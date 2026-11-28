package database

import (
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/lifei6671/opensource-hub/internal/security"
	"github.com/lifei6671/opensource-hub/migrations"
	"github.com/pressly/goose/v3"
)

func TestLegacyCollectionIdentitySurvivesHistoricalMigrationAndReplay(t *testing.T) {
	var uid string
	var restriction security.Event
	for attempt := 0; attempt < 2; attempt++ {
		db, err := Open(filepath.Join(t.TempDir(), "legacy.db"), true)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		files := fstest.MapFS{}
		for _, name := range []string{"00001_initial.sql", "00002_content.sql", "00003_sync.sql"} {
			b, e := migrations.Files.ReadFile(name)
			if e != nil {
				t.Fatal(e)
			}
			files[name] = &fstest.MapFile{Data: b}
		}
		provider, e := goose.NewProvider(goose.DialectSQLite3, db.Write, files)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = provider.Up(t.Context()); e != nil {
			t.Fatal(e)
		}
		if _, e = db.Write.Exec(`INSERT INTO collections(id,slug,title,visibility,revision) VALUES(9007199254740993,'legacy','Existing','published',7)`); e != nil {
			t.Fatal(e)
		}
		if e = db.Migrate(t.Context()); e != nil {
			t.Fatal(e)
		}
		var current, title string
		var rev int
		if e = db.Read.QueryRow("SELECT resource_uid,title,revision FROM collections").Scan(&current, &title, &rev); e != nil || title != "Existing" || rev != 7 {
			t.Fatal(current, title, rev, e)
		}
		if attempt == 0 {
			uid = current
			restriction = security.NewEvent(security.Resource{Kind: "collection", UID: uid}, "block", "historical complaint")
		} else if current != uid {
			t.Fatal("legacy identity changed across restores", uid, current)
		}
		tx, e := db.Write.BeginTx(t.Context(), nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = security.ReplayTx(t.Context(), tx, restriction); e != nil {
			tx.Rollback()
			t.Fatal(e)
		}
		if e = tx.Commit(); e != nil {
			t.Fatal(e)
		}
		var state string
		if e = db.Read.QueryRow("SELECT visibility FROM collections").Scan(&state); e != nil || state != "blocked" {
			t.Fatal("restored collection escaped restriction", state, e)
		}
	}
}
