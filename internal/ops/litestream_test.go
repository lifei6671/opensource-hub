package ops

import (
	"github.com/lifei6671/opensource-hub/internal/config"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLitestreamConfigurationIdentityAndUnknownFields(t *testing.T) {
	c := config.Config{SQLitePath: filepath.Join(t.TempDir(), "app.db"), Backup: config.Storage{Bucket: "test", Prefix: "test/generation", Endpoint: "https://test.r2.cloudflarestorage.com", AccessKey: "fake-key", SecretKey: "fake-secret"}}
	vars := map[string]string{"SQLITE_PATH": filepath.ToSlash(c.SQLitePath), "BACKUP_R2_BUCKET": c.Backup.Bucket, "BACKUP_REPLICA_PREFIX": c.Backup.Prefix, "BACKUP_R2_ENDPOINT": c.Backup.Endpoint, "BACKUP_R2_ACCESS_KEY_ID": c.Backup.AccessKey, "BACKUP_R2_SECRET_ACCESS_KEY": c.Backup.SecretKey}
	for k, v := range vars {
		t.Setenv(k, v)
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "deployments", "litestream.yml"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "litestream.yml")
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	if err = ValidateLitestream(c, path); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{strings.Replace(string(b), "auto-recover: false", "auto-recover: true", 1), strings.Replace(string(b), "retention: 168h", "retention: 24h", 1), string(b) + "\nmisspelled-option: true\n"} {
		if err = os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if err = ValidateLitestream(c, path); err == nil {
			t.Fatal("invalid or ignored configuration accepted")
		}
	}
}
func TestMaintenanceRefusesRunningReplicator(t *testing.T) {
	c := testConfig(t)
	lock, err := Lock(c.SQLitePath + ".replicator.lock")
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if unlock, err := Maintenance(c.SQLitePath); err == nil {
		unlock()
		t.Fatal("maintenance allowed while replicator active")
	}
}
