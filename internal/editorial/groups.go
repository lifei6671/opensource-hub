package editorial

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/media"
	"github.com/lifei6671/opensource-hub/internal/search"
	"github.com/lifei6671/opensource-hub/internal/security"
)

// Groups owns collections and alternative-product recommendations. Software fields remain separate.
type Groups struct {
	DB        *database.DB
	Tokenizer *search.Tokenizer
}
type Member struct {
	AppID     int64  `json:"app_id"`
	SortOrder int    `json:"sort_order"`
	Reason    string `json:"reason"`
}
type Group struct {
	ID           int64      `json:"id"`
	Slug         string     `json:"slug"`
	Title        string     `json:"title,omitempty"`
	Name         string     `json:"name,omitempty"`
	Description  string     `json:"description"`
	Visibility   string     `json:"visibility,omitempty"`
	CoverMediaID *int64     `json:"cover_media_id,omitempty"`
	Revision     int64      `json:"revision"`
	UpdatedAt    *time.Time `json:"updated_at"`
	CreatedAt    *time.Time `json:"created_at,omitempty"`
	Members      []Member   `json:"members"`
	UID          string     `json:"-"`
}
type GroupInput struct {
	Revision     int64     `json:"revision"`
	Slug         *string   `json:"slug"`
	Title        *string   `json:"title"`
	Name         *string   `json:"name"`
	Description  *string   `json:"description"`
	Visibility   *string   `json:"visibility"`
	CoverMediaID *int64    `json:"cover_media_id"`
	ClearCover   bool      `json:"clear_cover"`
	Members      *[]Member `json:"members"`
	Reviewed     bool      `json:"reviewed"`
	Reason       string    `json:"reason"`
}

func groupTable(kind string) (string, error) {
	if kind != "collections" && kind != "alternatives" {
		return "", apperror.NotFound()
	}
	return kind, nil
}
func timestamp(n int64) *time.Time {
	if n == 0 {
		return nil
	}
	v := time.Unix(n, 0).UTC()
	return &v
}
func groupTx(ctx context.Context, tx *sql.Tx, kind string, id int64) (Group, error) {
	g := Group{Members: []Member{}}
	var updated int64
	cols := "id,slug,name,description,revision,updated_at"
	if kind == "collections" {
		cols = "id,slug,title,description,revision,updated_at,visibility,cover_media_id,resource_uid,created_at"
	}
	var e error
	if kind == "collections" {
		var created int64
		e = tx.QueryRowContext(ctx, "SELECT "+cols+" FROM collections WHERE id=?", id).Scan(&g.ID, &g.Slug, &g.Title, &g.Description, &g.Revision, &updated, &g.Visibility, &g.CoverMediaID, &g.UID, &created)
		g.CreatedAt = timestamp(created)
	} else {
		e = tx.QueryRowContext(ctx, "SELECT "+cols+" FROM alternatives WHERE id=?", id).Scan(&g.ID, &g.Slug, &g.Name, &g.Description, &g.Revision, &updated)
	}
	if errors.Is(e, sql.ErrNoRows) {
		return g, apperror.NotFound()
	}
	if e != nil {
		return g, e
	}
	g.UpdatedAt = timestamp(updated)
	query := "SELECT app_id,sort_order,'' FROM collection_apps WHERE collection_id=? ORDER BY sort_order,app_id"
	if kind == "alternatives" {
		query = "SELECT app_id,0,reason FROM app_alternatives WHERE alternative_id=? ORDER BY app_id"
	}
	rows, e := tx.QueryContext(ctx, query, id)
	if e != nil {
		return g, e
	}
	defer rows.Close()
	for rows.Next() {
		var m Member
		if e = rows.Scan(&m.AppID, &m.SortOrder, &m.Reason); e != nil {
			return g, e
		}
		g.Members = append(g.Members, m)
	}
	return g, rows.Err()
}
func (s *Groups) Get(ctx context.Context, kind string, id int64) (Group, error) {
	if _, e := groupTable(kind); e != nil {
		return Group{}, e
	}
	tx, e := s.DB.Read.BeginTx(ctx, nil)
	if e != nil {
		return Group{}, e
	}
	defer tx.Rollback()
	g, e := groupTx(ctx, tx, kind, id)
	if e != nil {
		return g, e
	}
	return g, tx.Commit()
}
func (s *Groups) List(ctx context.Context, kind string, page, size int) ([]Group, int, error) {
	table, e := groupTable(kind)
	if e != nil {
		return nil, 0, e
	}
	if page < 1 || page > 1000000 || size < 1 || size > 100 {
		return nil, 0, apperror.Invalid("分页无效")
	}
	tx, e := s.DB.Read.BeginTx(ctx, nil)
	if e != nil {
		return nil, 0, e
	}
	defer tx.Rollback()
	var total int
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&total); e != nil {
		return nil, 0, e
	}
	rows, e := tx.QueryContext(ctx, "SELECT id FROM "+table+" ORDER BY id DESC LIMIT ? OFFSET ?", size, (page-1)*size)
	if e != nil {
		return nil, 0, e
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, 0, e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, 0, e
	}
	out := []Group{}
	for _, id := range ids {
		g, e := groupTx(ctx, tx, kind, id)
		if e != nil {
			return nil, 0, e
		}
		out = append(out, g)
	}
	return out, total, tx.Commit()
}
func groupSlug(raw string) bool {
	if raw == "" || len(raw) > 100 {
		return false
	}
	for i, c := range raw {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			continue
		}
		if c != '-' || i == 0 || i == len(raw)-1 {
			return false
		}
	}
	return !strings.Contains(raw, "--")
}
func (s *Groups) Save(ctx context.Context, kind string, id, actor int64, in GroupInput) (Group, error) {
	table, e := groupTable(kind)
	if e != nil {
		return Group{}, e
	}
	if kind == "collections" && in.Name != nil || kind == "alternatives" && (in.Title != nil || in.Visibility != nil || in.CoverMediaID != nil || in.ClearCover) {
		return Group{}, apperror.Invalid("字段不适用于此内容类型")
	}
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return Group{}, e
	}
	defer tx.Rollback()
	g := Group{Visibility: "draft", Revision: 1, UID: uuid.NewString(), Members: []Member{}}
	if kind == "alternatives" {
		g.Visibility = ""
	}
	var old Group
	if id > 0 {
		g, e = groupTx(ctx, tx, kind, id)
		if e != nil {
			return g, e
		}
		old = g
		if in.Revision < 1 {
			return g, apperror.Invalid("请提供当前revision")
		}
		if in.Revision != g.Revision {
			return g, apperror.Conflict()
		}
	}
	if in.Slug != nil {
		g.Slug = *in.Slug
	}
	if in.Title != nil {
		g.Title = strings.TrimSpace(*in.Title)
	}
	if in.Name != nil {
		g.Name = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		g.Description = *in.Description
	}
	if in.Visibility != nil {
		g.Visibility = *in.Visibility
	}
	if in.CoverMediaID != nil {
		g.CoverMediaID = in.CoverMediaID
	}
	if in.ClearCover {
		g.CoverMediaID = nil
	}
	if in.Members != nil {
		g.Members = *in.Members
	}
	title := g.Title
	if kind == "alternatives" {
		title = g.Name
	}
	if title == "" || len(title) > 300 || !groupSlug(g.Slug) || len(g.Description) > 5000 || len(g.Members) > 100 || len(in.Reason) > 2000 {
		return g, apperror.Invalid("标题、标识、介绍或关联数量无效")
	}
	if kind == "collections" {
		if g.Visibility != "draft" && g.Visibility != "published" && g.Visibility != "hidden" && g.Visibility != "blocked" {
			return g, apperror.Invalid("公开状态无效")
		}
		if g.Visibility == "published" && old.Visibility != "published" && !in.Reviewed {
			return g, apperror.Invalid("发布须人工复核")
		}
		if old.Visibility == "blocked" && g.Visibility != "blocked" && (g.Visibility != "draft" || !in.Reviewed || strings.TrimSpace(in.Reason) == "") {
			return g, apperror.Forbidden("解除下架须复核及原因，只回到草稿")
		}
		if g.Visibility == "blocked" && old.Visibility != "blocked" && strings.TrimSpace(in.Reason) == "" {
			return g, apperror.Invalid("下架须说明原因")
		}
	}
	if g.CoverMediaID != nil {
		var exists bool
		if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM media WHERE id=? AND deleted_at IS NULL)", *g.CoverMediaID).Scan(&exists); e != nil {
			return g, e
		}
		if !exists {
			return g, apperror.Invalid("封面图片不存在")
		}
	}
	seen := map[int64]bool{}
	for _, m := range g.Members {
		if m.AppID < 1 || seen[m.AppID] || len(m.Reason) > 2000 || m.SortOrder < -1000000 || m.SortOrder > 1000000 {
			return g, apperror.Invalid("关联软件、排序或理由无效")
		}
		seen[m.AppID] = true
		var exists bool
		if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM apps WHERE id=?)", m.AppID).Scan(&exists); e != nil {
			return g, e
		}
		if !exists {
			return g, apperror.Invalid("关联软件不存在")
		}
	}
	aliasTable, foreign := "collection_slug_aliases", "collection_id"
	if kind == "alternatives" {
		aliasTable, foreign = "alternative_slug_aliases", "alternative_id"
	}
	var reserved bool
	if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+table+" WHERE slug=? AND id<>? UNION ALL SELECT 1 FROM "+aliasTable+" WHERE slug=? AND "+foreign+"<>?)", g.Slug, id, g.Slug, id).Scan(&reserved); e != nil {
		return g, e
	}
	if reserved {
		return g, apperror.Conflict()
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM "+aliasTable+" WHERE slug=? AND "+foreign+"=?", g.Slug, id); e != nil {
		return g, e
	}
	now := time.Now().Unix()
	initialVisibility := g.Visibility
	if g.Visibility == "blocked" && old.Visibility != "blocked" {
		initialVisibility = old.Visibility
		if id == 0 {
			initialVisibility = "draft"
		}
	}
	if id == 0 {
		var result sql.Result
		if kind == "collections" {
			result, e = tx.ExecContext(ctx, "INSERT INTO collections(slug,title,description,visibility,cover_media_id,resource_uid,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)", g.Slug, g.Title, g.Description, initialVisibility, g.CoverMediaID, g.UID, now, now)
		} else {
			result, e = tx.ExecContext(ctx, "INSERT INTO alternatives(slug,name,description,updated_at) VALUES(?,?,?,?)", g.Slug, g.Name, g.Description, now)
		}
		if e == nil {
			id, e = result.LastInsertId()
		}
	} else {
		revision := old.Revision + 1
		if g.Visibility == "blocked" && old.Visibility != "blocked" {
			revision = old.Revision
		}
		if kind == "collections" {
			_, e = tx.ExecContext(ctx, "UPDATE collections SET slug=?,title=?,description=?,visibility=?,cover_media_id=?,revision=?,updated_at=? WHERE id=? AND revision=?", g.Slug, g.Title, g.Description, initialVisibility, g.CoverMediaID, revision, now, id, old.Revision)
		} else {
			_, e = tx.ExecContext(ctx, "UPDATE alternatives SET slug=?,name=?,description=?,revision=revision+1,updated_at=? WHERE id=? AND revision=?", g.Slug, g.Name, g.Description, now, id, old.Revision)
		}
	}
	if e != nil {
		return g, e
	}
	if old.ID > 0 && old.Slug != g.Slug {
		if _, e = tx.ExecContext(ctx, "INSERT INTO "+aliasTable+"(slug,"+foreign+") VALUES(?,?)", old.Slug, id); e != nil {
			return g, e
		}
	}
	if kind == "collections" && g.Visibility == "blocked" && old.Visibility != "blocked" {
		if e = security.RestrictTx(ctx, tx, security.NewEvent(security.Resource{Kind: "collection", UID: g.UID}, "block", in.Reason)); e != nil {
			return g, e
		}
	}
	link, owner := "collection_apps", "collection_id"
	if kind == "alternatives" {
		link, owner = "app_alternatives", "alternative_id"
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM "+link+" WHERE "+owner+"=?", id); e != nil {
		return g, e
	}
	for _, m := range g.Members {
		if kind == "collections" {
			_, e = tx.ExecContext(ctx, "INSERT INTO collection_apps(collection_id,app_id,sort_order) VALUES(?,?,?)", id, m.AppID, m.SortOrder)
		} else {
			_, e = tx.ExecContext(ctx, "INSERT INTO app_alternatives(alternative_id,app_id,reason) VALUES(?,?,?)", id, m.AppID, m.Reason)
		}
		if e != nil {
			return g, e
		}
	}
	if kind == "alternatives" && s.Tokenizer != nil {
		for _, m := range old.Members {
			seen[m.AppID] = true
		}
		for appID := range seen {
			if e = s.Tokenizer.IndexAppTx(ctx, tx, appID); e != nil {
				return g, e
			}
		}
	}
	covers := []int64{}
	if old.CoverMediaID != nil {
		covers = append(covers, *old.CoverMediaID)
	}
	if g.CoverMediaID != nil {
		covers = append(covers, *g.CoverMediaID)
	}
	if e = media.RefreshReferenceTx(ctx, tx, covers...); e != nil {
		return g, e
	}
	if e = security.MatchPendingTx(ctx, tx); e != nil {
		return g, e
	}
	g, e = groupTx(ctx, tx, kind, id)
	if e != nil {
		return g, e
	}
	if e = database.Audit(ctx, tx, actor, kind+".save", kind, id, old, g); e != nil {
		return g, e
	}
	return g, tx.Commit()
}
func (s *Groups) Delete(ctx context.Context, kind string, id, revision, actor int64, confirmed bool) error {
	table, e := groupTable(kind)
	if e != nil {
		return e
	}
	if !confirmed || revision < 1 {
		return apperror.Invalid("删除须确认并提供revision")
	}
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	old, e := groupTx(ctx, tx, kind, id)
	if e != nil {
		return e
	}
	if old.Revision != revision {
		return apperror.Conflict()
	}
	link, owner, aliases := "collection_apps", "collection_id", "collection_slug_aliases"
	if kind == "alternatives" {
		link, owner, aliases = "app_alternatives", "alternative_id", "alternative_slug_aliases"
	}
	for _, t := range []string{link, aliases} {
		if _, e = tx.ExecContext(ctx, "DELETE FROM "+t+" WHERE "+owner+"=?", id); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE id=? AND revision=?", id, revision); e != nil {
		return e
	}
	if kind == "alternatives" && s.Tokenizer != nil {
		for _, m := range old.Members {
			if e = s.Tokenizer.IndexAppTx(ctx, tx, m.AppID); e != nil {
				return e
			}
		}
	}
	if old.CoverMediaID != nil {
		if e = media.RefreshReferenceTx(ctx, tx, *old.CoverMediaID); e != nil {
			return e
		}
	}
	if e = database.Audit(ctx, tx, actor, kind+".delete", kind, id, old, nil); e != nil {
		return e
	}
	return tx.Commit()
}
