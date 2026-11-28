package editorial

import (
	"github.com/lifei6671/opensource-hub/internal/search"
	"github.com/lifei6671/opensource-hub/internal/security"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"testing"
)

func pointer[T any](v T) *T { return &v }
func groupFixture(t *testing.T) *Groups {
	t.Helper()
	db := testutil.DB(t)
	_, e := db.Write.Exec(`INSERT INTO admins VALUES(1,'admin','test-only',0);INSERT INTO apps(id,resource_uid,slug,name,visibility,approval_state,created_at,updated_at) VALUES(1,'test-one','one','Image editor','published','approved',1,1),(2,'test-two','two','Private draft','draft','pending',1,1);INSERT INTO media(id,object_key,sha256,content_type,size_bytes,width,height,created_at) VALUES(1,'covers/test.png','test','image/png',1,1,1,1);`)
	if e != nil {
		t.Fatal(e)
	}
	tok, e := search.New("")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(tok.Close)
	return &Groups{DB: db, Tokenizer: tok}
}
func TestCollectionLifecycleSlugCoverRevisionAndHistoricalBlock(t *testing.T) {
	s := groupFixture(t)
	members := []Member{{AppID: 1, SortOrder: 2}, {AppID: 2, SortOrder: 1}}
	g, e := s.Save(t.Context(), "collections", 0, 1, GroupInput{Title: pointer("图像工具"), Slug: pointer("image-tools"), CoverMediaID: pointer(int64(1)), Members: &members})
	if e != nil {
		t.Fatal(e)
	}
	if g.Revision != 1 || g.Visibility != "draft" {
		t.Fatal(g)
	}
	if _, _, e = s.Public(t.Context(), "collections", g.Slug); e == nil {
		t.Fatal("draft collection public")
	}
	if _, e = s.Save(t.Context(), "collections", g.ID, 1, GroupInput{Revision: g.Revision, Visibility: pointer("published")}); e == nil {
		t.Fatal("unreviewed publish")
	}
	g, e = s.Save(t.Context(), "collections", g.ID, 1, GroupInput{Revision: g.Revision, Visibility: pointer("published"), Reviewed: true})
	if e != nil {
		t.Fatal(e)
	}
	g, e = s.Save(t.Context(), "collections", g.ID, 1, GroupInput{Revision: g.Revision, Slug: pointer("image-new")})
	if e != nil {
		t.Fatal(e)
	}
	_, canonical, e := s.Public(t.Context(), "collections", "image-tools")
	if e != nil || canonical != "image-new" {
		t.Fatal(canonical, e)
	}
	if _, e = s.Save(t.Context(), "collections", 0, 1, GroupInput{Title: pointer("collision"), Slug: pointer("image-tools")}); e == nil {
		t.Fatal("historic slug reused")
	}
	if _, e = s.Save(t.Context(), "collections", g.ID, 1, GroupInput{Revision: 1, Description: pointer("stale")}); e == nil {
		t.Fatal("stale revision")
	}
	g, e = s.Save(t.Context(), "collections", g.ID, 1, GroupInput{Revision: g.Revision, Visibility: pointer("blocked"), Reason: "copyright report"})
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.Public(t.Context(), "collections", g.Slug); e == nil {
		t.Fatal("blocked public")
	}
	var pending string
	if e = s.DB.Read.QueryRow("SELECT payload_json FROM security_event_outbox WHERE action='block'").Scan(&pending); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Save(t.Context(), "collections", g.ID, 1, GroupInput{Revision: g.Revision, Visibility: pointer("published"), Reviewed: true}); e == nil {
		t.Fatal("block bypass")
	}
	g, e = s.Save(t.Context(), "collections", g.ID, 1, GroupInput{Revision: g.Revision, Visibility: pointer("draft"), Reviewed: true, Reason: "reviewed"})
	if e != nil {
		t.Fatal(e)
	}
	event := security.NewEvent(security.Resource{Kind: "collection", UID: g.UID}, "block", "historical restriction")
	tx, e := s.DB.Write.BeginTx(t.Context(), nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = security.ReplayTx(t.Context(), tx, event); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	g, e = s.Get(t.Context(), "collections", g.ID)
	if e != nil || g.Visibility != "blocked" {
		t.Fatal(g, e)
	}
	if e = s.Delete(t.Context(), "collections", g.ID, g.Revision, 1, true); e != nil {
		t.Fatal(e)
	}
	var grace *int64
	if e = s.DB.Read.QueryRow("SELECT unreferenced_at FROM media WHERE id=1").Scan(&grace); e != nil || grace == nil {
		t.Fatal("cover reference not released", e)
	}
}
func TestAlternativeSearchAssociationsAndRemoval(t *testing.T) {
	s := groupFixture(t)
	members := []Member{{AppID: 1, Reason: "替代常用图像功能"}, {AppID: 2, Reason: "尚未发布"}}
	g, e := s.Save(t.Context(), "alternatives", 0, 1, GroupInput{Name: pointer("PhotoPlus"), Slug: pointer("photoplus"), Members: &members})
	if e != nil {
		t.Fatal(e)
	}
	var n int
	if e = s.DB.Read.QueryRow("SELECT count(*) FROM app_search WHERE app_search MATCH '\"PhotoPlus\"'").Scan(&n); e != nil || n != 1 {
		t.Fatal("alternative not indexed or draft leaked", n, e)
	}
	duplicate := []Member{{AppID: 1}, {AppID: 1}}
	if _, e = s.Save(t.Context(), "alternatives", g.ID, 1, GroupInput{Revision: g.Revision, Members: &duplicate}); e == nil {
		t.Fatal("duplicate association")
	}
	empty := []Member{}
	g, e = s.Save(t.Context(), "alternatives", g.ID, 1, GroupInput{Revision: g.Revision, Members: &empty})
	if e != nil {
		t.Fatal(e)
	}
	if e = s.DB.Read.QueryRow("SELECT count(*) FROM app_search WHERE app_search MATCH '\"PhotoPlus\"'").Scan(&n); e != nil || n != 0 {
		t.Fatal("stale alternative index", n, e)
	}
	if _, _, e = s.Public(t.Context(), "alternatives", g.Slug); e == nil {
		t.Fatal("empty alternative concept exposed")
	}
}
func TestContactUsesExplicitSafeChannelAndRevision(t *testing.T) {
	s := groupFixture(t)
	old, e := s.Contact(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{"javascript:alert(1)", "http://example.com", "mailto:a@example.com?bcc=evil@example.com", "mailto:wrong", "https://u:p@example.com"} {
		if _, e = s.SaveContact(t.Context(), Contact{Revision: old.Revision, Label: "反馈", URL: bad}, 1); e == nil {
			t.Fatal("bad channel", bad)
		}
	}
	v, e := s.SaveContact(t.Context(), Contact{Revision: old.Revision, Label: "投诉与反馈", URL: "mailto:help@example.com"}, 1)
	if e != nil || v.Revision != old.Revision+1 {
		t.Fatal(v, e)
	}
	if _, e = s.SaveContact(t.Context(), old, 1); e == nil {
		t.Fatal("stale contact update")
	}
}
