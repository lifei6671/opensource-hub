package database

import (
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/lifei6671/opensource-hub/migrations"
	"github.com/pressly/goose/v3"
)

func TestContentSchemaUpgradeKeepsEditorialDataAndQueuedJobs(t *testing.T) {
	db, e := Open(filepath.Join(t.TempDir(), "content.db"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	fs := fstest.MapFS{}
	for _, name := range []string{"00001_initial.sql", "00002_content.sql"} {
		b, e := migrations.Files.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		fs[name] = &fstest.MapFile{Data: b}
	}
	provider, e := goose.NewProvider(goose.DialectSQLite3, db.Write, fs)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = provider.Up(t.Context()); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,visibility,approval_state,revision,created_at,updated_at) VALUES(1,'preserved','keep','人工标题','published','approved',7,0,0); INSERT INTO app_upstreams(id,app_id,provider,external_id,owner,repository,repository_url) VALUES(1,1,'github','9007199254740993','o','r','https://github.com/o/r'); INSERT INTO sync_jobs(upstream_id,kind,state,next_run_at,created_at,updated_at) VALUES(1,'releases','pending',0,0,0); INSERT INTO sync_http_cache(upstream_id,request_key,etag,checked_at) VALUES(1,'/repos/o/r','old-etag',0)`); e != nil {
		t.Fatal(e)
	}
	if e = db.Migrate(t.Context()); e != nil {
		t.Fatal(e)
	}
	if e = db.CheckVersion(t.Context()); e != nil {
		t.Fatal(e)
	}
	if e = db.Integrity(t.Context()); e != nil {
		t.Fatal(e)
	}
	var title, visibility, approval string
	var rev int
	if e = db.Read.QueryRow("SELECT name,visibility,approval_state,revision FROM apps").Scan(&title, &visibility, &approval, &rev); e != nil || title != "人工标题" || visibility != "published" || approval != "approved" || rev != 7 {
		t.Fatal("migration rebuilt or changed content", title, rev, e)
	}
	var state, progress string
	var priority int
	if e = db.Read.QueryRow("SELECT state,progress_json,priority FROM sync_jobs").Scan(&state, &progress, &priority); e != nil || state != "pending" || progress != "{}" || priority != 20 {
		t.Fatal("queued job lost", state, progress, priority, e)
	}
}
