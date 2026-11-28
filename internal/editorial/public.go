package editorial

import (
	"context"
	"database/sql"
	"errors"
	"github.com/lifei6671/opensource-hub/internal/apperror"
)

func (s *Groups) Public(ctx context.Context, kind, slug string) (Group, string, error) {
	table, e := groupTable(kind)
	if e != nil {
		return Group{}, "", e
	}
	alias, owner := "collection_slug_aliases", "collection_id"
	where := " AND g.visibility='published'"
	if kind == "alternatives" {
		alias, owner = "alternative_slug_aliases", "alternative_id"
		where = " AND EXISTS(SELECT 1 FROM app_alternatives x JOIN apps a ON a.id=x.app_id WHERE x.alternative_id=g.id AND a.visibility='published' AND a.approval_state='approved')"
	}
	tx, e := s.DB.Read.BeginTx(ctx, nil)
	if e != nil {
		return Group{}, "", e
	}
	defer tx.Rollback()
	var id int64
	var canonical string
	e = tx.QueryRowContext(ctx, "SELECT g.id,g.slug FROM "+table+" g LEFT JOIN "+alias+" h ON h."+owner+"=g.id WHERE (g.slug=? OR h.slug=?)"+where+" LIMIT 1", slug, slug).Scan(&id, &canonical)
	if errors.Is(e, sql.ErrNoRows) {
		return Group{}, "", apperror.NotFound()
	}
	if e != nil {
		return Group{}, "", e
	}
	g, e := groupTx(ctx, tx, kind, id)
	if e != nil {
		return g, "", e
	}
	return g, canonical, tx.Commit()
}
func (s *Groups) PublicList(ctx context.Context, kind string, page, size int) ([]Group, int, error) {
	table, e := groupTable(kind)
	if e != nil {
		return nil, 0, e
	}
	if page < 1 || page > 1000000 || size < 1 || size > 100 {
		return nil, 0, apperror.Invalid("分页无效")
	}
	where := " WHERE visibility='published'"
	if kind == "alternatives" {
		where = " WHERE EXISTS(SELECT 1 FROM app_alternatives x JOIN apps a ON a.id=x.app_id WHERE x.alternative_id=alternatives.id AND a.visibility='published' AND a.approval_state='approved')"
	}
	tx, e := s.DB.Read.BeginTx(ctx, nil)
	if e != nil {
		return nil, 0, e
	}
	defer tx.Rollback()
	var total int
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM "+table+where).Scan(&total); e != nil {
		return nil, 0, e
	}
	rows, e := tx.QueryContext(ctx, "SELECT id FROM "+table+where+" ORDER BY id DESC LIMIT ? OFFSET ?", size, (page-1)*size)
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
	list := []Group{}
	for _, id := range ids {
		g, e := groupTx(ctx, tx, kind, id)
		if e != nil {
			return nil, 0, e
		}
		list = append(list, g)
	}
	return list, total, tx.Commit()
}
