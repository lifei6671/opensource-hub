package backup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/testutil"
)

func TestOnlineSnapshotRoundTripAndCorruption(t *testing.T) {
	db := testutil.DB(t)
	ctx := t.Context()
	if _, err := db.Write.ExecContext(ctx, `INSERT INTO apps(resource_uid,slug,name,created_at,updated_at) VALUES('uid','app','snapshot',0,0)`); err != nil {
		t.Fatal(err)
	}
	manifest, err := Export(ctx, db, t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	m, err := Verify(ctx, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if m.Counts["apps"] != 1 {
		t.Fatalf("snapshot lost committed WAL: %+v", m.Counts)
	}
	store := &testutil.Store{}
	if err = Upload(ctx, store, manifest); err != nil {
		t.Fatal(err)
	}
	if len(store.Objects) != 2 {
		t.Fatal("snapshot and manifest not uploaded")
	}
	if _, err = db.Write.ExecContext(ctx, `UPDATE apps SET name='after snapshot'`); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "restored.db")
	if _, err = Extract(ctx, manifest, path); err != nil {
		t.Fatal(err)
	}
	compressed := filepath.Join(filepath.Dir(manifest), m.File)
	f, err := os.OpenFile(compressed, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("corrupt"))
	f.Close()
	if _, err = Verify(ctx, manifest); err == nil {
		t.Fatal("corrupt snapshot accepted")
	}
}
