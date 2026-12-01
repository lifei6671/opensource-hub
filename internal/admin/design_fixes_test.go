package admin_test

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicDownloadSelectionKeepsPlatformAndRequiresArchitecture(t *testing.T) {
	h := setupPublic(t)
	_, err := h.handler.Catalog.DB.Write.Exec(`INSERT INTO release_assets(id,release_id,external_asset_id,filename,platform,architecture,format,package_type,size_bytes,official_url,upstream_updated_at,visibility,recommended)
 SELECT 3,release_id,'3','tool-arm64.dmg','macos','arm64','dmg','installer',size_bytes,replace(official_url,filename,'tool-arm64.dmg'),1,'published',1 FROM release_assets WHERE id=1;
 INSERT INTO release_assets(id,release_id,external_asset_id,filename,platform,architecture,format,package_type,size_bytes,official_url,upstream_updated_at,visibility,recommended)
 SELECT 4,release_id,'4','tool-x64.dmg','macos','x64','dmg','installer',size_bytes,replace(official_url,filename,'tool-x64.dmg'),1,'published',1 FROM release_assets WHERE id=1;`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.handler.DownloadService().Reconcile(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	h.cookie = nil
	list := h.request(t, "GET", "/apps?platform=macos", nil, 200).Body.String()
	if !strings.Contains(list, `href="/apps/terminal?platform=macos"`) {
		t.Fatal("catalog lost the selected platform on the detail link")
	}
	body := h.request(t, "GET", "/apps/terminal?platform=macos", nil, 200).Body.String()
	if strings.Contains(body, `download-primary" href="/download/`) || strings.Contains(body, "tool-win-x64-setup.exe") {
		t.Fatal("ambiguous chip selection guessed a primary download or leaked another platform")
	}
	for _, value := range []string{"Apple Silicon (arm64)", "Intel (x64)", `name="architecture"`, `name="platform"`} {
		if !strings.Contains(body, value) {
			t.Fatalf("missing explicit choice: %s", value)
		}
	}
	body = h.request(t, "GET", "/apps/terminal?platform=macos&architecture=x64", nil, 200).Body.String()
	if !strings.Contains(body, `download-primary" href="/download/4/`) || strings.Contains(body, "tool-arm64.dmg") {
		t.Fatal("explicit architecture did not select the matching file")
	}
	for path, targets := range map[string][]string{
		"/apps/terminal?platform=macos&architecture=x64":            {"/apps/terminal/releases?architecture=x64&amp;platform=macos", "/apps/terminal/releases/1?architecture=x64&amp;platform=macos"},
		"/apps/terminal/releases?platform=macos&architecture=x64":   {"/apps/terminal?architecture=x64&amp;platform=macos#downloads", "/apps/terminal/releases/1?architecture=x64&amp;platform=macos"},
		"/apps/terminal/releases/1?platform=macos&architecture=x64": {"/apps/terminal?architecture=x64&amp;platform=macos", "/apps/terminal/releases?architecture=x64&amp;platform=macos"},
	} {
		body := h.request(t, "GET", path, nil, 200).Body.String()
		for _, target := range targets {
			if !strings.Contains(body, `href="`+target+`"`) {
				t.Fatalf("selection lost on %s: missing %s", path, target)
			}
		}
	}
	req := httptest.NewRequest("GET", "/apps/terminal", nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X)")
	response := httptest.NewRecorder()
	h.router.ServeHTTP(response, req)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `<option value="macos" selected>`) || strings.Contains(response.Body.String(), "tool-win-x64-setup.exe") {
		t.Fatal("device default did not select macOS")
	}
}

func TestPublicAuxiliaryFilesAreSeparatedAndHomeDoesNotDuplicate(t *testing.T) {
	h := setupPublic(t)
	_, err := h.handler.Catalog.DB.Write.Exec(`INSERT INTO release_assets(id,release_id,external_asset_id,filename,platform,architecture,format,package_type,size_bytes,official_url,upstream_updated_at,visibility)
 SELECT 3,release_id,'3','latest.json','unknown','unknown','json','other',1,replace(official_url,filename,'latest.json'),1,'published' FROM release_assets WHERE id=1;
 INSERT INTO categories(id,name,slug) VALUES(2,'Empty category','empty-category');`)
	if err != nil {
		t.Fatal(err)
	}
	h.cookie = nil
	body := h.request(t, "GET", "/apps/terminal?platform=", nil, 200).Body.String()
	parts := strings.SplitN(body, `<details class="other-files">`, 2)
	if len(parts) != 2 || strings.Contains(parts[0], `class="filename">latest.json`) || !strings.Contains(parts[1], `class="filename">latest.json`) {
		t.Fatal("auxiliary file was omitted or mixed into installation files")
	}
	home := h.request(t, "GET", "/", nil, 200).Body.String()
	if strings.Count(home, `<article class="app-card">`) != 1 || strings.Contains(home, "empty-category") || strings.Contains(home, "热门软件") {
		t.Fatal("small catalog contains duplicate cards, empty category entries or a false popularity label")
	}
}
