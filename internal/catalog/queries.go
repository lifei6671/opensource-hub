package catalog

import (
	"context"
	"database/sql"
	"errors"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/search"
	"slices"
	"strconv"
	"strings"
)

type Filter struct {
	Public                                           bool
	Query, Visibility, Platform, Category, Tag, Sort string
	Page, PageSize                                   int
	Featured                                         bool
	CollectionID, AlternativeID                      int64
}

func (s *Service) List(ctx context.Context, f Filter) ([]App, int, error) {
	tx, err := s.DB.Read.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	where := "1=1"
	args := []any{}
	var fromArgs []any
	var searchCTE, countCTE string
	if f.Page < 1 || f.Page > 1000000 || f.PageSize < 1 || f.PageSize > 100 {
		return nil, 0, apperror.Invalid("分页参数无效")
	}
	if f.Platform != "" && !slices.Contains([]string{"windows", "macos", "linux", "android", "ios", "web", "unknown"}, f.Platform) {
		return nil, 0, apperror.Invalid("平台无效")
	}
	from := "apps a"
	order := "a.id DESC"
	if f.Featured {
		where += " AND a.featured=1"
	}
	if f.CollectionID > 0 {
		where += " AND EXISTS(SELECT 1 FROM collection_apps cg WHERE cg.app_id=a.id AND cg.collection_id=?)"
		args = append(args, f.CollectionID)
		order = "(SELECT cg.sort_order FROM collection_apps cg WHERE cg.app_id=a.id AND cg.collection_id=" + strconv.FormatInt(f.CollectionID, 10) + "),a.id"
	}
	if f.AlternativeID > 0 {
		where += " AND EXISTS(SELECT 1 FROM app_alternatives av WHERE av.app_id=a.id AND av.alternative_id=?)"
		args = append(args, f.AlternativeID)
	}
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
		var match string
		if f.Public && s.Tokenizer != nil {
			match = search.Match(s.Tokenizer.Tokens(f.Query))
		}
		if match != "" {
			// Materialize once: flattening this outer join makes FTS rerun the
			// corpus search for each app. Counts do not need BM25 scores.
			searchCTE = `WITH matched AS MATERIALIZED (SELECT rowid,rank FROM app_search WHERE app_search MATCH ? AND rank MATCH 'bm25(10,8,6,5,4,1)') `
			countCTE = `WITH matched AS MATERIALIZED (SELECT rowid FROM app_search WHERE app_search MATCH ?) `
			from += ` LEFT JOIN matched ON matched.rowid=a.id`
			fromArgs = append(fromArgs, match)
			where += ` AND (matched.rowid IS NOT NULL OR a.name LIKE ? ESCAPE '\' OR a.name_zh LIKE ? ESCAPE '\' OR a.id IN (SELECT app_id FROM app_aliases WHERE alias LIKE ? ESCAPE '\'))`
			args = append(args, "%"+q+"%", "%"+q+"%", "%"+q+"%")
			order = `CASE WHEN lower(a.name)=lower(?) OR a.name_zh=? OR a.id IN (SELECT app_id FROM app_aliases WHERE lower(alias)=lower(?)) THEN 0 ELSE 1 END,coalesce(matched.rank,0),a.id DESC`
		} else {
			where += ` AND (a.name LIKE ? ESCAPE '\' OR a.name_zh LIKE ? ESCAPE '\' OR a.tagline LIKE ? ESCAPE '\' OR a.id IN (SELECT app_id FROM app_aliases WHERE alias LIKE ? ESCAPE '\'))`
			args = append(args, "%"+q+"%", "%"+q+"%", "%"+q+"%", "%"+q+"%")
		}
	}
	for _, filter := range []struct{ value, clause string }{{f.Platform, " AND EXISTS(SELECT 1 FROM app_platforms p WHERE p.app_id=a.id AND p.platform=?)"}, {f.Category, " AND EXISTS(SELECT 1 FROM app_categories ac JOIN categories c ON c.id=ac.category_id WHERE ac.app_id=a.id AND c.slug=?)"}, {f.Tag, " AND EXISTS(SELECT 1 FROM app_tags at JOIN tags t ON t.id=at.tag_id WHERE at.app_id=a.id AND t.slug=?)"}} {
		if filter.value != "" {
			where += filter.clause
			args = append(args, filter.value)
		}
	}
	// Filters are independent even when their values happen to be identical.
	args = append(fromArgs, args...)
	var total int
	windowTotal := searchCTE != ""
	if !windowTotal {
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM "+from+" WHERE "+where, args...).Scan(&total); err != nil {
			return nil, 0, err
		}
	}
	if f.Sort == "name" {
		order = "a.name,a.id"
	} else if f.Sort == "updated" {
		order = "a.updated_at DESC,a.id DESC"
	} else if f.Sort == "newest" {
		order = "a.id DESC"
	} else if f.Sort != "" && f.Sort != "relevance" {
		return nil, 0, apperror.Invalid("排序方式无效")
	}
	queryArgs := append([]any{}, args...)
	if strings.Contains(order, "lower(?)") {
		queryArgs = append(queryArgs, f.Query, f.Query, f.Query)
	}
	queryArgs = append(queryArgs, f.PageSize, (f.Page-1)*f.PageSize)
	// FTS counts share the match scan. Plain lists keep their covering-index
	// count and early LIMIT instead of materializing every published item.
	columns := "a.id"
	if windowTotal {
		columns += ",count(*) OVER()"
	}
	rows, err := tx.QueryContext(ctx, searchCTE+"SELECT "+columns+" FROM "+from+" WHERE "+where+" ORDER BY "+order+" LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if windowTotal {
			err = rows.Scan(&id, &total)
		} else {
			err = rows.Scan(&id)
		}
		if err != nil {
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
	if windowTotal && len(ids) == 0 {
		if err = tx.QueryRowContext(ctx, countCTE+"SELECT count(*) FROM "+from+" WHERE "+where, args...).Scan(&total); err != nil {
			return nil, 0, err
		}
	}
	apps, err := loadMany(ctx, tx, ids)
	if err != nil {
		return nil, 0, err
	}
	return apps, total, tx.Commit()
}
func (s *Service) PublicBySlug(ctx context.Context, slug string) (App, string, error) {
	tx, err := s.DB.Read.BeginTx(ctx, nil)
	if err != nil {
		return App{}, "", err
	}
	defer tx.Rollback()
	var id int64
	var canonical string
	err = tx.QueryRowContext(ctx, `SELECT a.id,a.slug FROM apps a WHERE a.id IN (SELECT id FROM apps WHERE slug=? UNION SELECT app_id FROM app_slug_aliases WHERE slug=?) AND a.visibility='published' AND a.approval_state='approved' LIMIT 1`, slug, slug).Scan(&id, &canonical)
	if errors.Is(err, sql.ErrNoRows) {
		return App{}, "", apperror.NotFound()
	}
	if err != nil {
		return App{}, "", err
	}
	// Keep slug resolution and all app relations in one snapshot and borrow
	// the business connection once instead of queueing a second time under load.
	a, err := load(ctx, tx, id)
	if err != nil {
		return a, "", err
	}
	if a.Visibility != "published" || a.ApprovalState != "approved" {
		return App{}, "", apperror.NotFound()
	}
	return a, canonical, tx.Commit()
}
