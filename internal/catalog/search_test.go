package catalog

import (
	"fmt"
	"github.com/lifei6671/opensource-hub/internal/search"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"testing"
)

func TestPublicSearchRankingFiltersLiteralsAndRebuild(t *testing.T) {
	db := testutil.DB(t)
	tokenizer, e := search.New("")
	if e != nil {
		t.Fatal(e)
	}
	defer tokenizer.Close()
	s := &Service{DB: db, Tokenizer: tokenizer}
	_, e = db.Write.Exec(`INSERT INTO categories(id,name,slug) VALUES(1,'开发','dev');INSERT INTO tags(id,name,slug) VALUES(1,'终端','terminal');`)
	if e != nil {
		t.Fatal(e)
	}
	for i := 1; i <= 5; i++ {
		visibility := "published"
		if i == 5 {
			visibility = "hidden"
		}
		_, e = db.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,name_zh,tagline,description_md,visibility,approval_state,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?, 'approved',1,1)`, i, fmt.Sprintf("uid-%d", i), fmt.Sprintf("app-%d", i), fmt.Sprintf("App%d", i), "软件", "工具介绍", "这是用于开发的终端工具，支持中文检索", visibility)
		if e != nil {
			t.Fatal(e)
		}
	}
	_, e = db.Write.Exec(`UPDATE apps SET name='Terminal' WHERE id=2;INSERT INTO app_aliases VALUES(3,'控制台'),(4,'100%_tool');INSERT INTO app_platforms VALUES(2,'windows');INSERT INTO app_categories VALUES(2,1);INSERT INTO app_tags VALUES(2,1);`)
	if e != nil {
		t.Fatal(e)
	}
	rebuild := func() {
		tx, e := db.Write.BeginTx(t.Context(), nil)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback()
		if e = tokenizer.RebuildTx(t.Context(), tx); e != nil {
			t.Fatal(e)
		}
		if e = tx.Commit(); e != nil {
			t.Fatal(e)
		}
	}
	rebuild()
	if _, e = db.Write.Exec(`INSERT INTO collections(id,slug,title,resource_uid) VALUES(1,'tools','Tools','legacy-test'); INSERT INTO collection_apps VALUES(1,2,0); INSERT INTO alternatives(id,slug,name) VALUES(1,'shell','Shell'); INSERT INTO app_alternatives VALUES(2,1,'Useful');`); e != nil {
		t.Fatal(e)
	}
	for _, f := range []Filter{{CollectionID: 1}, {AlternativeID: 1}, {CollectionID: 1, AlternativeID: 1}} {
		f.Public = true
		f.Query = "Terminal"
		f.Page = 1
		f.PageSize = 24
		items, total, err := s.List(t.Context(), f)
		if err != nil || total != 1 || len(items) != 1 || items[0].ID != 2 {
			t.Fatal("group + FTS filter binding", items, total, err)
		}
	}
	for _, q := range []string{"终端", "开发工具", "Terminal", "控制台", "100%_tool", "\" OR * : ( ) -", "%", "_", "' UNION SELECT", "中", "😀"} {
		list, _, e := s.List(t.Context(), Filter{Public: true, Query: q, Page: 1, PageSize: 24})
		if e != nil {
			t.Fatalf("%q: %v", q, e)
		}
		for _, v := range list {
			if v.ID == 5 {
				t.Fatal("hidden search leak")
			}
		}
		if q == "Terminal" && (len(list) == 0 || list[0].ID != 2) {
			t.Fatal("exact name not first", list)
		}
		if q == "控制台" && (len(list) == 0 || list[0].ID != 3) {
			t.Fatal("exact alias not first", list)
		}
		if q == "100%_tool" && (len(list) != 1 || list[0].ID != 4) {
			t.Fatal("LIKE wildcard not literal", list)
		}
		if q == "终端" && len(list) != 4 {
			t.Fatal("body/tag FTS missing", len(list))
		}
	}
	list, total, e := s.List(t.Context(), Filter{Public: true, Query: "终端", Platform: "windows", Category: "dev", Tag: "terminal", Page: 1, PageSize: 1})
	if e != nil || total != 1 || len(list) != 1 || list[0].ID != 2 {
		t.Fatal(list, total, e)
	}
	for _, sort := range []string{"", "relevance", "name", "newest", "updated"} {
		seen := map[int64]bool{}
		for page := 1; page <= 2; page++ {
			items, total, err := s.List(t.Context(), Filter{Public: true, Query: "终端", Page: page, PageSize: 2, Sort: sort})
			if err != nil || total != 4 || len(items) != 2 {
				t.Fatalf("sort=%s page=%d: %v total=%d err=%v", sort, page, items, total, err)
			}
			for _, item := range items {
				if seen[item.ID] || item.ID == 5 {
					t.Fatal("duplicate or hidden result", sort, item.ID)
				}
				seen[item.ID] = true
			}
		}
		if len(seen) != 4 {
			t.Fatal("page omitted match", sort, seen)
		}
	}
	for _, query := range []string{"", "终端", "no-match-at-all"} {
		items, total, err := s.List(t.Context(), Filter{Public: true, Query: query, Page: 100, PageSize: 2})
		want := 4
		if query == "no-match-at-all" {
			want = 0
		}
		if err != nil || items == nil || len(items) != 0 || total != want {
			t.Fatal("empty page lost total", items, total, err)
		}
	}
	if _, _, e = s.List(t.Context(), Filter{Public: true, Platform: "windows|macos", Page: 1, PageSize: 24}); e == nil {
		t.Fatal("bad platform")
	}
	if _, e = db.Write.Exec("UPDATE apps SET visibility='hidden' WHERE id=2"); e != nil {
		t.Fatal(e)
	}
	// Visibility is checked live even if a stale FTS row has not been rebuilt.
	_, total, e = s.List(t.Context(), Filter{Public: true, Query: "Terminal", Page: 1, PageSize: 24})
	if e != nil || total != 0 {
		t.Fatal("stale index disclosed hidden app", total, e)
	}
	rebuild()
	_, total, e = s.List(t.Context(), Filter{Public: true, Query: "Terminal", Page: 1, PageSize: 24})
	if e != nil || total != 0 {
		t.Fatal(total, e)
	}
}
