package admin

import (
	"os"
	"runtime"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/catalog"
	"github.com/lifei6671/opensource-hub/internal/editorial"
	"github.com/lifei6671/opensource-hub/internal/ops"
	"github.com/lifei6671/opensource-hub/internal/stats"
)

func (h *Handler) GroupsService() *editorial.Groups {
	return &editorial.Groups{DB: h.Catalog.DB, Tokenizer: h.Catalog.Tokenizer}
}
func (h *Handler) registerOperations(api *gin.RouterGroup, r *gin.Engine) {
	for _, kind := range []string{"collections", "alternatives"} {
		api.GET("/"+kind, func(c *gin.Context) {
			page, size, ok := h.pagination(c)
			if !ok {
				return
			}
			items, total, e := h.GroupsService().List(c.Request.Context(), kind, page, size)
			if e != nil {
				h.fail(c, e)
				return
			}
			c.JSON(200, gin.H{"data": items, "pagination": gin.H{"page": page, "page_size": size, "total": total}})
		})
		api.GET("/"+kind+"/:id", func(c *gin.Context) {
			id, ok := h.id(c)
			if !ok {
				return
			}
			v, e := h.GroupsService().Get(c.Request.Context(), kind, id)
			if e != nil {
				h.fail(c, e)
				return
			}
			c.JSON(200, gin.H{"data": v})
		})
		save := func(c *gin.Context) {
			var id int64
			if c.Param("id") != "" {
				var ok bool
				id, ok = h.id(c)
				if !ok {
					return
				}
			}
			var in editorial.GroupInput
			if !h.decodeNonNull(c, &in) {
				return
			}
			v, e := h.GroupsService().Save(c.Request.Context(), kind, id, current(c).AdminID, in)
			if e != nil {
				h.fail(c, e)
				return
			}
			status := 200
			if id == 0 {
				status = 201
			}
			c.JSON(status, gin.H{"data": v})
		}
		api.POST("/"+kind, save)
		api.PATCH("/"+kind+"/:id", save)
		api.DELETE("/"+kind+"/:id", func(c *gin.Context) {
			id, ok := h.id(c)
			if !ok {
				return
			}
			var in struct {
				Revision  int64 `json:"revision"`
				Confirmed bool  `json:"confirmed"`
			}
			if !h.decodeNonNull(c, &in) {
				return
			}
			if e := h.GroupsService().Delete(c.Request.Context(), kind, id, in.Revision, current(c).AdminID, in.Confirmed); e != nil {
				h.fail(c, e)
				return
			}
			c.Status(204)
		})
		r.GET("/api/v1/"+kind, func(c *gin.Context) {
			page, size, ok := h.pagination(c)
			if !ok {
				return
			}
			items, total, e := h.GroupsService().PublicList(c.Request.Context(), kind, page, size)
			if e != nil {
				h.fail(c, e)
				return
			}
			out := []gin.H{}
			for _, g := range items {
				v, e := h.publicGroup(c, g)
				if e != nil {
					h.fail(c, e)
					return
				}
				out = append(out, v)
			}
			c.JSON(200, gin.H{"data": out, "pagination": gin.H{"page": page, "page_size": size, "total": total}})
		})
		r.GET("/api/v1/"+kind+"/:slug", func(c *gin.Context) {
			g, canonical, e := h.GroupsService().Public(c.Request.Context(), kind, c.Param("slug"))
			if e != nil {
				h.fail(c, e)
				return
			}
			if canonical != c.Param("slug") {
				c.Redirect(301, "/api/v1/"+kind+"/"+canonical+query(c))
				return
			}
			page, size, ok := h.pagination(c)
			if !ok {
				return
			}
			f := catalog.Filter{Public: true, Page: page, PageSize: size, Query: c.Query("q"), Platform: c.Query("platform")}
			if kind == "collections" {
				f.CollectionID = g.ID
			} else {
				f.AlternativeID = g.ID
			}
			apps, total, e := h.Catalog.List(c.Request.Context(), f)
			if e != nil {
				h.fail(c, e)
				return
			}
			view, e := h.publicGroup(c, g)
			if e != nil {
				h.fail(c, e)
				return
			}
			members := []gin.H{}
			for _, a := range apps {
				av, e := h.publicApp(c, a)
				if e != nil {
					h.fail(c, e)
					return
				}
				reason := ""
				for _, m := range g.Members {
					if m.AppID == a.ID {
						reason = m.Reason
						break
					}
				}
				members = append(members, gin.H{"app": av, "reason": reason})
			}
			view["members"] = members
			c.JSON(200, gin.H{"data": view, "pagination": gin.H{"page": page, "page_size": size, "total": total}})
		})
	}
	api.GET("/site-settings", func(c *gin.Context) {
		v, e := h.GroupsService().Contact(c.Request.Context())
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": v})
	})
	api.PATCH("/site-settings", func(c *gin.Context) {
		var in struct {
			Revision int64   `json:"revision"`
			Label    *string `json:"contact_label"`
			URL      *string `json:"contact_url"`
		}
		if !h.decodeNonNull(c, &in) {
			return
		}
		if in.Label == nil || in.URL == nil {
			h.fail(c, apperror.Invalid("请提供联系名称与地址；留空地址可关闭联系入口"))
			return
		}
		v, e := h.GroupsService().SaveContact(c.Request.Context(), editorial.Contact{Revision: in.Revision, Label: *in.Label, URL: *in.URL}, current(c).AdminID)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": v})
	})
	api.GET("/stats", func(c *gin.Context) {
		var appID int64
		if raw := c.Query("app_id"); raw != "" {
			var e error
			appID, e = strconv.ParseInt(raw, 10, 64)
			if e != nil || appID < 1 {
				h.fail(c, apperror.Invalid("软件ID无效"))
				return
			}
		}
		v, e := stats.ReadReport(c.Request.Context(), h.Catalog.DB, c.Query("from"), c.Query("to"), appID)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": v})
	})
	api.POST("/sources/:id/check", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var in struct {
			Revision int64 `json:"revision"`
		}
		if !h.decodeNonNull(c, &in) {
			return
		}
		v, e := h.DownloadService().CheckSource(c.Request.Context(), id, in.Revision, current(c).AdminID)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": v})
	})
	api.GET("/system/health", h.systemHealth)
	api.GET("/system/backup", h.systemBackup)
	api.GET("/audit-logs", h.auditLogs)
}
func (h *Handler) publicGroup(c *gin.Context, g editorial.Group) (gin.H, error) {
	v := gin.H{"id": g.ID, "slug": g.Slug, "description": g.Description, "updated_at": g.UpdatedAt}
	if g.Title != "" {
		v["title"] = g.Title
	} else {
		v["name"] = g.Name
	}
	if g.CoverMediaID != nil {
		m, e := h.Media.Get(c.Request.Context(), *g.CoverMediaID)
		if e != nil {
			return nil, e
		}
		v["cover"] = gin.H{"url": m.URL, "width": m.Width, "height": m.Height}
	}
	return v, nil
}
func (h *Handler) systemHealth(c *gin.Context) {
	db := h.Catalog.DB
	ctx := c.Request.Context()
	if e := db.Read.PingContext(ctx); e != nil {
		h.fail(c, e)
		return
	}
	version, e := db.Version(ctx)
	if e != nil {
		h.fail(c, e)
		return
	}
	counts := map[string]int64{}
	for _, state := range []string{"draft", "published", "hidden", "blocked"} {
		var n int64
		if e = db.Read.QueryRowContext(ctx, "SELECT count(*) FROM apps WHERE visibility=?", state).Scan(&n); e != nil {
			h.fail(c, e)
			return
		}
		counts[state] = n
	}
	var wal int64
	if info, e := os.Stat(db.Path + "-wal"); e == nil {
		wal = info.Size()
	} else if !os.IsNotExist(e) {
		h.fail(c, e)
		return
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	s, stateErr := ops.CheckState(ctx, h.Config, db)
	var uptime *int64
	if !h.StartedAt.IsZero() {
		v := int64(time.Since(h.StartedAt).Seconds())
		uptime = &v
	}
	out := gin.H{"database": "ok", "schema_version": version, "wal_bytes": wal, "go_heap_bytes": mem.Alloc, "uptime_seconds": uptime, "apps": counts, "downloads_open": stateErr == nil && s.DownloadsEnabled && s.ReplayComplete, "operations_state_valid": stateErr == nil, "source_health_checks_enabled": h.Config.SourceHealthChecks, "media": h.Media.Status()}
	if h.Sync != nil {
		q, e := h.Sync.Queue(ctx)
		if e != nil {
			h.fail(c, e)
			return
		}
		out["queue"] = q
		out["github"] = h.Sync.GitHub.Metrics()
	}
	c.JSON(200, gin.H{"data": out})
}
func (h *Handler) systemBackup(c *gin.Context) {
	ctx := c.Request.Context()
	s, e := ops.CheckState(ctx, h.Config, h.Catalog.DB)
	if e != nil {
		h.fail(c, apperror.Unavailable("运行状态文件与数据库不一致"))
		return
	}
	snapshot, e := ops.LoadReceipt(h.Config.StatePath, "snapshot", s)
	if e != nil {
		h.fail(c, e)
		return
	}
	check, e := ops.LoadReceipt(h.Config.StatePath, "restore-check", s)
	if e != nil {
		h.fail(c, e)
		return
	}
	var pending, unmatched int
	var oldest, last *int64
	if e = h.Catalog.DB.Read.QueryRowContext(ctx, "SELECT count(*),min(created_at),(SELECT max(uploaded_at) FROM security_event_outbox) FROM security_event_outbox WHERE uploaded_at IS NULL").Scan(&pending, &oldest, &last); e != nil {
		h.fail(c, e)
		return
	}
	if e = h.Catalog.DB.Read.QueryRowContext(ctx, "SELECT count(*) FROM security_restrictions WHERE matched_at IS NULL").Scan(&unmatched); e != nil {
		h.fail(c, e)
		return
	}
	c.JSON(200, gin.H{"data": gin.H{"replication": ops.ReadReplicationMetrics(ctx, h.Config.LitestreamMetricsURL, h.Catalog.DB.Path), "snapshot": snapshot, "restore_check": check, "security_events": gin.H{"pending": pending, "oldest_pending_at": oldest, "last_uploaded_at": last, "unmatched_restrictions": unmatched}, "downloads_open": s.DownloadsEnabled && s.ReplayComplete, "replay_complete": s.ReplayComplete}})
}
func (h *Handler) auditLogs(c *gin.Context) {
	page, size, ok := h.pagination(c)
	if !ok {
		return
	}
	tx, e := h.Catalog.DB.Read.BeginTx(c.Request.Context(), nil)
	if e != nil {
		h.fail(c, e)
		return
	}
	defer tx.Rollback()
	var total int
	if e = tx.QueryRowContext(c.Request.Context(), "SELECT count(*) FROM audit_logs").Scan(&total); e != nil {
		h.fail(c, e)
		return
	}
	rows, e := tx.QueryContext(c.Request.Context(), "SELECT id,actor_id,action,entity_type,entity_id,summary,before_json,after_json,created_at FROM audit_logs ORDER BY id DESC LIMIT ? OFFSET ?", size, (page-1)*size)
	if e != nil {
		h.fail(c, e)
		return
	}
	out := []gin.H{}
	for rows.Next() {
		var id, at int64
		var actor *int64
		var action, kind, entity, summary, before, after string
		if e = rows.Scan(&id, &actor, &action, &kind, &entity, &summary, &before, &after, &at); e != nil {
			rows.Close()
			h.fail(c, e)
			return
		}
		out = append(out, gin.H{"id": id, "actor_id": actor, "action": action, "entity_type": kind, "entity_id": entity, "summary": summary, "before_json": before, "after_json": after, "created_at": time.Unix(at, 0).UTC()})
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		h.fail(c, e)
		return
	}
	if e = tx.Commit(); e != nil {
		h.fail(c, e)
		return
	}
	c.JSON(200, gin.H{"data": out, "pagination": gin.H{"page": page, "page_size": size, "total": total}})
}
