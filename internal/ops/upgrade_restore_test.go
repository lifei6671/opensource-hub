package ops

import (
	"github.com/lifei6671/opensource-hub/internal/backup"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"github.com/lifei6671/opensource-hub/migrations"
	"github.com/pressly/goose/v3"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestRestoreSchemaOneSnapshotMigratesOnlyIsolatedCopy(t *testing.T) {
	ctx := t.Context()
	oldPath := filepath.Join(t.TempDir(), "v1.db")
	db, err := database.Open(oldPath, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sql, err := migrations.Files.ReadFile("00001_initial.sql")
	if err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, db.Write, fstest.MapFS{"00001_initial.sql": &fstest.MapFile{Data: sql}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Write.Exec("INSERT INTO settings VALUES('instance_uid','old-instance'),('replica_prefix','old-prefix')"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Write.Exec("INSERT INTO apps(resource_uid,slug,name,visibility,created_at,updated_at) VALUES('old-uid','old-app','旧版软件','published',0,0)"); err != nil {
		t.Fatal(err)
	}
	manifest, err := backup.Export(ctx, db, t.TempDir(), "p0")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(t.TempDir(), "restored.db")
	if _, err = backup.Extract(ctx, manifest, stage); err != nil {
		t.Fatal(err)
	}
	c := testConfig(t)
	c.Backup.Prefix = "new-p1-generation"
	if err = Restore(ctx, c, &testutil.Store{}, &testutil.Store{}, stage, true); err != nil {
		t.Fatal(err)
	}
	restored, err := database.Open(c.SQLitePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	version, err := restored.Version(ctx)
	if err != nil || version != 4 {
		t.Fatalf("restored schema %d %v", version, err)
	}
	original, err := db.Version(ctx)
	if err != nil || original != 1 {
		t.Fatal("original database was migrated")
	}
	var name, approval string
	if err = restored.Read.QueryRow("SELECT name,approval_state FROM apps").Scan(&name, &approval); err != nil || name != "旧版软件" || approval != "pending" {
		t.Fatal("legacy data lost or automatically approved")
	}
	after, err := os.ReadFile(manifest)
	if err != nil || string(before) != string(after) {
		t.Fatal("original snapshot manifest was changed")
	}
	if _, err = backup.Verify(ctx, manifest); err != nil {
		t.Fatal(err)
	}
}
