package database

import (
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/lifei6671/opensource-hub/migrations"
	"github.com/pressly/goose/v3"
)

func TestPublicIndexUpgradePreservesExistingContent(t *testing.T) {
	db, e := Open(filepath.Join(t.TempDir(), "v4.db"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	files := fstest.MapFS{}
	for _, name := range []string{"00001_initial.sql", "00002_content.sql", "00003_sync.sql", "00004_operations.sql"} {
		b, e := migrations.Files.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		files[name] = &fstest.MapFile{Data: b}
	}
	p, e := goose.NewProvider(goose.DialectSQLite3, db.Write, files)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = p.Up(t.Context()); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,description_md,visibility,approval_state,featured,revision,created_at,updated_at) VALUES(1,'kept','kept','Kept','Existing Markdown','published','approved',1,9,10,20)`); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Write.Exec(`INSERT INTO app_aliases(app_id,alias) VALUES(1,'KeptAlias')`); e != nil {
		t.Fatal(e)
	}
	if e = db.Migrate(t.Context()); e != nil {
		t.Fatal(e)
	}
	var revision, updated int
	var body, uid string
	if e = db.Read.QueryRow("SELECT revision,updated_at,description_md,resource_uid FROM apps WHERE id=1").Scan(&revision, &updated, &body, &uid); e != nil || revision != 9 || updated != 20 || body != "Existing Markdown" || uid != "kept" {
		t.Fatal("content altered during index upgrade", revision, updated, body, uid, e)
	}
	for _, sql := range []string{"SELECT count(*) FROM apps WHERE visibility='published' AND approval_state='approved' AND featured=1", "SELECT id FROM apps WHERE visibility='published' AND approval_state='approved' ORDER BY updated_at DESC,id DESC LIMIT 6", "SELECT id FROM apps WHERE visibility='published' AND approval_state='approved' AND (name LIKE '%kept%' OR name_zh LIKE '%kept%') ORDER BY id DESC LIMIT 24"} {
		rows, e := db.Read.Query("EXPLAIN QUERY PLAN " + sql)
		if e != nil {
			t.Fatal(e)
		}
		covered := false
		for rows.Next() {
			var a, b, c int
			var detail string
			if e = rows.Scan(&a, &b, &c, &detail); e != nil {
				rows.Close()
				t.Fatal(e)
			}
			if strings.Contains(detail, "USING COVERING INDEX apps_public_") {
				covered = true
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil || !covered {
			t.Fatal("public query reads app bodies", sql, e)
		}
	}
	if e = db.Integrity(t.Context()); e != nil {
		t.Fatal(e)
	}
	rows, e := db.Read.Query(`EXPLAIN QUERY PLAN SELECT app_id FROM app_aliases WHERE lower(alias)=lower(?)`, "KEPTALIAS")
	if e != nil {
		t.Fatal(e)
	}
	covered := false
	for rows.Next() {
		var a, b, c int
		var detail string
		if e = rows.Scan(&a, &b, &c, &detail); e != nil {
			rows.Close()
			t.Fatal(e)
		}
		covered = covered || strings.Contains(detail, "SEARCH app_aliases USING COVERING INDEX app_aliases_lower")
	}
	e = rows.Err()
	rows.Close()
	if e != nil || !covered {
		t.Fatal("exact alias priority scans all aliases", e)
	}
	var appID int64
	if e = db.Read.QueryRow(`SELECT app_id FROM app_aliases WHERE lower(alias)=lower(?)`, "KEPTALIAS").Scan(&appID); e != nil || appID != 1 {
		t.Fatal("alias changed during migration", appID, e)
	}
}
