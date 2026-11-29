package web

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"go.uber.org/zap"
)

func TestAdminHistoryRoutesServeShell(t *testing.T) {
	db := testutil.DB(t)
	r := Router(config.Config{StatePath: filepath.Join(t.TempDir(), "state.json")}, db, zap.NewNop())
	for _, path := range []string{
		"/admin/apps?q=editor&visibility=draft&page=2",
		"/admin/apps/12/edit?q=editor&page=2", "/admin/categories/new",
		"/admin/collections/7/edit", "/admin/sources/providers/3/edit",
		"/admin/sources/assets/10/sources/11/edit", "/admin/nonexistent",
	} {
		t.Run(path, func(t *testing.T) {
			response := httptest.NewRecorder()
			r.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
			if response.Code != 200 || !strings.Contains(response.Body.String(), `id="root"`) {
				t.Fatalf("history route returned %d: %s", response.Code, response.Body)
			}
			if !strings.Contains(response.Header().Get("Content-Security-Policy"), "script-src 'self'") {
				t.Fatal("admin CSP missing")
			}
		})
	}
	for _, path := range []string{"/admin/assets/missing.js", "/admin/missing.css"} {
		response := httptest.NewRecorder()
		r.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		if response.Code != 404 {
			t.Fatalf("missing asset %s returned %d", path, response.Code)
		}
	}
}
