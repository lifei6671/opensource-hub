package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/auth"
	"github.com/lifei6671/opensource-hub/internal/backup"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/download"
	"github.com/lifei6671/opensource-hub/internal/media"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
	"github.com/lifei6671/opensource-hub/internal/ops"
	"github.com/lifei6671/opensource-hub/internal/security"
)

// Deliberately separate from normal CI: real writes only under a fresh UUID in
// the operator-designated dedicated test bucket. No remote objects are deleted.
func TestR2P2LaunchDisaster(t *testing.T) {
	if os.Getenv("HUB_R2_LAUNCH_DRILL") != "1" {
		t.Skip("explicit R2/Docker disaster drill opt-in required")
	}
	path, binary, imageName, dockerContext := os.Getenv("HUB_R2_TEST_CONFIG"), os.Getenv("HUB_LITESTREAM_BIN"), os.Getenv("HUB_ACCEPTANCE_IMAGE"), os.Getenv("HUB_ACCEPTANCE_DOCKER_CONTEXT")
	if path == "" || binary == "" || imageName == "" || dockerContext == "" {
		t.Fatal("dedicated config, Litestream probe binary, Docker context and candidate image required")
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
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if json.Unmarshal(b, &input) != nil || input.Schema != 1 || input.Environment != "dedicated-test" || input.Prefix == "" {
		t.Fatal("isolated dedicated-test configuration required")
	}
	redact := func(s string) string {
		for _, secret := range []string{input.Primary.AccessKey, input.Primary.SecretKey, input.Reader.AccessKey, input.Reader.SecretKey} {
			if secret != "" {
				s = strings.ReplaceAll(s, secret, "[redacted]")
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
	root := os.Getenv("HUB_R2_LAUNCH_ARTIFACT_DIR")
	if root == "" {
		root = t.TempDir()
	}
	root, e = filepath.Abs(root)
	must("artifact path", e)
	must("new artifact directory", os.MkdirAll(root, 0700))
	run := uuid.NewString()
	prefix := strings.TrimSuffix(input.Prefix, "/") + "/opensource-hub-launch/" + run + "/"
	storage := func(part string) config.Storage {
		return config.Storage{Endpoint: input.Endpoint, Bucket: input.Bucket, AccessKey: input.Primary.AccessKey, SecretKey: input.Primary.SecretKey, Prefix: prefix + part}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Minute)
	defer cancel()
	c := config.Config{Environment: "test", SQLitePath: filepath.Join(root, "live.db"), StatePath: filepath.Join(root, "live.db.state.json"), Backup: storage("replica-original"), SecurityEvent: storage("events"), Snapshot: storage("snapshots"), Media: storage("media")}
	replica, e := objectstore.New(c.Backup)
	must("replica store", e)
	events, e := objectstore.New(c.SecurityEvent)
	must("event store", e)
	snapshots, e := objectstore.New(c.Snapshot)
	must("snapshot store", e)
	password := "drill-only-" + uuid.NewString()
	must("initialize isolated database", ops.Init(ctx, c, replica))
	db, e := database.Open(c.SQLitePath, false)
	must("open source", e)
	defer db.Close()
	appUID, collectionUID := uuid.NewString(), uuid.NewString()
	_, e = db.Write.ExecContext(ctx, `INSERT INTO apps(id,resource_uid,slug,name,visibility,approval_state,license,created_at,updated_at) VALUES(1,?,'drill-blocked','Drill restricted','published','approved','MIT',1,1),(2,?,'drill-public','Drill public','published','approved','MIT',1,1);
INSERT INTO collections(id,resource_uid,slug,title,visibility,created_at,updated_at) VALUES(1,?,'drill-collection','Drill collection','published',1,1);
INSERT INTO collection_apps VALUES(1,1,0);INSERT INTO app_upstreams(id,app_id,provider,external_id,owner,repository,repository_url,sync_enabled) VALUES(1,1,'github','101','drill','one','https://github.com/drill/one',0),(2,2,'github','102','drill','two','https://github.com/drill/two',0);
INSERT INTO releases(id,app_id,upstream_id,external_release_id,tag_name,visibility,synced_at) VALUES(1,1,1,'201','v1','published',1),(2,2,2,'202','v1','published',1);
INSERT INTO release_assets(id,release_id,external_asset_id,filename,size_bytes,official_url,upstream_updated_at,visibility) VALUES(1,1,'301','one.zip',1,'https://github.com/drill/one/releases/download/v1/one.zip',1,'published'),(2,2,'302','two.zip',1,'https://github.com/drill/two/releases/download/v1/two.zip',1,'published');
INSERT INTO sync_jobs(upstream_id,kind,state,lease_until,lease_token,next_run_at,created_at,updated_at) VALUES(1,'releases','running',9999999999,'drill-lease',0,1,1)`, appUID, uuid.NewString(), collectionUID)
	must("seed metadata", e)
	svc := download.Service{DB: db, Config: c}
	_, e = svc.Reconcile(ctx, 0)
	must("seed official sources", e)
	sessions, e := auth.New(db, password)
	must("sessions", e)
	_, _, e = sessions.Login(ctx, password, "127.0.0.1", "")
	must("seed session", e)
	images, e := media.New(c.Media, "https://assets.example.invalid")
	must("media store", e)
	var pngData bytes.Buffer
	must("encode image", png.Encode(&pngData, image.NewNRGBA(image.Rect(0, 0, 2, 2))))
	pngHash := sha256.Sum256(pngData.Bytes())
	mediaHash := hex.EncodeToString(pngHash[:])
	mediaKey, e := images.PutEncoded(ctx, "icons", "png", pngData.Bytes())
	must("real media write", e)
	_, e = db.Write.ExecContext(ctx, `INSERT INTO media(id,object_key,sha256,content_type,size_bytes,width,height,created_at) VALUES(1,?,?,'image/png',?,2,2,1);INSERT INTO app_media VALUES(1,1,'icon',0,'Drill image')`, mediaKey, mediaHash, pngData.Len())
	must("media reference", e)
	manifest, e := backup.Export(ctx, db, filepath.Join(root, "snapshots"), "p2-launch")
	must("snapshot", e)
	must("real snapshot upload", backup.Upload(ctx, snapshots, manifest))
	// Prove a real authentication failure cannot initialize an empty database.
	badCfg := c.Backup
	badCfg.Prefix = prefix + "denied-init"
	badCfg.SecretKey = "invalid-drill-signature-not-a-real-secret"
	bad, e := objectstore.New(badCfg)
	must("negative storage configuration", e)
	denied := c
	denied.SQLitePath = filepath.Join(root, "must-not-exist.db")
	denied.StatePath = denied.SQLitePath + ".state.json"
	denied.Backup = badCfg
	denyCtx, denyCancel := context.WithTimeout(ctx, 20*time.Second)
	errDenied := ops.Init(denyCtx, denied, bad)
	denyCancel()
	if errDenied == nil {
		t.Fatal("invalid signature initialized a database")
	}
	if _, e = os.Stat(denied.SQLitePath); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("denied init left a database")
	}
	appEvent := security.NewEvent(security.Resource{Kind: "app", UID: appUID}, "block", "P2 disaster restriction")
	must("local restriction", security.Restrict(ctx, db.Write, appEvent))
	badEventsCfg := c.SecurityEvent
	badEventsCfg.SecretKey = badCfg.SecretKey
	badEvents, e := objectstore.New(badEventsCfg)
	must("negative events store", e)
	failureCtx, failureCancel := context.WithTimeout(ctx, 20*time.Second)
	flushErr := security.Flush(failureCtx, db.Write, badEvents)
	failureCancel()
	if flushErr == nil {
		t.Fatal("invalid signature uploaded an event")
	}
	var visibility string
	must("local ban after upload failure", db.Read.QueryRowContext(ctx, "SELECT visibility FROM apps WHERE id=1").Scan(&visibility))
	if visibility != "blocked" {
		t.Fatal("remote failure undid restriction")
	}
	_, e = db.Write.ExecContext(ctx, "UPDATE security_event_outbox SET next_attempt_at=0")
	must("make explicit retry due", e)
	must("collection restriction", security.Restrict(ctx, db.Write, security.NewEvent(security.Resource{Kind: "collection", UID: collectionUID}, "block", "P2 collection restriction")))
	must("retry real event upload", security.Flush(ctx, db.Write, events))
	// Independent read credentials retrieve the snapshot and historical media.
	readCfg := c.Snapshot
	readCfg.AccessKey = input.Reader.AccessKey
	readCfg.SecretKey = input.Reader.SecretKey
	reader, e := objectstore.New(readCfg)
	must("reader", e)
	m, e := backup.ReadManifest(manifest)
	must("manifest", e)
	downloadDir := filepath.Join(root, "remote-snapshot")
	must("download directory", os.Mkdir(downloadDir, 0700))
	for _, name := range []string{m.File, m.File + ".json"} {
		r, e := reader.Get(ctx, name)
		must("independent snapshot read", e)
		out, e := os.OpenFile(filepath.Join(downloadDir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		must("new downloaded object", e)
		_, e = io.Copy(out, r)
		must("read object", errors.Join(e, r.Close(), out.Close()))
	}
	remoteManifest := filepath.Join(downloadDir, m.File+".json")
	_, e = backup.Verify(ctx, remoteManifest)
	must("remote snapshot integrity", e)
	mediaReadCfg := c.Media
	mediaReadCfg.AccessKey = input.Reader.AccessKey
	mediaReadCfg.SecretKey = input.Reader.SecretKey
	mediaReader, e := objectstore.New(mediaReadCfg)
	must("media reader", e)
	r, e := mediaReader.Get(ctx, strings.TrimPrefix(mediaKey, c.Media.Prefix+"/"))
	must("historical image read", e)
	raw, e := io.ReadAll(r)
	must("image bytes", errors.Join(e, r.Close()))
	if !bytes.Equal(raw, pngData.Bytes()) {
		t.Fatal("historical image changed")
	}
	// Corrupt a NEW local copy; never touch the original or remote snapshot.
	corrupt := filepath.Join(root, "corrupt")
	must("corrupt directory", os.Mkdir(corrupt, 0700))
	original, e := os.ReadFile(filepath.Join(downloadDir, m.File))
	must("read downloaded snapshot", e)
	original[len(original)/2] ^= 1
	must("corrupt copy", os.WriteFile(filepath.Join(corrupt, m.File), original, 0600))
	manifestBytes, e := os.ReadFile(remoteManifest)
	must("manifest bytes", e)
	must("copy manifest", os.WriteFile(filepath.Join(corrupt, m.File+".json"), manifestBytes, 0600))
	if _, e = backup.Verify(ctx, filepath.Join(corrupt, m.File+".json")); e == nil {
		t.Fatal("corrupt snapshot passed")
	}
	// Restore the genuinely OLD snapshot, which predates both restrictions.
	historical := c
	historical.SQLitePath = filepath.Join(root, "historical.db")
	historical.StatePath = historical.SQLitePath + ".state.json"
	historical.Backup = storage("replica-historical")
	historicalReplica, e := objectstore.New(historical.Backup)
	must("historical replica", e)
	historicalStage := filepath.Join(root, "historical-stage.db")
	_, e = backup.Extract(ctx, remoteManifest, historicalStage)
	must("extract historical snapshot", e)
	historicalStart := time.Now()
	must("restore genuinely historical snapshot", ops.Restore(ctx, historical, historicalReplica, events, historicalStage, true))
	historicalDuration := time.Since(historicalStart)
	history, e := database.Open(historical.SQLitePath, false)
	must("historical result", e)
	for query, want := range map[string]string{"SELECT visibility FROM apps WHERE id=1": "blocked", "SELECT visibility FROM collections WHERE id=1": "blocked", "SELECT object_key FROM media WHERE id=1": mediaKey} {
		var got string
		must("historical replay invariant", history.Read.QueryRowContext(ctx, query).Scan(&got))
		if got != want {
			t.Fatal("historical replay did not restrict old state", query)
		}
	}
	must("close historical check", history.Close())
	historicalState, e := ops.LoadState(historical.StatePath)
	must("historical gate", e)
	if historicalState.DownloadsEnabled || !historicalState.ReplayComplete {
		t.Fatal("historical gate unsafe")
	}
	// A real invalid-signature event read must fail closed before installation.
	failedRecovery := c
	failedRecovery.SQLitePath = filepath.Join(root, "denied-recovery.db")
	failedRecovery.StatePath = failedRecovery.SQLitePath + ".state.json"
	failedRecovery.Backup = storage("replica-denied-replay")
	failedReplica, e := objectstore.New(failedRecovery.Backup)
	must("failed recovery destination", e)
	failedStage := filepath.Join(root, "denied-recovery-stage.db")
	_, e = backup.Extract(ctx, remoteManifest, failedStage)
	must("failure-path snapshot", e)
	replayCtx, replayCancel := context.WithTimeout(ctx, 25*time.Second)
	replayErr := ops.Restore(replayCtx, failedRecovery, failedReplica, badEvents, failedStage, true)
	replayCancel()
	if replayErr == nil {
		t.Fatal("invalid event signature allowed restore")
	}
	if _, e = os.Stat(failedRecovery.SQLitePath); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("failed replay installed database")
	}
	closedState, e := ops.LoadState(failedRecovery.StatePath)
	must("failed replay external gate", e)
	if closedState.DownloadsEnabled || closedState.ReplayComplete {
		t.Fatal("failed replay gate open")
	}
	state, e := ops.LoadState(c.StatePath)
	must("load original gate", e)
	must("complete empty/original replay", security.Replay(ctx, db.Write, events))
	state.ReplayComplete = true
	must("original state", ops.SaveState(c.StatePath, state))
	var baseline int
	must("baseline marker count", db.Read.QueryRowContext(ctx, "SELECT count(*) FROM audit_logs").Scan(&baseline))
	must("close source before copying", db.Close())
	report := map[string]any{"run_id": run, "remote_run_prefix": prefix, "started_at": time.Now().UTC(), "snapshot_hash_verified": true, "corrupt_snapshot_rejected": true, "invalid_signature_init_refused": true, "failed_event_upload_kept_local_block": true, "historical_media_independent_read": true, "snapshot_bytes": m.DatabaseSize}
	report["historical_snapshot_restore_ms"] = historicalDuration.Milliseconds()
	report["failed_remote_replay_closed_gate"] = true
	secrets := map[string]string{"ADMIN_PASSWORD": password, "BACKUP_R2_ENDPOINT": input.Endpoint, "BACKUP_R2_BUCKET": input.Bucket, "BACKUP_R2_ACCESS_KEY_ID": input.Primary.AccessKey, "BACKUP_R2_SECRET_ACCESS_KEY": input.Primary.SecretKey, "BACKUP_REPLICA_PREFIX": c.Backup.Prefix, "SECURITY_EVENT_R2_ENDPOINT": input.Endpoint, "SECURITY_EVENT_R2_BUCKET": input.Bucket, "SECURITY_EVENT_R2_ACCESS_KEY_ID": input.Primary.AccessKey, "SECURITY_EVENT_R2_SECRET_ACCESS_KEY": input.Primary.SecretKey, "SECURITY_EVENT_PREFIX": c.SecurityEvent.Prefix, "APP_ENV": "test", "SQLITE_PATH": "/data/live.db", "OPS_STATE_PATH": "/data/live.db.state.json", "JIEBA_DICT_DIR": "/opt/hub/dict"}
	// Secrets travel via the child environment, never CLI values or config files.
	childEnv := os.Environ()
	for k, v := range secrets {
		childEnv = append(childEnv, k+"="+v)
	}
	docker := func(ctx context.Context, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "docker", append([]string{"--context", dockerContext}, args...)...)
		cmd.Env = childEnv
		return cmd.CombinedOutput()
	}
	var stopped []string
	// Register every executing container before Docker can start it. A cancelled
	// CLI does not stop a detached/--rm container on the remote Docker engine.
	defer func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cleanCancel()
		for i := len(stopped) - 1; i >= 0; i-- {
			n := stopped[i]
			docker(cleanCtx, "unpause", n) // harmless for non-paused/missing containers
			docker(cleanCtx, "stop", "--timeout", "5", n)
			out, err := docker(cleanCtx, "inspect", "--format", "{{.State.Running}}", n)
			if err != nil && strings.Contains(strings.ToLower(string(out)), "no such") {
				continue // --rm container already removed.
			}
			if err == nil && strings.TrimSpace(string(out)) == "false" {
				continue
			}
			docker(cleanCtx, "kill", n)
			out, err = docker(cleanCtx, "inspect", "--format", "{{.State.Running}}", n)
			if (err != nil && !strings.Contains(strings.ToLower(string(out)), "no such")) || (err == nil && strings.TrimSpace(string(out)) != "false") {
				t.Errorf("could not confirm drill container stopped: %s", n)
			}
		}
	}()
	do := func(args ...string) []byte {
		t.Helper()
		if args[0] == "run" {
			name := ""
			for i, arg := range args {
				if arg == "--name" && i+1 < len(args) {
					name = args[i+1]
				}
			}
			if name == "" {
				name = "hub-drill-step-" + uuid.NewString()
				args = append([]string{"run", "--name", name}, args[1:]...)
			}
			stopped = append(stopped, name)
		}
		out, e := docker(ctx, args...)
		if e != nil {
			t.Fatalf("Docker %s: %s: %v", args[0], redact(string(out)), e)
		}
		return out
	}
	checkSandbox := func(container string) map[string]string {
		t.Helper()
		status := string(do("exec", container, "cat", "/proc/1/status"))
		fields := map[string]string{}
		for _, line := range strings.Split(status, "\n") {
			if key, value, ok := strings.Cut(line, ":"); ok {
				fields[key] = strings.TrimSpace(value)
			}
		}
		if fields["NoNewPrivs"] != "1" || fields["CapEff"] != "0000000000000000" || fields["CapBnd"] != "0000000000000000" || !strings.HasPrefix(fields["Uid"], "10001\t") {
			t.Fatal("drill runtime sandbox not applied")
		}
		readOnly := strings.TrimSpace(string(do("inspect", "--format", "{{.HostConfig.ReadonlyRootfs}}", container)))
		if readOnly != "true" {
			t.Fatal("drill root filesystem is writable")
		}
		return map[string]string{"uid": fields["Uid"], "cap_eff": fields["CapEff"], "cap_bnd": fields["CapBnd"], "no_new_privs": fields["NoNewPrivs"], "read_only_root": readOnly}
	}
	envArgs := func(values map[string]string) []string {
		a := []string{}
		for k := range values {
			a = append(a, "-e", k)
		}
		return a
	}
	name := "hub-drill-" + strings.ReplaceAll(run, "-", "")[:12]
	vol, netName, stage, replicatorName := name+"-data", name+"-net", name+"-stage", name+"-replica"
	do("volume", "create", vol)
	do("network", "create", netName)
	do("run", "-d", "--name", stage, "--network", "none", "--user", "0:0", "-v", vol+":/data", "--entrypoint", "sleep", imageName, "1800")
	do("cp", c.SQLitePath, stage+":/data/live.db")
	do("cp", c.StatePath, stage+":/data/live.db.state.json")
	cfg := map[string]any{"addr": ":9090", "snapshot": map[string]string{"interval": "24h", "retention": "168h"}, "l0-retention": "24h", "validation": map[string]string{"interval": "6h"}, "shutdown-sync-timeout": "30s", "dbs": []any{map[string]any{"path": "/data/live.db", "replica": map[string]any{"type": "s3", "bucket": input.Bucket, "path": c.Backup.Prefix, "endpoint": input.Endpoint, "region": "auto", "access-key-id": "${BACKUP_R2_ACCESS_KEY_ID}", "secret-access-key": "${BACKUP_R2_SECRET_ACCESS_KEY}", "force-path-style": true, "sync-interval": "1s", "auto-recover": false}}}}
	cfgBytes, e := json.MarshalIndent(cfg, "", "  ")
	must("replica config", e)
	cfgPath := filepath.Join(root, "source.public.json")
	must("write nonsecret config", os.WriteFile(cfgPath, cfgBytes, 0600))
	do("cp", cfgPath, stage+":/data/source.json")
	do("exec", stage, "chown", "-R", "10001:10001", "/data")
	common := []string{"--rm", "--network", netName, "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges=true", "--tmpfs", "/tmp:size=256m,mode=1777", "-v", vol + ":/data"}
	common = append(common, envArgs(secrets)...)
	start := append([]string{"run", "-d", "--name", replicatorName, "--network-alias", "replica"}, common...) // remove --rm so exit/logs remain inspectable
	for i := 0; i < len(start); i++ {
		if start[i] == "--rm" {
			start = append(start[:i], start[i+1:]...)
			break
		}
	}
	start = append(start, "--entrypoint", "ops", imageName, "replicate", "--litestream-config", "/data/source.json")
	do(start...)
	report["image"] = strings.TrimSpace(string(do("image", "inspect", imageName, "--format", "{{.Id}}")))
	// Read-only native restore probes use the independent reader environment.
	probeCfg := map[string]any{}
	must("copy probe configuration", json.Unmarshal(cfgBytes, &probeCfg))
	probeCfg["dbs"].([]any)[0].(map[string]any)["path"] = c.SQLitePath
	probeCfgBytes, e := json.MarshalIndent(probeCfg, "", "  ")
	must("probe configuration", e)
	probeCfgPath := filepath.Join(root, "probe.public.json")
	must("write probe configuration", os.WriteFile(probeCfgPath, probeCfgBytes, 0600))
	probeEnv := append(os.Environ(), "BACKUP_R2_ACCESS_KEY_ID="+input.Reader.AccessKey, "BACKUP_R2_SECRET_ACCESS_KEY="+input.Reader.SecretKey)
	probe := func() (int, error) {
		dir, e := os.MkdirTemp(root, "probe-")
		if e != nil {
			return 0, e
		}
		destination := filepath.Join(dir, "live.db")
		probeCtx, probeCancel := context.WithTimeout(ctx, 35*time.Second)
		defer probeCancel()
		cmd := exec.CommandContext(probeCtx, binary, "restore", "-config", probeCfgPath, "-o", destination, c.SQLitePath)
		cmd.Env = probeEnv
		out, e := cmd.CombinedOutput()
		if e != nil {
			return 0, fmt.Errorf("read-only restore: %s", redact(string(out)))
		}
		candidate, e := database.Open(destination, false)
		if e != nil {
			return 0, e
		}
		defer candidate.Close()
		if e = candidate.Integrity(ctx); e != nil {
			return 0, e
		}
		var n int
		e = candidate.Read.QueryRowContext(ctx, "SELECT count(*) FROM audit_logs").Scan(&n)
		return n, e
	}
	waitFor := func(want int) {
		t.Helper()
		deadline := time.Now().Add(100 * time.Second)
		for {
			n, e := probe()
			if e == nil && n >= want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("remote marker %d was not restorable; last count %d, error %v", want, n, e)
			}
			time.Sleep(time.Second)
		}
	}
	waitFor(baseline)
	report["replicator_security"] = checkSandbox(replicatorName)
	metricsScript := filepath.Join(root, "metrics-check.js")
	must("write metrics probe", os.WriteFile(metricsScript, []byte(`import http from 'k6/http'; import {check} from 'k6'; export const options={vus:1,iterations:1,thresholds:{checks:['rate==1']}}; export default function(){ const r=http.get('http://replica:9090/metrics'); check(r,{'metrics HTTP 200':r=>r.status===200}); console.log('BEGIN_METRICS\n'+r.body+'\nEND_METRICS'); }`), 0600))
	do("cp", metricsScript, stage+":/data/metrics-check.js")
	do("exec", stage, "chmod", "0644", "/data/metrics-check.js")
	metricsOutput := string(do("run", "--rm", "--network", netName, "-v", vol+":/data:ro", "grafana/k6:1.8.3@sha256:2cd9cd09e4119340a122aaf06f30cf3009c19db23b87954909fba0d3eda58e08", "run", "--quiet", "--log-format", "raw", "/data/metrics-check.js"))
	_, metricsBody, found := strings.Cut(metricsOutput, "BEGIN_METRICS\n")
	if !found {
		t.Fatal("metrics probe did not return exporter data")
	}
	metricsBody, _, found = strings.Cut(metricsBody, "\nEND_METRICS")
	if !found {
		t.Fatal("incomplete exporter data")
	}
	must("save exporter evidence", os.WriteFile(filepath.Join(root, "replication-metrics.txt"), []byte(metricsBody), 0600))
	metricsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, metricsBody) }))
	metrics := ops.ReadReplicationMetrics(ctx, metricsServer.URL+"/metrics", "/data/live.db")
	metricsServer.Close()
	if metrics.Status != "available" || metrics.LagSeconds != nil || len(metrics.Values) == 0 {
		t.Fatal("actual exporter data incompatible with ops metrics adapter")
	}
	report["replication_metrics"] = metrics
	duplicateName := name + "-duplicate"
	stopped = append(stopped, duplicateName)
	duplicate := append([]string{"run", "--name", duplicateName}, common...)
	duplicate = append(duplicate, "--entrypoint", "ops", imageName, "replicate", "--litestream-config", "/data/source.json")
	duplicateCtx, duplicateCancel := context.WithTimeout(ctx, 10*time.Second)
	duplicateOut, duplicateErr := docker(duplicateCtx, duplicate...)
	duplicateCancel()
	if duplicateErr == nil || !strings.Contains(string(duplicateOut), "holds") {
		t.Fatalf("second replica was not fenced: %s", redact(string(duplicateOut)))
	}
	report["second_replica_fenced"] = true
	marker := func() {
		t.Helper()
		args := append([]string{"run"}, common...)
		args = append(args, "--entrypoint", "ops", imageName, "enable-downloads", "--reviewed")
		do(args...)
	}
	partitionOut, partitionErr := docker(ctx, "network", "disconnect", netName, replicatorName)
	networkDisconnected := partitionErr == nil
	if partitionErr != nil {
		if os.Getenv("HUB_R2_LAUNCH_PAUSE_FALLBACK") != "1" || !strings.Contains(string(partitionOut), "Kiri cannot disconnect a container from its first network") {
			t.Fatalf("network fault injection: %s: %v", redact(string(partitionOut)), partitionErr)
		}
		// Explicit partial-coverage mode: process pause is a different failure
		// scenario and MUST NOT be reported as a network partition/reconnect.
		do("pause", replicatorName)
		report["network_fault_not_tested_reason"] = "Kiri cannot detach first network; internal-first topology also has no external route; rerun network fault on target Linux Docker host"
	}
	report["network_partition_tested"] = networkDisconnected
	marker()
	ackPartition := time.Now()
	n, e := probe()
	must("restore during network partition", e)
	if n != baseline {
		t.Fatal("partitioned write unexpectedly present", n, baseline)
	}
	if networkDisconnected {
		do("network", "connect", netName, replicatorName)
	} else {
		do("unpause", replicatorName)
	}
	waitFor(baseline + 1)
	if networkDisconnected {
		report["partition_commit_to_restorable_ms"] = time.Since(ackPartition).Milliseconds()
		report["network_partition_reconnected"] = true
	} else {
		report["process_pause_commit_to_restorable_ms"] = time.Since(ackPartition).Milliseconds()
		report["process_pause_resumed"] = true
	}
	ackTimes := []time.Time{}
	for i := 0; i < 8; i++ {
		marker()
		ackTimes = append(ackTimes, time.Now().UTC())
		if i < 7 {
			time.Sleep(time.Second)
		}
	}
	crashAt := time.Now().UTC()
	do("kill", "--signal", "KILL", replicatorName)
	latest, e := probe()
	must("restore after forced crash", e)
	lost := baseline + 1 + len(ackTimes) - latest
	if lost < 0 || lost > len(ackTimes) {
		t.Fatal("invalid recovered marker count", latest)
	}
	rpo := float64(0)
	if lost > 0 {
		last := latest - (baseline + 1) - 1
		if last >= 0 {
			rpo = crashAt.Sub(ackTimes[last]).Seconds()
		} else {
			rpo = crashAt.Sub(ackPartition).Seconds()
		}
	}
	report["crash_at"] = crashAt
	report["acknowledged_marker_times"] = ackTimes
	report["acknowledged_markers"] = 8
	report["lost_acknowledged_markers"] = lost
	report["observed_rpo_seconds"] = rpo
	report["rpo_measurement"] = "at least 1s between each previous acknowledgment and next write; 0 means no acknowledged marker lost in this sample"
	logs := do("logs", replicatorName)
	must("sanitized replica log", os.WriteFile(filepath.Join(root, "replica.log"), []byte(redact(string(logs))), 0600))
	// Simulate total local disk loss by restoring into a DIFFERENT, empty volume.
	recoveryVol, recoveryStage := name+"-recovered", name+"-recovery-stage"
	do("volume", "create", recoveryVol)
	do("run", "-d", "--name", recoveryStage, "--user", "0:0", "--network", "none", "-v", recoveryVol+":/data", "--entrypoint", "sleep", imageName, "1800")
	do("cp", cfgPath, recoveryStage+":/data/source.json")
	do("exec", recoveryStage, "chown", "-R", "10001:10001", "/data")
	newPrefix := prefix + "replica-recovered"
	recoverEnv := recoveryEnvironment(secrets, newPrefix)
	recoverBase := []string{"run", "--rm", "--network", netName, "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges=true", "--tmpfs", "/tmp:size=256m,mode=1777", "-v", recoveryVol + ":/data"}
	recoverBase = append(recoverBase, recoverEnv...)
	rtoStart := time.Now()
	restoreArgs := append(append([]string{}, recoverBase...), "--entrypoint", "ops", imageName, "restore", "--source-db", "/data/live.db", "--litestream-config", "/data/source.json", "--stopped-old-writer")
	do(restoreArgs...)
	// The recovery gate is inspected before any manual enable operation.
	do("cp", recoveryStage+":/data/recovered.db.state.json", filepath.Join(root, "recovered.state.json"))
	recoveredState, e := ops.LoadState(filepath.Join(root, "recovered.state.json"))
	must("recovered state", e)
	if recoveredState.DownloadsEnabled || !recoveredState.ReplayComplete || recoveredState.ReplicaPrefix == state.ReplicaPrefix {
		t.Fatal("recovery gate or generation invalid")
	}
	checkArgs := append(append([]string{}, recoverBase...), "--entrypoint", "ops", imageName, "export", "--out", "/data/exports")
	exportPath := strings.TrimSpace(string(do(checkArgs...)))
	do("cp", recoveryStage+":"+exportPath, filepath.Join(root, "recovered-manifest.json"))
	m2, e := backup.ReadManifest(filepath.Join(root, "recovered-manifest.json"))
	must("recovery export manifest", e)
	do("cp", recoveryStage+":"+filepath.ToSlash(filepath.Dir(exportPath))+"/"+m2.File, filepath.Join(root, m2.File))
	_, e = backup.Verify(ctx, filepath.Join(root, "recovered-manifest.json"))
	must("recovery export verification", e)
	finalDB := filepath.Join(root, "verified-recovery.db")
	_, e = backup.Extract(ctx, filepath.Join(root, "recovered-manifest.json"), finalDB)
	must("independent recovered copy", e)
	final, e := database.Open(finalDB, false)
	must("open recovered copy", e)
	defer final.Close()
	for query, want := range map[string]string{"SELECT visibility FROM apps WHERE id=1": "blocked", "SELECT visibility FROM collections WHERE id=1": "blocked", "SELECT object_key FROM media WHERE id=1": mediaKey} {
		var got string
		must("recovered invariant", final.Read.QueryRowContext(ctx, query).Scan(&got))
		if got != want {
			t.Fatal("recovered state mismatch", query)
		}
	}
	for query, want := range map[string]int{"SELECT count(*) FROM admin_sessions": 0, "SELECT count(*) FROM sync_jobs WHERE state='running' OR lease_token IS NOT NULL": 0, "SELECT count(*) FROM app_search WHERE rowid=1": 0, "SELECT count(*) FROM apps": 2} {
		var got int
		must("recovered count", final.Read.QueryRowContext(ctx, query).Scan(&got))
		if got != want {
			t.Fatal("recovered count mismatch", query, got)
		}
	}
	report["linux_restore_export_verify_ms"] = time.Since(rtoStart).Milliseconds()
	serverArgs := append([]string{"run", "-d", "--network-alias", "recovered", "-e", "APP_ADDR=0.0.0.0:8080", "-e", "APP_BASE_URL=http://recovered:8080", "-e", "SOURCE_HEALTH_CHECKS_ENABLED=false"}, recoverBase[1:]...)
	serverName := name + "-recovered-app"
	serverArgs = append(serverArgs, "--name", serverName, imageName)
	do(serverArgs...)
	readyDeadline := time.Now().Add(45 * time.Second)
	for {
		_, err := docker(ctx, "exec", serverName, "ops", "healthcheck")
		if err == nil {
			break
		}
		if time.Now().After(readyDeadline) {
			t.Fatal("restored server did not become ready")
		}
		time.Sleep(time.Second)
	}
	report["restored_server_security"] = checkSandbox(serverName)
	readinessScript := filepath.Join(root, "recovery-check.js")
	must("write public recovery probe", os.WriteFile(readinessScript, []byte(`import http from 'k6/http'; import {check} from 'k6'; export const options={vus:1,iterations:1,maxRedirects:0,thresholds:{checks:['rate==1']}}; export default function(){ for(const [path,status] of [['/readyz',200],['/apps/drill-public',200],['/download/2/2',503]]) { const r=http.get('http://recovered:8080'+path); check(r,{[path]:r=>r.status===status}); } }`), 0600))
	do("cp", readinessScript, recoveryStage+":/data/recovery-check.js")
	do("exec", recoveryStage, "chmod", "0644", "/data/recovery-check.js")
	do("run", "--rm", "--network", netName, "-v", recoveryVol+":/data:ro", "grafana/k6:1.8.3@sha256:2cd9cd09e4119340a122aaf06f30cf3009c19db23b87954909fba0d3eda58e08", "run", "--quiet", "/data/recovery-check.js")
	report["linux_recovery_ready_ms"] = time.Since(rtoStart).Milliseconds()
	report["restored_server_ready_and_download_503"] = true
	report["rto_scope"] = "fresh Linux volume, remote restore, event replay, generation claim, export, independent integrity verification, server startup, readyz/public page and closed download HTTP checks; excludes DNS/TLS/manual traffic switch"
	report["downloads_enabled"] = false
	report["sessions_revoked"] = true
	report["leases_reset"] = true
	report["historical_app_and_collection_blocks_replayed"] = true
	report["replica_volumes"] = []string{vol, recoveryVol}
	report["completed_at"] = time.Now().UTC()
	encoded, e := json.MarshalIndent(report, "", "  ")
	must("report", e)
	must("save report", os.WriteFile(filepath.Join(root, "report.json"), encoded, 0600))
	// Save the verified compressed hash as evidence, not a claim of remote RPO.
	h := sha256.Sum256(pngData.Bytes())
	t.Logf("R2 launch drill report %s, image SHA256 %s, lost markers %s", filepath.Join(root, "report.json"), hex.EncodeToString(h[:]), strconv.Itoa(lost))
}

// recoveryEnvironment keeps credential values out of Docker command arguments.
func recoveryEnvironment(values map[string]string, prefix string) []string {
	args := []string{}
	for k, v := range values {
		if k == "SQLITE_PATH" {
			v = "/data/recovered.db"
		}
		if k == "OPS_STATE_PATH" {
			v = "/data/recovered.db.state.json"
		}
		if k == "BACKUP_REPLICA_PREFIX" {
			v = prefix
		}
		if k == "ADMIN_PASSWORD" || strings.Contains(k, "ACCESS_KEY") || strings.Contains(k, "SECRET_KEY") {
			args = append(args, "-e", k)
		} else {
			args = append(args, "-e", k+"="+v)
		}
	}
	return args
}
