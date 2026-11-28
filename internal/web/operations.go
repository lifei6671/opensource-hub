package web

import (
	"github.com/gin-gonic/gin"
	"github.com/lifei6671/opensource-hub/internal/catalog"
	"github.com/lifei6671/opensource-hub/internal/editorial"
	"strings"
)

type groupView struct {
	ID                                   int64
	Slug, Name, Description, Path, Cover string
	Width, Height, Count                 int
}

func (p *publicSite) groupView(c *gin.Context, kind string, g editorial.Group) (groupView, error) {
	v := groupView{ID: g.ID, Slug: g.Slug, Name: g.Title, Description: g.Description, Path: "/" + kind + "/" + g.Slug}
	if kind == "alternatives" {
		v.Name = g.Name
	}
	if g.CoverMediaID != nil {
		m, e := p.h.Media.Get(c.Request.Context(), *g.CoverMediaID)
		if e != nil {
			return v, e
		}
		v.Cover = m.URL
		v.Width = m.Width
		v.Height = m.Height
	}
	return v, nil
}
func (p *publicSite) registerOperations(r *gin.Engine) {
	for _, kind := range []string{"collections", "alternatives"} {
		r.GET("/"+kind, func(c *gin.Context) {
			page, e := parsePage(c.Query("page"))
			if e != nil {
				p.fail(c, e)
				return
			}
			title := "精选合集"
			if kind == "alternatives" {
				title = "替代方案"
			}
			v := publicPage{GroupKind: kind, Kind: "groups", Title: title, Heading: title, Description: title, Path: "/" + kind, NoIndex: c.Request.URL.RawQuery != ""}
			items, total, e := p.h.GroupsService().PublicList(c.Request.Context(), kind, page, 24)
			if e != nil {
				p.fail(c, e)
				return
			}
			for _, g := range items {
				view, e := p.groupView(c, kind, g)
				if e != nil {
					p.fail(c, e)
					return
				}
				v.Groups = append(v.Groups, view)
			}

			if len(v.Groups) > 0 {
				table, column := "collection_apps", "collection_id"
				if kind == "alternatives" {
					table, column = "app_alternatives", "alternative_id"
				}
				args := make([]any, len(v.Groups))
				marks := make([]string, len(v.Groups))
				for i, g := range v.Groups {
					args[i] = g.ID
					marks[i] = "?"
				}
				rows, err := p.h.Catalog.DB.Read.QueryContext(c.Request.Context(), "SELECT m."+column+",count(*) FROM "+table+" m JOIN apps a ON a.id=m.app_id WHERE a.visibility='published' AND a.approval_state='approved' AND m."+column+" IN ("+strings.Join(marks, ",")+") GROUP BY m."+column, args...)
				if err != nil {
					p.fail(c, err)
					return
				}
				counts := map[int64]int{}
				for rows.Next() {
					var id int64
					var count int
					if err = rows.Scan(&id, &count); err != nil {
						rows.Close()
						p.fail(c, err)
						return
					}
					counts[id] = count
				}
				err = rows.Err()
				rows.Close()
				if err != nil {
					p.fail(c, err)
					return
				}
				for i := range v.Groups {
					v.Groups[i].Count = counts[v.Groups[i].ID]
				}
			}
			pagination(c, &v, page, 24, total)
			p.countPage()
			p.render(c, v)
		})
		r.GET("/"+kind+"/:slug", func(c *gin.Context) {
			g, canonical, e := p.h.GroupsService().Public(c.Request.Context(), kind, c.Param("slug"))
			if e != nil {
				p.fail(c, e)
				return
			}
			if canonical != c.Param("slug") {
				suffix := ""
				if c.Request.URL.RawQuery != "" {
					suffix = "?" + c.Request.URL.RawQuery
				}
				c.Redirect(301, "/"+kind+"/"+canonical+suffix)
				return
			}
			page, e := parsePage(c.Query("page"))
			if e != nil {
				p.fail(c, e)
				return
			}
			v := publicPage{GroupKind: kind, Kind: "group", Description: g.Description, Path: "/" + kind + "/" + g.Slug, NoIndex: c.Request.URL.RawQuery != "", Reasons: map[int64]string{}}
			v.Group, e = p.groupView(c, kind, g)
			if e != nil {
				p.fail(c, e)
				return
			}
			if e = p.taxonomy(c, &v); e != nil {
				p.fail(c, e)
				return
			}
			v.Title = v.Group.Name
			v.Heading = v.Group.Name
			v.OGImage = v.Group.Cover
			v.Filter = catalog.Filter{Public: true, Query: c.Query("q"), Platform: c.Query("platform"), Page: page, PageSize: 24}
			if kind == "collections" {
				v.Filter.CollectionID = g.ID
			} else {
				v.Filter.AlternativeID = g.ID
			}
			for _, m := range g.Members {
				v.Reasons[m.AppID] = m.Reason
			}
			var total int
			v.Cards, total, e = p.cards(c, v.Filter)
			if e != nil {
				p.fail(c, e)
				return
			}
			pagination(c, &v, page, 24, total)
			p.countPage()
			p.render(c, v)
		})
	}
	r.GET("/feedback", func(c *gin.Context) {
		contact, e := p.h.GroupsService().Contact(c.Request.Context())
		if e != nil {
			p.fail(c, e)
			return
		}
		v := publicPage{Kind: "feedback", Title: "反馈与投诉", Description: "联系站点管理员，反馈失效链接、版权或安全问题。", Contact: contact}
		if slug := c.Query("app"); slug != "" {
			a, _, e := p.h.Catalog.PublicBySlug(c.Request.Context(), slug)
			if e == nil {
				v.App, e = p.card(c, a)
				if e != nil {
					p.fail(c, e)
					return
				}
			}
		}
		p.render(c, v)
	})
	p.registerSEO(r)
}
func (p *publicSite) countPage() {
	if p.h.Stats != nil {
		p.h.Stats.Add(0, 0, "page_view")
	}
}
func (p *publicSite) relatedGroups(c *gin.Context, v *publicPage, appID int64) error {
	rows, e := p.h.Catalog.DB.Read.QueryContext(c.Request.Context(), `SELECT kind,slug FROM (
 SELECT * FROM (SELECT 'collections' AS kind,g.id,g.slug FROM collections g JOIN collection_apps m ON m.collection_id=g.id WHERE m.app_id=? AND g.visibility='published' ORDER BY g.id DESC LIMIT 6)
 UNION ALL
 SELECT * FROM (SELECT 'alternatives' AS kind,g.id,g.slug FROM alternatives g JOIN app_alternatives m ON m.alternative_id=g.id WHERE m.app_id=? ORDER BY g.id DESC LIMIT 6)
 ) ORDER BY kind DESC,id DESC`, appID, appID)
	if e != nil {
		return e
	}
	type reference struct{ kind, slug string }
	var refs []reference
	for rows.Next() {
		var ref reference
		if e = rows.Scan(&ref.kind, &ref.slug); e != nil {
			rows.Close()
			return e
		}
		refs = append(refs, ref)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	for _, ref := range refs {
		g, _, e := p.h.GroupsService().Public(c.Request.Context(), ref.kind, ref.slug)
		if e != nil {
			return e
		}
		view, e := p.groupView(c, ref.kind, g)
		if e != nil {
			return e
		}
		if ref.kind == "collections" {
			v.RelatedCollections = append(v.RelatedCollections, view)
		} else {
			v.RelatedAlternatives = append(v.RelatedAlternatives, view)
		}
	}
	return nil
}
