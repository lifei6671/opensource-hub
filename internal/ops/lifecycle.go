package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/auth"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
	"github.com/lifei6671/opensource-hub/internal/search"
	"github.com/lifei6671/opensource-hub/internal/security"
)

const ownerKey = "_hub-owner.json"

type Owner struct {
	InstanceUID   string `json:"instance_uid"`
	ReplicaPrefix string `json:"replica_prefix"`
}

func claim(ctx context.Context, store objectstore.Store, s State) error {
	b, err := json.Marshal(Owner{s.InstanceUID, s.ReplicaPrefix})
	if err != nil {
		return err
	}
	return objectstore.PutBytes(ctx, store, ownerKey, b, "application/json")
}
func CheckRemoteOwner(ctx context.Context, store objectstore.Store, s State) error {
	r, err := store.Get(ctx, ownerKey)
	if err != nil {
		return err
	}
	defer r.Close()
	var owner Owner
	if err = json.NewDecoder(io.LimitReader(r, 4096)).Decode(&owner); err != nil {
		return err
	}
	if owner.InstanceUID != s.InstanceUID || owner.ReplicaPrefix != s.ReplicaPrefix {
		return errors.New("remote replica belongs to another instance; refuse to reset replication")
	}
	return nil
}
func absent(path string) error {
	_, err := os.Lstat(path)
	if err == nil {
		return fmt.Errorf("target already exists: %s; preserve/quarantine it before recovery", path)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
func newStage(c config.Config) (string, func(), error) {
	dir, err := os.MkdirTemp(filepath.Dir(c.SQLitePath), ".init-restore-*")
	if err != nil {
		return "", nil, err
	}
	return filepath.Join(dir, "app.db"), func() { os.RemoveAll(dir) }, nil
}
func setIdentity(ctx context.Context, db *database.DB, s State) error {
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for key, value := range map[string]string{"instance_uid": s.InstanceUID, "replica_prefix": s.ReplicaPrefix} {
		if _, err = tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Init never interprets a failed remote listing as an empty prefix.
func Init(ctx context.Context, c config.Config, store objectstore.Store, username, password string) error {
	if username == "" || len(username) > 100 {
		return errors.New("administrator username required")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(c.SQLitePath), 0700); err != nil {
		return err
	}
	unlock, err := Maintenance(c.SQLitePath)
	if err != nil {
		return err
	}
	defer unlock()
	if err = absent(c.SQLitePath); err != nil {
		return err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err = absent(c.SQLitePath + suffix); err != nil {
			return err
		}
	}
	if err = absent(c.StatePath); err != nil {
		return err
	}
	if err = objectstore.RequireEmpty(ctx, store); err != nil {
		return err
	}
	stage, clean, err := newStage(c)
	if err != nil {
		return err
	}
	defer clean()
	db, err := database.Open(stage, true)
	if err != nil {
		return err
	}
	s := State{SchemaVersion: 1, InstanceUID: uuid.NewString(), ReplicaPrefix: c.Backup.Prefix}
	setupErr := func() error {
		if err := db.Migrate(ctx); err != nil {
			return err
		}
		if err := db.CheckFeatures(ctx); err != nil {
			return err
		}
		if err := setIdentity(ctx, db, s); err != nil {
			return err
		}
		if _, err := db.Write.ExecContext(ctx, "INSERT INTO admins(id,username,password_hash,created_at) VALUES(1,?,?,?)", username, hash, time.Now().Unix()); err != nil {
			return err
		}
		return db.Integrity(ctx)
	}()
	closeErr := db.Close()
	if err = errors.Join(setupErr, closeErr); err != nil {
		return err
	}
	if err = claim(ctx, store, s); err != nil {
		return err
	}
	if err = os.Chmod(stage, 0600); err != nil {
		return err
	}
	if err = os.Rename(stage, c.SQLitePath); err != nil {
		return err
	}
	return SaveState(c.StatePath, s)
}

// Restore installs only into a missing target. The caller first restores/extracts into stage.
// Stopping the former host is an operator prerequisite; local locks cannot fence another VPS.
func Restore(ctx context.Context, c config.Config, replica, events objectstore.Store, stage string, stoppedOldWriter bool) error {
	if !stoppedOldWriter {
		return errors.New("confirm the former app and replicator are stopped")
	}
	unlock, err := Maintenance(c.SQLitePath)
	if err != nil {
		return err
	}
	defer unlock()
	if err = absent(c.SQLitePath); err != nil {
		return err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err = absent(c.SQLitePath + suffix); err != nil {
			return err
		}
	}
	if err = objectstore.RequireEmpty(ctx, replica); err != nil {
		return err
	}
	db, err := database.Open(stage, false)
	if err != nil {
		return err
	}
	defer db.Close()
	if err = db.Integrity(ctx); err != nil {
		return err
	}
	// Migrate only the isolated restored copy; preserve the original backup.
	if err = db.Migrate(ctx); err != nil {
		return err
	}
	if err = db.CheckVersion(ctx); err != nil {
		return err
	}
	var oldPrefix string
	if err = db.Read.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='replica_prefix'").Scan(&oldPrefix); err != nil {
		return err
	}
	if oldPrefix == c.Backup.Prefix {
		return errors.New("restore requires a new replica generation")
	}
	s := State{SchemaVersion: 1, InstanceUID: uuid.NewString(), ReplicaPrefix: c.Backup.Prefix, RestoredAt: time.Now().Unix()}
	// The gate is external to restored data and is closed before any event I/O.
	if err = SaveState(c.StatePath, s); err != nil {
		return err
	}
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{"DELETE FROM admin_sessions", "UPDATE sync_jobs SET state='retry_wait',lease_until=NULL,lease_token=NULL,next_run_at=0 WHERE state='running'", "UPDATE security_restrictions SET matched_at=NULL"} {
		if _, err = tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if err = security.Replay(ctx, db.Write, events); err != nil {
		return err
	}
	// Also enforce local outbox events that might not yet have reached R2.
	rows, err := db.Read.QueryContext(ctx, "SELECT payload_json FROM security_event_outbox")
	if err != nil {
		return err
	}
	var local []security.Event
	for rows.Next() {
		var b string
		var e security.Event
		if err = rows.Scan(&b); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal([]byte(b), &e); err != nil {
			rows.Close()
			return err
		}
		local = append(local, e)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	tx, err = db.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, e := range local {
		if err = security.ReplayTx(ctx, tx, e); err != nil {
			return err
		}
	}
	if err = security.MatchPendingTx(ctx, tx); err != nil {
		return err
	}
	tokenizer, err := search.New(c.DictionaryDir)
	if err != nil {
		return err
	}
	defer tokenizer.Close()
	if err = tokenizer.RebuildTx(ctx, tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if err = setIdentity(ctx, db, s); err != nil {
		return err
	}
	if err = db.Integrity(ctx); err != nil {
		return err
	}
	if err = db.Close(); err != nil {
		return err
	}
	if err = claim(ctx, replica, s); err != nil {
		return err
	}
	if err = os.Chmod(stage, 0600); err != nil {
		return err
	}
	if err = os.Rename(stage, c.SQLitePath); err != nil {
		return err
	}
	s.ReplayComplete = true
	return SaveState(c.StatePath, s)
}
