package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/opensource-hub/internal/upstream/github"
)

// Interactive browser previews must not resolve every repository to the unit-test fixture.
func configureBrowserGitHub(h *harness) {
	client := github.New(h.handler.Config.GitHubToken)
	h.handler.Catalog.GitHub = client
	h.handler.Sync.GitHub = client
}

// Stop the worker before the harness closes its database.
func startBrowserSync(t *testing.T, h *harness) {
	t.Helper()
	// These exact identities belong to synthetic UI fixtures.
	if _, err := h.handler.Catalog.DB.Write.Exec(`UPDATE app_upstreams SET sync_enabled=0 WHERE external_id='yt-dlp-preview' OR (external_id='9007199254740993' AND repository_url='https://github.com/owner/repo' AND app_id IN (SELECT id FROM apps WHERE resource_uid='8ad13229-97c2-4879-bc79-301ff0f0b14f'))`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); h.handler.Sync.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
}

func TestBrowserWorkerProcessesQueuedReleaseAndAssets(t *testing.T) {
	h := setup(t)
	a := data(t, h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://github.com/owner/repo"}, 201))
	id := int64(a["id"].(float64))
	startBrowserSync(t, h)
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		var state, failure string
		if err := h.handler.Catalog.DB.Read.QueryRow("SELECT state,last_error FROM sync_jobs WHERE upstream_id=(SELECT id FROM app_upstreams WHERE app_id=?) AND kind='releases' ORDER BY id DESC LIMIT 1", id).Scan(&state, &failure); err != nil {
			t.Fatal(err)
		}
		if state == "failed" || state == "retry_wait" {
			t.Fatalf("worker failed: %s", failure)
		}
		if state == "success" {
			break
		}
		select {
		case <-deadline.C:
			t.Fatal("browser worker did not execute queued releases")
		case <-ticker.C:
		}
	}
	var releaseID int64
	if err := h.handler.Catalog.DB.Read.QueryRow("SELECT id FROM releases WHERE app_id=? AND tag_name='v1.0.0' AND sync_complete=1", id).Scan(&releaseID); err != nil {
		t.Fatal(err)
	}
	body := h.request(t, "GET", fmt.Sprintf("/api/admin/v1/releases/%d/assets", releaseID), nil, 200).Body.String()
	if !strings.Contains(body, `"filename":"tool-win-x64-setup.exe"`) || !strings.Contains(body, `"recommended":true`) {
		t.Fatal("completed sync did not expose the upstream asset")
	}
	var visibility string
	if err := h.handler.Catalog.DB.Read.QueryRow("SELECT visibility FROM apps WHERE id=?", id).Scan(&visibility); err != nil || visibility != "draft" {
		t.Fatal("sync published an unreviewed app", err)
	}
}

func TestBrowserImportKeepsDistinctRepositoryIdentities(t *testing.T) {
	h := setupPublic(t)
	configureBrowserGitHub(h)
	if h.handler.Catalog.GitHub.BaseURL != "https://api.github.com" || h.handler.Catalog.GitHub != h.handler.Sync.GitHub {
		t.Fatal("interactive imports and sync must share the real GitHub client")
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/repos/FortoGraphy/prism-download-manager":
			fmt.Fprint(w, `{"id":2468,"name":"prism-download-manager","owner":{"login":"FortoGraphy"},"html_url":"https://github.com/FortoGraphy/prism-download-manager","description":"A download manager","license":{"spdx_id":"MIT"}}`)
		case "/repos/owner/another":
			fmt.Fprint(w, `{"id":2469,"name":"another","owner":{"login":"owner"},"html_url":"https://github.com/owner/another"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	h.handler.Catalog.GitHub.BaseURL = upstream.URL
	var prismID float64
	for _, repo := range []string{"FortoGraphy/prism-download-manager", "owner/another"} {
		app := data(t, h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://github.com/" + repo}, 201))
		if app["id"] == float64(1) || app["visibility"] != "draft" || app["approval_state"] != "pending" {
			t.Fatalf("new repository selected an existing app or bypassed review: %+v", app)
		}
		if repo == "FortoGraphy/prism-download-manager" {
			prismID = app["id"].(float64)
			if app["name"] != "prism-download-manager" {
				t.Fatal("import returned another repository's name")
			}
		}
	}
	duplicate := data(t, h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://github.com/FortoGraphy/prism-download-manager"}, 200))
	if duplicate["id"] != prismID {
		t.Fatal("repeat import must return the same project")
	}
	h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://github.com/owner/missing"}, 400)
	var existingName, existingRepository string
	if err := h.handler.Catalog.DB.Read.QueryRow("SELECT name,repository_url FROM apps JOIN app_upstreams ON apps.id=app_upstreams.app_id WHERE apps.id=1").Scan(&existingName, &existingRepository); err != nil || existingName != "Terminal" || existingRepository != "https://github.com/owner/repo" {
		t.Fatalf("import modified the existing fixture: %q %q %v", existingName, existingRepository, err)
	}
	response := h.request(t, "GET", fmt.Sprintf("/api/admin/v1/apps/%d", int64(prismID)), nil, 200)
	var body struct {
		Data struct {
			Upstreams []struct {
				URL string `json:"repository_url"`
			} `json:"upstreams"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || len(body.Data.Upstreams) != 1 || body.Data.Upstreams[0].URL != "https://github.com/FortoGraphy/prism-download-manager" {
		t.Fatalf("editor data does not belong to the submitted repository: %v", err)
	}
}
