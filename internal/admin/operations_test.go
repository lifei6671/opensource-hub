package admin_test

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"strings"
	"testing"
)

func TestDetailRelatedGroupsKeepIndependentLimitsAndOrder(t *testing.T) {
	h := setupPublic(t)
	for n := 1; n <= 12; n++ {
		visibility := "published"
		if n == 12 {
			visibility = "hidden"
		}
		if _, e := h.handler.Catalog.DB.Write.Exec(`INSERT INTO collections(id,slug,title,visibility,resource_uid) VALUES(?,?,?,?,?);INSERT INTO collection_apps VALUES(?,1,0);INSERT INTO alternatives(id,slug,name) VALUES(?,?,?);INSERT INTO app_alternatives VALUES(1,?,'Reason')`, n, fmt.Sprintf("collection-%d", n), fmt.Sprintf("Collection %d", n), visibility, fmt.Sprintf("uid-%d", n), n, n, fmt.Sprintf("alternative-%d", n), fmt.Sprintf("Alternative %d", n), n); e != nil {
			t.Fatal(e)
		}
	}
	body := h.request(t, "GET", "/apps/terminal", nil, 200).Body.String()
	for n := 1; n <= 12; n++ {
		collection := fmt.Sprintf(`href="/collections/collection-%d"`, n)
		alternative := fmt.Sprintf(`href="/alternatives/alternative-%d"`, n)
		if strings.Contains(body, collection) != (n >= 6 && n <= 11) || strings.Contains(body, alternative) != (n >= 7) {
			t.Fatalf("independent visibility/limit failed: %d", n)
		}
	}
	if strings.Index(body, `href="/collections/collection-11"`) > strings.Index(body, `href="/collections/collection-10"`) || strings.Index(body, `href="/alternatives/alternative-12"`) > strings.Index(body, `href="/alternatives/alternative-11"`) {
		t.Fatal("group order changed")
	}
}

func TestOperationsWorkflowPublicProjectionSEOAndImmediateTakedown(t *testing.T) {
	h := setupPublic(t)
	h.request(t, "POST", "/api/admin/v1/apps", map[string]any{"name": "Secret draft title", "slug": "private-draft", "kind": "software", "pricing_type": "unknown"}, 201)
	members := []map[string]any{{"app_id": 1, "sort_order": 1}, {"app_id": 2, "sort_order": 0}}
	g := data(t, h.request(t, "POST", "/api/admin/v1/collections", map[string]any{"title": "Editors <&>", "slug": "editors", "description": "Test collection", "members": members}, 201))
	id := int(g["id"].(float64))
	h.request(t, "GET", "/collections/editors", nil, 404)
	h.request(t, "PATCH", fmt.Sprintf("/api/admin/v1/collections/%d", id), map[string]any{"revision": 1, "visibility": "published"}, 400)
	g = data(t, h.request(t, "PATCH", fmt.Sprintf("/api/admin/v1/collections/%d", id), map[string]any{"revision": 1, "visibility": "published", "reviewed": true}, 200))
	h.request(t, "PATCH", fmt.Sprintf("/api/admin/v1/collections/%d", id), map[string]any{"revision": 1, "title": "stale"}, 409)
	alt := data(t, h.request(t, "POST", "/api/admin/v1/alternatives", map[string]any{"name": "ShellProduct", "slug": "shell-product", "members": []map[string]any{{"app_id": 1, "reason": "Keyboard workflow <&>"}, {"app_id": 2, "reason": "Secret draft reason"}}}, 201))
	if alt["revision"].(float64) != 1 {
		t.Fatal(alt)
	}
	contact := data(t, h.request(t, "GET", "/api/admin/v1/site-settings", nil, 200))
	contact["contact_url"] = "mailto:help@example.com"
	h.request(t, "PATCH", "/api/admin/v1/site-settings", contact, 200)
	for _, path := range []string{"/collections", "/collections/editors", "/collections/editors?q=Terminal&platform=windows", "/alternatives", "/alternatives/shell-product", "/api/v1/collections", "/api/v1/collections/editors", "/api/v1/alternatives/shell-product", "/feedback?app=terminal", "/feed.xml", "/sitemap.xml", "/sitemaps/apps/1.xml", "/sitemaps/collections/1.xml", "/sitemaps/alternatives/1.xml"} {
		r := h.request(t, "GET", path, nil, 200)
		body := r.Body.String()
		for _, secret := range []string{"Secret draft title", "private-draft", "Secret draft reason", "resource_uid", "\"revision\""} {
			if strings.Contains(body, secret) {
				t.Fatalf("public leak %s in %s", secret, path)
			}
		}
		if strings.HasSuffix(path, ".xml") {
			var v any
			if e := xml.Unmarshal(r.Body.Bytes(), &v); e != nil {
				t.Fatal(path, e)
			}
		}
	}
	r := h.request(t, "GET", "/apps/terminal", nil, 200)
	body := r.Body.String()
	if !strings.Contains(body, `property="og:title"`) || !strings.Contains(body, `type="application/ld+json"`) || !strings.Contains(body, `href="/collections/editors"`) {
		t.Fatal("missing SEO or related groups")
	}
	start := strings.Index(body, `type="application/ld+json"`)
	start += strings.Index(body[start:], ">") + 1
	end := strings.Index(body[start:], "</script>")
	var schema map[string]any
	if e := json.Unmarshal([]byte(body[start:start+end]), &schema); e != nil || schema["@type"] != "SoftwareApplication" {
		t.Fatal(schema, e)
	}
	if schema["aggregateRating"] != nil || schema["offers"] != nil {
		t.Fatal("invented rating or price", schema)
	}
	if r = h.request(t, "GET", "/collections/editors?q=x", nil, 200); !strings.Contains(r.Body.String(), `content="noindex,follow"`) {
		t.Fatal("filtered group indexed")
	}
	if _, e := h.handler.Catalog.DB.Write.Exec("UPDATE apps SET kind='resource' WHERE id=1"); e != nil {
		t.Fatal(e)
	}
	if r = h.request(t, "GET", "/apps/terminal", nil, 200); strings.Contains(r.Body.String(), "SoftwareApplication") {
		t.Fatal("resource labeled as software")
	}
	if _, e := h.handler.Catalog.DB.Write.Exec("UPDATE apps SET kind='software' WHERE id=1"); e != nil {
		t.Fatal(e)
	}
	h.request(t, "PATCH", fmt.Sprintf("/api/admin/v1/collections/%d", id), map[string]any{"revision": g["revision"], "visibility": "blocked", "reason": "copyright report"}, 200)
	h.request(t, "GET", "/collections/editors", nil, 404)
	h.request(t, "GET", "/api/v1/collections/editors", nil, 404)
	h.request(t, "GET", "/sitemaps/collections/1.xml", nil, 404)
	rev := revision(t, h, 1)
	h.request(t, "POST", "/api/admin/v1/apps/1/block", map[string]any{"revision": rev, "reason": "unsafe release"}, 200)
	for _, path := range []string{"/feed.xml", "/sitemap.xml", "/alternatives", "/api/v1/alternatives"} {
		r = h.request(t, "GET", path, nil, 200)
		if strings.Contains(r.Body.String(), "/apps/terminal") || strings.Contains(r.Body.String(), "shell-product") {
			t.Fatal("takedown still indexed", path)
		}
	}
	h.request(t, "GET", "/alternatives/shell-product", nil, 404)
	h.request(t, "GET", "/sitemaps/apps/1.xml", nil, 404)
	h.request(t, "GET", "/sitemaps/alternatives/1.xml", nil, 404)
	for _, path := range []string{"/sitemaps/apps/0.xml", "/sitemaps/apps/999999999.xml", "/sitemaps/x/1.xml", "/sitemaps/pages/2.xml"} {
		r = h.request(t, "GET", path, nil, map[bool]int{true: 400, false: 404}[strings.Contains(path, "/0.") || strings.Contains(path, "999999999")])
		_ = r
	}
}
func TestOperationsAuthenticationReportsSettingsAndAudit(t *testing.T) {
	h := setupPublic(t)
	for _, path := range []string{"/api/admin/v1/collections", "/api/admin/v1/alternatives", "/api/admin/v1/stats", "/api/admin/v1/system/health", "/api/admin/v1/system/backup", "/api/admin/v1/audit-logs", "/api/admin/v1/site-settings"} {
		r := h.request(t, "GET", path, nil, 200)
		if strings.Contains(r.Body.String(), "password_hash") || strings.Contains(r.Body.String(), "SECRET_ACCESS_KEY") {
			t.Fatal("sensitive runtime fields", path)
		}
	}
	for _, path := range []string{"/api/admin/v1/stats?app_id=0", "/api/admin/v1/stats?from=2026-01-01&to=2026-12-01"} {
		h.request(t, "GET", path, nil, 400)
	}
	h.request(t, "PATCH", "/api/admin/v1/site-settings", map[string]any{"revision": 1, "contact_label": "feedback", "contact_url": "javascript:alert(1)"}, 400)
	h.request(t, "PATCH", "/api/admin/v1/site-settings", map[string]any{"revision": 1, "contact_label": "feedback"}, 400)
	h.request(t, "POST", "/api/admin/v1/collections", map[string]any{"title": "null", "slug": nil}, 400)
	h.cookie = nil
	h.csrf = ""
	for _, path := range []string{"/api/admin/v1/collections", "/api/admin/v1/alternatives", "/api/admin/v1/stats", "/api/admin/v1/system/health", "/api/admin/v1/system/backup", "/api/admin/v1/audit-logs", "/api/admin/v1/site-settings"} {
		h.request(t, "GET", path, nil, 401)
	}
	h.request(t, "POST", "/api/admin/v1/collections", map[string]any{"title": "no", "slug": "no"}, 401)
}
