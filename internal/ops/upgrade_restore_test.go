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
	if err != nil || version != 5 {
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

func TestRestoreSchemaFourSnapshotAddsIndexesWithoutChangingOriginal(t *testing.T) {
	old, e := database.Open(filepath.Join(t.TempDir(), "v4.db"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer old.Close()
	files := fstest.MapFS{}
	for _, name := range []string{"00001_initial.sql", "00002_content.sql", "00003_sync.sql", "00004_operations.sql"} {
		b, e := migrations.Files.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		files[name] = &fstest.MapFile{Data: b}
	}
	p, e := goose.NewProvider(goose.DialectSQLite3, old.Write, files)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = p.Up(t.Context()); e != nil {
		t.Fatal(e)
	}
	if _, e = old.Write.Exec(`INSERT INTO settings VALUES('instance_uid','previous-instance'),('replica_prefix','previous-prefix');INSERT INTO apps(resource_uid,slug,name,visibility,approval_state,revision,created_at,updated_at) VALUES('preserved','preserved','Preserved','published','approved',7,10,20)`); e != nil {
		t.Fatal(e)
	}
	manifest, e := backup.Export(t.Context(), old, t.TempDir(), "schema4")
	if e != nil {
		t.Fatal(e)
	}
	stage := filepath.Join(t.TempDir(), "restore.db")
	if _, e = backup.Extract(t.Context(), manifest, stage); e != nil {
		t.Fatal(e)
	}
	c := testConfig(t)
	if e = Restore(t.Context(), c, &testutil.Store{}, &testutil.Store{}, stage, true); e != nil {
		t.Fatal(e)
	}
	restored, e := database.Open(c.SQLitePath, false)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close()
	v, e := restored.Version(t.Context())
	if e != nil || v != 5 {
		t.Fatal(v, e)
	}
	var revision int
	var name string
	if e = restored.Read.QueryRow("SELECT name,revision FROM apps WHERE resource_uid='preserved'").Scan(&name, &revision); e != nil || name != "Preserved" || revision != 7 {
		t.Fatal(name, revision, e)
	}
	var indexes int
	if e = restored.Read.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='index' AND name IN ('apps_public_updated','apps_public_featured','apps_public_search','app_aliases_lower')").Scan(&indexes); e != nil || indexes != 4 {
		t.Fatal(indexes, e)
	}
	s, e := LoadState(c.StatePath)
	if e != nil || s.DownloadsEnabled {
		t.Fatal("restored download gate opened", s, e)
	}
	v, e = old.Version(t.Context())
	if e != nil || v != 4 {
		t.Fatal("original was migrated", v, e)
	}
	if _, e = backup.Verify(t.Context(), manifest); e != nil {
		t.Fatal("original snapshot invalidated", e)
	}
}
