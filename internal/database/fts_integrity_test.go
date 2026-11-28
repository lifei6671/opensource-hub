package database_test

import (
	"testing"

	"github.com/lifei6671/opensource-hub/internal/testutil"
)

func TestIntegrityAfterFTSChangesOnAnotherConnection(t *testing.T) {
	db := testutil.DB(t)
	if err := db.Integrity(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Write.Exec(`INSERT INTO app_search(rowid,name) VALUES(1,'public tool')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Integrity(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Corrupt the content/index relationship in this disposable test database.
	// The consistency check must still reject actual damage.
	if _, err := db.Write.Exec(`UPDATE app_search_content SET c0='different content' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if err := db.Integrity(t.Context()); err == nil {
		t.Fatal("damaged FTS content was accepted")
	}
}
