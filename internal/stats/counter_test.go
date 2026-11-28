package stats

import (
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"sync"
	"testing"
)

func TestConcurrentAnonymousAggregationIsBoundedAndFlushesOnce(t *testing.T) {
	db := testutil.DB(t)
	c := &Counter{DB: db}
	var wg sync.WaitGroup
	for range 100 {
		wg.Add(1)
		go func() { defer wg.Done(); c.Add(0, 0, "page_view") }()
	}
	wg.Wait()
	if e := c.Flush(t.Context()); e != nil {
		t.Fatal(e)
	}
	if e := c.Flush(t.Context()); e != nil {
		t.Fatal(e)
	}
	var n int
	if e := db.Read.QueryRow("SELECT count FROM daily_site_stats WHERE metric='page_view'").Scan(&n); e != nil || n != 100 {
		t.Fatal(n, e)
	}
	for i := range 1000 {
		c.Add(int64(i), 0, "page_view")
	}
	if len(c.counts) > 512 {
		t.Fatal("unbounded counters")
	}
}
