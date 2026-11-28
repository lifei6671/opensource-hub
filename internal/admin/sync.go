package admin

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/release"
	"time"
)

func (h *Handler) registerSync(api *gin.RouterGroup) {
	api.POST("/apps/:id/sync", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var input struct {
			Revision int64 `json:"revision"`
		}
		if !h.decode(c, &input) {
			return
		}
		if input.Revision < 1 {
			h.fail(c, apperror.Invalid("revision必须大于0"))
			return
		}
		if h.Sync == nil {
			h.fail(c, apperror.Unavailable("同步服务未配置"))
			return
		}
		ids, e := h.Sync.Enqueue(c.Request.Context(), id, input.Revision, current(c).AdminID)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(202, gin.H{"data": gin.H{"job_ids": ids}})
	})
	api.GET("/apps/:id/sync", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var exists int
		if e := h.Catalog.DB.Read.QueryRowContext(c.Request.Context(), "SELECT 1 FROM apps WHERE id=?", id).Scan(&exists); e != nil {
			if errors.Is(e, sql.ErrNoRows) {
				h.fail(c, apperror.NotFound())
			} else {
				h.fail(c, e)
			}
			return
		}
		rows, e := h.Catalog.DB.Read.QueryContext(c.Request.Context(), "SELECT id,sync_status,upstream_state,last_success_at,next_sync_at,coalesce((SELECT state FROM sync_jobs j WHERE j.upstream_id=u.id AND j.kind='releases' ORDER BY id DESC LIMIT 1),'pending') FROM app_upstreams u WHERE app_id=? ORDER BY id", id)
		if e != nil {
			h.fail(c, e)
			return
		}
		defer rows.Close()
		list := []gin.H{}
		for rows.Next() {
			var upstreamID, next int64
			var status, state, jobState string
			var last *int64
			if e = rows.Scan(&upstreamID, &status, &state, &last, &next, &jobState); e != nil {
				h.fail(c, e)
				return
			}
			var success *time.Time
			if last != nil {
				v := time.Unix(*last, 0).UTC()
				success = &v
			}
			list = append(list, gin.H{"id": upstreamID, "sync_status": status, "job_state": jobState, "upstream_state": state, "last_success_at": success, "next_sync_at": time.Unix(next, 0).UTC()})
		}
		if e = rows.Err(); e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": list})
	})
	api.GET("/jobs", func(c *gin.Context) {
		page, size, ok := h.pagination(c)
		if !ok {
			return
		}
		if h.Sync == nil {
			h.fail(c, apperror.Unavailable("同步服务未配置"))
			return
		}
		items, total, e := h.Sync.Jobs(c.Request.Context(), page, size)
		if e != nil {
			h.fail(c, e)
			return
		}
		queue, e := h.Sync.Queue(c.Request.Context())
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": items, "pagination": gin.H{"page": page, "page_size": size, "total": total}, "github": h.Sync.GitHub.Metrics(), "queue": queue})
	})
	api.GET("/apps/:id/releases", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		page, size, ok := h.pagination(c)
		if !ok {
			return
		}
		items, total, e := h.Releases.List(c.Request.Context(), id, page, size)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": items, "pagination": gin.H{"page": page, "page_size": size, "total": total}})
	})
	api.GET("/releases/:id", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		item, e := h.Releases.Get(c.Request.Context(), id)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": item})
	})
	api.GET("/releases/:id/assets", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		page, size, ok := h.pagination(c)
		if !ok {
			return
		}
		items, total, e := h.Releases.Assets(c.Request.Context(), id, page, size)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": items, "pagination": gin.H{"page": page, "page_size": size, "total": total}})
	})
	api.PATCH("/releases/:id", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var in release.Patch
		if !h.decodeSyncPatch(c, &in) {
			return
		}
		item, e := h.Releases.Patch(c.Request.Context(), id, current(c).AdminID, in)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": item})
	})
	api.GET("/assets/:id", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		item, e := h.Releases.Asset(c.Request.Context(), id)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": item})
	})
	api.PATCH("/assets/:id", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var in release.AssetPatch
		if !h.decodeSyncPatch(c, &in) {
			return
		}
		item, e := h.Releases.PatchAsset(c.Request.Context(), id, current(c).AdminID, in)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": item})
	})
	api.GET("/apps/:id/rules", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		items, e := h.Releases.Rules(c.Request.Context(), id)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": items})
	})
	api.POST("/apps/:id/rules", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var input map[string]json.RawMessage
		if !h.decode(c, &input) {
			return
		}
		item := release.RuleRecord{AppID: id, Enabled: true}
		if e := mergeCreate(input, &item, ruleFields()); e != nil {
			h.fail(c, e)
			return
		}
		item, e := h.Releases.SaveRule(c.Request.Context(), 0, 0, current(c).AdminID, item)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(201, gin.H{"data": item})
	})
	api.PATCH("/rules/:id", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var input map[string]json.RawMessage
		if !h.decode(c, &input) {
			return
		}
		rev, e := revision(input)
		if e != nil {
			h.fail(c, e)
			return
		}
		var appID int64
		if e = h.Catalog.DB.Read.QueryRowContext(c.Request.Context(), "SELECT app_id FROM asset_rules WHERE id=?", id).Scan(&appID); e != nil {
			if errors.Is(e, sql.ErrNoRows) {
				h.fail(c, apperror.NotFound())
			} else {
				h.fail(c, e)
			}
			return
		}
		items, e := h.Releases.Rules(c.Request.Context(), appID)
		if e != nil {
			h.fail(c, e)
			return
		}
		var item release.RuleRecord
		for _, r := range items {
			if r.ID == id {
				item = r
				break
			}
		}
		if e = mergePatch(input, &item, ruleFields()); e != nil {
			h.fail(c, e)
			return
		}
		item, e = h.Releases.SaveRule(c.Request.Context(), id, rev, current(c).AdminID, item)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": item})
	})
	api.DELETE("/rules/:id", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var in struct {
			Revision  int64 `json:"revision"`
			Confirmed bool  `json:"confirmed"`
		}
		if !h.decode(c, &in) {
			return
		}
		if e := h.Releases.DeleteRule(c.Request.Context(), id, in.Revision, current(c).AdminID, in.Confirmed); e != nil {
			h.fail(c, e)
			return
		}
		c.Status(204)
	})
}
func ruleFields() map[string]bool {
	return map[string]bool{"pattern": false, "platform": false, "architecture": false, "package_type": false, "priority": false, "enabled": false}
}

func (h *Handler) decodeSyncPatch(c *gin.Context, target any) bool {
	var fields map[string]json.RawMessage
	if !h.decode(c, &fields) {
		return false
	}
	if _, e := revision(fields); e != nil {
		h.fail(c, e)
		return false
	}
	for _, v := range fields {
		if string(v) == "null" {
			h.fail(c, apperror.Invalid("字段不能为null"))
			return false
		}
	}
	b, e := json.Marshal(fields)
	if e != nil {
		h.fail(c, e)
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if e = decoder.Decode(target); e != nil {
		h.fail(c, apperror.Invalid("字段类型或名称无效"))
		return false
	}
	return true
}
