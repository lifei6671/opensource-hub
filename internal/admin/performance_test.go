package admin_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/web"
)

// Explicit local synthetic fixture only; enables go test -cpuprofile without a
// profiler endpoint in the product. No workers, outbound calls or binary fetches.
func TestPerformanceProfile(t *testing.T) {
	root := os.Getenv("HUB_PERFORMANCE_FIXTURE")
	if root == "" {
		t.Skip("synthetic performance fixture opt-in required")
	}
	var metadata struct {
		Fixture string `json:"fixture"`
		Prefix  string `json:"replica_prefix"`
	}
	b, e := os.ReadFile(filepath.Join(root, "fixture.json"))
	if e != nil || json.Unmarshal(b, &metadata) != nil || metadata.Fixture != "synthetic-5000-100000" {
		t.Fatal("synthetic fixture required")
	}
	db, e := database.Open(filepath.Join(root, "app.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	h := setup(t)
	h.handler.Catalog.DB = db
	h.handler.Taxonomy.DB = db
	h.handler.Articles.DB = db
	h.handler.Media.DB = db
	h.handler.Releases.DB = db
	h.handler.Config.StatePath = filepath.Join(root, "app.db.state.json")
	h.handler.Config.Backup.Prefix = metadata.Prefix
	r := web.Router(h.handler.Config, db, h.handler.Log, h.handler)
	deadline := time.Now().Add(15 * time.Second)
	var wg sync.WaitGroup
	var completed, failed atomic.Int64
	for worker := 0; worker < 50; worker++ {
		wg.Go(func() {
			for n := 0; time.Now().Before(deadline); n++ {
				id := 1 + (worker*109+n*37)%4999
				if id%10 == 0 {
					id++
				}
				slug := fmt.Sprintf("tool-%05d", id)
				paths := []string{"/", "/apps?platform=windows", "/apps/" + slug, "/apps?q=Tool00001", "/apps?q=%E5%BC%80%E5%8F%91&platform=windows&category=development", "/apps/" + slug + "/releases", fmt.Sprintf("/download/%d/%d", (id-1)*20+1, (id-1)*20+1)}
				resp := httptest.NewRecorder()
				r.ServeHTTP(resp, httptest.NewRequest("GET", paths[(worker+n)%len(paths)], nil))
				if resp.Code != 200 && resp.Code != 302 {
					failed.Add(1)
				}
				completed.Add(1)
			}
		})
	}
	wg.Wait()
	t.Logf("completed=%d failed=%d business_read_wait_count=%d wait_duration=%s", completed.Load(), failed.Load(), db.Read.Stats().WaitCount, db.Read.Stats().WaitDuration)
	if failed.Load() != 0 {
		t.Fatal("profile fixture requests failed")
	}
}
