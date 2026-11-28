package ops

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
)

type State struct {
	SchemaVersion    int    `json:"schema_version"`
	InstanceUID      string `json:"instance_uid"`
	ReplicaPrefix    string `json:"replica_prefix"`
	DownloadsEnabled bool   `json:"downloads_enabled"`
	ReplayComplete   bool   `json:"replay_complete"`
	RestoredAt       int64  `json:"restored_at,omitempty"`
	ReviewedAt       int64  `json:"reviewed_at,omitempty"`
}

func Lock(path string) (*flock.Flock, error) {
	lock := flock.New(path)
	ok, err := lock.TryLock()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("another writer or maintenance operation holds %s", path)
	}
	return lock, nil
}
func LoadState(path string) (State, error) {
	var s State
	b, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	if err = json.Unmarshal(b, &s); err != nil {
		return s, err
	}
	if s.SchemaVersion != 1 || s.InstanceUID == "" || s.ReplicaPrefix == "" {
		return s, errors.New("invalid operations state")
	}
	return s, nil
}
func SaveState(path string, s State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func CheckState(ctx context.Context, c config.Config, db *database.DB) (State, error) {
	return checkState(ctx, c, db.Read)
}
func CheckReadyState(ctx context.Context, c config.Config, db *database.DB) (State, error) {
	return checkState(ctx, c, db.Probe)
}
func checkState(ctx context.Context, c config.Config, read *sql.DB) (State, error) {
	s, err := LoadState(c.StatePath)
	if err != nil {
		return s, fmt.Errorf("operations state missing or invalid; init/restore required: %w", err)
	}
	var instance, prefix string
	if err = read.QueryRowContext(ctx, "SELECT (SELECT value FROM settings WHERE key='instance_uid'),(SELECT value FROM settings WHERE key='replica_prefix')").Scan(&instance, &prefix); err != nil {
		return s, err
	}
	if instance != s.InstanceUID || prefix != s.ReplicaPrefix || prefix != c.Backup.Prefix {
		return s, errors.New("database, operations state and configured replica generation disagree")
	}
	return s, nil
}
func EnableDownloads(ctx context.Context, c config.Config, db *database.DB, reviewed bool) error {
	if !reviewed {
		return errors.New("manual review acknowledgment is required")
	}
	s, err := CheckState(ctx, c, db)
	if err != nil {
		return err
	}
	if !s.ReplayComplete {
		return errors.New("security event replay has not completed")
	}
	now := time.Now().Unix()
	if _, err = db.Write.ExecContext(ctx, "INSERT INTO audit_logs(action,entity_type,entity_id,summary,created_at) VALUES('downloads.enable','instance',?,'operator reviewed upstream withdrawals, approvals, event gaps and media references',?)", s.InstanceUID, now); err != nil {
		return err
	}
	s.DownloadsEnabled = true
	s.ReviewedAt = now
	return SaveState(c.StatePath, s)
}
