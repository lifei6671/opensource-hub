package stats

import (
	"context"
	"fmt"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
	"time"
)

type Day struct {
	Date   string `json:"date"`
	Views  int64  `json:"page_views"`
	Clicks int64  `json:"download_clicks"`
}
type Ranked struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Views  int64  `json:"page_views"`
	Clicks int64  `json:"download_clicks"`
}
type Report struct {
	From    string   `json:"from"`
	To      string   `json:"to"`
	Views   int64    `json:"page_views"`
	Clicks  int64    `json:"download_clicks"`
	Days    []Day    `json:"days"`
	Apps    []Ranked `json:"apps"`
	Sources []Ranked `json:"sources"`
}

func ReadReport(ctx context.Context, db *database.DB, from, to string, appID int64) (Report, error) {
	end := time.Now().UTC().Truncate(24 * time.Hour)
	if to != "" {
		v, e := time.Parse("2006-01-02", to)
		if e != nil {
			return Report{}, apperror.Invalid("日期无效")
		}
		end = v
	}
	start := end.AddDate(0, 0, -29)
	if from != "" {
		v, e := time.Parse("2006-01-02", from)
		if e != nil {
			return Report{}, apperror.Invalid("日期无效")
		}
		start = v
	}
	if start.After(end) || end.Sub(start) > 89*24*time.Hour || appID < 0 {
		return Report{}, apperror.Invalid("最多查询连续90天")
	}
	r := Report{From: start.Format("2006-01-02"), To: end.Format("2006-01-02"), Days: []Day{}, Apps: []Ranked{}, Sources: []Ranked{}}
	tx, e := db.Read.BeginTx(ctx, nil)
	if e != nil {
		return r, e
	}
	defer tx.Rollback()
	if appID > 0 {
		var exists bool
		if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM apps WHERE id=?)", appID).Scan(&exists); e != nil {
			return r, e
		}
		if !exists {
			return r, apperror.NotFound()
		}
	}
	query := "SELECT date,metric,count FROM daily_site_stats WHERE date BETWEEN ? AND ?"
	args := []any{r.From, r.To}
	if appID > 0 {
		query = "SELECT date,metric,count FROM daily_app_stats WHERE date BETWEEN ? AND ? AND app_id=?"
		args = append(args, appID)
	}
	rows, e := tx.QueryContext(ctx, query, args...)
	if e != nil {
		return r, e
	}
	byDate := map[string]Day{}
	for rows.Next() {
		var date, metric string
		var count int64
		if e = rows.Scan(&date, &metric, &count); e != nil {
			rows.Close()
			return r, e
		}
		d := byDate[date]
		d.Date = date
		if metric == "page_view" {
			d.Views += count
			r.Views += count
		} else {
			d.Clicks += count
			r.Clicks += count
		}
		byDate[date] = d
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return r, e
	}
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		date := d.Format("2006-01-02")
		day := byDate[date]
		day.Date = date
		r.Days = append(r.Days, day)
	}
	filter := ""
	rankArgs := []any{r.From, r.To}
	if appID > 0 {
		filter = " AND a.id=?"
		rankArgs = append(rankArgs, appID)
	}
	rows, e = tx.QueryContext(ctx, `SELECT a.id,coalesce(nullif(a.name_zh,''),a.name),sum(CASE metric WHEN 'page_view' THEN count ELSE 0 END),sum(CASE metric WHEN 'download_click' THEN count ELSE 0 END) FROM daily_app_stats s JOIN apps a ON a.id=s.app_id WHERE date BETWEEN ? AND ?`+filter+` GROUP BY a.id ORDER BY sum(CASE metric WHEN 'download_click' THEN count ELSE 0 END) DESC,a.id LIMIT 20`, rankArgs...)
	if e != nil {
		return r, e
	}
	for rows.Next() {
		var v Ranked
		if e = rows.Scan(&v.ID, &v.Name, &v.Views, &v.Clicks); e != nil {
			rows.Close()
			return r, e
		}
		r.Apps = append(r.Apps, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return r, e
	}
	rows, e = tx.QueryContext(ctx, `SELECT src.id,p.name||' / '||asset.filename,sum(s.count) FROM daily_source_stats s JOIN asset_sources src ON src.id=s.source_id JOIN download_providers p ON p.id=src.provider_id JOIN release_assets asset ON asset.id=src.asset_id JOIN releases rel ON rel.id=asset.release_id JOIN apps a ON a.id=rel.app_id WHERE s.date BETWEEN ? AND ?`+filter+` GROUP BY src.id ORDER BY sum(s.count) DESC,src.id LIMIT 20`, rankArgs...)
	if e != nil {
		return r, e
	}
	for rows.Next() {
		var v Ranked
		if e = rows.Scan(&v.ID, &v.Name, &v.Clicks); e != nil {
			rows.Close()
			return r, e
		}
		r.Sources = append(r.Sources, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return r, e
	}
	if e = tx.Commit(); e != nil {
		return r, fmt.Errorf("read statistics: %w", e)
	}
	return r, nil
}
