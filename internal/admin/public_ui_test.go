package admin_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/ops"
)

func TestPublicRecommendedThirdPartyKeepsVisiblePlatform(t *testing.T) {
	h := setupPublic(t)
	if _, err := h.handler.Catalog.DB.Write.Exec(`UPDATE release_assets SET sha256=? WHERE id=1`, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	provider := data(t, h.request(t, "POST", "/api/admin/v1/download-providers", map[string]any{"name": "测试加速", "type": "github_proxy", "host": "proxy.example.com", "url_template": "https://proxy.example.com/{official_url}"}, 201))
	providerID := int64(provider["id"].(float64))
	h.request(t, "PATCH", fmt.Sprintf("/api/admin/v1/download-providers/%d", providerID), map[string]any{"revision": 1, "enabled": true, "approval_state": "approved", "reviewed": true, "reason": "test review", "authorization_note": "test terms checked"}, 200)
	if _, err := h.handler.DownloadService().Reconcile(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	sources, err := h.handler.DownloadService().ManagedSources(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range sources {
		if source.ProviderID != providerID {
			continue
		}
		h.request(t, "PATCH", fmt.Sprintf("/api/admin/v1/sources/%d", source.ID), map[string]any{"revision": source.Revision, "enabled": true, "approval_state": "approved", "reviewed": true, "reason": "test file review"}, 200)
		if _, err = h.handler.Catalog.DB.Write.Exec(`UPDATE asset_sources SET health_status='healthy' WHERE id=?; UPDATE download_providers SET health_status='healthy' WHERE id=?`, source.ID, providerID); err != nil {
			t.Fatal(err)
		}
	}
	h.cookie = nil
	body := h.request(t, "GET", "/apps/terminal", nil, 200).Body.String()
	if !strings.Contains(body, `国内加速（第三方）：测试加速 Windows 版</a>`) {
		t.Fatal("recommended third-party button lost visible source or platform")
	}
}

func TestPublicHomeMetadataCountsExcludeUnpublishedApps(t *testing.T) {
	h := setupPublic(t)
	_, err := h.handler.Catalog.DB.Write.Exec(`UPDATE app_upstreams SET stars=10900 WHERE app_id=1;
 INSERT INTO apps(id,resource_uid,slug,name,visibility,approval_state,created_at,updated_at) VALUES(2,'hidden-ui','hidden-ui','Hidden','hidden','approved',1,1),(3,'pending-ui','pending-ui','Pending','published','pending',1,1);
 INSERT INTO app_categories VALUES(2,1),(3,1)`)
	if err != nil {
		t.Fatal(err)
	}
	h.cookie = nil
	body := h.request(t, "GET", "/", nil, 200).Body.String()
	for _, want := range []string{`已收录 1 个软件和资源</span>`, `>1 个分类</span>`, `开发工具<span class="category-count">1</span>`, `10.9k`, `class="app-card"`, `aria-label="菜单"`} {
		if !strings.Contains(body, want) {
			t.Errorf("home missing %q", want)
		}
	}
	if strings.Count(body, `<article class="app-card">`) != 1 || !strings.Contains(body, `<h2>收录软件</h2>`) {
		t.Error("small catalog duplicated cards or mislabeled editorial selections")
	}
	if strings.Contains(body, `/apps/hidden-ui`) || strings.Contains(body, `/apps/pending-ui`) {
		t.Error("unpublished card leaked")
	}
}

func TestCatalogCardPlatformOrderAndGETFilterPagination(t *testing.T) {
	h := setupPublic(t)
	if _, err := h.handler.Catalog.DB.Write.Exec(`INSERT INTO app_platforms VALUES(1,'linux')`); err != nil {
		t.Fatal(err)
	}
	h.cookie = nil
	for _, path := range []string{"/", "/apps", "/categories/development"} {
		body := h.request(t, "GET", path, nil, 200).Body.String()
		card := strings.Split(strings.Split(body, `<article class="app-card">`)[1], `</article>`)[0]
		win, mac, linux := strings.Index(card, `class="platform-label">Windows`), strings.Index(card, `class="platform-label">macOS`), strings.Index(card, `class="platform-label">Linux`)
		if win < 0 || win >= mac || mac >= linux {
			t.Fatalf("%s card platforms not in display order", path)
		}
		if path != "/" && (!strings.Contains(body, `class="directory-toolbar"`) || !strings.Contains(body, `method="get" action="/apps"`)) {
			t.Fatal("directory lost native GET filter controls")
		}
	}
	for i := 2; i <= 26; i++ {
		if _, err := h.handler.Catalog.DB.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,visibility,approval_state,created_at,updated_at) VALUES(?,?,?,?,'published','approved',1,1); INSERT INTO app_categories VALUES(?,1); INSERT INTO app_platforms VALUES(?,'windows')`, i, fmt.Sprint("catalog-ui-", i), fmt.Sprint("catalog-ui-", i), fmt.Sprintf("Catalog %02d", i), i, i); err != nil {
			t.Fatal(err)
		}
	}
	path := "/apps?platform=windows&category=development&sort=name"
	body := h.request(t, "GET", path, nil, 200).Body.String()
	if strings.Count(body, `<article class="app-card">`) != 24 || !strings.Contains(body, `category=development&amp;page=2&amp;platform=windows&amp;sort=name`) {
		t.Fatal("first catalog page lost its bound or filter query")
	}
	body = h.request(t, "GET", path+"&page=2", nil, 200).Body.String()
	if strings.Count(body, `<article class="app-card">`) != 2 || !strings.Contains(body, `category=development&amp;page=1&amp;platform=windows&amp;sort=name`) {
		t.Fatal("second catalog page lost remaining items or previous query")
	}
}

func TestPublicSidebarDownloadUsesEligibleSourceAndHonorsGates(t *testing.T) {
	h := setupPublic(t)
	if _, err := h.handler.Catalog.DB.Write.Exec(`UPDATE release_assets SET recommended=1 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	h.cookie = nil
	body := h.request(t, "GET", "/apps/terminal", nil, 200).Body.String()
	if !strings.Contains(body, `class="button primary download-primary" href="/download/1/1"`) {
		t.Fatal("sidebar did not use the eligible official source")
	}
	aside := strings.Split(strings.Split(body, `<aside aria-label="软件信息">`)[1], `</aside>`)[0]
	if strings.Count(aside, `<dt>版本</dt>`) != 1 {
		t.Fatal("duplicate version facts")
	}
	if _, err := h.handler.Catalog.DB.Write.Exec(`UPDATE asset_sources SET enabled=0 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	body = h.request(t, "GET", "/apps/terminal", nil, 200).Body.String()
	if strings.Contains(body, `href="/download/1/1"`) {
		t.Fatal("disabled source leaked into sidebar")
	}
	if _, err := h.handler.Catalog.DB.Write.Exec(`UPDATE asset_sources SET enabled=1 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	state, err := ops.LoadState(h.handler.Config.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	state.DownloadsEnabled = false
	if err = ops.SaveState(h.handler.Config.StatePath, state); err != nil {
		t.Fatal(err)
	}
	body = h.request(t, "GET", "/apps/terminal", nil, 200).Body.String()
	if strings.Contains(body, `href="/download/`) {
		t.Fatal("download gate bypassed in sidebar")
	}
	h.request(t, "GET", "/download/1/1", nil, 503)
	body = h.request(t, "GET", "/apps/terminal/releases", nil, 200).Body.String()
	if !strings.Contains(body, `href="/apps/terminal?platform=#downloads"`) {
		t.Fatal("history sidebar points at missing in-page anchor")
	}
}

func TestPublicSidebarOnlyProjectsExplicitRecommendedPlatforms(t *testing.T) {
	h := setupPublic(t)
	_, err := h.handler.Catalog.DB.Write.Exec(`UPDATE release_assets SET recommended=1 WHERE id=1;
 INSERT INTO release_assets(id,release_id,external_asset_id,filename,platform,architecture,format,package_type,size_bytes,official_url,upstream_updated_at,recommended,visibility) SELECT 3,release_id,'3','tool-macos-arm64.dmg','macos','arm64','dmg','installer',size_bytes,replace(official_url,filename,'tool-macos-arm64.dmg'),upstream_updated_at,1,'published' FROM release_assets WHERE id=1;
 INSERT INTO release_assets(id,release_id,external_asset_id,filename,platform,architecture,format,package_type,size_bytes,official_url,upstream_updated_at,recommended,visibility) SELECT 4,release_id,'4','tool-linux-x64.tar.gz','linux','x64','tar.gz','archive',size_bytes,replace(official_url,filename,'tool-linux-x64.tar.gz'),upstream_updated_at,0,'published' FROM release_assets WHERE id=1`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.handler.DownloadService().Reconcile(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	h.cookie = nil
	body := h.request(t, "GET", "/apps/terminal", nil, 200).Body.String()
	aside := strings.Split(strings.Split(body, `<aside aria-label="软件信息">`)[1], `</aside>`)[0]
	if !strings.Contains(aside, `class="other-downloads"`) || !strings.Contains(aside, `?platform=macos#downloads`) || !strings.Contains(aside, `选择下载文件`) {
		t.Fatal("missing eligible recommended macOS choice or source identity")
	}
	if strings.Contains(aside, `/download/4/`) {
		t.Fatal("inferred recommendation for unreviewed Linux file")
	}
	if _, err = h.handler.Catalog.DB.Write.Exec(`UPDATE release_assets SET visibility='hidden' WHERE id=3`); err != nil {
		t.Fatal(err)
	}
	body = h.request(t, "GET", "/apps/terminal", nil, 200).Body.String()
	if strings.Contains(body, `/download/3/`) {
		t.Fatal("hidden file retained in sidebar")
	}
}

func TestPublicGroupCountsAndComparisonExcludeUnpublishedMembers(t *testing.T) {
	h := setupPublic(t)
	_, err := h.handler.Catalog.DB.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,visibility,approval_state,created_at,updated_at) VALUES(2,'group-hidden-ui','group-hidden-ui','Hidden member','hidden','approved',1,1),(3,'group-pending-ui','group-pending-ui','Pending member','published','pending',1,1);
 INSERT INTO alternatives(id,slug,name) VALUES(1,'editor-choice','Editor choice');
 INSERT INTO app_alternatives VALUES(1,1,'Visible reason'),(2,1,'Hidden reason'),(3,1,'Pending reason');
 INSERT INTO collections(id,slug,title,visibility,resource_uid) VALUES(1,'public-collection','Collection','published','ui-collection');
 INSERT INTO collection_apps VALUES(1,1,0),(1,2,1),(1,3,2)`)
	if err != nil {
		t.Fatal(err)
	}
	h.cookie = nil
	for _, path := range []string{"/alternatives", "/collections"} {
		body := h.request(t, "GET", path, nil, 200).Body.String()
		if !strings.Contains(body, `class="group-count">1</span>`) {
			t.Fatalf("%s exposed a nonpublic member in count", path)
		}
	}
	body := h.request(t, "GET", "/alternatives/editor-choice", nil, 200).Body.String()
	if !strings.Contains(body, `aria-label="当前页软件对比"`) || !strings.Contains(body, "开发工具") {
		t.Fatal("missing comparison or shared card taxonomy")
	}
	for _, secret := range []string{"Hidden member", "Pending member", "Hidden reason", "Pending reason"} {
		if strings.Contains(body, secret) {
			t.Fatalf("group exposed %s", secret)
		}
	}
	if _, err = h.handler.Catalog.DB.Write.Exec(`UPDATE apps SET visibility='hidden' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	h.request(t, "GET", "/alternatives/editor-choice", nil, 404)
	body = h.request(t, "GET", "/collections", nil, 200).Body.String()
	if !strings.Contains(body, `class="group-count">0</span>`) {
		t.Fatal("collection count retained hidden member")
	}
}

func TestPublicPlatformGroupsKeepAssetsUniqueAndRespectFilters(t *testing.T) {
	h := setupPublic(t)
	_, err := h.handler.Catalog.DB.Write.Exec(`INSERT INTO release_assets(id,release_id,external_asset_id,filename,platform,architecture,format,package_type,size_bytes,official_url,upstream_updated_at,visibility) SELECT 3,release_id,'3','aaa-macos-arm64.dmg','macos','arm64','dmg','installer',size_bytes,replace(official_url,filename,'aaa-macos-arm64.dmg'),upstream_updated_at,'published' FROM release_assets WHERE id=1;
 INSERT INTO release_assets(id,release_id,external_asset_id,filename,platform,architecture,format,package_type,size_bytes,official_url,upstream_updated_at,visibility) SELECT 4,release_id,'4','zzz-macos-x64.dmg','macos','x64','dmg','installer',size_bytes,replace(official_url,filename,'zzz-macos-x64.dmg'),upstream_updated_at,'published' FROM release_assets WHERE id=1`)
	if err != nil {
		t.Fatal(err)
	}
	h.cookie = nil
	body := h.request(t, "GET", "/apps/terminal", nil, 200).Body.String()
	if strings.Count(body, `class="asset-platform">macOS</h3>`) != 1 {
		t.Fatal("same platform split into repeated headings")
	}
	for _, filename := range []string{"aaa-macos-arm64.dmg", "zzz-macos-x64.dmg", "tool-win-x64-setup.exe"} {
		if strings.Count(body, `class="filename">`+filename+`</div>`) != 1 {
			t.Fatalf("asset omitted or repeated: %s", filename)
		}
	}
	body = h.request(t, "GET", "/apps/terminal?platform=macos", nil, 200).Body.String()
	if strings.Contains(body, "tool-win-x64-setup.exe") || strings.Count(body, `class="asset-platform"`) != 1 {
		t.Fatal("platform filter lost in display grouping")
	}
}

func TestPublicDownloadRowsMatchReferenceAndKeepChecksumAndGates(t *testing.T) {
	h := setupPublic(t)
	checksum := strings.Repeat("a", 64)
	if _, err := h.handler.Catalog.DB.Write.Exec(`UPDATE release_assets SET sha256=?,size_bytes=22500000 WHERE id=1;
 INSERT INTO release_assets(id,release_id,external_asset_id,filename,platform,architecture,format,package_type,size_bytes,official_url,upstream_updated_at,visibility) SELECT 3,release_id,'3','aaa-macos-arm64.dmg','macos','arm64','dmg','installer',size_bytes,replace(official_url,filename,'aaa-macos-arm64.dmg'),upstream_updated_at,'published' FROM release_assets WHERE id=1;
 INSERT INTO release_assets(id,release_id,external_asset_id,filename,platform,architecture,format,package_type,size_bytes,official_url,upstream_updated_at,visibility) SELECT 4,release_id,'4','bbb-musllinux-arm64','linux','arm64','other','portable',size_bytes,replace(official_url,filename,'bbb-musllinux-arm64'),upstream_updated_at,'published' FROM release_assets WHERE id=1`, checksum); err != nil {
		t.Fatal(err)
	}
	if _, err := h.handler.DownloadService().Reconcile(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	h.cookie = nil
	for _, path := range []string{"/apps/terminal", "/apps/terminal/releases/1"} {
		body := h.request(t, "GET", path, nil, 200).Body.String()
		for _, removed := range []string{`x-data="assetFilter"`, `当前系统`} {
			if strings.Contains(body, removed) {
				t.Fatalf("%s still contains removed download control %s", path, removed)
			}
		}
		for _, want := range []string{`<select name="architecture"`, `<select name="platform"`, `<h2>原站下载</h2>`, `直接链接到开发者发布的原始文件。`, `sha256:aaaaaaaa`, `<code class="checksum">` + checksum, `<span>.exe</span>`, `<span>Binary</span>`, `class="recommended-file"`, `class="file-variant">musl</span>`, `class="asset-size">22.5 MB`, `class="button asset-download"`, `aria-label="从原站下载 tool-win-x64-setup.exe"`} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s missing %s", path, want)
			}
		}
		win, mac, linux := strings.Index(body, `class="asset-platform">Windows`), strings.Index(body, `class="asset-platform">macOS`), strings.Index(body, `class="asset-platform">Linux`)
		if win < 0 || win >= mac || mac >= linux {
			t.Fatal("platform order differs from reference")
		}
	}
	if _, err := h.handler.Catalog.DB.Write.Exec(`UPDATE asset_sources SET enabled=0 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if body := h.request(t, "GET", "/apps/terminal", nil, 200).Body.String(); strings.Contains(body, `href="/download/1/1"`) {
		t.Fatal("disabled source remained downloadable")
	}
	state, err := ops.LoadState(h.handler.Config.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	state.DownloadsEnabled = false
	if err = ops.SaveState(h.handler.Config.StatePath, state); err != nil {
		t.Fatal(err)
	}
	if body := h.request(t, "GET", "/apps/terminal", nil, 200).Body.String(); strings.Contains(body, `href="/download/`) {
		t.Fatal("new download rows bypassed closed gate")
	}
}

func TestPublicDetailSectionsUseRealMetadataAndPublicSimilarApps(t *testing.T) {
	h := setupPublic(t)
	_, err := h.handler.Catalog.DB.Write.Exec(`INSERT INTO categories(id,name,slug) VALUES(2,'效率工具','productivity'); INSERT INTO app_categories VALUES(1,2);
 UPDATE apps SET license_url='https://example.com/LICENSE' WHERE id=1;
 INSERT INTO apps(id,resource_uid,slug,name,visibility,approval_state,created_at,updated_at) VALUES
 (2,'detail-related-hidden','related-hidden','Hidden similar','hidden','approved',1,100),
 (3,'detail-related-pending','related-pending','Pending similar','published','pending',1,99),
 (4,'detail-related-visible','related-visible','Visible similar','published','approved',1,98),
 (5,'detail-related-other','related-other','Unrelated app','published','approved',1,97),
 (6,'detail-related-six','related-six','Similar six','published','approved',1,96),
 (7,'detail-related-seven','related-seven','Similar seven','published','approved',1,95),
 (8,'detail-related-eight','related-eight','Similar eight','published','approved',1,94);
 INSERT INTO app_categories VALUES(2,1),(3,1),(4,1),(5,2),(6,1),(7,1),(8,1)`)
	if err != nil {
		t.Fatal(err)
	}
	h.cookie = nil
	body := h.request(t, "GET", "/apps/terminal", nil, 200).Body.String()
	for _, want := range []string{`aria-labelledby="license-heading"`, `href="https://example.com/LICENSE"`, `项目组织`, `class="similar-apps"`, `href="/apps/related-visible"`, `href="/categories/productivity"`, `class="version-link" href="/apps/terminal/releases/1?platform="`, `1970年1月1日`, `class="report-problem text-link"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing detail section or metadata %s", want)
		}
	}
	if strings.Contains(body, `<h2>推荐版本</h2>`) {
		t.Fatal("duplicate version heading retained above download rows")
	}
	related := strings.Split(strings.Split(body, `<section class="similar-apps">`)[1], `</section>`)[0]
	if strings.Count(related, `class="app-card"`) != 3 {
		t.Fatal("similar cards not capped at three")
	}

	for _, excluded := range []string{"related-hidden", "related-pending", "related-other", `href="/apps/terminal"`} {
		if strings.Contains(related, excluded) {
			t.Fatalf("similar apps exposed %s", excluded)
		}
	}
	if _, err = h.handler.Catalog.DB.Write.Exec(`UPDATE apps SET visibility='hidden' WHERE id IN (4,6,7,8); UPDATE apps SET license='',license_url='' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	body = h.request(t, "GET", "/apps/terminal", nil, 200).Body.String()
	if strings.Contains(body, `class="similar-apps"`) || !strings.Contains(body, `许可证未提供`) || strings.Contains(body, `授权文件核对日期`) {
		t.Fatal("empty/unknown detail state invented related content or licensing facts")
	}
}
