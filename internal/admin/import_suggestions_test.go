package admin_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestImportSuggestionsRemainUnconfirmedUntilSaved(t *testing.T) {
	h := setup(t)
	if _, err := h.handler.Catalog.DB.Write.Exec(`INSERT INTO categories(id,name,slug) VALUES(10,'下载工具','download'),(11,'办公与阅读','reading'); INSERT INTO tags(id,name,slug) VALUES(10,'下载','download-manager'),(11,'跨平台','cross-platform')`); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/repos/owner/repo":
			fmt.Fprint(w, `{"id":42,"name":"repo","owner":{"login":"owner"},"html_url":"https://github.com/owner/repo","description":"A download manager","topics":["cross-platform"]}`)
		case "/repositories/42/releases":
			fmt.Fprint(w, `[{"id":20,"tag_name":"v2","published_at":"2026-11-28T00:00:00Z"}]`)
		case "/repositories/42/releases/20/assets":
			var assets []map[string]any
			for i, name := range []string{"tool-win-x64-setup.exe", "tool.dmg", "tool-linux.AppImage", "source-android.zip", "tool-ios.pdb", "tool-android.apk.sig", "tool-linux-debug.tar.gz", "readme-ios.txt", "tool-windows.zip", "tool-android.apk"} {
				state := "uploaded"
				if strings.HasSuffix(name, ".apk") {
					state = "starter"
				}
				assets = append(assets, map[string]any{"id": i + 1, "name": name, "size": 100, "browser_download_url": "https://github.com/owner/repo/releases/download/v2/" + name, "updated_at": "2026-11-28T00:00:00Z", "state": state})
			}
			json.NewEncoder(w).Encode(assets)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	h.handler.Catalog.GitHub.BaseURL = server.URL
	a := data(t, h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://github.com/owner/repo"}, 201))
	suggestions := a["import_suggestions"].(map[string]any)
	if !reflect.DeepEqual(suggestions["category_ids"], []any{float64(10)}) || !reflect.DeepEqual(suggestions["tag_ids"], []any{float64(10), float64(11)}) || !reflect.DeepEqual(suggestions["platforms"], []any{"windows", "macos", "linux"}) || suggestions["release_tag"] != "v2" {
		t.Fatalf("suggestions=%v", suggestions)
	}
	id := int64(a["id"].(float64))
	appPath := fmt.Sprintf("/api/admin/v1/apps/%d", id)
	stored := data(t, h.request(t, "GET", appPath, nil, 200))
	for _, key := range []string{"category_ids", "tag_ids", "platforms"} {
		if len(stored[key].([]any)) != 0 {
			t.Fatalf("unconfirmed %s persisted", key)
		}
	}
	if stored["visibility"] != "draft" || stored["approval_state"] != "pending" {
		t.Fatal("automatic publication", stored)
	}
	// A human can replace every suggestion; a repeated import cannot undo those choices.
	patch := map[string]any{}
	for _, key := range []string{"name", "name_zh", "slug", "tagline", "description_md", "kind", "website_url", "license", "license_url", "pricing_type", "featured", "category_ids", "tag_ids", "article_ids", "aliases", "platforms", "media", "revision"} {
		patch[key] = stored[key]
	}
	patch["category_ids"] = []int{11}
	patch["tag_ids"] = []int{}
	patch["platforms"] = []string{"web"}
	saved := data(t, h.request(t, "PATCH", appPath, patch, 200))
	duplicate := data(t, h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://github.com/owner/repo"}, 200))
	if duplicate["import_suggestions"] != nil || !reflect.DeepEqual(duplicate["platforms"], saved["platforms"]) || !reflect.DeepEqual(duplicate["category_ids"], saved["category_ids"]) || duplicate["revision"] != saved["revision"] {
		t.Fatalf("duplicate overwrote human input: %v", duplicate)
	}
}

func TestImportSuggestionFailureStillCreatesDraft(t *testing.T) {
	h := setup(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/releases") {
			http.Error(w, "unavailable", 503)
			return
		}
		fmt.Fprint(w, `{"id":42,"name":"repo","owner":{"login":"owner"},"html_url":"https://github.com/owner/repo","topics":["terminal"]}`)
	}))
	defer server.Close()
	h.handler.Catalog.GitHub.BaseURL = server.URL
	a := data(t, h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://github.com/owner/repo"}, 201))
	suggestions := a["import_suggestions"].(map[string]any)
	if len(suggestions["warnings"].([]any)) == 0 || len(suggestions["platforms"].([]any)) != 0 || a["visibility"] != "draft" {
		t.Fatal(a)
	}
	if _, exists := suggestions["Failure"]; exists {
		t.Fatal("internal error serialized")
	}
}
