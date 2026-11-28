package admin_test

import (
	"encoding/json"
	"testing"
)

func TestBatchImportRetainsSuccessfulItemsAcrossFailureAndDuplicate(t *testing.T) {
	h := setup(t)
	response := h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"urls": []string{"https://evil.example/repo", "https://github.com/owner/repo", "https://github.com/owner/repo"}}, 200)
	var body struct {
		Data []struct {
			URL     string `json:"url"`
			ID      int64  `json:"id"`
			Created bool   `json:"created"`
			Error   string `json:"error"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 3 || body.Data[0].Error == "" || !body.Data[1].Created || body.Data[1].ID < 1 || body.Data[2].Created || body.Data[2].ID != body.Data[1].ID {
		t.Fatalf("batch lost partial results: %+v", body.Data)
	}
	for _, table := range []string{"apps", "app_upstreams", "sync_jobs"} {
		var n int
		if err := h.handler.Catalog.DB.Read.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != 1 {
			t.Fatalf("batch duplicated %s: %d %v", table, n, err)
		}
	}
	var priority int
	if err := h.handler.Catalog.DB.Read.QueryRow("SELECT priority FROM sync_jobs").Scan(&priority); err != nil || priority != 30 {
		t.Fatalf("batch import must retain history budget: priority=%d err=%v", priority, err)
	}
	h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"url": "https://github.com/owner/repo", "urls": []string{"https://github.com/owner/repo"}}, 400)
	h.request(t, "POST", "/api/admin/v1/apps/import", map[string]any{"urls": make([]string, 11)}, 400)
}
