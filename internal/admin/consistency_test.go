package admin_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestSameRevisionConcurrentWritesAndMetadataPatch(t *testing.T) {
	h := setup(t)
	app := data(t, h.request(t, "POST", "/api/admin/v1/apps", map[string]any{"name": "Manual", "slug": "manual", "kind": "software", "pricing_type": "unknown"}, 201))
	path := fmt.Sprintf("/api/admin/v1/apps/%.0f", app["id"])
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	start := make(chan struct{})
	for _, name := range []string{"First", "Second"} {
		wg.Go(func() {
			<-start
			b, _ := json.Marshal(map[string]any{"revision": 1, "name": name})
			r := httptest.NewRequest("PATCH", "https://hub.example"+path, bytes.NewReader(b))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", "https://hub.example")
			r.Header.Set("X-CSRF-Token", h.csrf)
			r.AddCookie(h.cookie)
			w := httptest.NewRecorder()
			h.router.ServeHTTP(w, r)
			codes <- w.Code
		})
	}
	close(start)
	wg.Wait()
	close(codes)
	counts := map[int]int{}
	for c := range codes {
		counts[c]++
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatalf("concurrent writes: %v", counts)
	}
	cat := data(t, h.request(t, "POST", "/api/admin/v1/categories", map[string]any{"name": "Root", "slug": "root"}, 201))
	cp := fmt.Sprintf("/api/admin/v1/categories/%.0f", cat["id"])
	h.request(t, "PATCH", cp, map[string]any{"revision": 1, "id": 99}, 400)
	h.request(t, "PATCH", cp, map[string]any{"revision": 1, "name": nil}, 400)
	h.request(t, "PATCH", cp, map[string]any{"revision": 1, "name": "Changed"}, 200)
	child := data(t, h.request(t, "POST", "/api/admin/v1/categories", map[string]any{"name": "Child", "slug": "child", "parent_id": cat["id"]}, 201))
	h.request(t, "PATCH", cp, map[string]any{"revision": 2, "parent_id": child["id"]}, 400)
	var b bytes.Buffer
	png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 8, 8)))
	m, err := h.handler.Media.Upload(t.Context(), &b, "covers", "original", 1)
	if err != nil {
		t.Fatal(err)
	}
	mp := fmt.Sprintf("/api/admin/v1/media/%d", m.ID)
	h.request(t, "PATCH", mp, map[string]any{"revision": 1, "source_url": "https://example.com/source"}, 200)
	m, err = h.handler.Media.Get(t.Context(), m.ID)
	if err != nil || m.RightsNote != "original" {
		t.Fatal("partial patch cleared rights", err)
	}
	article := data(t, h.request(t, "POST", "/api/admin/v1/articles", map[string]any{"title": "Guide", "url": "https://example.com/guide", "cover_media_id": m.ID}, 201))
	var unreferenced sql.NullInt64
	read := func() {
		t.Helper()
		if err := h.handler.Media.DB.Read.QueryRow("SELECT unreferenced_at FROM media WHERE id=?", m.ID).Scan(&unreferenced); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if unreferenced.Valid {
		t.Fatal("referenced cover has grace deadline")
	}
	ap := fmt.Sprintf("/api/admin/v1/articles/%.0f", article["id"])
	h.request(t, "PATCH", ap, map[string]any{"revision": 1, "cover_media_id": nil}, 200)
	read()
	if !unreferenced.Valid {
		t.Fatal("last reference removal did not start grace period")
	}
	h.request(t, "PATCH", ap, map[string]any{"revision": 2, "title": nil}, 400)
	h.request(t, "DELETE", ap, map[string]any{"revision": 2, "confirmed": true}, 204)
}
