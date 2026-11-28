package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lifei6671/opensource-hub/migrations"
	"github.com/mattn/go-sqlite3"
	"github.com/pressly/goose/v3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type DB struct {
	Write, Read *sql.DB
	// Probe has one query-only connection reserved for readiness. Business
	// transactions must not consume this pool or make health depend on its queue.
	Probe *sql.DB
	ORM   *gorm.DB
	Path  string
}

func Open(path string, create bool) (*DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if !create {
		if info, err := os.Stat(path); err != nil {
			return nil, fmt.Errorf("database must exist (use ops init or restore): %w", err)
		} else if !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, errors.New("database is not a nonempty regular file")
		}
	}
	mode := "rw"
	if create {
		mode = "rwc"
	}
	open := func(read bool) (*sql.DB, error) {
		q := url.Values{"mode": {mode}, "_busy_timeout": {"5000"}, "_foreign_keys": {"on"}, "_synchronous": {"FULL"}}
		if read {
			q.Set("_query_only", "true")
		} else {
			q.Set("_journal_mode", "WAL")
		}
		uriPath := filepath.ToSlash(path)
		if !strings.HasPrefix(uriPath, "/") {
			uriPath = "/" + uriPath
		}
		u := url.URL{Scheme: "file", Path: uriPath, RawQuery: q.Encode()}
		db, err := sql.Open("sqlite3", u.String())
		if err != nil {
			return nil, err
		}
		if read {
			db.SetMaxOpenConns(4)
			db.SetMaxIdleConns(4)
		} else {
			db.SetMaxOpenConns(1)
			db.SetMaxIdleConns(1)
		}
		if err = db.Ping(); err != nil {
			db.Close()
			return nil, err
		}
		return db, nil
	}
	w, err := open(false)
	if err != nil {
		return nil, err
	}
	r, err := open(true)
	if err != nil {
		w.Close()
		return nil, err
	}
	probe, err := open(true)
	if err != nil {
		r.Close()
		w.Close()
		return nil, err
	}
	probe.SetMaxOpenConns(1)
	probe.SetMaxIdleConns(1)
	orm, err := gorm.Open(sqlite.New(sqlite.Config{Conn: w}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), DisableAutomaticPing: true})
	if err != nil {
		probe.Close()
		r.Close()
		w.Close()
		return nil, err
	}
	return &DB{Write: w, Read: r, Probe: probe, ORM: orm, Path: path}, nil
}

func (d *DB) Close() error { return errors.Join(d.Probe.Close(), d.Read.Close(), d.Write.Close()) }

func provider(db *sql.DB) (*goose.Provider, error) {
	return goose.NewProvider(goose.DialectSQLite3, db, migrations.Files)
}
func (d *DB) Migrate(ctx context.Context) error {
	p, err := provider(d.Write)
	if err != nil {
		return err
	}
	_, err = p.Up(ctx)
	return err
}
func (d *DB) Version(ctx context.Context) (int64, error) {
	p, err := provider(d.Read)
	if err != nil {
		return 0, err
	}
	return p.GetDBVersion(ctx)
}
func (d *DB) CheckVersion(ctx context.Context) error {
	p, err := provider(d.Read)
	if err != nil {
		return err
	}
	current, target, err := p.GetVersions(ctx)
	if err != nil {
		return err
	}
	if current != target {
		return fmt.Errorf("schema mismatch (%d != %d): run ops migrate before starting", current, target)
	}
	return nil
}

func (d *DB) Integrity(ctx context.Context) error {
	// Use the serialized writer connection: with the pinned SQLite version an
	// already-open reader can retain FTS5 state across another connection's
	// index rebuild and falsely report a checksum mismatch. Keep the full FTS,
	// table/index and foreign-key checks; never repair or ignore a failed check.
	rows, err := d.Write.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return err
	}
	for rows.Next() {
		var result string
		if err = rows.Scan(&result); err != nil {
			rows.Close()
			return err
		}
		if result != "ok" {
			rows.Close()
			return fmt.Errorf("integrity_check: %s", result)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	rows, err = d.Write.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("foreign_key_check failed")
	}
	return rows.Err()
}

func (d *DB) CheckFeatures(ctx context.Context) error {
	var enabled int
	if err := d.Read.QueryRowContext(ctx, "SELECT sqlite_compileoption_used('ENABLE_FTS5')").Scan(&enabled); err != nil {
		return err
	}
	if enabled != 1 {
		return errors.New("SQLite requires -tags sqlite_fts5")
	}
	var journal string
	if err := d.Read.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journal); err != nil {
		return err
	}
	if journal != "wal" {
		return errors.New("SQLite requires WAL")
	}
	return nil
}

// Snapshot uses SQLite's online backup API; it never copies a live database file.
func (d *DB) Snapshot(ctx context.Context, destination string) error {
	f, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	dst, err := sql.Open("sqlite3", destination)
	if err != nil {
		return err
	}
	defer dst.Close()
	srcConn, err := d.Read.Conn(ctx)
	if err != nil {
		return err
	}
	defer srcConn.Close()
	dstConn, err := dst.Conn(ctx)
	if err != nil {
		return err
	}
	defer dstConn.Close()
	return srcConn.Raw(func(src any) error {
		return dstConn.Raw(func(target any) error {
			backup, err := target.(*sqlite3.SQLiteConn).Backup("main", src.(*sqlite3.SQLiteConn), "main")
			if err != nil {
				return err
			}
			for {
				if err = ctx.Err(); err != nil {
					backup.Finish()
					return err
				}
				done, stepErr := backup.Step(128)
				if stepErr != nil {
					backup.Finish()
					return stepErr
				}
				if done {
					break
				}
				select {
				case <-ctx.Done():
					backup.Finish()
					return ctx.Err()
				case <-time.After(time.Millisecond):
				}
			}
			return backup.Finish()
		})
	})
}
