package ops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/testutil"
)

func testConfig(t *testing.T) config.Config {
	path := filepath.Join(t.TempDir(), "app.db")
	return config.Config{SQLitePath: path, StatePath: path + ".state.json", Backup: config.Storage{Prefix: "litestream/test/generation-a"}}
}
func TestInitRemoteFailureNeverCreatesDatabase(t *testing.T) {
	for _, store := range []*testutil.Store{{ListErr: errors.New("permission denied")}, {Objects: map[string][]byte{"existing": []byte("chain")}}} {
		c := testConfig(t)
		if err := Init(t.Context(), c, store); err == nil {
			t.Fatal("unsafe init succeeded")
		}
		if _, err := os.Stat(c.SQLitePath); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("failed init left a database")
		}
	}
}
func TestInitIdentityAndWriterLock(t *testing.T) {
	c := testConfig(t)
	store := &testutil.Store{}
	if err := Init(t.Context(), c, store); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(c.SQLitePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var bootstrapHash string
	if err = db.Read.QueryRow("SELECT password_hash FROM admins WHERE id=1").Scan(&bootstrapHash); err != nil || bootstrapHash != "" {
		t.Fatal("init installed a password outside application configuration", err)
	}
	s, err := CheckState(t.Context(), c, db)
	if err != nil {
		t.Fatal(err)
	}
	if s.DownloadsEnabled {
		t.Fatal("downloads enabled without review")
	}
	if err = CheckRemoteOwner(t.Context(), store, s); err != nil {
		t.Fatal(err)
	}
	c.Backup.Prefix = "another-generation"
	if _, err = CheckState(t.Context(), c, db); err == nil {
		t.Fatal("replica mismatch accepted")
	}
	lock, err := Lock(c.SQLitePath + ".writer.lock")
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, err = Lock(c.SQLitePath + ".writer.lock"); err == nil {
		t.Fatal("second writer accepted")
	}
}
func TestRestoreNewGenerationGateAndRemoteReadFailure(t *testing.T) {
	c := testConfig(t)
	if err := Init(t.Context(), c, &testutil.Store{}); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(c.SQLitePath, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Write.Exec(`INSERT INTO admin_sessions VALUES('hash',1,'csrf',9999999999,0)`); err != nil {
		t.Fatal(err)
	}
	staging := filepath.Join(t.TempDir(), "recovered.db")
	if err = db.Snapshot(t.Context(), staging); err != nil {
		t.Fatal(err)
	}
	db.Close()
	recovered := testConfig(t)
	recovered.Backup.Prefix = "litestream/test/generation-b"
	events := &testutil.Store{ListErr: errors.New("R2 offline")}
	if err = Restore(t.Context(), recovered, &testutil.Store{}, events, staging, true); err == nil {
		t.Fatal("unreadable event store accepted")
	}
	s, err := LoadState(recovered.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if s.DownloadsEnabled || s.ReplayComplete {
		t.Fatal("failed replay opened gate")
	}
	if _, err = os.Stat(recovered.SQLitePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed recovery installed DB")
	}
	events.ListErr = nil
	if err = Restore(t.Context(), recovered, &testutil.Store{}, events, staging, true); err != nil {
		t.Fatal(err)
	}
	restored, err := database.Open(recovered.SQLitePath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	s, err = CheckState(t.Context(), recovered, restored)
	if err != nil {
		t.Fatal(err)
	}
	if s.DownloadsEnabled || !s.ReplayComplete {
		t.Fatal("recovery gate incorrect")
	}
	var sessions int
	if err = restored.Read.QueryRow("SELECT count(*) FROM admin_sessions").Scan(&sessions); err != nil || sessions != 0 {
		t.Fatalf("sessions not cleared %d %v", sessions, err)
	}
	if err = EnableDownloads(t.Context(), recovered, restored, false); err == nil {
		t.Fatal("enabled without acknowledgment")
	}
	if err = EnableDownloads(t.Context(), recovered, restored, true); err != nil {
		t.Fatal(err)
	}
	s, err = LoadState(recovered.StatePath)
	if err != nil || !s.DownloadsEnabled {
		t.Fatal("explicit enable failed")
	}
}
