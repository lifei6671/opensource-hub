// Package stats aggregates anonymous counters; counts describe clicks, not completed downloads.
package stats

import (
	"context"
	"github.com/lifei6671/opensource-hub/internal/database"
	"go.uber.org/zap"
	"sync"
	"time"
)

type key struct {
	Date, Metric string
	App, Source  int64
}
type Counter struct {
	DB     *database.DB
	mu     sync.Mutex
	counts map[key]int64
}

func (c *Counter) Add(app, source int64, metric string) {
	if metric != "page_view" && metric != "download_click" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.counts == nil {
		c.counts = map[key]int64{}
	}
	k := key{time.Now().UTC().Format("2006-01-02"), metric, app, source}
	if _, ok := c.counts[k]; !ok && len(c.counts) >= 512 {
		return
	}
	c.counts[k]++
}
func (c *Counter) Flush(ctx context.Context) error {
	c.mu.Lock()
	batch := c.counts
	c.counts = map[key]int64{}
	c.mu.Unlock()
	if len(batch) == 0 {
		return nil
	}
	tx, e := c.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	// At most 512 keys; occasional loss after an error or process crash is acceptable.
	for k, n := range batch {
		if _, e = tx.ExecContext(ctx, `INSERT INTO daily_site_stats(date,metric,count) VALUES(?,?,?) ON CONFLICT(date,metric) DO UPDATE SET count=count+excluded.count`, k.Date, k.Metric, n); e != nil {
			return e
		}
		if k.App > 0 {
			if _, e = tx.ExecContext(ctx, `INSERT INTO daily_app_stats(date,app_id,metric,count) VALUES(?,?,?,?) ON CONFLICT(date,app_id,metric) DO UPDATE SET count=count+excluded.count`, k.Date, k.App, k.Metric, n); e != nil {
				return e
			}
		}
		if k.Source > 0 {
			if _, e = tx.ExecContext(ctx, `INSERT INTO daily_source_stats(date,source_id,count) VALUES(?,?,?) ON CONFLICT(date,source_id) DO UPDATE SET count=count+excluded.count`, k.Date, k.Source, n); e != nil {
				return e
			}
		}
	}
	return tx.Commit()
}
func (c *Counter) Run(ctx context.Context, log *zap.Logger) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	flush := func() {
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if e := c.Flush(deadline); e != nil {
			log.Error("anonymous statistics flush failed", zap.Error(e))
		}
	}
	for {
		select {
		case <-ctx.Done():
			flush()
			return
		case <-ticker.C:
			flush()
		}
	}
}
