package admin

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/download"
	"github.com/lifei6671/opensource-hub/internal/site"
	"net/http"
	"strconv"
	"strings"
)

func (h *Handler) PublicStore() *site.Store { return &site.Store{DB: h.Catalog.DB} }
func (h *Handler) DownloadService() *download.Service {
	return &download.Service{DB: h.Catalog.DB, Config: h.Config, Prober: h.Prober}
}
func (h *Handler) registerPublic(r *gin.Engine) {
	for _, suffix := range []string{"releases", "latest"} {
		r.GET("/api/v1/apps/:slug/"+suffix, func(c *gin.Context) {
			a, canonical, e := h.Catalog.PublicBySlug(c.Request.Context(), c.Param("slug"))
			if e != nil {
				h.fail(c, e)
				return
			}
			if canonical != c.Param("slug") {
				c.Redirect(301, "/api/v1/apps/"+canonical+"/"+suffix+query(c))
				return
			}
			if suffix == "latest" {
				v, e := h.PublicStore().Preferred(c.Request.Context(), a.ID)
				if e != nil {
					h.fail(c, e)
					return
				}
				if v == nil {
					h.fail(c, apperror.NotFound())
					return
				}
				c.JSON(200, gin.H{"data": v})
				return
			}
			page, size, ok := h.pagination(c)
			if !ok {
				return
			}
			v, total, e := h.PublicStore().Releases(c.Request.Context(), a.ID, page, size)
			if e != nil {
				h.fail(c, e)
				return
			}
			c.JSON(200, gin.H{"data": v, "pagination": gin.H{"page": page, "page_size": size, "total": total}})
		})
	}
	r.GET("/api/v1/apps/:slug/releases/:id", func(c *gin.Context) {
		a, canonical, e := h.Catalog.PublicBySlug(c.Request.Context(), c.Param("slug"))
		if e != nil {
			h.fail(c, e)
			return
		}
		id, ok := h.id(c)
		if !ok {
			return
		}
		if canonical != c.Param("slug") {
			c.Redirect(301, "/api/v1/apps/"+canonical+"/releases/"+strconv.FormatInt(id, 10)+query(c))
			return
		}
		v, e := h.PublicStore().Release(c.Request.Context(), a.ID, id)
		if e != nil {
			h.fail(c, e)
			return
		}
		page, size, ok := h.pagination(c)
		if !ok {
			return
		}
		assets, total, e := h.PublicStore().Assets(c.Request.Context(), a.ID, id, c.Query("platform"), c.Query("architecture"), page, size)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": gin.H{"release": v, "assets": assets}, "pagination": gin.H{"page": page, "page_size": size, "total": total}})
	})
	h.registerDownloadManagement(r)
}
func query(c *gin.Context) string {
	if c.Request.URL.RawQuery != "" {
		return "?" + c.Request.URL.RawQuery
	}
	return ""
}
func (h *Handler) registerDownloadManagement(r *gin.Engine) {
	api := r.Group("/api/admin/v1")
	api.Use(h.authenticate)
	api.GET("/download-providers", func(c *gin.Context) {
		v, e := h.DownloadService().Providers(c.Request.Context())
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": v})
	})
	saveProvider := func(c *gin.Context) {
		var id int64
		var ok bool
		if c.Param("id") != "" {
			id, ok = h.id(c)
			if !ok {
				return
			}
		}
		var in download.ProviderInput
		if !h.decodeNonNull(c, &in) {
			return
		}
		v, e := h.DownloadService().SaveProvider(c.Request.Context(), id, current(c).AdminID, in)
		if e != nil {
			h.fail(c, e)
			return
		}
		status := 200
		if id == 0 {
			status = http.StatusCreated
		}
		c.JSON(status, gin.H{"data": v})
	}
	api.POST("/download-providers", saveProvider)
	api.PATCH("/download-providers/:id", saveProvider)
	api.GET("/assets/:id/sources", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		v, e := h.DownloadService().ManagedSources(c.Request.Context(), id)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": v})
	})
	api.POST("/assets/:id/sources", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var in download.SourceInput
		if !h.decodeNonNull(c, &in) {
			return
		}
		if in.ProviderID < 1 {
			h.fail(c, apperror.Invalid("请提供有效provider_id"))
			return
		}
		v, e := h.DownloadService().SaveSource(c.Request.Context(), 0, id, current(c).AdminID, in)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(201, gin.H{"data": v})
	})
	api.PATCH("/sources/:id", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var in download.SourceInput
		if !h.decodeNonNull(c, &in) {
			return
		}
		v, e := h.DownloadService().SaveSource(c.Request.Context(), id, 0, current(c).AdminID, in)
		if e != nil {
			h.fail(c, e)
			return
		}
		c.JSON(200, gin.H{"data": v})
	})
}
func (h *Handler) decodeNonNull(c *gin.Context, target any) bool {
	var fields map[string]json.RawMessage
	if !h.decode(c, &fields) {
		return false
	}
	if fields == nil {
		h.fail(c, apperror.Invalid("需要JSON对象"))
		return false
	}
	for _, v := range fields {
		if string(v) == "null" {
			h.fail(c, apperror.Invalid("字段不能为null"))
			return false
		}
	}
	if raw, ok := fields["provider_id"]; ok {
		var id int64
		if json.Unmarshal(raw, &id) != nil || id < 1 {
			h.fail(c, apperror.Invalid("provider_id必须大于0"))
			return false
		}
	}
	raw, _ := json.Marshal(fields)
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(target); e != nil {
		h.fail(c, apperror.Invalid("字段无效"))
		return false
	}
	return true
}
