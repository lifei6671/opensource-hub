package admin

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/editorial"
	"github.com/lifei6671/opensource-hub/internal/media"
	"github.com/lifei6671/opensource-hub/internal/taxonomy"
	"github.com/lifei6671/opensource-hub/internal/upstream/github"
	"go.uber.org/zap"
	"net/http"
	"time"
)

func (h *Handler) importApps(c *gin.Context) {
	var input struct {
		URL  string   `json:"url"`
		URLs []string `json:"urls"`
	}
	if !h.decode(c, &input) {
		return
	}
	if input.URL != "" && len(input.URLs) > 0 {
		h.fail(c, apperror.Invalid("单条与批量导入不能同时使用"))
		return
	}
	if input.URL != "" {
		ctx, cancel := context.WithTimeout(c.Request.Context(), importTimeout)
		defer cancel()
		a, created, err := h.Catalog.Import(ctx, input.URL, current(c).AdminID)
		if err != nil {
			h.fail(c, err)
			return
		}
		status := 200
		if created {
			status = 201
		}
		if a.ImportSuggestions != nil && a.ImportSuggestions.Failure != nil {
			h.Log.Warn("import suggestions incomplete", zap.Int64("app_id", a.ID), zap.Error(a.ImportSuggestions.Failure))
		}
		c.JSON(status, gin.H{"data": a, "created": created})
		return
	}
	if len(input.URLs) == 0 || len(input.URLs) > 10 {
		h.fail(c, apperror.Invalid("每次批量收录 1–10 个仓库"))
		return
	}
	results := []gin.H{}
	ctx, cancel := context.WithTimeout(github.WithPriority(c.Request.Context(), github.History), 25*time.Second)
	defer cancel()
	for _, raw := range input.URLs {
		a, created, err := h.Catalog.Import(ctx, raw, current(c).AdminID)
		if err != nil {
			var api *apperror.Error
			message := "收录失败"
			if errors.As(err, &api) {
				message = api.Message
			}
			results = append(results, gin.H{"url": raw, "error": message})
			continue
		}
		results = append(results, gin.H{"url": raw, "id": a.ID, "created": created})
	}
	c.JSON(200, gin.H{"data": results})
}
func (h *Handler) upload(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	release, err := h.Media.Acquire(ctx)
	if err != nil {
		h.fail(c, err)
		return
	}
	defer release()
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, media.MaxUploadBytes+(1<<20))
	if err = c.Request.ParseMultipartForm(1 << 20); err != nil {
		var oversized *http.MaxBytesError
		if errors.As(err, &oversized) {
			h.fail(c, &apperror.Error{Status: 413, Code: "upload_too_large", Message: "上传图片超过大小限制"})
			return
		}
		h.fail(c, apperror.Invalid("上传表单无效或超过大小限制"))
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	files := c.Request.MultipartForm.File["file"]
	if len(files) != 1 || len(c.Request.MultipartForm.File) != 1 {
		h.fail(c, apperror.Invalid("每次只能上传一张图片"))
		return
	}
	file, err := files[0].Open()
	if err != nil {
		h.fail(c, err)
		return
	}
	defer file.Close()
	item, err := h.Media.Upload(ctx, file, c.PostForm("kind"), c.PostForm("rights_note"), current(c).AdminID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(201, gin.H{"data": item})
}
func (h *Handler) registerMetadata(api *gin.RouterGroup) {
	for _, kind := range []string{"categories", "tags"} {
		api.GET("/"+kind, func(c *gin.Context) {
			list, err := h.Taxonomy.List(c.Request.Context(), kind)
			if err != nil {
				h.fail(c, err)
				return
			}
			c.JSON(200, gin.H{"data": list})
		})
		api.POST("/"+kind, func(c *gin.Context) {
			var item taxonomy.Item
			var input map[string]json.RawMessage
			if !h.decode(c, &input) {
				return
			}
			allowed := map[string]bool{"name": false, "slug": false}
			if kind == "categories" {
				allowed["parent_id"] = true
				allowed["sort_order"] = false
			}
			if err := mergeCreate(input, &item, allowed); err != nil {
				h.fail(c, err)
				return
			}
			saved, err := h.Taxonomy.Save(c.Request.Context(), kind, 0, 0, item, current(c).AdminID)
			if err != nil {
				h.fail(c, err)
				return
			}
			c.JSON(201, gin.H{"data": saved})
		})
		api.PATCH("/"+kind+"/:id", func(c *gin.Context) {
			id, ok := h.id(c)
			if !ok {
				return
			}
			var patch map[string]json.RawMessage
			if !h.decode(c, &patch) {
				return
			}
			rev, err := revision(patch)
			if err != nil {
				h.fail(c, err)
				return
			}
			list, err := h.Taxonomy.List(c.Request.Context(), kind)
			if err != nil {
				h.fail(c, err)
				return
			}
			var item taxonomy.Item
			found := false
			for _, v := range list {
				if v.ID == id {
					item = v
					found = true
					break
				}
			}
			if !found {
				h.fail(c, apperror.NotFound())
				return
			}
			allowed := map[string]bool{"name": false, "slug": false}
			if kind == "categories" {
				allowed["parent_id"] = true
				allowed["sort_order"] = false
			}
			if err = mergePatch(patch, &item, allowed); err != nil {
				h.fail(c, err)
				return
			}
			saved, err := h.Taxonomy.Save(c.Request.Context(), kind, id, rev, item, current(c).AdminID)
			if err != nil {
				h.fail(c, err)
				return
			}
			c.JSON(200, gin.H{"data": saved})
		})
		api.DELETE("/"+kind+"/:id", func(c *gin.Context) {
			id, ok := h.id(c)
			if !ok {
				return
			}
			var input struct {
				Revision  int64 `json:"revision"`
				Confirmed bool  `json:"confirmed"`
			}
			if !h.decode(c, &input) {
				return
			}
			if err := h.Taxonomy.Delete(c.Request.Context(), kind, id, input.Revision, current(c).AdminID, input.Confirmed); err != nil {
				h.fail(c, err)
				return
			}
			c.Status(204)
		})
	}
	api.GET("/articles", func(c *gin.Context) {
		items, err := h.Articles.List(c.Request.Context())
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(200, gin.H{"data": items})
	})
	api.POST("/articles", func(c *gin.Context) {
		var a editorial.Article
		var input map[string]json.RawMessage
		if !h.decode(c, &input) {
			return
		}
		if err := mergeCreate(input, &a, map[string]bool{"title": false, "url": false, "published_at": true, "cover_media_id": true}); err != nil {
			h.fail(c, err)
			return
		}
		saved, err := h.Articles.Save(c.Request.Context(), 0, 0, a, current(c).AdminID)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(201, gin.H{"data": saved})
	})
	api.PATCH("/articles/:id", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var patch map[string]json.RawMessage
		if !h.decode(c, &patch) {
			return
		}
		rev, err := revision(patch)
		if err != nil {
			h.fail(c, err)
			return
		}
		list, err := h.Articles.List(c.Request.Context())
		if err != nil {
			h.fail(c, err)
			return
		}
		var a editorial.Article
		found := false
		for _, v := range list {
			if v.ID == id {
				a = v
				found = true
				break
			}
		}
		if !found {
			h.fail(c, apperror.NotFound())
			return
		}
		if err = mergePatch(patch, &a, map[string]bool{"title": false, "url": false, "published_at": true, "cover_media_id": true}); err != nil {
			h.fail(c, err)
			return
		}
		saved, err := h.Articles.Save(c.Request.Context(), id, rev, a, current(c).AdminID)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(200, gin.H{"data": saved})
	})
	api.DELETE("/articles/:id", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var input struct {
			Revision  int64 `json:"revision"`
			Confirmed bool  `json:"confirmed"`
		}
		if !h.decode(c, &input) {
			return
		}
		if err := h.Articles.Delete(c.Request.Context(), id, input.Revision, current(c).AdminID, input.Confirmed); err != nil {
			h.fail(c, err)
			return
		}
		c.Status(204)
	})
	api.GET("/media", func(c *gin.Context) {
		page, size, ok := h.pagination(c)
		if !ok {
			return
		}
		items, total, err := h.Media.List(c.Request.Context(), page, size)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(200, gin.H{"data": items, "pagination": gin.H{"page": page, "page_size": size, "total": total}})
	})
	api.GET("/media/:id", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		m, err := h.Media.Get(c.Request.Context(), id)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(200, gin.H{"data": m})
	})
	api.PATCH("/media/:id", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var patch map[string]json.RawMessage
		if !h.decode(c, &patch) {
			return
		}
		rev, err := revision(patch)
		if err != nil {
			h.fail(c, err)
			return
		}
		item, err := h.Media.Get(c.Request.Context(), id)
		if err != nil {
			h.fail(c, err)
			return
		}
		if err = mergePatch(patch, &item, map[string]bool{"rights_note": false, "source_url": false}); err != nil {
			h.fail(c, err)
			return
		}
		m, err := h.Media.Update(c.Request.Context(), id, rev, current(c).AdminID, item.RightsNote, item.SourceURL)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(200, gin.H{"data": m})
	})
	api.DELETE("/media/:id", func(c *gin.Context) {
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
		if err := h.Media.Delete(c.Request.Context(), id, in.Revision, current(c).AdminID, in.Confirmed); err != nil {
			h.fail(c, err)
			return
		}
		c.Status(204)
	})
}

// allowed maps writable fields to whether an explicit JSON null is meaningful.
func mergePatch(patch map[string]json.RawMessage, target any, allowed map[string]bool) error {
	for key, value := range patch {
		if key == "revision" {
			continue
		}
		nullable, ok := allowed[key]
		if !ok || (!nullable && string(value) == "null") {
			return apperror.Invalid("未知字段或不允许的空值：" + key)
		}
	}
	b, err := json.Marshal(patch)
	if err == nil {
		err = json.Unmarshal(b, target)
	}
	if err != nil {
		return apperror.Invalid("字段类型无效")
	}
	return nil
}

func mergeCreate(input map[string]json.RawMessage, target any, allowed map[string]bool) error {
	if _, ok := input["revision"]; ok {
		return apperror.Invalid("创建时不能指定revision")
	}
	return mergePatch(input, target, allowed)
}
