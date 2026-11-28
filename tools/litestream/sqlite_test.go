package litestreambuild_test

import (
	"database/sql"
	"strconv"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// C SQLite advisories are not necessarily present in the Go vulnerability DB.
// Keep the minimum covering CVE-2026-119373/119374/119379 independently checked.
func TestEmbeddedSQLiteSecurityMinimum(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version string
	if err = db.QueryRow("SELECT sqlite_version()").Scan(&version); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		t.Fatalf("unexpected SQLite version: %q", version)
	}
	major, e1 := strconv.Atoi(parts[0])
	minor, e2 := strconv.Atoi(parts[1])
	if e1 != nil || e2 != nil || major < 3 || (major == 3 && minor < 54) {
		t.Fatalf("SQLite %s is below the security minimum 3.54.0", version)
	}
	var fts5, session int
	if err = db.QueryRow("SELECT sqlite_compileoption_used('ENABLE_FTS5'),sqlite_compileoption_used('ENABLE_SESSION')").Scan(&fts5, &session); err != nil {
		t.Fatal(err)
	}
	t.Logf("SQLite %s, FTS5=%d, SESSION=%d", version, fts5, session)
}
