package search

import (
	"strings"
	"sync"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/testutil"
)

func TestDictionaryAndSearchRebuild(t *testing.T) {
	tokenizer, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	defer tokenizer.Close()
	if got := tokenizer.Tokens("开源软件管理"); !strings.Contains(got, "软件") {
		t.Fatalf("unexpected tokens %q", got)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); tokenizer.Tokens("中文软件 SQLite") }()
	}
	wg.Wait()
	db := testutil.DB(t)
	if _, err = db.Write.Exec(`INSERT INTO apps(resource_uid,slug,name,tagline,visibility,approval_state,created_at,updated_at) VALUES('u','app','开源软件','中文管理','published','approved',0,0),('v','draft','草稿软件','','draft','pending',0,0)`); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Write.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = tokenizer.RebuildTx(t.Context(), tx); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.Read.QueryRow("SELECT count(*) FROM app_search WHERE app_search MATCH ?", `"软件"`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("search count=%d err=%v", count, err)
	}
}
func TestMissingDictionaryReturnsError(t *testing.T) {
	if _, err := New(t.TempDir()); err == nil {
		t.Fatal("missing dictionary accepted")
	}
}
