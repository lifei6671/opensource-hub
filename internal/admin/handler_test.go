package admin_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/lifei6671/opensource-hub/internal/admin"
	"github.com/lifei6671/opensource-hub/internal/auth"
	"github.com/lifei6671/opensource-hub/internal/catalog"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/editorial"
	"github.com/lifei6671/opensource-hub/internal/media"
	"github.com/lifei6671/opensource-hub/internal/release"
	"github.com/lifei6671/opensource-hub/internal/scheduler"
	"github.com/lifei6671/opensource-hub/internal/search"
	"github.com/lifei6671/opensource-hub/internal/taxonomy"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"github.com/lifei6671/opensource-hub/internal/upstream/github"
	"github.com/lifei6671/opensource-hub/internal/web"
	"go.uber.org/zap"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type harness struct {
	router  *gin.Engine
	handler *admin.Handler
	cookie  *http.Cookie
	csrf    string
}

func setup(t *testing.T) *harness {
	t.Helper()
	db := testutil.DB(t)
	hash, err := auth.HashPassword("correct-test-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Write.Exec("INSERT INTO admins VALUES(1,'admin',?,0)", hash); err != nil {
		t.Fatal(err)
	}
	tokenizer, err := search.New("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tokenizer.Close)
	manager, err := auth.New(db, "correct-test-password")
	if err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-GitHub-Api-Version") == "" || r.Header.Get("User-Agent") == "" {
			t.Error("missing GitHub headers")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/repos/owner/repo/releases/latest", "/repositories/9007199254740993/releases/latest":
			fmt.Fprint(w, `{"id":100,"tag_name":"v1.0.0","name":"Version 1","published_at":"2026-11-27T00:00:00Z"}`)
			return
		case "/repos/owner/repo/releases", "/repositories/9007199254740993/releases":
			fmt.Fprint(w, `[{"id":100,"tag_name":"v1.0.0","name":"Version 1","published_at":"2026-11-27T00:00:00Z"}]`)
			return
		case "/repos/owner/repo/releases/100/assets", "/repositories/9007199254740993/releases/100/assets":
			fmt.Fprint(w, `[{"id":200,"name":"tool-win-x64-setup.exe","size":1024,"browser_download_url":"https://github.com/owner/repo/releases/download/v1.0.0/tool-win-x64-setup.exe","updated_at":"2026-11-27T00:00:00Z","state":"uploaded"}]`)
			return
		}
		fmt.Fprint(w, `{"id":9007199254740993,"name":"repo","owner":{"login":"owner"},"html_url":"https://github.com/owner/repo","description":"上游说明","stargazers_count":123,"license":null}`)
	}))
	t.Cleanup(upstream.Close)
	githubClient := github.New("")
	githubClient.BaseURL = upstream.URL
	c := config.Config{BaseURL: "https://hub.example"}
	handler := &admin.Handler{Config: c, Auth: manager, Catalog: &catalog.Service{DB: db, Tokenizer: tokenizer, GitHub: githubClient}, Taxonomy: &taxonomy.Service{DB: db, Tokenizer: tokenizer}, Articles: &editorial.Articles{DB: db}, Media: media.NewUploader(db, &media.Storage{Objects: &testutil.Store{}, BaseURL: "https://assets.example"}), Log: zap.NewNop()}
	handler.Sync = scheduler.New(db, githubClient, zap.NewNop())
	handler.Releases = &release.Store{DB: db}
	h := &harness{handler: handler, router: web.Router(c, db, zap.NewNop(), handler)}
	response := h.request(t, "POST", "/api/admin/v1/auth/login", map[string]any{"password": "correct-test-password"}, 200)
	h.cookie = response.Result().Cookies()[0]
	h.csrf = data(t, response)["csrf_token"].(string)
	return h
}
func (h *harness) request(t *testing.T, method, path string, body any, want int) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&b).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "https://hub.example"+path, &b)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://hub.example")
	if h.cookie != nil {
		req.AddCookie(h.cookie)
		req.Header.Set("X-CSRF-Token", h.csrf)
	}
	resp := httptest.NewRecorder()
	h.router.ServeHTTP(resp, req)
	if resp.Code != want {
		t.Fatalf("%s %s: status %d want %d: %s", method, path, resp.Code, want, resp.Body)
	}
	return resp
}
func data(t *testing.T, response *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.Data
}

func TestPasswordOnlyLoginAndForwardedAddressCannotBypassLimit(t *testing.T) {
	h := setup(t) // One successful attempt from httptest's default remote address.
	h.request(t, "POST", "/api/admin/v1/auth/login", map[string]any{"username": "admin", "password": "correct-test-password"}, 400)
	session := data(t, h.request(t, "GET", "/api/admin/v1/auth/session", nil, 200))
	if _, ok := session["username"]; ok {
		t.Fatal("session exposes account name")
	}
	for i := range 5 {
		req := httptest.NewRequest("POST", "https://hub.example/api/admin/v1/auth/login", strings.NewReader(`{"password":"incorrect"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://hub.example")
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i+1))
		req.Header.Set("X-Real-IP", fmt.Sprintf("203.0.113.%d", i+1))
		resp := httptest.NewRecorder()
		h.router.ServeHTTP(resp, req)
		want := 401
		if i == 4 {
			want = 429
		}
		if resp.Code != want {
			t.Fatalf("attempt %d status %d want %d: %s", i, resp.Code, want, resp.Body)
		}
		if want == 429 && resp.Header().Get("Retry-After") != "900" {
			t.Fatal("missing retry delay")
		}
	}
}
func revision(t *testing.T, h *harness, id int64) int64 {
	return int64(data(t, h.request(t, "GET", fmt.Sprintf("/api/admin/v1/apps/%d", id), nil, 200))["revision"].(float64))
}
func TestContentPublicationIsolationRevisionSlugAndSafety(t *testing.T) {
	h := setup(t)
	category := data(t, h.request(t, "POST", "/api/admin/v1/categories", map[string]any{"name": "开发工具", "slug": "development"}, 201))
	categoryID := int64(category["id"].(float64))
	h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://evil.example/owner/repo"}, 400)
	imported := data(t, h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://github.com/owner/repo"}, 201))
	id := int64(imported["id"].(float64))
	path := fmt.Sprintf("/api/admin/v1/apps/%d", id)
	if imported["license"] != "" || imported["visibility"] != "draft" {
		t.Fatal("unreviewed import changed state or invented license")
	}
	h.request(t, "GET", "/api/v1/apps/repo", nil, 404)
	public := h.request(t, "GET", "/api/v1/apps", nil, 200)
	if !strings.Contains(public.Body.String(), `"total":0`) {
		t.Fatal("draft leaked to public list")
	}
	duplicate := data(t, h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://github.com/owner/repo"}, 200))
	if duplicate["id"] != imported["id"] {
		t.Fatal("duplicate GitHub identity created another app")
	}
	changed := data(t, h.request(t, "PATCH", path, map[string]any{"revision": 1, "name_zh": "测试软件", "tagline": "安全的中文简介", "description_md": "# 正文\n<script>alert(1)</script>\n[危险](javascript:alert(1))\n![跟踪](https://evil.example/track.png)", "category_ids": []int64{categoryID}}, 200))
	h.request(t, "PATCH", path, map[string]any{"revision": 1, "name": "stale"}, 409)
	h.request(t, "POST", path+"/publish", map[string]any{"revision": changed["revision"], "reviewed": false}, 400)
	h.request(t, "POST", path+"/publish", map[string]any{"revision": changed["revision"], "reviewed": true}, 200)
	published := h.request(t, "GET", "/api/v1/apps/repo", nil, 200)
	for _, secret := range []string{"resource_uid", "revision", "approval_state", "<script", "javascript:", "<img"} {
		if strings.Contains(published.Body.String(), secret) {
			t.Fatalf("unsafe public projection: %s", secret)
		}
	}
	h.request(t, "PATCH", path, map[string]any{"revision": revision(t, h, id), "slug": "new-slug"}, 200)
	redirected := h.request(t, "GET", "/api/v1/apps/repo", nil, 301)
	if redirected.Header().Get("Location") != "/api/v1/apps/new-slug" {
		t.Fatal("slug alias failed")
	}
	h.request(t, "POST", path+"/hide", map[string]any{"revision": revision(t, h, id)}, 200)
	h.request(t, "GET", "/api/v1/apps/repo", nil, 404)
	h.request(t, "GET", "/api/v1/apps/new-slug", nil, 404)
	var count int
	if err := h.handler.Catalog.DB.Read.QueryRow("SELECT count(*) FROM app_search WHERE rowid=?", id).Scan(&count); err != nil || count != 0 {
		t.Fatal("hidden content remains indexed")
	}
	h.request(t, "POST", path+"/publish", map[string]any{"revision": revision(t, h, id), "reviewed": true}, 200)
	h.request(t, "POST", path+"/block", map[string]any{"revision": revision(t, h, id), "reason": "安全下架"}, 200)
	h.request(t, "GET", "/api/v1/apps/new-slug", nil, 404)
	if err := h.handler.Catalog.DB.Read.QueryRow("SELECT count(*) FROM security_event_outbox").Scan(&count); err != nil || count != 2 {
		t.Fatal("safety restriction omitted durable outbox")
	}
	h.request(t, "POST", path+"/publish", map[string]any{"revision": revision(t, h, id), "reviewed": true}, 403)
	h.request(t, "POST", path+"/unblock", map[string]any{"revision": revision(t, h, id), "reviewed": true, "reason": "复核完成"}, 200)
	h.request(t, "GET", "/api/v1/apps/new-slug", nil, 404)
	h.request(t, "DELETE", fmt.Sprintf("/api/admin/v1/categories/%d", categoryID), map[string]any{"revision": 1, "confirmed": true}, 409)
}
func TestAuthorizationCSRFOriginAndDraftDeletion(t *testing.T) {
	h := setup(t)
	request := httptest.NewRequest("POST", "https://hub.example/api/admin/v1/apps", strings.NewReader(`{"name":"App","slug":"app"}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(h.cookie)
	response := httptest.NewRecorder()
	h.router.ServeHTTP(response, request)
	if response.Code != 403 {
		t.Fatalf("missing CSRF accepted: %d", response.Code)
	}
	request = httptest.NewRequest("POST", "https://hub.example/api/admin/v1/auth/login", strings.NewReader(`{"password":"correct-test-password"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://evil.example")
	response = httptest.NewRecorder()
	h.router.ServeHTTP(response, request)
	if response.Code != 403 {
		t.Fatal("cross-origin login accepted")
	}
	a := data(t, h.request(t, "POST", "/api/admin/v1/apps", map[string]any{"name": "手动草稿", "slug": "manual"}, 201))
	path := fmt.Sprintf("/api/admin/v1/apps/%.0f", a["id"])
	h.request(t, "DELETE", path, map[string]any{"revision": 1, "confirmed": false}, 400)
	h.request(t, "DELETE", path, map[string]any{"revision": 1, "confirmed": true}, 204)
	h.request(t, "POST", "/api/admin/v1/auth/logout", map[string]any{}, 204)
	h.request(t, "GET", "/api/admin/v1/apps", nil, 401)
	h.request(t, "GET", "/api/admin/v1/apps/not-an-id", nil, 401)
}
