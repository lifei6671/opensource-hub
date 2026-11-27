package catalog

import (
	"context"
	"database/sql"
	"errors"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"strings"
)

type Filter struct {
	Public                                           bool
	Query, Visibility, Platform, Category, Tag, Sort string
	Page, PageSize                                   int
}

func (s *Service) List(ctx context.Context, f Filter) ([]App, int, error) {
	tx, err := s.DB.Read.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	where := "1=1"
	args := []any{}
	if f.Public {
		where += " AND a.visibility='published' AND a.approval_state='approved'"
	} else if f.Visibility != "" {
		if f.Visibility != "draft" && f.Visibility != "published" && f.Visibility != "hidden" && f.Visibility != "blocked" {
			return nil, 0, apperror.Invalid("公开状态无效")
		}
		where += " AND a.visibility=?"
		args = append(args, f.Visibility)
	}
	if len([]rune(f.Query)) > 100 {
		return nil, 0, apperror.Invalid("关键词不能超过 100 字")
	}
	if f.Query != "" {
		q := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(f.Query)
		where += ` AND (a.name LIKE ? ESCAPE '\' OR a.name_zh LIKE ? ESCAPE '\' OR a.tagline LIKE ? ESCAPE '\')`
		args = append(args, "%"+q+"%", "%"+q+"%", "%"+q+"%")
	}
	for _, filter := range []struct{ value, clause string }{{f.Platform, " AND EXISTS(SELECT 1 FROM app_platforms p WHERE p.app_id=a.id AND p.platform=?)"}, {f.Category, " AND EXISTS(SELECT 1 FROM app_categories ac JOIN categories c ON c.id=ac.category_id WHERE ac.app_id=a.id AND c.slug=?)"}, {f.Tag, " AND EXISTS(SELECT 1 FROM app_tags at JOIN tags t ON t.id=at.tag_id WHERE at.app_id=a.id AND t.slug=?)"}} {
		if filter.value != "" {
			where += filter.clause
			args = append(args, filter.value)
		}
	}
	// Filters are independent even when their values happen to be identical.
	var total int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM apps a WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "a.id DESC"
	if f.Sort == "name" {
		order = "a.name,a.id"
	} else if f.Sort != "" && f.Sort != "newest" {
		return nil, 0, apperror.Invalid("排序方式无效")
	}
	queryArgs := append(append([]any{}, args...), f.PageSize, (f.Page-1)*f.PageSize)
	rows, err := tx.QueryContext(ctx, "SELECT a.id FROM apps a WHERE "+where+" ORDER BY "+order+" LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, 0, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, 0, err
	}
	apps := []App{}
	for _, id := range ids {
		a, err := load(ctx, tx, id)
		if err != nil {
			return nil, 0, err
		}
		apps = append(apps, a)
	}
	return apps, total, tx.Commit()
}
func (s *Service) PublicBySlug(ctx context.Context, slug string) (App, string, error) {
	var id int64
	var canonical string
	err := s.DB.Read.QueryRowContext(ctx, `SELECT a.id,a.slug FROM apps a LEFT JOIN app_slug_aliases sl ON sl.app_id=a.id WHERE (a.slug=? OR sl.slug=?) AND a.visibility='published' AND a.approval_state='approved' LIMIT 1`, slug, slug).Scan(&id, &canonical)
	if errors.Is(err, sql.ErrNoRows) {
		return App{}, "", apperror.NotFound()
	}
	if err != nil {
		return App{}, "", err
	}
	a, err := s.Get(ctx, id)
	if err != nil {
		return a, "", err
	}
	if a.Visibility != "published" || a.ApprovalState != "approved" {
		return App{}, "", apperror.NotFound()
	}
	return a, canonical, nil
}
