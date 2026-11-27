package ops

import (
	"fmt"
	"github.com/goccy/go-yaml"
	"github.com/lifei6671/opensource-hub/internal/config"
	"os"
	"path/filepath"
	"strings"
)

// ValidateLitestream rejects ignored fields and replication identity drift.
func ValidateLitestream(c config.Config, path string) error {
	type period struct {
		Interval  string `yaml:"interval"`
		Retention string `yaml:"retention"`
	}
	type validation struct {
		Interval string `yaml:"interval"`
	}
	type replica struct {
		Type           string `yaml:"type"`
		Bucket         string `yaml:"bucket"`
		Path           string `yaml:"path"`
		Endpoint       string `yaml:"endpoint"`
		Region         string `yaml:"region"`
		AccessKey      string `yaml:"access-key-id"`
		SecretKey      string `yaml:"secret-access-key"`
		SyncInterval   string `yaml:"sync-interval"`
		AutoRecover    bool   `yaml:"auto-recover"`
		ForcePathStyle bool   `yaml:"force-path-style"`
	}
	type db struct {
		Path    string  `yaml:"path"`
		Replica replica `yaml:"replica"`
	}
	var cfg struct {
		Addr            string     `yaml:"addr"`
		Snapshot        period     `yaml:"snapshot"`
		L0Retention     string     `yaml:"l0-retention"`
		Validation      validation `yaml:"validation"`
		ShutdownTimeout string     `yaml:"shutdown-sync-timeout"`
		DBs             []db       `yaml:"dbs"`
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	// Expanded configuration contains secrets and must not appear in errors.
	if err = yaml.UnmarshalWithOptions([]byte(os.ExpandEnv(string(b))), &cfg, yaml.Strict()); err != nil {
		return fmt.Errorf("invalid Litestream configuration (unknown fields or invalid YAML)")
	}
	if cfg.Addr != ":9090" || cfg.Snapshot.Interval != "24h" || cfg.Snapshot.Retention != "168h" || cfg.L0Retention != "24h" || cfg.Validation.Interval != "6h" || cfg.ShutdownTimeout != "30s" || len(cfg.DBs) != 1 {
		return fmt.Errorf("Litestream settings differ from the tested P0 policy")
	}
	d := cfg.DBs[0]
	actual, err := filepath.Abs(d.Path)
	if err != nil {
		return err
	}
	r := d.Replica
	if actual != c.SQLitePath || r.Type != "s3" || r.Bucket != c.Backup.Bucket || strings.TrimSuffix(r.Path, "/") != strings.TrimSuffix(c.Backup.Prefix, "/") || r.Endpoint != c.Backup.Endpoint || r.Region != "auto" || r.AccessKey != c.Backup.AccessKey || r.SecretKey != c.Backup.SecretKey || r.SyncInterval != "1s" || r.AutoRecover || !r.ForcePathStyle {
		return fmt.Errorf("Litestream database/replica identity or safety settings mismatch")
	}
	return nil
}
