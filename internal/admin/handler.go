package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/auth"
	"github.com/lifei6671/opensource-hub/internal/catalog"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/download"
	"github.com/lifei6671/opensource-hub/internal/editorial"
	"github.com/lifei6671/opensource-hub/internal/media"
	"github.com/lifei6671/opensource-hub/internal/release"
	"github.com/lifei6671/opensource-hub/internal/scheduler"
	"github.com/lifei6671/opensource-hub/internal/stats"
	"github.com/lifei6671/opensource-hub/internal/taxonomy"
	"github.com/mattn/go-sqlite3"
	"go.uber.org/zap"
)

type Handler struct {
	Config    config.Config
	Auth      *auth.Manager
	Catalog   *catalog.Service
	Media     *media.Uploader
	Taxonomy  *taxonomy.Service
	Articles  *editorial.Articles
	Log       *zap.Logger
	Sync      *scheduler.Service
	Releases  *release.Store
	Stats     *stats.Counter
	Prober    *download.Prober
	StartedAt time.Time
}

func (h *Handler) fail(c *gin.Context, err error) {
	var application *apperror.Error
	if !errors.As(err, &application) {
		var sqliteError sqlite3.Error
		if errors.As(err, &sqliteError) && sqliteError.Code == sqlite3.ErrConstraint {
			application = &apperror.Error{Status: 409, Code: "constraint_conflict", Message: "数据冲突或仍有引用，请检查标识和关联"}
		} else {
			application = &apperror.Error{Status: 500, Code: "internal_error", Message: "操作失败，请稍后重试"}
			h.Log.Error("management operation failed", zap.String("request_id", c.GetString("request_id")), zap.Error(err))
		}
	}
	if application.Status == 429 {
		c.Header("Retry-After", "900")
	}
	c.AbortWithStatusJSON(application.Status, gin.H{"error": gin.H{"code": application.Code, "message": application.Message, "request_id": c.GetString("request_id")}})
}
func (h *Handler) decode(c *gin.Context, target any) bool {
	contentType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || contentType != "application/json" {
		h.fail(c, apperror.Invalid("请求须为 JSON"))
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(target); err != nil {
		h.fail(c, apperror.Invalid("请求 JSON 或字段无效"))
		return false
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		h.fail(c, apperror.Invalid("请求只能包含一个 JSON 对象"))
		return false
	}
	return true
}
func (h *Handler) origin(c *gin.Context) bool {
	protection := http.NewCrossOriginProtection()
	if err := protection.Check(c.Request); err != nil {
		h.fail(c, apperror.Forbidden("不允许跨站管理请求"))
		return false
	}
	if origin := c.GetHeader("Origin"); origin != "" {
		base, _ := url.Parse(h.Config.BaseURL)
		if base == nil || origin != base.Scheme+"://"+base.Host {
			h.fail(c, apperror.Forbidden("请求来源与站点不一致"))
			return false
		}
	}
	return true
}
func current(c *gin.Context) auth.Session { return c.MustGet("admin_session").(auth.Session) }
func (h *Handler) authenticate(c *gin.Context) {
	cookie, _ := c.Cookie(auth.CookieName)
	session, err := h.Auth.Authenticate(c.Request.Context(), cookie)
	if err != nil {
		h.fail(c, err)
		return
	}
	if c.Request.Method != "GET" && c.Request.Method != "HEAD" {
		if !h.origin(c) {
			return
		}
		if !session.CheckCSRF(c.GetHeader("X-CSRF-Token")) {
			h.fail(c, apperror.Forbidden("安全校验失败，请重新加载"))
			return
		}
	}
	c.Set("admin_session", session)
	c.Next()
}
func (h *Handler) id(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		h.fail(c, apperror.Invalid("资源 ID 无效"))
		return 0, false
	}
	return id, true
}
func (h *Handler) pagination(c *gin.Context) (int, int, bool) {
	page, size := 1, 24
	var err error
	if raw := c.Query("page"); raw != "" {
		page, err = strconv.Atoi(raw)
		if err != nil {
			h.fail(c, apperror.Invalid("页码无效"))
			return 0, 0, false
		}
	}
	if raw := c.Query("page_size"); raw != "" {
		size, err = strconv.Atoi(raw)
		if err != nil {
			h.fail(c, apperror.Invalid("分页大小无效"))
			return 0, 0, false
		}
	}
	if page < 1 || page > 1000000 || size < 1 || size > 100 {
		h.fail(c, apperror.Invalid("页码或分页大小超出范围"))
		return 0, 0, false
	}
	return page, size, true
}
func revision(patch map[string]json.RawMessage) (int64, error) {
	var rev int64
	raw, ok := patch["revision"]
	if !ok || json.Unmarshal(raw, &rev) != nil || rev < 1 {
		return 0, apperror.Invalid("请提供当前 revision")
	}
	return rev, nil
}
func (h *Handler) Register(r *gin.Engine) {
	if h.Prober == nil {
		h.Prober = download.NewProber()
	}
	api := r.Group("/api/admin/v1")
	api.POST("/auth/login", func(c *gin.Context) {
		if !h.origin(c) {
			return
		}
		var input struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if !h.decode(c, &input) {
			return
		}
		previous, _ := c.Cookie(auth.CookieName)
		session, cookie, err := h.Auth.Login(c.Request.Context(), input.Username, input.Password, c.ClientIP(), previous)
		if err != nil {
			h.fail(c, err)
			return
		}
		http.SetCookie(c.Writer, cookie)
		c.JSON(200, gin.H{"data": session})
	})
	protected := api.Group("")
	protected.Use(h.authenticate)
	protected.GET("/auth/session", func(c *gin.Context) { c.JSON(200, gin.H{"data": current(c)}) })
	protected.POST("/auth/logout", func(c *gin.Context) {
		if err := h.Auth.Logout(c.Request.Context(), current(c)); err != nil {
			h.fail(c, err)
			return
		}
		http.SetCookie(c.Writer, auth.ClearCookie())
		c.Status(204)
	})
	protected.GET("/apps", func(c *gin.Context) { h.listApps(c, false) })
	protected.POST("/apps", func(c *gin.Context) {
		var input catalog.Input
		if !h.decode(c, &input) {
			return
		}
		app, err := h.Catalog.Create(c.Request.Context(), input, current(c).AdminID)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(201, gin.H{"data": app})
	})
	protected.POST("/apps/import", h.importApps)
	protected.POST("/preview", func(c *gin.Context) {
		var input struct {
			Description string `json:"description_md"`
		}
		if !h.decode(c, &input) {
			return
		}
		if len(input.Description) > 200000 {
			h.fail(c, apperror.Invalid("正文过长"))
			return
		}
		html, err := editorial.Render(input.Description)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(200, gin.H{"data": gin.H{"description_html": html}})
	})
	protected.POST("/apps/:id/upstreams", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		var in struct {
			URL      string `json:"url"`
			Revision int64  `json:"revision"`
		}
		if !h.decode(c, &in) {
			return
		}
		if in.Revision < 1 {
			h.fail(c, apperror.Invalid("请提供当前 revision"))
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), importTimeout)
		defer cancel()
		a, err := h.Catalog.AttachUpstream(ctx, id, in.Revision, in.URL, current(c).AdminID)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(200, gin.H{"data": a})
	})
	protected.GET("/apps/:id", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		a, err := h.Catalog.Get(c.Request.Context(), id)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(200, gin.H{"data": a})
	})
	protected.PATCH("/apps/:id", func(c *gin.Context) {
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
		a, err := h.Catalog.Update(c.Request.Context(), id, rev, patch, current(c).AdminID)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(200, gin.H{"data": a})
	})
	protected.GET("/apps/:id/preview", func(c *gin.Context) {
		id, ok := h.id(c)
		if !ok {
			return
		}
		html, err := h.Catalog.Preview(c.Request.Context(), id)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(200, gin.H{"data": gin.H{"description_html": html}})
	})
	for action, state := range map[string]string{"publish": "published", "hide": "hidden", "block": "blocked", "unblock": "draft"} {
		protected.POST("/apps/:id/"+action, func(c *gin.Context) {
			id, ok := h.id(c)
			if !ok {
				return
			}
			var input struct {
				Revision int64  `json:"revision"`
				Reviewed bool   `json:"reviewed"`
				Reason   string `json:"reason"`
			}
			if !h.decode(c, &input) {
				return
			}
			if input.Revision < 1 {
				h.fail(c, apperror.Invalid("请提供当前 revision"))
				return
			}
			a, err := h.Catalog.State(c.Request.Context(), id, input.Revision, state, input.Reviewed, input.Reason, current(c).AdminID)
			if err != nil {
				h.fail(c, err)
				return
			}
			c.JSON(200, gin.H{"data": a})
		})
	}
	protected.DELETE("/apps/:id", func(c *gin.Context) {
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
		if err := h.Catalog.Delete(c.Request.Context(), id, in.Revision, current(c).AdminID, in.Confirmed); err != nil {
			h.fail(c, err)
			return
		}
		c.Status(204)
	})
	h.registerMetadata(protected)
	h.registerSync(protected)
	h.registerOperations(protected, r)
	h.registerPublic(r)
	protected.POST("/media/upload", h.upload)
	r.GET("/api/v1/apps", func(c *gin.Context) { h.listApps(c, true) })
	r.GET("/api/v1/apps/:slug", func(c *gin.Context) {
		a, canonical, err := h.Catalog.PublicBySlug(c.Request.Context(), c.Param("slug"))
		if err != nil {
			h.fail(c, err)
			return
		}
		if canonical != c.Param("slug") {
			c.Redirect(http.StatusMovedPermanently, "/api/v1/apps/"+canonical)
			return
		}
		view, err := h.publicApp(c, a)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.JSON(200, gin.H{"data": view})
	})
	r.GET("/api/v1/categories", func(c *gin.Context) {
		items, err := h.Taxonomy.List(c.Request.Context(), "categories")
		if err != nil {
			h.fail(c, err)
			return
		}
		out := []gin.H{}
		for _, item := range items {
			out = append(out, gin.H{"id": item.ID, "name": item.Name, "slug": item.Slug, "parent_id": item.ParentID, "sort_order": item.SortOrder})
		}
		c.JSON(200, gin.H{"data": out})
	})
}
func (h *Handler) listApps(c *gin.Context, public bool) {
	page, size, ok := h.pagination(c)
	if !ok {
		return
	}
	items, total, err := h.Catalog.List(c.Request.Context(), catalog.Filter{Public: public, Query: c.Query("q"), Visibility: c.Query("visibility"), Platform: c.Query("platform"), Category: c.Query("category"), Tag: c.Query("tag"), Sort: c.Query("sort"), Page: page, PageSize: size})
	if err != nil {
		h.fail(c, err)
		return
	}
	var out any = items
	if public {
		views := []gin.H{}
		for _, a := range items {
			view, err := h.publicApp(c, a)
			if err != nil {
				h.fail(c, err)
				return
			}
			views = append(views, view)
		}
		out = views
	}
	c.JSON(200, gin.H{"data": out, "pagination": gin.H{"page": page, "page_size": size, "total": total}})
}

// Explicit projection keeps revision, audit, administrative identity and jobs private.
func (h *Handler) publicApp(c *gin.Context, a catalog.App) (gin.H, error) {
	html, err := editorial.Render(a.Description)
	if err != nil {
		return nil, err
	}
	images := []gin.H{}
	for _, ref := range a.Media {
		m, err := h.Media.Get(c.Request.Context(), ref.MediaID)
		if err != nil {
			return nil, err
		}
		images = append(images, gin.H{"id": m.ID, "url": m.URL, "width": m.Width, "height": m.Height, "role": ref.Role, "alt_text": ref.AltText})
	}
	repos := []gin.H{}
	for _, r := range a.Upstreams {
		repos = append(repos, gin.H{"repository_url": r.URL, "stars": r.Stars, "archived": r.Archived})
	}
	articles := []gin.H{}
	for _, id := range a.ArticleIDs {
		var title, raw string
		if err := h.Catalog.DB.Read.QueryRowContext(c.Request.Context(), "SELECT title,url FROM articles WHERE id=?", id).Scan(&title, &raw); err != nil {
			return nil, err
		}
		articles = append(articles, gin.H{"id": id, "title": title, "url": raw})
	}
	return gin.H{"id": a.ID, "slug": a.Slug, "name": a.Name, "name_zh": a.NameZH, "tagline": a.Tagline, "description_html": html, "license": a.License, "license_url": a.LicenseURL, "website_url": a.Website, "kind": a.Kind, "pricing_type": a.PricingType, "platforms": a.Platforms, "category_ids": a.CategoryIDs, "tag_ids": a.TagIDs, "aliases": a.Aliases, "media": images, "articles": articles, "upstreams": repos, "published_at": a.PublishedAt, "updated_at": a.UpdatedAt}, nil
}

// Keep API operation deadlines bounded independently of the HTTP write timeout.
var importTimeout = 20 * time.Second
