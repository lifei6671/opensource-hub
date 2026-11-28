package admin_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestSyncEndpointsRevisionManualClassificationAndRules(t *testing.T) {
	h := setup(t)
	a := data(t, h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://github.com/owner/repo"}, 201))
	id := int64(a["id"].(float64))
	appPath := fmt.Sprintf("/api/admin/v1/apps/%d", id)
	for _, bad := range []map[string]any{{}, {"revision": 0}, {"revision": -1}, {"revision": nil}} {
		h.request(t, "POST", appPath+"/sync", bad, 400)
	}
	h.request(t, "POST", appPath+"/sync", map[string]any{"revision": 99}, 409)
	h.request(t, "POST", appPath+"/sync", map[string]any{"revision": 1}, 202)
	h.request(t, "POST", appPath+"/sync", map[string]any{"revision": 1}, 202)
	var n int
	if e := h.handler.Catalog.DB.Read.QueryRow("SELECT count(*) FROM sync_jobs WHERE state='pending'").Scan(&n); e != nil || n != 1 {
		t.Fatal("manual trigger created duplicate active job", n, e)
	}
	jobs := h.request(t, "GET", "/api/admin/v1/jobs", nil, 200)
	for _, secret := range []string{"lease_token", "progress_json", "test-token"} {
		if strings.Contains(jobs.Body.String(), secret) {
			t.Fatal("private job details leaked")
		}
	}
	h.request(t, "GET", appPath+"/sync", nil, 200)
	if _, e := h.handler.Catalog.DB.Write.Exec(`INSERT INTO releases(id,app_id,upstream_id,external_release_id,tag_name,title,visibility,synced_at) VALUES(10,?,1,'9007199254740995','not-semver','Release','published',0); INSERT INTO release_assets(id,release_id,external_asset_id,filename,size_bytes,official_url,upstream_updated_at,visibility,platform,architecture,package_type,recommended) VALUES(20,10,'9007199254740997','tool-win-x64.exe',42,'https://github.com/owner/repo/releases/download/not-semver/tool-win-x64.exe',0,'published','windows','x64','installer',1)`, id); e != nil {
		t.Fatal(e)
	}
	h.request(t, "GET", appPath+"/releases", nil, 200)
	r := data(t, h.request(t, "GET", "/api/admin/v1/releases/10", nil, 200))
	if r["external_release_id"] != "9007199254740995" {
		t.Fatal("release ID lost precision")
	}
	h.request(t, "PATCH", "/api/admin/v1/releases/10", map[string]any{"revision": 1, "preferred": true, "app_revision": 99}, 409)
	h.request(t, "PATCH", "/api/admin/v1/releases/10", map[string]any{"revision": 1, "preferred": true, "app_revision": 1, "changelog_zh": "人工更新说明"}, 200)
	if revision(t, h, id) != 2 {
		t.Fatal("manual recommendation did not revise app")
	}
	h.request(t, "GET", "/api/admin/v1/releases/10/assets", nil, 200)
	item := data(t, h.request(t, "PATCH", "/api/admin/v1/assets/20", map[string]any{"revision": 1, "platform": "macos", "architecture": "arm64", "format": "dmg", "package_type": "installer"}, 200))
	if item["classification_source"] != "manual" {
		t.Fatal("manual classification not marked")
	}
	h.request(t, "PATCH", "/api/admin/v1/assets/20", map[string]any{"revision": 1, "platform": "linux"}, 409)
	h.request(t, "PATCH", "/api/admin/v1/assets/20", map[string]any{"revision": 2, "official_url": "https://evil.example"}, 400)
	h.request(t, "PATCH", "/api/admin/v1/assets/20", map[string]any{"revision": 2, "platform": nil}, 400)
	hidden := data(t, h.request(t, "PATCH", "/api/admin/v1/assets/20", map[string]any{"revision": 2, "visibility": "hidden"}, 200))
	if hidden["recommended"] != false {
		t.Fatal("hidden asset remains recommended")
	}
	h.request(t, "PATCH", "/api/admin/v1/releases/10", map[string]any{"revision": 2, "visibility": "blocked", "reason": "不安全版本"}, 200)
	h.request(t, "PATCH", "/api/admin/v1/releases/10", map[string]any{"revision": 3, "visibility": "published"}, 403)
	input := map[string]any{"pattern": "[", "platform": "windows", "architecture": "x64", "package_type": "installer"}
	h.request(t, "POST", appPath+"/rules", input, 400)
	input["pattern"] = `.*\.exe$`
	rule := data(t, h.request(t, "POST", appPath+"/rules", input, 201))
	rulePath := fmt.Sprintf("/api/admin/v1/rules/%.0f", rule["id"])
	h.request(t, "PATCH", rulePath, map[string]any{"revision": 1, "priority": 10}, 200)
	h.request(t, "PATCH", rulePath, map[string]any{"revision": 1, "priority": 20}, 409)
	h.request(t, "GET", appPath+"/rules", nil, 200)
	h.request(t, "DELETE", rulePath, map[string]any{"revision": 2, "confirmed": true}, 204)
	for _, bad := range []map[string]any{{"platform": "windows|macos"}, {"architecture": "x64|arm64"}, {"package_type": "installer|portable"}} {
		payload := map[string]any{"pattern": ".*", "platform": "windows", "architecture": "x64", "package_type": "installer"}
		for k, v := range bad {
			payload[k] = v
		}
		h.request(t, "POST", appPath+"/rules", payload, 400)
	}
	if e := h.handler.Catalog.DB.Read.QueryRow("SELECT count(*) FROM asset_rules").Scan(&n); e != nil || n != 0 {
		t.Fatal("invalid enum rule persisted", n, e)
	}
	asset := data(t, h.request(t, "GET", "/api/admin/v1/assets/20", nil, 200))
	asset = data(t, h.request(t, "PATCH", "/api/admin/v1/assets/20", map[string]any{"revision": asset["revision"], "visibility": "published", "recommended": true}, 200))
	asset = data(t, h.request(t, "PATCH", "/api/admin/v1/assets/20", map[string]any{"revision": asset["revision"], "package_type": "checksum"}, 200))
	if asset["recommended"] != false {
		t.Fatal("manual recommendation survived checksum reclassification")
	}
	var oldState string
	if e := h.handler.Catalog.DB.Read.QueryRow("SELECT json_extract(payload_json,'$.old_state') FROM security_event_outbox WHERE action='block'").Scan(&oldState); e != nil || oldState != "published" {
		t.Fatal("block event did not preserve actual prior state", oldState, e)
	}
	if _, e := h.handler.Catalog.DB.Write.Exec("UPDATE releases SET visibility='published',upstream_state='withdrawn'; UPDATE release_assets SET visibility='published',upstream_state='withdrawn',recommended=0"); e != nil {
		t.Fatal(e)
	}
	r = data(t, h.request(t, "GET", "/api/admin/v1/releases/10", nil, 200))
	h.request(t, "PATCH", "/api/admin/v1/releases/10", map[string]any{"revision": r["revision"], "changelog_zh": "撤回后的人工补充说明"}, 200)
	r = data(t, h.request(t, "GET", "/api/admin/v1/releases/10", nil, 200))
	h.request(t, "PATCH", "/api/admin/v1/releases/10", map[string]any{"revision": r["revision"], "visibility": "published"}, 403)
	asset = data(t, h.request(t, "GET", "/api/admin/v1/assets/20", nil, 200))
	h.request(t, "PATCH", "/api/admin/v1/assets/20", map[string]any{"revision": asset["revision"], "platform": "linux"}, 200)
	asset = data(t, h.request(t, "GET", "/api/admin/v1/assets/20", nil, 200))
	h.request(t, "PATCH", "/api/admin/v1/assets/20", map[string]any{"revision": asset["revision"], "visibility": "published"}, 403)
}
