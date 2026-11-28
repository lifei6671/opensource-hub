package taxonomy

import (
	"context"
	"database/sql"
	"errors"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/catalog"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/search"
	"strings"
)

type Item struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	ParentID  *int64 `json:"parent_id"`
	SortOrder int    `json:"sort_order"`
	Revision  int64  `json:"revision"`
}
type Service struct {
	DB        *database.DB
	Tokenizer *search.Tokenizer
}

func table(kind string) (string, error) {
	if kind != "categories" && kind != "tags" {
		return "", apperror.NotFound()
	}
	return kind, nil
}
func (s *Service) List(ctx context.Context, kind string) ([]Item, error) {
	t, err := table(kind)
	if err != nil {
		return nil, err
	}
	columns := "id,name,slug,NULL,0,revision"
	order := "name,id"
	if kind == "categories" {
		columns = "id,name,slug,parent_id,sort_order,revision"
		order = "sort_order,id"
	}
	rows, err := s.DB.Read.QueryContext(ctx, "SELECT "+columns+" FROM "+t+" ORDER BY "+order)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Item{}
	for rows.Next() {
		var item Item
		if err = rows.Scan(&item.ID, &item.Name, &item.Slug, &item.ParentID, &item.SortOrder, &item.Revision); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// References reads the two public filter lists in one snapshot and pool turn.
func (s *Service) References(ctx context.Context) ([]Item, []Item, error) {
	rows, err := s.DB.Read.QueryContext(ctx, `SELECT kind,id,name,slug,parent_id,sort_order,revision FROM (
 SELECT 'categories' AS kind,id,name,slug,parent_id,sort_order,revision FROM categories
 UNION ALL SELECT 'tags' AS kind,id,name,slug,NULL,0,revision FROM tags
 ) ORDER BY kind,sort_order,CASE WHEN kind='tags' THEN name ELSE '' END,id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	categories, tags := []Item{}, []Item{}
	for rows.Next() {
		var kind string
		var item Item
		if err = rows.Scan(&kind, &item.ID, &item.Name, &item.Slug, &item.ParentID, &item.SortOrder, &item.Revision); err != nil {
			return nil, nil, err
		}
		if kind == "categories" {
			categories = append(categories, item)
		} else {
			tags = append(tags, item)
		}
	}
	return categories, tags, rows.Err()
}
func (s *Service) Save(ctx context.Context, kind string, id, revision int64, input Item, actor int64) (Item, error) {
	t, err := table(kind)
	if err != nil {
		return input, err
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 100 || !catalog.ValidSlug(input.Slug) {
		return input, apperror.Invalid("名称或 slug 无效")
	}
	if kind == "tags" && input.ParentID != nil {
		return input, apperror.Invalid("标签没有父级")
	}
	tx, err := s.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return input, err
	}
	defer tx.Rollback()
	var before Item
	if id > 0 {
		columns := "id,name,slug,NULL,0,revision"
		if kind == "categories" {
			columns = "id,name,slug,parent_id,sort_order,revision"
		}
		err = tx.QueryRowContext(ctx, "SELECT "+columns+" FROM "+t+" WHERE id=?", id).Scan(&before.ID, &before.Name, &before.Slug, &before.ParentID, &before.SortOrder, &before.Revision)
		if errors.Is(err, sql.ErrNoRows) {
			return input, apperror.NotFound()
		}
		if err != nil {
			return input, err
		}
		if before.Revision != revision {
			return input, apperror.Conflict()
		}
	}
	if input.ParentID != nil {
		if *input.ParentID <= 0 || *input.ParentID == id {
			return input, apperror.Invalid("父分类无效")
		}
		var exists int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM categories WHERE id=?", *input.ParentID).Scan(&exists); err != nil {
			return input, err
		}
		if exists != 1 {
			return input, apperror.Invalid("父分类不存在")
		}
		if id > 0 {
			var cycle int
			err = tx.QueryRowContext(ctx, `WITH RECURSIVE descendants(id) AS (SELECT id FROM categories WHERE parent_id=? UNION ALL SELECT c.id FROM categories c JOIN descendants d ON c.parent_id=d.id) SELECT count(*) FROM descendants WHERE id=?`, id, *input.ParentID).Scan(&cycle)
			if err != nil {
				return input, err
			}
			if cycle > 0 {
				return input, apperror.Invalid("父分类不能是当前分类的子项")
			}
		}
	}
	if id == 0 {
		var result sql.Result
		if kind == "categories" {
			result, err = tx.ExecContext(ctx, "INSERT INTO categories(name,slug,parent_id,sort_order) VALUES(?,?,?,?)", input.Name, input.Slug, input.ParentID, input.SortOrder)
		} else {
			result, err = tx.ExecContext(ctx, "INSERT INTO tags(name,slug) VALUES(?,?)", input.Name, input.Slug)
		}
		if err != nil {
			return input, err
		}
		id, err = result.LastInsertId()
		if err != nil {
			return input, err
		}
		input.Revision = 1
	} else {
		if kind == "categories" {
			_, err = tx.ExecContext(ctx, "UPDATE categories SET name=?,slug=?,parent_id=?,sort_order=?,revision=revision+1 WHERE id=? AND revision=?", input.Name, input.Slug, input.ParentID, input.SortOrder, id, revision)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE tags SET name=?,slug=?,revision=revision+1 WHERE id=? AND revision=?", input.Name, input.Slug, id, revision)
		}
		if err != nil {
			return input, err
		}
		input.Revision = revision + 1
	}
	input.ID = id
	if kind == "tags" {
		rows, err := tx.QueryContext(ctx, "SELECT app_id FROM app_tags WHERE tag_id=?", id)
		if err != nil {
			return input, err
		}
		var ids []int64
		for rows.Next() {
			var appID int64
			if err = rows.Scan(&appID); err != nil {
				rows.Close()
				return input, err
			}
			ids = append(ids, appID)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return input, err
		}
		for _, appID := range ids {
			if err = s.Tokenizer.IndexAppTx(ctx, tx, appID); err != nil {
				return input, err
			}
		}
	}
	if err = database.Audit(ctx, tx, actor, t+".save", t, id, before, input); err != nil {
		return input, err
	}
	return input, tx.Commit()
}
func (s *Service) Delete(ctx context.Context, kind string, id, revision, actor int64, confirmed bool) error {
	t, err := table(kind)
	if err != nil {
		return err
	}
	if !confirmed {
		return apperror.Invalid("删除需要明确确认")
	}
	tx, err := s.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current int64
	if err = tx.QueryRowContext(ctx, "SELECT revision FROM "+t+" WHERE id=?", id).Scan(&current); errors.Is(err, sql.ErrNoRows) {
		return apperror.NotFound()
	}
	if err != nil {
		return err
	}
	if current != revision {
		return apperror.Conflict()
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM "+t+" WHERE id=? AND revision=?", id, revision); err != nil {
		return err
	}
	if err = database.Audit(ctx, tx, actor, t+".delete", t, id, map[string]int64{"revision": revision}, nil); err != nil {
		return err
	}
	return tx.Commit()
}
