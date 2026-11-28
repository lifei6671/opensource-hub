package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
	"github.com/lifei6671/opensource-hub/internal/ops"
)

// Real dedicated test bucket only; fresh UUID namespace, no remote deletion.
func TestR2ScheduledAutomation(t *testing.T) {
	if os.Getenv("HUB_R2_SCHEDULED_TEST") != "1" {
		t.Skip("dedicated R2 scheduled automation opt-in required")
	}
	var input struct {
		Schema      int    `json:"schema_version"`
		Environment string `json:"environment"`
		Endpoint    string `json:"endpoint"`
		Bucket      string `json:"bucket"`
		Prefix      string `json:"prefix"`
		Primary     struct {
			AccessKey string `json:"access_key_id"`
			SecretKey string `json:"secret_access_key"`
		} `json:"primary"`
		Reader struct {
			AccessKey string `json:"access_key_id"`
			SecretKey string `json:"secret_access_key"`
		} `json:"reader"`
	}
	b, e := os.ReadFile(os.Getenv("HUB_R2_TEST_CONFIG"))
	if e != nil {
		t.Fatal(e)
	}
	if json.Unmarshal(b, &input) != nil || input.Schema != 1 || input.Environment != "dedicated-test" || input.Prefix == "" {
		t.Fatal("dedicated-test configuration required")
	}
	independent := input.Primary.AccessKey != input.Reader.AccessKey
	if !independent && os.Getenv("HUB_R2_ALLOW_SHARED_TEST_READER") != "1" {
		t.Fatal("independent reader required; explicit shared test opt-in only provides partial readback coverage")
	}
	if !independent {
		t.Log("PARTIAL credential coverage: supplied reader reuses writer; read-only permission isolation NOT verified")
	}
	redact := func(s string) string {
		for _, v := range []string{input.Primary.AccessKey, input.Primary.SecretKey, input.Reader.AccessKey, input.Reader.SecretKey} {
			if v != "" {
				s = strings.ReplaceAll(s, v, "[redacted]")
			}
		}
		return s
	}
	must := func(step string, e error) {
		t.Helper()
		if e != nil {
			t.Fatalf("%s: %s", step, redact(e.Error()))
		}
	}
	run := uuid.NewString()
	root := t.TempDir()
	prefix := strings.TrimSuffix(input.Prefix, "/") + "/scheduled/" + run
	storage := func(part string) config.Storage {
		return config.Storage{Endpoint: input.Endpoint, Bucket: input.Bucket, Prefix: prefix + "/" + part, AccessKey: input.Primary.AccessKey, SecretKey: input.Primary.SecretKey}
	}
	c := config.Config{Environment: "test", SQLitePath: filepath.Join(root, "app.db"), StatePath: filepath.Join(root, "app.db.state.json"), Backup: storage("replica"), Snapshot: storage("snapshots")}
	c.SnapshotRead = c.Snapshot
	c.SnapshotRead.AccessKey = input.Reader.AccessKey
	c.SnapshotRead.SecretKey = input.Reader.SecretKey
	replica, e := objectstore.New(c.Backup)
	must("replica config", e)
	writer, e := objectstore.New(c.Snapshot)
	must("snapshot config", e)
	reader, e := objectstore.New(c.SnapshotRead)
	must("reader config", e)
	must("initialize", ops.Init(t.Context(), c, replica, "admin", "test-only-"+run))
	db, e := database.Open(c.SQLitePath, false)
	must("open", e)
	defer db.Close()
	_, e = ops.Snapshot(t.Context(), c, db, writer, filepath.Join(root, "scratch"), "scheduled-test", true)
	must("real snapshot upload/readback", e)
	must("remote recovery check", ops.VerifyLatest(t.Context(), c, db, reader, filepath.Join(root, "scratch")))
	entries, e := os.ReadDir(filepath.Join(root, "scratch"))
	must("scratch", e)
	if len(entries) != 0 {
		t.Fatal("scratch retained")
	}
	if independent && reader.Put(t.Context(), "reader-write-probe", strings.NewReader("must-not-write"), "text/plain", "") == nil {
		t.Fatal("reader credentials allow writing")
	}
	s, e := ops.LoadState(c.StatePath)
	must("state", e)
	if s.DownloadsEnabled {
		t.Fatal("verification opened downloads")
	}
	// This freshly initialized synthetic fixture has no historical events.
	// Acknowledge that empty baseline; downloads remain closed throughout.
	s.ReplayComplete = true
	must("empty fixture replay baseline", ops.SaveState(c.StatePath, s))
	var notices []ops.Notification
	var noticeMu sync.Mutex
	webhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n ops.Notification
		if e := json.NewDecoder(r.Body).Decode(&n); e != nil {
			t.Error(e)
		}
		noticeMu.Lock()
		notices = append(notices, n)
		noticeMu.Unlock()
		w.WriteHeader(204)
	}))
	defer webhook.Close()
	metrics := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "litestream_txid{db=%q} 1\nlitestream_sync_error_count 0\n", c.SQLitePath)
	}))
	defer metrics.Close()
	c.LitestreamMetricsURL = metrics.URL
	opt := ops.DefaultMonitorOptions()
	opt.WebhookURL = webhook.URL
	_, e = ops.Monitor(t.Context(), c, opt, replica, false)
	must("resolved webhook", e)
	must("record forced failure", ops.RecordOperation(c.StatePath, "snapshot", s, fmt.Errorf("synthetic failure")))
	_, e = ops.Monitor(t.Context(), c, opt, replica, false)
	must("firing webhook", e)
	_, e = ops.Monitor(t.Context(), c, opt, replica, false)
	must("dedupe", e)
	_, e = ops.Snapshot(t.Context(), c, db, writer, filepath.Join(root, "scratch"), "scheduled-test", true)
	must("repair snapshot", e)
	must("recheck", ops.VerifyLatest(t.Context(), c, db, reader, filepath.Join(root, "scratch")))
	_, e = ops.Monitor(t.Context(), c, opt, replica, false)
	must("recovery webhook", e)
	noticeMu.Lock()
	validNotices := len(notices) == 3 && notices[0].Status == "resolved" && notices[1].Status == "firing" && notices[2].Status == "resolved"
	noticeMu.Unlock()
	if !validNotices {
		t.Fatal("unexpected notification transition", notices)
	}
	must("close before Linux copy", db.Close())
	imageName, dockerContext := os.Getenv("HUB_ACCEPTANCE_IMAGE"), os.Getenv("HUB_ACCEPTANCE_DOCKER_CONTEXT")
	if imageName == "" || dockerContext == "" {
		t.Fatal("Linux candidate image and context required")
	}
	env := os.Environ()
	for k, v := range map[string]string{"APP_ENV": "test", "SQLITE_PATH": "/data/app.db", "OPS_STATE_PATH": "/data/app.db.state.json", "BACKUP_REPLICA_PREFIX": c.Backup.Prefix, "SNAPSHOT_R2_ENDPOINT": input.Endpoint, "SNAPSHOT_R2_BUCKET": input.Bucket, "SNAPSHOT_PREFIX": c.Snapshot.Prefix, "SNAPSHOT_R2_ACCESS_KEY_ID": input.Primary.AccessKey, "SNAPSHOT_R2_SECRET_ACCESS_KEY": input.Primary.SecretKey, "SNAPSHOT_READ_R2_ACCESS_KEY_ID": input.Reader.AccessKey, "SNAPSHOT_READ_R2_SECRET_ACCESS_KEY": input.Reader.SecretKey} {
		env = append(env, k+"="+v)
	}
	docker := func(args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", append([]string{"--context", dockerContext}, args...)...)
		cmd.Env = env
		out, e := cmd.CombinedOutput()
		if e != nil {
			return nil, fmt.Errorf("%v: %s", e, redact(string(out)))
		}
		return out, nil
	}
	name := "hub-scheduled-" + run
	volume := name + "-data"
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", "--context", dockerContext, "rm", "-f", name)
		out, e := cmd.CombinedOutput()
		if e != nil && !strings.Contains(strings.ToLower(string(out)), "no such container") {
			t.Errorf("test container cleanup failed: %s", redact(string(out)))
		}
	}()
	_, e = docker("volume", "create", volume)
	must("Linux volume", e)
	_, e = docker("create", "--name", name, "--user", "0:0", "-v", volume+":/data", "--entrypoint", "sleep", imageName, "600")
	must("copy container", e)
	for _, file := range []string{"app.db", "app.db.state.json", "app.db.state.json.snapshot.json", "app.db.state.json.restore-check.json"} {
		_, e = docker("cp", filepath.Join(root, file), name+":/data/"+file)
		must("copy isolated database", e)
	}
	_, e = docker("start", name)
	must("copy helper start", e)
	_, e = docker("exec", name, "chown", "-R", "10001:10001", "/data")
	must("data ownership", e)
	_, e = docker("rm", "-f", name)
	must("remove copy helper", e)
	for _, command := range [][]string{{"snapshot", "--temporary", "--out", "/data/maintenance"}, {"restore-check", "--latest", "--out", "/data/maintenance"}} {
		args := []string{"run", "--rm", "--name", name, "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--tmpfs", "/tmp:size=256m,mode=1777", "-v", volume + ":/data", "--entrypoint", "ops"}
		for _, k := range []string{"APP_ENV", "SQLITE_PATH", "OPS_STATE_PATH", "BACKUP_REPLICA_PREFIX", "SNAPSHOT_R2_ENDPOINT", "SNAPSHOT_R2_BUCKET", "SNAPSHOT_PREFIX", "SNAPSHOT_R2_ACCESS_KEY_ID", "SNAPSHOT_R2_SECRET_ACCESS_KEY", "SNAPSHOT_READ_R2_ACCESS_KEY_ID", "SNAPSHOT_READ_R2_SECRET_ACCESS_KEY"} {
			if !independent && strings.HasPrefix(k, "SNAPSHOT_READ_") {
				continue
			}
			args = append(args, "-e", k)
		}
		args = append(args, imageName)
		args = append(args, command...)
		_, e = docker(args...)
		must("Linux "+command[0], e)
	}
	id, e := docker("image", "inspect", "--format", "{{.Id}}", imageName)
	must("candidate identity", e)
	report := map[string]any{"run_id": run, "remote_prefix": prefix, "image_id": strings.TrimSpace(string(id)), "linux_volume": volume, "independent_reader_write_denied": independent, "shared_test_reader": !independent, "notification_statuses": []string{"resolved", "firing", "resolved"}, "notification_deduplication": true, "scratch_cleaned": true, "downloads_closed": true, "linux_snapshot_and_restore_check": true, "observed_at": time.Now().UTC()}
	if output := os.Getenv("HUB_SCHEDULED_REPORT"); output != "" {
		b, e := json.MarshalIndent(report, "", "  ")
		must("report JSON", e)
		must("report", os.WriteFile(output, b, 0600))
	}
	t.Logf("R2/Linux scheduled automation passed; run=%s", run)
}
