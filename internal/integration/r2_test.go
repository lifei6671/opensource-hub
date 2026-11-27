package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/backup"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/media"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
	"github.com/lifei6671/opensource-hub/internal/ops"
	"github.com/lifei6671/opensource-hub/internal/security"
)

// Explicit opt-in only. The operator supplies a dedicated test bucket, never production.
func TestR2P0Live(t *testing.T) {
	configPath := os.Getenv("HUB_R2_TEST_CONFIG")
	if configPath == "" {
		t.Skip("set HUB_R2_TEST_CONFIG to a dedicated R2 test configuration")
	}
	var input struct {
		Schema      int    `json:"schema_version"`
		Environment string `json:"environment"`
		Endpoint    string `json:"endpoint"`
		Region      string `json:"region"`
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
	b, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &input); err != nil {
		t.Fatal("invalid local test configuration")
	}
	if input.Schema != 1 || input.Environment != "dedicated-test" || input.Prefix == "" {
		t.Fatal("dedicated-test environment and isolated prefix required")
	}
	runID := uuid.NewString()
	prefix := strings.TrimSuffix(input.Prefix, "/") + "/opensource-hub/" + runID + "/"
	root := os.Getenv("HUB_P0_ARTIFACT_DIR")
	if root == "" {
		root = t.TempDir()
	}
	root, err = filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	storage := func(part string) config.Storage {
		return config.Storage{Endpoint: input.Endpoint, Bucket: input.Bucket, AccessKey: input.Primary.AccessKey, SecretKey: input.Primary.SecretKey, Prefix: prefix + part}
	}
	c := config.Config{Environment: "test", SQLitePath: filepath.Join(root, "live.db"), StatePath: filepath.Join(root, "live.state.json"), Backup: storage("replica-a"), SecurityEvent: storage("events"), Snapshot: storage("snapshots"), Media: storage("media")}
	replica, err := objectstore.New(c.Backup)
	if err != nil {
		t.Fatal(err)
	}
	events, err := objectstore.New(c.SecurityEvent)
	if err != nil {
		t.Fatal(err)
	}
	snapshots, err := objectstore.New(c.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	if err = ops.Init(ctx, c, replica, "admin", "integration-"+uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(c.SQLitePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	uid := uuid.NewString()
	if _, err = db.Write.ExecContext(ctx, `INSERT INTO apps(id,resource_uid,slug,name,visibility,created_at,updated_at) VALUES(1,?,'test-app','测试软件','published',0,0)`, uid); err != nil {
		t.Fatal(err)
	}
	images, err := media.New(c.Media, "https://assets.example.com")
	if err != nil {
		t.Fatal(err)
	}
	var pngBytes bytes.Buffer
	if err = png.Encode(&pngBytes, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	key, err := images.PutEncoded(ctx, "icons", "png", pngBytes.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = images.PutEncoded(ctx, "icons", "png", pngBytes.Bytes()); err != nil {
		t.Fatal("idempotent media upload:", err)
	}
	if _, err = db.Write.ExecContext(ctx, `INSERT INTO media(id,object_key,sha256,content_type,size_bytes,width,height,created_at) VALUES(1,?,'test','image/png',?,1,1,0)`, key, pngBytes.Len()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Write.ExecContext(ctx, `INSERT INTO app_media VALUES(1,1,'icon',0,'测试图标')`); err != nil {
		t.Fatal(err)
	}
	manifest, err := backup.Export(ctx, db, filepath.Join(root, "exports"), "p0-integration")
	if err != nil {
		t.Fatal(err)
	}
	if err = backup.Upload(ctx, snapshots, manifest); err != nil {
		t.Fatal(err)
	}
	// Verify snapshots using independent read credentials and a fresh local directory.
	readCfg := c.Snapshot
	readCfg.AccessKey = input.Reader.AccessKey
	readCfg.SecretKey = input.Reader.SecretKey
	reader, err := objectstore.New(readCfg)
	if err != nil {
		t.Fatal(err)
	}
	m, err := backup.ReadManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	downloadDir := filepath.Join(root, "downloaded")
	os.MkdirAll(downloadDir, 0700)
	for _, name := range []string{m.File, m.File + ".json"} {
		r, err := reader.Get(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		out, err := os.OpenFile(filepath.Join(downloadDir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			r.Close()
			t.Fatal(err)
		}
		_, err = io.Copy(out, r)
		r.Close()
		out.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	remoteManifest := filepath.Join(downloadDir, m.File+".json")
	if _, err = backup.Verify(ctx, remoteManifest); err != nil {
		t.Fatal(err)
	}
	event := security.NewEvent(security.Resource{Kind: "app", UID: uid}, "block", "P0 restore exercise")
	if err = security.Restrict(ctx, db.Write, event); err != nil {
		t.Fatal(err)
	}
	if err = security.Flush(ctx, db.Write, events); err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(root, "snapshot-restored.db")
	if _, err = backup.Extract(ctx, remoteManifest, staged); err != nil {
		t.Fatal(err)
	}
	recovered := c
	recovered.SQLitePath = filepath.Join(root, "restored.db")
	recovered.StatePath = filepath.Join(root, "restored.state.json")
	recovered.Backup = storage("replica-b")
	newReplica, err := objectstore.New(recovered.Backup)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err = ops.Restore(ctx, recovered, newReplica, events, staged, true); err != nil {
		t.Fatal(err)
	}
	restoreDuration := time.Since(start)
	restored, err := database.Open(recovered.SQLitePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var visibility string
	var objectKey string
	if err = restored.Read.QueryRowContext(ctx, "SELECT visibility FROM apps WHERE resource_uid=?", uid).Scan(&visibility); err != nil || visibility != "blocked" {
		t.Fatalf("historical restriction lost: %s %v", visibility, err)
	}
	if err = restored.Read.QueryRowContext(ctx, "SELECT object_key FROM media WHERE id=1").Scan(&objectKey); err != nil || objectKey != key {
		t.Fatal("historical media reference lost")
	}
	mediaRead := c.Media
	mediaRead.AccessKey = input.Reader.AccessKey
	mediaRead.SecretKey = input.Reader.SecretKey
	imageReader, err := objectstore.New(mediaRead)
	if err != nil {
		t.Fatal(err)
	}
	r, err := imageReader.Get(ctx, strings.TrimPrefix(objectKey, strings.TrimSuffix(c.Media.Prefix, "/")+"/"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	r.Close()
	if err != nil || !bytes.Equal(data, pngBytes.Bytes()) {
		t.Fatal("historical media not retrievable")
	}
	state, err := ops.CheckState(ctx, recovered, restored)
	if err != nil || state.DownloadsEnabled || !state.ReplayComplete {
		t.Fatalf("restore gate invalid: %+v %v", state, err)
	}
	report := map[string]any{"run_id": runID, "remote_prefix": prefix, "snapshot_restore_ms": restoreDuration.Milliseconds(), "snapshot_manifest": remoteManifest, "historical_event_replay": true, "historical_media_read": true, "downloads_enabled": false}
	if binary := os.Getenv("HUB_LITESTREAM_BIN"); binary != "" {
		measurements := liveLitestream(t, ctx, binary, root, c, db)
		for key, value := range measurements {
			report[key] = value
		}
		report["litestream_version"] = "0.5.18"
	} else {
		t.Log("Litestream exercise omitted: HUB_LITESTREAM_BIN not set")
	}
	report["completed_at"] = time.Now().UTC()
	reportBytes, _ := json.MarshalIndent(report, "", "  ")
	if err = os.WriteFile(filepath.Join(root, "report.json"), reportBytes, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("P0 R2 exercise report: %s", filepath.Join(root, "report.json"))
}

func liveLitestream(t *testing.T, ctx context.Context, binary, root string, c config.Config, db *database.DB) map[string]any {
	t.Helper()
	output, err := exec.CommandContext(ctx, binary, "version").CombinedOutput()
	if err != nil || strings.TrimPrefix(strings.TrimSpace(string(output)), "v") != "0.5.18" {
		t.Fatalf("Litestream version: %s %v", output, err)
	}
	cfg := map[string]any{"addr": "127.0.0.1:19091", "snapshot": map[string]string{"interval": "24h", "retention": "168h"}, "l0-retention": "24h", "validation": map[string]string{"interval": "6h"}, "shutdown-sync-timeout": "30s", "dbs": []any{map[string]any{"path": c.SQLitePath, "replica": map[string]any{"type": "s3", "bucket": c.Backup.Bucket, "path": c.Backup.Prefix, "endpoint": c.Backup.Endpoint, "region": "auto", "access-key-id": c.Backup.AccessKey, "secret-access-key": c.Backup.SecretKey, "force-path-style": true, "sync-interval": "1s", "auto-recover": false}}}}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	path := filepath.Join(root, "litestream.private.json")
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	logFile, err := os.OpenFile(filepath.Join(root, "litestream.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	process := exec.CommandContext(ctx, binary, "replicate", "-config", path)
	process.Stdout = logFile
	process.Stderr = logFile
	if err = process.Start(); err != nil {
		t.Fatal(err)
	}
	// Crash the replicator after proving remote durability; restore must not depend on graceful shutdown.
	crashed := false
	defer func() {
		if !crashed {
			process.Process.Kill()
			process.Wait()
		}
		os.Remove(path)
	}()
	commitAt := time.Now()
	expectedMarker := uuid.NewString()
	phase := 0
	measurements := map[string]any{}
	if _, err = db.Write.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES('p0_replication_marker',?)", expectedMarker); err != nil {
		t.Fatal(err)
	}
	for time.Since(commitAt) < 90*time.Second {
		destination := filepath.Join(root, "litestream-restored.db")
		cmd := exec.CommandContext(ctx, binary, "restore", "-config", path, "-o", destination, c.SQLitePath)
		out, restoreErr := cmd.CombinedOutput()
		if restoreErr == nil {
			candidate, openErr := database.Open(destination, false)
			if openErr == nil {
				var marker string
				readErr := candidate.Read.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='p0_replication_marker'").Scan(&marker)
				integrityErr := candidate.Integrity(ctx)
				candidate.Close()
				if readErr == nil && marker == expectedMarker && integrityErr == nil {
					if phase == 0 {
						measurements["litestream_initial_commit_to_restorable_ms"] = time.Since(commitAt).Milliseconds()
						phase = 1
						expectedMarker = uuid.NewString()
						commitAt = time.Now()
						if _, err = db.Write.ExecContext(ctx, "UPDATE settings SET value=? WHERE key='p0_replication_marker'", expectedMarker); err != nil {
							t.Fatal(err)
						}
					} else {
						measurements["litestream_steady_commit_to_restorable_ms"] = time.Since(commitAt).Milliseconds()
						client := http.Client{Timeout: 3 * time.Second}
						resp, err := client.Get("http://127.0.0.1:19091/metrics")
						if err != nil {
							t.Fatal(err)
						}
						metrics, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
						resp.Body.Close()
						if err != nil || resp.StatusCode != 200 {
							t.Fatal("metrics unavailable")
						}
						if err = os.WriteFile(filepath.Join(root, "litestream-metrics.txt"), metrics, 0600); err != nil {
							t.Fatal(err)
						}
						if err = process.Process.Kill(); err != nil {
							t.Fatal(err)
						}
						process.Wait()
						crashed = true
						crashStart := time.Now()
						crashDest := filepath.Join(root, "after-crash.db")
						out, err := exec.CommandContext(ctx, binary, "restore", "-config", path, "-o", crashDest, c.SQLitePath).CombinedOutput()
						if err != nil {
							t.Fatalf("restore after crash: %s %v", out, err)
						}
						check, err := database.Open(crashDest, false)
						if err != nil {
							t.Fatal(err)
						}
						defer check.Close()
						if err = check.Integrity(ctx); err != nil {
							t.Fatal(err)
						}
						if err = check.Read.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='p0_replication_marker'").Scan(&marker); err != nil || marker != expectedMarker {
							t.Fatal("committed marker lost after crash")
						}
						measurements["litestream_after_crash_restore_ms"] = time.Since(crashStart).Milliseconds()
						return measurements
					}
				}
			}
		} else if strings.Contains(string(out), "unknown") || strings.Contains(string(out), "configuration") {
			t.Fatalf("Litestream configuration rejected: %s", out)
		}
		for _, suffix := range []string{"", "-wal", "-shm"} {
			os.Remove(destination + suffix)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Second):
		}
	}
	t.Fatal(fmt.Sprintf("no restorable marker within 90s; inspect %s", filepath.Join(root, "litestream.log")))
	return nil
}
