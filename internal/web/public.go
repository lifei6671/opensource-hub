package web

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lifei6671/opensource-hub/internal/admin"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/catalog"
	"github.com/lifei6671/opensource-hub/internal/editorial"
	"github.com/lifei6671/opensource-hub/internal/ops"
	"github.com/lifei6671/opensource-hub/internal/site"
	"github.com/lifei6671/opensource-hub/internal/taxonomy"
	siteassets "github.com/lifei6671/opensource-hub/web/site"
	"go.uber.org/zap"
)

type option struct{ Value, Label string }

var platforms = []option{{"", "全部平台"}, {"windows", "Windows"}, {"macos", "macOS"}, {"linux", "Linux"}, {"android", "Android"}, {"ios", "iOS"}, {"web", "Web"}, {"unknown", "未知平台"}}
var architectures = []option{{"", "全部架构"}, {"x64", "x64"}, {"arm64", "arm64"}, {"x86", "x86"}, {"armv7", "armv7"}, {"universal", "universal"}, {"unknown", "未知架构"}}

type publicCard struct {
	App                    catalog.App
	Display, Initial, Icon string
	Category, CategorySlug string
	Repository, Stars      string
	Href                   string
}
type releaseView struct {
	site.Release
	HTML template.HTML
}

func assetFormat(a site.Asset) string {
	if a.Format != "" && a.Format != "other" && a.Format != "unknown" {
		return "." + a.Format
	}
	if a.PackageType == "portable" {
		return "Binary"
	}
	return "文件"
}

func releaseHTML(r site.Release) releaseView { return releaseView{r, template.HTML(r.Notes)} } // Store.Render is the only source of Notes.
type imageView struct {
	URL, Alt      string
	Width, Height int
}
type articleView struct{ Title, URL string }
type downloadView struct {
	Href, Label, Platform, Architecture, Format string
	Size                                        int64
}
type assetGroup struct {
	Platform      string
	Assets        []site.Asset
	DownloadsOpen bool
}
type publicPage struct {
	FiltersOpen                                                                  bool
	GroupKind                                                                    string
	AssetGroups                                                                  []assetGroup
	OtherFiles                                                                   assetGroup
	CategoryCounts                                                               map[int64]int
	PrimaryDownload                                                              *downloadView
	Kind, Title, Heading, Description, Canonical, Path, CSS, JS, Back, BackLabel string
	SelectionQuery, FeaturedHeading                                              string
	NoIndex, DownloadsOpen                                                       bool
	Filter                                                                       catalog.Filter
	Cards, Featured, Recent, Updated, Similar                                    []publicCard
	Categories, Tags, AppTags, AppCategories                                     []taxonomy.Item
	AppPlatforms                                                                 []string
	App                                                                          publicCard
	Body                                                                         template.HTML
	Version                                                                      *releaseView
	Releases                                                                     []releaseView
	Assets                                                                       []site.Asset
	Images                                                                       []imageView
	Articles                                                                     []articleView
	Platforms, Architectures                                                     []option
	DownloadPlatforms                                                            []option
	Platform, Architecture                                                       string
	Total, Page, Status, AssetTotal                                              int
	Prev, Next                                                                   string
	Groups, RelatedCollections, RelatedAlternatives                              []groupView
	Group                                                                        groupView
	Reasons                                                                      map[int64]string
	Contact                                                                      editorial.Contact
	JSONLD                                                                       template.JS
	Nonce, OGImage                                                               string
}
type publicSite struct {
	h         *admin.Handler
	templates *template.Template
	css, js   string
}

func registerSite(r *gin.Engine, h *admin.Handler) {
	manifestBytes, e := siteassets.Files.ReadFile("dist/.vite/manifest.json")
	if e != nil {
		panic(e)
	}
	var manifest map[string]struct {
		File string   `json:"file"`
		CSS  []string `json:"css"`
	}
	if e = json.Unmarshal(manifestBytes, &manifest); e != nil {
		panic(e)
	}
	entry := manifest["public-site/main.js"]
	if entry.File == "" || len(entry.CSS) != 1 {
		panic("public frontend manifest invalid")
	}
	funcs := template.FuncMap{"relative": func(t time.Time) string {
		d := time.Since(t)
		if d < 0 {
			return t.UTC().Format("2006-01-02")
		}
		if d < time.Hour {
			return "刚刚"
		}
		if d < 24*time.Hour {
			return fmt.Sprintf("%d小时前", int(d.Hours()))
		}
		if d < 30*24*time.Hour {
			return fmt.Sprintf("%d天前", int(d.Hours()/24))
		}
		return t.UTC().Format("2006-01-02")
	}, "platform": func(s string) string {
		for _, v := range platforms {
			if v.Value == s {
				return v.Label
			}
		}
		return s
	}, "packageType": func(s string) string {
		v := map[string]string{"installer": "安装版", "portable": "便携版", "archive": "压缩包", "source": "源码", "checksum": "校验文件", "signature": "签名", "debug": "调试文件", "other": "其他"}
		if x, ok := v[s]; ok {
			return x
		}
		return s
	}, "fileFormat": assetFormat, "musl": func(filename string) bool {
		return strings.Contains(strings.ToLower(filename), "musllinux")
	}, "shortChecksum": func(s string) string {
		if len(s) > 8 {
			return s[:8]
		}
		return s
	}, "size": func(n int64) string {
		if n < 1024 {
			return fmt.Sprintf("%d B", n)
		}
		if n < 1024*1024 {
			return fmt.Sprintf("%.1f KiB", float64(n)/1024)
		}
		if n < 1024*1024*1024 {
			return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
		}
		return fmt.Sprintf("%.1f GiB", float64(n)/(1024*1024*1024))
	}, "fileSize": func(n int64) string {
		if n < 1000 {
			return fmt.Sprintf("%d B", n)
		}
		if n < 1000000 {
			return fmt.Sprintf("%.1f KB", float64(n)/1000)
		}
		if n < 1000000000 {
			return fmt.Sprintf("%.1f MB", float64(n)/1000000)
		}
		return fmt.Sprintf("%.1f GB", float64(n)/1000000000)
	}, "date": func(t *time.Time) string {
		if t == nil {
			return "发布时间未提供"
		}
		return t.UTC().Format("2006-01-02")
	}, "longDate": func(t *time.Time) string {
		if t == nil {
			return "发布时间未提供"
		}
		return t.UTC().Format("2006年1月2日")
	}, "urlHost": func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return raw
		}
		return strings.TrimPrefix(u.Hostname(), "www.")
	}, "dateValue": func(t time.Time) string { return t.UTC().Format("2006-01-02") }}
	p := &publicSite{h: h, templates: template.Must(template.New("site").Funcs(funcs).ParseFS(siteassets.Files, "templates/*.html")), css: "/site/" + entry.CSS[0], js: "/site/" + entry.File}
	r.GET("/favicon.svg", func(c *gin.Context) {
		body, e := siteassets.Files.ReadFile("templates/favicon.svg")
		if e != nil {
			c.Status(500)
			return
		}
		c.Header("Cache-Control", "public,max-age=3600")
		c.Data(200, "image/svg+xml", body)
	})
	files, e := fs.Sub(siteassets.Files, "dist")
	if e != nil {
		panic(e)
	}
	r.GET("/site/*asset", func(c *gin.Context) {
		name := strings.TrimPrefix(c.Param("asset"), "/")
		if !fs.ValidPath(name) || !strings.HasPrefix(name, "assets/") {
			c.Status(404)
			return
		}
		if _, e := fs.Stat(files, name); e != nil {
			c.Status(404)
			return
		}
		c.Header("Cache-Control", "public,max-age=31536000,immutable")
		c.FileFromFS("/"+name, http.FS(files))
	})
	r.GET("/", p.home)
	r.GET("/apps", p.list)
	r.GET("/updates", p.list)
	r.GET("/categories/:slug", p.list)
	r.GET("/apps/:slug", p.detail)
	r.GET("/apps/:slug/releases", p.detail)
	r.GET("/apps/:slug/releases/:id", p.detail)
	r.GET("/about", func(c *gin.Context) {
		p.render(c, publicPage{Kind: "about", Title: "关于本站", Description: "人工整理的开源软件索引与版本信息。"})
	})
	r.GET("/download/:asset_id/:source_id", p.download)
	p.registerOperations(r)
}
func (p *publicSite) render(c *gin.Context, v publicPage) {
	selection := url.Values{"platform": {v.Platform}}
	if v.Architecture != "" {
		selection.Set("architecture", v.Architecture)
	}
	v.SelectionQuery = "?" + selection.Encode()
	// Project already-loaded taxonomy and upstream metadata without extra queries.
	enrich := func(card *publicCard) {
		card.Href = "/apps/" + card.App.Slug
		selectedPlatform := v.Filter.Platform
		if selectedPlatform == "" {
			selectedPlatform = v.Platform
		}
		if selectedPlatform != "" {
			card.Href += "?" + url.Values{"platform": {selectedPlatform}}.Encode()
		}
		// Stable display order without mutating the catalog/API slice.
		original := card.App.Platforms
		card.App.Platforms = nil
		for _, platform := range platforms {
			for _, actual := range original {
				if actual == platform.Value {
					card.App.Platforms = append(card.App.Platforms, actual)
					break
				}
			}
		}

		for _, category := range v.Categories {
			if len(card.App.CategoryIDs) > 0 && category.ID == card.App.CategoryIDs[0] {
				card.Category, card.CategorySlug = category.Name, category.Slug
				break
			}
		}
		if len(card.App.Upstreams) > 0 {
			repo := card.App.Upstreams[0]
			card.Repository = repo.URL
			card.Stars = strconv.FormatInt(repo.Stars, 10)
			if repo.Stars >= 1000 {
				card.Stars = strings.TrimSuffix(fmt.Sprintf("%.1f", float64(repo.Stars)/1000), ".0") + "k"
			}
		}
	}
	for _, cards := range [][]publicCard{v.Cards, v.Featured, v.Recent, v.Updated, v.Similar} {
		for i := range cards {
			enrich(&cards[i])
		}
	}
	enrich(&v.App)
	for _, platform := range platforms {
		for _, actual := range v.App.App.Platforms {
			if platform.Value == actual {
				v.AppPlatforms = append(v.AppPlatforms, actual)
				break
			}
		}
	}

	for _, id := range v.App.App.CategoryIDs {
		for _, category := range v.Categories {
			if category.ID == id {
				v.AppCategories = append(v.AppCategories, category)
				break
			}
		}
	}

	prepareDownloads(&v)
	v.CSS = p.css
	v.JS = p.js
	v.Platforms = platforms
	v.Architectures = architectures
	if v.Canonical == "" {
		v.Canonical = strings.TrimRight(p.h.Config.BaseURL, "/") + c.Request.URL.Path
	}
	var nonce [18]byte
	if _, e := rand.Read(nonce[:]); e != nil {
		c.AbortWithStatus(500)
		return
	}
	v.Nonce = base64.RawStdEncoding.EncodeToString(nonce[:])
	c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self' 'nonce-"+v.Nonce+"'; style-src 'self'; font-src 'self'; img-src 'self' https: data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	c.Header("Cache-Control", "no-store")
	var body bytes.Buffer
	if e := p.templates.ExecuteTemplate(&body, "site", v); e != nil {
		p.h.Log.Error("public template failed", zap.Error(e))
		c.AbortWithStatus(500)
		return
	}
	status := v.Status
	if status == 0 {
		status = 200
	}
	c.Data(status, "text/html; charset=utf-8", body.Bytes())
}
func (p *publicSite) fail(c *gin.Context, e error) {
	v := publicPage{Kind: "error", Title: "访问暂不可用", Heading: "暂时无法访问", Description: "请稍后重试。", Status: 500, NoIndex: true, Back: "/apps", BackLabel: "返回软件目录"}
	var a *apperror.Error
	if errors.As(e, &a) {
		v.Status = a.Status
		v.Description = a.Message
		if a.Status == 404 {
			v.Heading = "内容不存在或已下架"
		}
		if a.Status == 400 {
			v.Heading = "请检查筛选条件"
		}
		if a.Status == 403 || a.Status == 503 {
			v.Heading = "下载暂不可用"
			v.Description = a.Message + "，请返回软件详情选择其他可用来源。"
		}
	} else {
		p.h.Log.Error("public request failed", zap.Error(e))
	}
	if strings.HasPrefix(c.Request.URL.Path, "/download/") {
		var slug string
		e := p.h.Catalog.DB.Read.QueryRowContext(c.Request.Context(), `SELECT app.slug FROM release_assets a JOIN releases r ON r.id=a.release_id JOIN apps app ON app.id=r.app_id WHERE a.id=? AND app.visibility='published' AND app.approval_state='approved'`, c.Param("asset_id")).Scan(&slug)
		if e == nil {
			v.Back = "/apps/" + slug + "#downloads"
			v.BackLabel = "返回软件详情"
		}
	}
	p.render(c, v)
}
func (p *publicSite) card(c *gin.Context, a catalog.App) (publicCard, error) {
	v := publicCard{App: a, Display: a.Name}
	if a.NameZH != "" {
		v.Display = a.NameZH
	}
	if v.Display != "" {
		v.Initial = string([]rune(v.Display)[0])
	}
	for _, m := range a.Media {
		if m.Role == "icon" {
			image, e := p.h.Media.Get(c.Request.Context(), m.MediaID)
			if e != nil {
				return v, e
			}
			v.Icon = image.URL
			break
		}
	}
	return v, nil
}
func (p *publicSite) cards(c *gin.Context, f catalog.Filter) ([]publicCard, int, error) {
	list, total, e := p.h.Catalog.List(c.Request.Context(), f)
	if e != nil {
		return nil, 0, e
	}
	out := []publicCard{}
	for _, a := range list {
		v, e := p.card(c, a)
		if e != nil {
			return nil, 0, e
		}
		out = append(out, v)
	}
	return out, total, nil
}
func (p *publicSite) taxonomy(c *gin.Context, v *publicPage) error {
	var e error
	v.Categories, v.Tags, e = p.h.Taxonomy.References(c.Request.Context())
	return e
}
func (p *publicSite) home(c *gin.Context) {
	v := publicPage{Kind: "home", Title: "精选开源软件", FeaturedHeading: "精选软件", Description: "发现经过人工整理的开源软件，查看中文介绍、历史版本与可信下载来源。"}
	if e := p.taxonomy(c, &v); e != nil {
		p.fail(c, e)
		return
	}
	v.CategoryCounts = map[int64]int{}
	rows, err := p.h.Catalog.DB.Read.QueryContext(c.Request.Context(), `SELECT ac.category_id,count(*) FROM app_categories ac JOIN apps a ON a.id=ac.app_id WHERE a.visibility='published' AND a.approval_state='approved' GROUP BY ac.category_id`)
	if err != nil {
		p.fail(c, err)
		return
	}
	for rows.Next() {
		var id int64
		var count int
		if err = rows.Scan(&id, &count); err != nil {
			rows.Close()
			p.fail(c, err)
			return
		}
		v.CategoryCounts[id] = count
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		p.fail(c, err)
		return
	}
	var e error
	v.Featured, _, e = p.cards(c, catalog.Filter{Public: true, Featured: true, Page: 1, PageSize: 9})
	if e != nil {
		p.fail(c, e)
		return
	}
	v.Recent, v.Total, e = p.cards(c, catalog.Filter{Public: true, Sort: "newest", Page: 1, PageSize: 9})
	if e != nil {
		p.fail(c, e)
		return
	}
	v.Updated, _, e = p.cards(c, catalog.Filter{Public: true, Sort: "updated", Page: 1, PageSize: 3})
	if e != nil {
		p.fail(c, e)
		return
	}
	seen := map[int64]bool{}
	unique := func(groups ...[]publicCard) []publicCard {
		var result []publicCard
		for _, cards := range groups {
			for _, card := range cards {
				if !seen[card.App.ID] {
					seen[card.App.ID] = true
					result = append(result, card)
				}
			}
		}
		return result
	}
	if v.Total <= 12 {
		v.FeaturedHeading = "收录软件"
		v.Featured = unique(v.Featured, v.Recent, v.Updated)
		v.Updated, v.Recent = nil, nil
	} else {
		v.Updated = unique(v.Updated)
		v.Featured = unique(v.Featured)
		v.Recent = unique(v.Recent)
	}
	var populated []taxonomy.Item
	for _, category := range v.Categories {
		if v.CategoryCounts[category.ID] > 0 {
			populated = append(populated, category)
		}
	}
	v.Categories = populated
	if p.h.Stats != nil {
		p.h.Stats.Add(0, 0, "page_view")
	}
	p.render(c, v)
}
func parsePage(raw string) (int, error) {
	if raw == "" {
		return 1, nil
	}
	n, e := strconv.Atoi(raw)
	if e != nil || n < 1 || n > 1000000 {
		return 0, apperror.Invalid("页码无效")
	}
	return n, nil
}
func pagination(c *gin.Context, v *publicPage, page, size, total int) {
	v.Page = page
	v.Total = total
	link := func(n int) string {
		q := c.Request.URL.Query()
		q.Set("page", strconv.Itoa(n))
		return c.Request.URL.Path + "?" + q.Encode()
	}
	if page > 1 {
		v.Prev = link(page - 1)
	}
	if page*size < total {
		v.Next = link(page + 1)
	}
}
func (p *publicSite) list(c *gin.Context) {
	v := publicPage{Kind: "list", Title: "软件目录", Heading: "软件目录", Description: "按名称、用途、平台、分类和标签检索开源软件。", Path: c.Request.URL.Path, NoIndex: c.Request.URL.RawQuery != ""}
	page, e := parsePage(c.Query("page"))
	if e != nil {
		p.fail(c, e)
		return
	}
	v.Filter = catalog.Filter{Public: true, Page: page, PageSize: 24, Query: strings.TrimSpace(c.Query("q")), Platform: c.Query("platform"), Category: c.Query("category"), Tag: c.Query("tag"), Sort: c.DefaultQuery("sort", "relevance")}
	if e = p.taxonomy(c, &v); e != nil {
		p.fail(c, e)
		return
	}
	if c.Request.URL.Path == "/updates" {
		v.Kind = "updates"
		v.Title = "最近更新"
		v.Heading = "最近更新"
		v.Filter.Sort = c.DefaultQuery("sort", "updated")
	}
	if c.Param("slug") != "" {
		v.Path = "/apps"
		found := false
		for _, category := range v.Categories {
			if category.Slug == c.Param("slug") {
				v.Filter.Category = category.Slug
				v.Title = category.Name
				v.Heading = category.Name
				found = true
				break
			}
		}
		if !found {
			p.fail(c, apperror.NotFound())
			return
		}
	}
	v.FiltersOpen = v.Filter.Query != "" || v.Filter.Platform != "" || v.Filter.Tag != "" || c.Query("sort") != "" || (c.Param("slug") == "" && v.Filter.Category != "")
	v.Cards, v.Total, e = p.cards(c, v.Filter)
	if e != nil {
		p.fail(c, e)
		return
	}
	pagination(c, &v, page, 24, v.Total)
	if p.h.Stats != nil {
		p.h.Stats.Add(0, 0, "page_view")
	}
	p.render(c, v)
}
func (p *publicSite) detail(c *gin.Context) {
	a, canonical, e := p.h.Catalog.PublicBySlug(c.Request.Context(), c.Param("slug"))
	if e != nil {
		p.fail(c, e)
		return
	}
	if canonical != c.Param("slug") {
		path := "/apps/" + canonical
		if strings.HasSuffix(c.FullPath(), "/releases") {
			path += "/releases"
		}
		if c.Param("id") != "" {
			path += "/releases/" + url.PathEscape(c.Param("id"))
		}
		if c.Request.URL.RawQuery != "" {
			path += "?" + c.Request.URL.RawQuery
		}
		c.Redirect(301, path)
		return
	}
	v := publicPage{Kind: "detail", Description: a.Tagline, Path: c.Request.URL.Path, Platform: c.Query("platform"), Architecture: c.Query("architecture"), NoIndex: c.Request.URL.RawQuery != ""}
	if _, explicit := c.Request.URL.Query()["platform"]; !explicit {
		v.Platform = platformFromUserAgent(c.Request.UserAgent())
	}
	v.App, e = p.card(c, a)
	if e != nil {
		p.fail(c, e)
		return
	}
	v.Title = v.App.Display
	if e = p.taxonomy(c, &v); e != nil {
		p.fail(c, e)
		return
	}
	for _, tag := range v.Tags {
		for _, id := range a.TagIDs {
			if tag.ID == id {
				v.AppTags = append(v.AppTags, tag)
			}
		}
	}
	rendered, e := editorial.Render(a.Description)
	if e != nil {
		p.fail(c, e)
		return
	}
	v.Body = template.HTML(rendered)
	for _, ref := range a.Media {
		if ref.Role == "screenshot" {
			image, e := p.h.Media.Get(c.Request.Context(), ref.MediaID)
			if e != nil {
				p.fail(c, e)
				return
			}
			alt := ref.AltText
			if alt == "" {
				alt = v.App.Display + "截图"
			}
			v.Images = append(v.Images, imageView{image.URL, alt, image.Width, image.Height})
		}
	}
	for _, id := range a.ArticleIDs {
		var article articleView
		if e = p.h.Catalog.DB.Read.QueryRowContext(c.Request.Context(), "SELECT title,url FROM articles WHERE id=?", id).Scan(&article.Title, &article.URL); e != nil {
			p.fail(c, e)
			return
		}
		v.Articles = append(v.Articles, article)
	}
	page, e := parsePage(c.Query("page"))
	if e != nil {
		p.fail(c, e)
		return
	}
	store := p.h.PublicStore()
	if strings.HasSuffix(c.FullPath(), "/releases") {
		v.Kind = "history"
		v.Title += " 历史版本"
		records, total, e := store.Releases(c.Request.Context(), a.ID, page, 24)
		if e != nil {
			p.fail(c, e)
			return
		}
		for _, r := range records {
			v.Releases = append(v.Releases, releaseHTML(r))
		}
		pagination(c, &v, page, 24, total)
	} else {
		var preferred *site.Release
		if c.Param("id") != "" {
			id, e := strconv.ParseInt(c.Param("id"), 10, 64)
			if e != nil || id < 1 {
				p.fail(c, apperror.Invalid("版本ID无效"))
				return
			}
			record, e := store.Release(c.Request.Context(), a.ID, id)
			if e != nil {
				p.fail(c, e)
				return
			}
			preferred = &record
			v.Kind = "release"
			v.Title += " " + record.Tag
		} else {
			preferred, e = store.Preferred(c.Request.Context(), a.ID)
			if e != nil {
				p.fail(c, e)
				return
			}
		}
		if !site.ValidFilters(v.Platform, v.Architecture) {
			p.fail(c, apperror.Invalid("文件筛选无效"))
			return
		}
		if preferred != nil {
			record := releaseHTML(*preferred)
			v.Version = &record
			var total int
			v.Assets, total, e = store.Assets(c.Request.Context(), a.ID, record.ID, v.Platform, v.Architecture, page, 24)
			if e != nil {
				p.fail(c, e)
				return
			}
			v.AssetTotal = total
			pagination(c, &v, page, 24, total)
		}
	}
	state, e := ops.CheckState(c.Request.Context(), p.h.Config, p.h.Catalog.DB)
	v.DownloadsOpen = e == nil && state.ReplayComplete && state.DownloadsEnabled
	if p.h.Stats != nil {
		p.h.Stats.Add(a.ID, 0, "page_view")
	}
	if v.Kind == "detail" {
		if e = p.relatedGroups(c, &v, a.ID); e != nil {
			p.fail(c, e)
			return
		}

		// Reuse the public catalog projection, fetching at most four candidates so
		// removing the current app still leaves up to three related cards.
		if len(a.CategoryIDs) > 0 {
			for _, category := range v.Categories {
				if category.ID != a.CategoryIDs[0] {
					continue
				}
				candidates, _, err := p.cards(c, catalog.Filter{Public: true, Category: category.Slug, Page: 1, PageSize: 4, Sort: "updated"})
				if err != nil {
					p.fail(c, err)
					return
				}
				for _, candidate := range candidates {
					if candidate.App.ID != a.ID && len(v.Similar) < 3 {
						v.Similar = append(v.Similar, candidate)
					}
				}
				break
			}
		}
		v.OGImage = v.App.Icon
	}
	if v.Kind == "detail" && a.Kind == "software" {
		schema := map[string]any{"@context": "https://schema.org", "@type": "SoftwareApplication", "name": v.App.Display, "description": a.Tagline, "url": strings.TrimRight(p.h.Config.BaseURL, "/") + "/apps/" + a.Slug}
		if len(a.Platforms) > 0 {
			schema["operatingSystem"] = strings.Join(a.Platforms, ", ")
		}
		if a.LicenseURL != "" {
			schema["license"] = a.LicenseURL
		} else if a.License != "" {
			schema["license"] = a.License
		}
		if v.App.Icon != "" {
			schema["image"] = v.App.Icon
			v.OGImage = v.App.Icon
		}
		b, e := json.Marshal(schema)
		if e != nil {
			p.fail(c, e)
			return
		}
		v.JSONLD = template.JS(b) // encoding/json escapes HTML; no raw user script.
	}
	p.render(c, v)
}
func (p *publicSite) download(c *gin.Context) {
	a, e := strconv.ParseInt(c.Param("asset_id"), 10, 64)
	if e != nil || a <= 0 {
		p.fail(c, apperror.Invalid("文件ID无效"))
		return
	}
	s, e := strconv.ParseInt(c.Param("source_id"), 10, 64)
	if e != nil || s <= 0 {
		p.fail(c, apperror.Invalid("来源ID无效"))
		return
	}
	if c.Request.URL.RawQuery != "" {
		p.fail(c, apperror.Invalid("下载入口不接受外部地址或查询参数"))
		return
	}
	raw, app, e := p.h.DownloadService().Resolve(c.Request.Context(), a, s)
	if e != nil {
		p.fail(c, e)
		return
	}
	if p.h.Stats != nil {
		p.h.Stats.Add(app, s, "download_click")
	}
	c.Header("X-Robots-Tag", "noindex")
	c.Redirect(http.StatusFound, raw)
}
