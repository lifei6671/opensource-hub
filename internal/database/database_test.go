package database_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"github.com/lifei6671/opensource-hub/migrations"
	"github.com/pressly/goose/v3"
)

func TestMissingDatabaseDoesNotInitialize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	if db, err := database.Open(path, false); err == nil {
		db.Close()
		t.Fatal("missing database opened")
	}
}

func TestUnsupportedRollbackDoesNotChangeSchemaVersion(t *testing.T) {
	db := testutil.DB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db.Write, migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Down(t.Context()); err == nil {
		t.Fatal("unsupported rollback succeeded")
	}
	version, err := db.Version(t.Context())
	if err != nil || version != 4 {
		t.Fatalf("schema version changed after rejected rollback: %d %v", version, err)
	}
}
func TestMigrationsConstraintsAndRollback(t *testing.T) {
	db := testutil.DB(t)
	ctx := t.Context()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.CheckVersion(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.CheckFeatures(ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO apps(resource_uid,slug,name,visibility,created_at,updated_at) VALUES('u','a','A','invalid',0,0)`,
		`INSERT INTO app_media(app_id,media_id,role) VALUES(999,999,'icon')`,
		`INSERT INTO daily_site_stats(date,metric,count) VALUES(NULL,'page_view',1)`,
		`INSERT INTO daily_app_stats(date,app_id,metric,count) VALUES('2026-11-27',NULL,'page_view',1)`,
		`INSERT INTO daily_source_stats(date,source_id,count) VALUES('2026-11-27',NULL,1)`,
	} {
		if _, err := db.Write.ExecContext(ctx, q); err == nil {
			t.Fatalf("constraint accepted: %s", q)
		}
	}
	if _, err := db.Write.ExecContext(ctx, `INSERT INTO apps(id,resource_uid,slug,name,created_at,updated_at) VALUES(1,'uid','app','App',0,0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Write.ExecContext(ctx, `INSERT INTO media(id,object_key,sha256,content_type,size_bytes,width,height,created_at) VALUES(1,'icons/a.png','a','image/png',1,1,1,0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Write.ExecContext(ctx, `INSERT INTO app_media VALUES(1,1,'icon',0,'icon')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Write.ExecContext(ctx, `INSERT INTO app_media VALUES(1,1,'icon',1,'duplicate')`); err == nil {
		t.Fatal("duplicate media relation accepted")
	}
	for range 2 {
		if _, err := db.Write.ExecContext(ctx, `INSERT INTO daily_site_stats VALUES('2026-11-27','page_view',1) ON CONFLICT(date,metric) DO UPDATE SET count=count+excluded.count`); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := db.Read.QueryRowContext(ctx, "SELECT count FROM daily_site_stats").Scan(&n); err != nil || n != 2 {
		t.Fatalf("UPSERT count=%d err=%v", n, err)
	}
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE apps SET name='rolled back' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	tx.Rollback()
	var name string
	if err = db.Read.QueryRowContext(ctx, "SELECT name FROM apps WHERE id=1").Scan(&name); err != nil || name != "App" {
		t.Fatalf("rollback: %s %v", name, err)
	}
	if err = db.Integrity(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestConnectionPragmasAndConcurrentReadWrite(t *testing.T) {
	db := testutil.DB(t)
	ctx := t.Context()
	var conns []*sql.Conn
	// Hold all four connections simultaneously so per-connection settings are checked.
	for range 4 {
		conn, err := db.Read.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conns = append(conns, conn)
		for pragma, want := range map[string]int{"foreign_keys": 1, "busy_timeout": 5000, "synchronous": 2, "query_only": 1} {
			var got int
			if err = conn.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
				t.Fatalf("%s=%d want=%d err=%v", pragma, got, want, err)
			}
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	// Release held connections before the concurrent workload.
	for _, conn := range conns {
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				_, err := db.Write.ExecContext(context.Background(), `INSERT INTO daily_site_stats VALUES('2026-11-27','page_view',1) ON CONFLICT(date,metric) DO UPDATE SET count=count+excluded.count`)
				errs <- err
			} else {
				var n int
				errs <- db.Read.QueryRowContext(context.Background(), "SELECT count(*) FROM settings").Scan(&n)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}
