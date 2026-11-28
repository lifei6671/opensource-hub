package ops

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
	"github.com/lifei6671/opensource-hub/internal/testutil"
)

type readOnlySnapshotStore struct {
	objectstore.Store
	gets  []string
	onGet func()
}

func (r *readOnlySnapshotStore) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	r.gets = append(r.gets, key)
	if r.onGet != nil {
		r.onGet()
	}
	return r.Store.Get(ctx, key)
}
func (r *readOnlySnapshotStore) Put(context.Context, string, io.ReadSeeker, string, string) error {
	return errors.New("reader cannot write")
}
func scheduledFixture(t *testing.T) (config.Config, *database.DB, *testutil.Store) {
	t.Helper()
	c := testConfig(t)
	if e := Init(t.Context(), c, &testutil.Store{}, "admin", "long-test-password"); e != nil {
		t.Fatal(e)
	}
	db, e := database.Open(c.SQLitePath, false)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	return c, db, &testutil.Store{}
}
func TestScheduledSnapshotReadbackAndIndependentRemoteValidation(t *testing.T) {
	c, db, store := scheduledFixture(t)
	out := filepath.Join(t.TempDir(), "scratch")
	path, e := Snapshot(t.Context(), c, db, store, out, "test", true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("temporary export retained", e)
	}
	dirs, e := os.ReadDir(out)
	if e != nil || len(dirs) != 0 {
		t.Fatal("job scratch not removed", dirs, e)
	}
	s, e := LoadState(c.StatePath)
	if e != nil {
		t.Fatal(e)
	}
	before := s
	r, e := LoadReceipt(c.StatePath, "snapshot", s)
	if e != nil || r.Snapshot == nil || r.InProgress || !r.Succeeded {
		t.Fatal(r, e)
	}
	reader := &readOnlySnapshotStore{Store: store}
	if e = VerifyLatest(t.Context(), c, db, reader, out); e != nil {
		t.Fatal(e)
	}
	if len(reader.gets) != 2 || reader.gets[0] != r.Snapshot.Manifest || reader.gets[1]+".json" != r.Snapshot.Manifest {
		t.Fatal("did not read exact uploaded target", reader.gets)
	}
	check, e := LoadReceipt(c.StatePath, "restore-check", s)
	if e != nil || !check.Succeeded || check.InProgress || check.Snapshot == nil || *check.Snapshot != *r.Snapshot {
		t.Fatal(check, e)
	}
	after, e := LoadState(c.StatePath)
	if e != nil || after != before {
		t.Fatal("verification changed download gate/identity", after, e)
	}
	// A failed subsequent upload cannot replace the last usable remote target.
	target := *r.Snapshot
	at := *r.LastSuccess
	store.PutErr = errors.New("private R2 error")
	if _, e = Snapshot(t.Context(), c, db, store, out, "test", true); e == nil {
		t.Fatal("failed upload accepted")
	}
	r, e = LoadReceipt(c.StatePath, "snapshot", s)
	if e != nil || r.Succeeded || r.InProgress || *r.Snapshot != target || !r.LastSuccess.Equal(at) {
		t.Fatal("last successful target lost", r, e)
	}
}
func TestScheduledVerificationRejectsRemoteDamageAndGenerationChanges(t *testing.T) {
	for _, scenario := range []string{"hash", "manifest", "read_failure", "generation"} {
		t.Run(scenario, func(t *testing.T) {
			c, db, store := scheduledFixture(t)
			out := t.TempDir()
			if _, e := Snapshot(t.Context(), c, db, store, out, "test", true); e != nil {
				t.Fatal(e)
			}
			s, _ := LoadState(c.StatePath)
			r, _ := LoadReceipt(c.StatePath, "snapshot", s)
			reader := &readOnlySnapshotStore{Store: store}
			switch scenario {
			case "hash":
				key := strings.TrimSuffix(r.Snapshot.Manifest, ".json")
				store.Objects[key] = []byte("corrupt")
			case "manifest":
				store.Objects[r.Snapshot.Manifest] = []byte(`{"manifest_schema":99}`)
			case "read_failure":
				store.GetErr = errors.New("secret credentials must not be recorded")
			case "generation":
				reader.onGet = func() {
					reader.onGet = nil
					changed := s
					changed.InstanceUID = "replacement"
					changed.ReplicaPrefix = "generation/new"
					if e := SaveState(c.StatePath, changed); e != nil {
						t.Fatal(e)
					}
				}
			}
			if e := VerifyLatest(t.Context(), c, db, reader, out); e == nil {
				t.Fatal("unsafe verification passed")
			}
			if scenario != "generation" {
				check, e := LoadReceipt(c.StatePath, "restore-check", s)
				if e != nil || check == nil || check.Succeeded || check.InProgress || check.ErrorCode != "operation_failed" {
					t.Fatal(check, e)
				}
				b, _ := os.ReadFile(c.StatePath + ".restore-check.json")
				if strings.Contains(string(b), "secret") {
					t.Fatal("raw error in receipt")
				}
			}
		})
	}
}
func TestScheduledJobsDoNotOverlapOrGuessRemoteTargets(t *testing.T) {
	c, db, store := scheduledFixture(t)
	if e := VerifyLatest(t.Context(), c, db, store, t.TempDir()); e == nil {
		t.Fatal("guessed remote object without upload receipt")
	}
	lock, e := Lock(c.StatePath + ".snapshot-job.lock")
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Close()
	if _, e = Snapshot(t.Context(), c, db, store, t.TempDir(), "test", true); e == nil {
		t.Fatal("overlapping job accepted")
	}
	s, _ := LoadState(c.StatePath)
	r, _ := LoadReceipt(c.StatePath, "snapshot", s)
	if r != nil {
		t.Fatal("rejected overlap changed receipt", r)
	}
}
