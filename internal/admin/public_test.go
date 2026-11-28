package admin_test

import (
	"encoding/json"
	"fmt"
	"github.com/lifei6671/opensource-hub/internal/ops"
	"github.com/lifei6671/opensource-hub/internal/stats"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func setupPublic(t *testing.T) *harness {
	t.Helper()
	h := setup(t)
	db := h.handler.Catalog.DB
	_, e := db.Write.Exec(`INSERT INTO settings VALUES('instance_uid','public-fixture'),('replica_prefix','public-fixture');
 INSERT INTO categories(id,name,slug) VALUES(1,'开发工具','development');INSERT INTO tags(id,name,slug) VALUES(1,'终端','terminal');
 INSERT INTO apps(id,resource_uid,slug,name,name_zh,tagline,description_md,visibility,approval_state,featured,license,website_url,created_at,updated_at) VALUES(1,'8ad13229-97c2-4879-bc79-301ff0f0b14f','terminal','Terminal','终端工具','为日常开发准备的终端工具','中文正文与终端功能介绍。','published','approved',1,'MIT','https://example.com',1,1);
 INSERT INTO app_categories VALUES(1,1);INSERT INTO app_tags VALUES(1,1);INSERT INTO app_aliases VALUES(1,'控制台');INSERT INTO app_platforms VALUES(1,'windows'),(1,'macos');
 INSERT INTO app_upstreams(id,app_id,provider,external_id,owner,repository,repository_url,role,next_sync_at) VALUES(1,1,'github','9007199254740993','owner','repo','https://github.com/owner/repo','primary',1);
 INSERT INTO releases(id,app_id,upstream_id,external_release_id,tag_name,visibility,synced_at,published_at,changelog_md) VALUES(1,1,1,'100','v1.0','published',1,1,'Release notes'),(2,1,1,'101','Nightly-X','published',1,2,'Historical prerelease'),(3,1,1,'102','hidden-secret','hidden',1,3,''),(4,1,1,'103','incomplete-secret','published',1,4,'');
 UPDATE releases SET prerelease=1 WHERE id=2;UPDATE releases SET sync_complete=0 WHERE id=4;UPDATE apps SET preferred_release_id=1 WHERE id=1;
 INSERT INTO release_assets(id,release_id,external_asset_id,filename,platform,architecture,format,package_type,size_bytes,official_url,upstream_updated_at,visibility,recommended) VALUES(1,1,'200','tool-win-x64-setup.exe','windows','x64','exe','installer',1048576,'https://github.com/owner/repo/releases/download/v1.0/tool-win-x64-setup.exe',1,'published',1),(2,1,'201','hidden-file.zip','unknown','unknown','zip','archive',1,'https://github.com/owner/repo/releases/download/v1.0/hidden-file.zip',1,'hidden',0);`)
	if e != nil {
		t.Fatal(e)
	}
	tx, e := db.Write.BeginTx(t.Context(), nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = h.handler.Catalog.Tokenizer.RebuildTx(t.Context(), tx); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	h.handler.Config.StatePath = filepath.Join(t.TempDir(), "state.json")
	h.handler.Config.Backup.Prefix = "public-fixture"
	if e = ops.SaveState(h.handler.Config.StatePath, ops.State{SchemaVersion: 1, InstanceUID: "public-fixture", ReplicaPrefix: "public-fixture", DownloadsEnabled: true, ReplayComplete: true}); e != nil {
		t.Fatal(e)
	}
	if _, e = h.handler.DownloadService().Reconcile(t.Context(), 0); e != nil {
		t.Fatal(e)
	}
	h.handler.Stats = &stats.Counter{DB: db}
	return h
}
func TestPublicPagesSearchHistoryAndLiveDownloadIsolation(t *testing.T) {
	h := setupPublic(t)
	h.cookie = nil
	h.csrf = ""
	for _, path := range []string{"/", "/apps", "/apps?q=控制台&platform=windows&category=development&tag=terminal", "/categories/development", "/updates", "/about", "/apps/terminal", "/apps/terminal/releases", "/apps/terminal/releases/1", "/apps/terminal/releases/2", "/api/v1/apps/terminal/releases", "/api/v1/apps/terminal/releases/1", "/api/v1/apps/terminal/latest"} {
		r := h.request(t, "GET", path, nil, 200)
		for _, secret := range []string{"hidden-secret", "incomplete-secret", "hidden-file.zip", "resource_uid", "lease_token", "password_hash"} {
			if strings.Contains(r.Body.String(), secret) {
				t.Fatalf("public leak %s in %s", secret, path)
			}
		}
		if r.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("dynamic cache", path)
		}
	}
	for _, path := range []string{"/apps/terminal/releases/3", "/apps/terminal/releases/4", "/apps/missing", "/api/v1/apps/terminal/releases/3"} {
		h.request(t, "GET", path, nil, 404)
	}
	for _, path := range []string{"/apps?page=0", "/apps?platform=windows%7Cmacos", "/apps?q=" + strings.Repeat("a", 101), "/apps/terminal?architecture=bad", "/download/no/1", "/download/1/0", "/download/1/1?url=https://evil.example"} {
		h.request(t, "GET", path, nil, 400)
	}
	response := h.request(t, "GET", "/download/1/1", nil, 302)
	if response.Header().Get("Location") != "https://github.com/owner/repo/releases/download/v1.0/tool-win-x64-setup.exe" {
		t.Fatal(response.Header())
	}
	if e := h.handler.Stats.Flush(t.Context()); e != nil {
		t.Fatal(e)
	}
	var clicks int
	if e := h.handler.Catalog.DB.Read.QueryRow("SELECT sum(count) FROM daily_source_stats").Scan(&clicks); e != nil || clicks != 1 {
		t.Fatal(clicks, e)
	}
	if _, e := h.handler.Catalog.DB.Write.Exec("UPDATE asset_sources SET enabled=0 WHERE id=1"); e != nil {
		t.Fatal(e)
	}
	response = h.request(t, "GET", "/download/1/1", nil, 403)
	if !strings.Contains(response.Body.String(), "返回软件详情") {
		t.Fatal("missing alternative link")
	}
	if _, e := h.handler.Catalog.DB.Write.Exec("UPDATE apps SET visibility='hidden'"); e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{"/apps/terminal", "/apps/terminal/releases", "/api/v1/apps/terminal", "/api/v1/apps/terminal/releases", "/download/1/1"} {
		h.request(t, "GET", path, nil, 404)
	}
	response = h.request(t, "GET", "/apps?q=终端", nil, 200)
	if strings.Contains(response.Body.String(), `href="/apps/terminal"`) {
		t.Fatal("hidden app cached")
	}
}
func TestPublicSlugRedirectAndSanitizedNotesAndFilters(t *testing.T) {
	h := setupPublic(t)
	db := h.handler.Catalog.DB
	_, e := db.Write.Exec("INSERT INTO app_slug_aliases(slug,app_id) VALUES('old-name',1); UPDATE releases SET changelog_zh=? WHERE id=1", `<script>alert('x')</script> [bad](javascript:alert(1)) ![tracking](https://example.com/pixel.png) **安全**`)
	if e != nil {
		t.Fatal(e)
	}
	for old, want := range map[string]string{"/apps/old-name": "/apps/terminal", "/apps/old-name/releases": "/apps/terminal/releases", "/apps/old-name/releases/1?platform=windows": "/apps/terminal/releases/1?platform=windows", "/api/v1/apps/old-name/releases": "/api/v1/apps/terminal/releases"} {
		r := h.request(t, "GET", old, nil, 301)
		if r.Header().Get("Location") != want {
			t.Fatal(old, r.Header())
		}
	}
	r := h.request(t, "GET", "/apps/terminal/releases/1", nil, 200)
	if strings.Contains(r.Body.String(), "<script>alert") || strings.Contains(r.Body.String(), "javascript:") || strings.Contains(r.Body.String(), "pixel.png") {
		t.Fatal("unsafe notes rendered")
	}
	r = h.request(t, "GET", "/api/v1/apps/terminal/releases/1?platform=macos", nil, 200)
	var body struct {
		Data struct {
			Assets []any `json:"assets"`
		} `json:"data"`
	}
	if e = json.Unmarshal(r.Body.Bytes(), &body); e != nil || len(body.Data.Assets) != 0 {
		t.Fatal(body, e)
	}
	req := httptest.NewRequest("GET", "/apps/terminal", nil)
	out := httptest.NewRecorder()
	h.router.ServeHTTP(out, req)
	if strings.Contains(out.Header().Get("Content-Security-Policy"), "unsafe-eval") {
		t.Fatal("CSP weakened")
	}
}
func TestProviderAndSourceAPIRequiresSessionRevisionAndReview(t *testing.T) {
	h := setupPublic(t)
	h.request(t, "POST", "/api/admin/v1/assets/1/sources", map[string]any{}, 400)
	h.request(t, "PATCH", "/api/admin/v1/sources/1", map[string]any{"revision": 1, "provider_id": 0}, 400)
	r := h.request(t, "POST", "/api/admin/v1/download-providers", map[string]any{"name": "代理", "type": "github_proxy", "host": "proxy.example.com", "url_template": "https://proxy.example.com/{official_url}"}, 201)
	v := data(t, r)
	id := int64(v["id"].(float64))
	path := fmt.Sprintf("/api/admin/v1/download-providers/%d", id)
	h.request(t, "PATCH", path, map[string]any{"revision": 1, "enabled": true}, 400)
	h.request(t, "PATCH", path, map[string]any{"revision": 1, "enabled": true, "approval_state": "approved", "reviewed": true, "reason": "checked", "authorization_note": "terms checked"}, 200)
	h.request(t, "PATCH", path, map[string]any{"revision": 1, "priority": 2}, 409)
	h.request(t, "PATCH", path, map[string]any{"revision": 2, "host": nil}, 400)
	if _, e := h.handler.DownloadService().Reconcile(t.Context(), 0); e != nil {
		t.Fatal(e)
	}
	h.request(t, "GET", "/api/admin/v1/assets/1/sources", nil, 200)
	rows, e := h.handler.DownloadService().ManagedSources(t.Context(), 1)
	if e != nil {
		t.Fatal(e)
	}
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	source := rows[1]
	h.request(t, "PATCH", fmt.Sprintf("/api/admin/v1/sources/%d", source.ID), map[string]any{"revision": source.Revision, "enabled": true, "approval_state": "approved"}, 400)
	h.request(t, "PATCH", fmt.Sprintf("/api/admin/v1/sources/%d", source.ID), map[string]any{"revision": source.Revision, "enabled": true, "approval_state": "approved", "reviewed": true, "reason": "individual check"}, 200)
	h.cookie = nil
	h.csrf = ""
	h.request(t, "GET", "/api/admin/v1/download-providers", nil, 401)
}
