package admin_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLaunchEveryManagementRouteRequiresSessionAndMutationCSRF(t *testing.T) {
	h := setupPublic(t)
	checked := 0
	for _, route := range h.router.Routes() {
		if !strings.HasPrefix(route.Path, "/api/admin/v1/") || route.Path == "/api/admin/v1/auth/login" {
			continue
		}
		path := strings.ReplaceAll(strings.ReplaceAll(route.Path, ":id", "1"), ":slug", "terminal")
		for _, signed := range []bool{false, true} {
			if signed && route.Method == "GET" {
				continue
			}
			req := httptest.NewRequest(route.Method, "https://hub.example"+path, strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "https://hub.example")
			want := 401
			if signed {
				req.AddCookie(h.cookie)
				want = 403
			}
			r := httptest.NewRecorder()
			h.router.ServeHTTP(r, req)
			if r.Code != want {
				t.Fatalf("route protection %s %s signed=%v: %d want%d", route.Method, path, signed, r.Code, want)
			}
			for _, secret := range []string{"password_hash", "session_hash", "csrf_hash", "SECRET_ACCESS_KEY", "stack trace"} {
				if strings.Contains(r.Body.String(), secret) {
					t.Fatal("error disclosure", path, secret)
				}
			}
			checked++
		}
	}
	if checked < 100 {
		t.Fatalf("unexpectedly small route security coverage: %d", checked)
	}
	t.Logf("verified %d anonymous/missing-CSRF route cases", checked)
}

func TestLaunchPublicInputsXSSSQLRedirectTraversalAndPrivateProjection(t *testing.T) {
	h := setupPublic(t)
	payload := `</script><script id="attack-marker">alert(1)</script><img src=x onerror=alert(2)>`
	patch := map[string]any{"revision": 1, "name_zh": payload, "tagline": payload, "description_md": "[unsafe](javascript:alert(1))\n\n" + payload}
	h.request(t, "PATCH", "/api/admin/v1/apps/1", patch, 200)
	h.cookie = nil
	h.csrf = ""
	for _, path := range []string{"/apps/terminal", "/api/v1/apps/terminal", "/feed.xml"} {
		r := h.request(t, "GET", path, nil, 200)
		if strings.Contains(r.Body.String(), `<script id="attack-marker">`) || strings.Contains(r.Body.String(), `<img src=x onerror=`) || strings.Contains(r.Body.String(), `href="javascript:`) {
			t.Fatal("executable stored input", path)
		}
		if path == "/apps/terminal" {
			policy := r.Header().Get("Content-Security-Policy")
			if strings.Contains(policy, "unsafe-inline") || strings.Contains(policy, "unsafe-eval") || !strings.Contains(policy, "frame-ancestors 'none'") {
				t.Fatal("CSP weakened", policy)
			}
		}
	}
	for _, query := range []string{"' OR 1=1 --", `" UNION SELECT password_hash FROM admins`, "%_", strings.Repeat("中", 100), "</title><script>alert(1)</script>"} {
		h.request(t, "GET", "/apps?q="+url.QueryEscape(query), nil, 200)
	}
	for _, path := range []string{"/download/1/1?url=https://evil.example", "/download/1/1?redirect=//evil.example", "/apps?page=-1", "/apps?sort=" + url.QueryEscape("name;DROP TABLE apps"), "/api/v1/apps?page_size=100000", "/api/v1/apps?q=" + strings.Repeat("a", 101)} {
		h.request(t, "GET", path, nil, 400)
	}
	for _, path := range []string{"/site/../go.mod", "/site/assets/../../s3-r2-test.local.json", "/admin/../s3-r2-test.local.json", "/debug/pprof/", "/metrics", "/.env", "/api/admin/v1/config"} {
		req := httptest.NewRequest("GET", "https://hub.example"+path, nil)
		r := httptest.NewRecorder()
		h.router.ServeHTTP(r, req)
		if r.Code < 400 || bytes.Contains(r.Body.Bytes(), []byte("module github.com")) {
			t.Fatal("unexpected file/diagnostic exposure", path, r.Code)
		}
	}
	for _, state := range []string{"draft", "hidden", "blocked"} {
		if _, e := h.handler.Catalog.DB.Write.Exec("UPDATE apps SET visibility=? WHERE id=1", state); e != nil {
			t.Fatal(e)
		}
		for _, path := range []string{"/apps/terminal", "/api/v1/apps/terminal", "/apps/terminal/releases/1", "/download/1/1"} {
			h.request(t, "GET", path, nil, 404)
		}
		for _, path := range []string{"/api/v1/apps", "/feed.xml", "/apps?q=Terminal"} {
			r := h.request(t, "GET", path, nil, 200)
			if strings.Contains(r.Body.String(), "/apps/terminal") || strings.Contains(r.Body.String(), `"slug":"terminal"`) {
				t.Fatal("private projection", state, path)
			}
		}
	}
	var n int
	if e := h.handler.Catalog.DB.Read.QueryRow("SELECT count(*) FROM apps").Scan(&n); e != nil || n != 1 {
		t.Fatal("input changed stored data", n, e)
	}
}

func TestLaunchCrossOriginCannotWriteAndErrorsDoNotEchoBodies(t *testing.T) {
	h := setup(t)
	for _, origin := range []string{"https://evil.example", "null", "http://hub.example"} {
		b, _ := json.Marshal(map[string]any{"name": "forged", "slug": "forged", "kind": "software", "pricing_type": "free"})
		req := httptest.NewRequest("POST", "https://hub.example/api/admin/v1/apps", bytes.NewReader(b))
		req.AddCookie(h.cookie)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Token", h.csrf)
		r := httptest.NewRecorder()
		h.router.ServeHTTP(r, req)
		if r.Code != 403 {
			t.Fatal("cross-origin write accepted", origin, r.Code)
		}
	}
	const marker = "confidential-test-marker"
	for _, body := range []string{fmt.Sprintf(`{"unknown_field":"%s"}`, marker), strings.Repeat("x", (1<<20)+1)} {
		req := httptest.NewRequest("POST", "https://hub.example/api/admin/v1/apps", strings.NewReader(body))
		req.AddCookie(h.cookie)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://hub.example")
		req.Header.Set("X-CSRF-Token", h.csrf)
		r := httptest.NewRecorder()
		h.router.ServeHTTP(r, req)
		if r.Code != 400 || strings.Contains(r.Body.String(), marker) {
			t.Fatal("malformed input echoed or accepted", r.Code)
		}
	}
}
