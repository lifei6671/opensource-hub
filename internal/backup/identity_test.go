package backup

import (
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"testing"
)

func TestRecordedVerificationRequiresActualSnapshotInstance(t *testing.T) {
	db := testutil.DB(t)
	if _, e := db.Write.Exec("INSERT INTO settings VALUES('instance_uid','source-instance'),('replica_prefix','generation/a/')"); e != nil {
		t.Fatal(e)
	}
	path, e := Export(t.Context(), db, t.TempDir(), "p2-test")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = VerifyInstance(t.Context(), path, "source-instance", "generation/a/"); e != nil {
		t.Fatal(e)
	}
	for _, pair := range [][2]string{{"other", "generation/a/"}, {"source-instance", "generation/b/"}, {"", ""}} {
		if _, e = VerifyInstance(t.Context(), path, pair[0], pair[1]); e == nil {
			t.Fatal("unrelated snapshot recorded", pair)
		}
	}
	if _, e = Verify(t.Context(), path); e != nil {
		t.Fatal("portable verification broken", e)
	}
}
