package web

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lifei6671/opensource-hub/internal/apperror"
)

const sitemapNS = "http://www.sitemaps.org/schemas/sitemap/0.9"

type sitemapURL struct {
	Loc      string `xml:"loc"`
	Modified string `xml:"lastmod,omitempty"`
}
type sitemapSet struct {
	XMLName xml.Name     `xml:"urlset"`
	NS      string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}
type sitemapIndex struct {
	XMLName xml.Name     `xml:"sitemapindex"`
	NS      string       `xml:"xmlns,attr"`
	Maps    []sitemapURL `xml:"sitemap"`
}

func sitemapQuery(kind string) (string, string, bool) {
	switch kind {
	case "apps":
		return "apps", "visibility='published' AND approval_state='approved'", true
	case "collections":
		return "collections", "visibility='published'", true
	case "alternatives":
		return "alternatives", "EXISTS(SELECT 1 FROM app_alternatives m JOIN apps a ON a.id=m.app_id WHERE m.alternative_id=alternatives.id AND a.visibility='published' AND a.approval_state='approved')", true
	default:
		return "", "", false
	}
}
func (p *publicSite) xml(c *gin.Context, v any) {
	b, e := xml.Marshal(v)
	if e != nil {
		p.fail(c, e)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(200, "application/xml; charset=utf-8", append([]byte(xml.Header), b...))
}
func (p *publicSite) registerSEO(r *gin.Engine) {
	base := strings.TrimRight(p.h.Config.BaseURL, "/")
	r.GET("/robots.txt", func(c *gin.Context) {
		c.Data(200, "text/plain; charset=utf-8", []byte("User-agent: *\nDisallow: /admin\nDisallow: /api/\nDisallow: /download/\nSitemap: "+base+"/sitemap.xml\n"))
	})
	r.GET("/sitemap.xml", func(c *gin.Context) {
		index := sitemapIndex{NS: sitemapNS, Maps: []sitemapURL{{Loc: base + "/sitemaps/pages/1.xml"}}}
		tx, e := p.h.Catalog.DB.Read.BeginTx(c.Request.Context(), nil)
		if e != nil {
			p.fail(c, e)
			return
		}
		defer tx.Rollback()
		for _, kind := range []string{"apps", "collections", "alternatives"} {
			table, where, _ := sitemapQuery(kind)
			var count int
			if e = tx.QueryRowContext(c.Request.Context(), "SELECT count(*) FROM "+table+" WHERE "+where).Scan(&count); e != nil {
				p.fail(c, e)
				return
			}
			for page := 1; page <= (count+999)/1000; page++ {
				if len(index.Maps) >= 50000 {
					p.fail(c, apperror.Unavailable("站点地图超出容量"))
					return
				}
				index.Maps = append(index.Maps, sitemapURL{Loc: fmt.Sprintf("%s/sitemaps/%s/%d.xml", base, kind, page)})
			}
		}
		if e = tx.Commit(); e != nil {
			p.fail(c, e)
			return
		}
		p.xml(c, index)
	})
	r.GET("/sitemaps/:kind/:page", func(c *gin.Context) {
		raw := c.Param("page")
		if !strings.HasSuffix(raw, ".xml") {
			p.fail(c, apperror.NotFound())
			return
		}
		page, e := parsePage(strings.TrimSuffix(raw, ".xml"))
		if e != nil {
			p.fail(c, e)
			return
		}
		kind := c.Param("kind")
		set := sitemapSet{NS: sitemapNS, URLs: []sitemapURL{}}
		if kind == "pages" {
			if page != 1 {
				p.fail(c, apperror.NotFound())
				return
			}
			for _, path := range []string{"/", "/apps", "/updates", "/collections", "/alternatives", "/about", "/feedback"} {
				set.URLs = append(set.URLs, sitemapURL{Loc: base + path})
			}
			p.xml(c, set)
			return
		}
		table, where, ok := sitemapQuery(kind)
		if !ok {
			p.fail(c, apperror.NotFound())
			return
		}
		rows, e := p.h.Catalog.DB.Read.QueryContext(c.Request.Context(), "SELECT slug,updated_at FROM "+table+" WHERE "+where+" ORDER BY id LIMIT 1000 OFFSET ?", (page-1)*1000)
		if e != nil {
			p.fail(c, e)
			return
		}
		for rows.Next() {
			var slug string
			var at int64
			if e = rows.Scan(&slug, &at); e != nil {
				rows.Close()
				p.fail(c, e)
				return
			}
			v := sitemapURL{Loc: base + "/" + kind + "/" + slug}
			if at > 0 {
				v.Modified = time.Unix(at, 0).UTC().Format(time.RFC3339)
			}
			set.URLs = append(set.URLs, v)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			p.fail(c, e)
			return
		}
		if len(set.URLs) == 0 {
			p.fail(c, apperror.NotFound())
			return
		}
		p.xml(c, set)
	})
	r.GET("/feed.xml", func(c *gin.Context) {
		feed := rss{Version: "2.0", Channel: rssChannel{Title: "OpenSource Hub 软件更新", Link: base + "/updates", Description: "已发布软件的版本与收录信息更新", Language: "zh-CN", Items: []rssItem{}}}
		rows, e := p.h.Catalog.DB.Read.QueryContext(c.Request.Context(), "SELECT id,slug,name,name_zh,tagline,updated_at FROM apps WHERE visibility='published' AND approval_state='approved' ORDER BY updated_at DESC,id DESC LIMIT 30")
		if e != nil {
			p.fail(c, e)
			return
		}
		for rows.Next() {
			var id, at int64
			var slug, name, zh, description string
			if e = rows.Scan(&id, &slug, &name, &zh, &description, &at); e != nil {
				rows.Close()
				p.fail(c, e)
				return
			}
			if zh != "" {
				name = zh
			}
			link := base + "/apps/" + slug
			feed.Channel.Items = append(feed.Channel.Items, rssItem{Title: name, Link: link, Description: description, GUID: rssGUID{Permalink: "false", Value: base + "/feed/items/" + strconv.FormatInt(id, 10) + "/" + strconv.FormatInt(at, 10)}, Date: time.Unix(at, 0).UTC().Format(time.RFC1123Z)})
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			p.fail(c, e)
			return
		}
		b, e := xml.Marshal(feed)
		if e != nil {
			p.fail(c, e)
			return
		}
		c.Data(200, "application/rss+xml; charset=utf-8", append([]byte(xml.Header), b...))
	})
}

type rss struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}
type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Language    string    `xml:"language"`
	Items       []rssItem `xml:"item"`
}
type rssItem struct {
	Title       string  `xml:"title"`
	Link        string  `xml:"link"`
	Description string  `xml:"description"`
	GUID        rssGUID `xml:"guid"`
	Date        string  `xml:"pubDate"`
}
type rssGUID struct {
	Permalink string `xml:"isPermaLink,attr"`
	Value     string `xml:",chardata"`
}
