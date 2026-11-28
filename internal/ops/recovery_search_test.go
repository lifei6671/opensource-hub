package ops

import (
	"path/filepath"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/testutil"
)

func TestRestoreRebuildsPublishedSearchAndIntegrity(t *testing.T) {
	c := testConfig(t)
	if err := Init(t.Context(), c, &testutil.Store{}, "admin", "long-test-password"); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(c.SQLitePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,visibility,approval_state,created_at,updated_at) VALUES(1,'restore-public','restore-public','Drill public','published','approved',1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(t.TempDir(), "stage.db")
	if err = db.Snapshot(t.Context(), stage); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	recovered := testConfig(t)
	recovered.Backup.Prefix = "litestream/test/search-recovery"
	if err = Restore(t.Context(), recovered, &testutil.Store{}, &testutil.Store{}, stage, true); err != nil {
		t.Fatal(err)
	}
	result, err := database.Open(recovered.SQLitePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer result.Close()
	if err = result.Integrity(t.Context()); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = result.Read.QueryRow(`SELECT count(*) FROM app_search WHERE app_search MATCH 'public'`).Scan(&count); err != nil || count != 1 {
		t.Fatal("recovered public index", count, err)
	}
}
