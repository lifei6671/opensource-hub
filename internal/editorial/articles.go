package editorial

import (
	"context"
	"database/sql"
	"errors"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/media"
	"net/url"
	"strings"
	"time"
)

type Article struct {
	ID           int64      `json:"id"`
	Title        string     `json:"title"`
	URL          string     `json:"url"`
	PublishedAt  *time.Time `json:"published_at"`
	CoverMediaID *int64     `json:"cover_media_id"`
	Revision     int64      `json:"revision"`
}
type Articles struct{ DB *database.DB }

func (s *Articles) List(ctx context.Context) ([]Article, error) {
	rows, err := s.DB.Read.QueryContext(ctx, "SELECT id,title,url,published_at,cover_media_id,revision FROM articles ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Article{}
	for rows.Next() {
		var a Article
		var published sql.NullInt64
		if err = rows.Scan(&a.ID, &a.Title, &a.URL, &published, &a.CoverMediaID, &a.Revision); err != nil {
			return nil, err
		}
		if published.Valid {
			v := time.Unix(published.Int64, 0).UTC()
			a.PublishedAt = &v
		}
		list = append(list, a)
	}
	return list, rows.Err()
}
func (s *Articles) Save(ctx context.Context, id, revision int64, a Article, actor int64) (Article, error) {
	if a.PublishedAt != nil {
		stored := time.Unix(a.PublishedAt.Unix(), 0).UTC()
		a.PublishedAt = &stored
	}
	u, err := url.Parse(a.URL)
	a.Title = strings.TrimSpace(a.Title)
	if a.Title == "" || len(a.Title) > 300 || len(a.URL) > 2000 || err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return a, apperror.Invalid("文章标题或链接无效")
	}
	tx, err := s.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return a, err
	}
	defer tx.Rollback()
	var before map[string]any
	var oldCover sql.NullInt64
	if id > 0 {
		var current int64
		var title, raw string
		if err = tx.QueryRowContext(ctx, "SELECT revision,title,url,cover_media_id FROM articles WHERE id=?", id).Scan(&current, &title, &raw, &oldCover); errors.Is(err, sql.ErrNoRows) {
			return a, apperror.NotFound()
		}
		if err != nil {
			return a, err
		}
		if current != revision {
			return a, apperror.Conflict()
		}
		before = map[string]any{"revision": current, "title": title, "url": raw}
	}
	if a.CoverMediaID != nil {
		var n int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM media WHERE id=? AND deleted_at IS NULL", *a.CoverMediaID).Scan(&n); err != nil {
			return a, err
		}
		if n != 1 {
			return a, apperror.Invalid("封面图片不存在")
		}
	}
	var published any
	if a.PublishedAt != nil {
		published = a.PublishedAt.Unix()
	}
	if id == 0 {
		result, err := tx.ExecContext(ctx, "INSERT INTO articles(title,url,published_at,cover_media_id) VALUES(?,?,?,?)", a.Title, a.URL, published, a.CoverMediaID)
		if err != nil {
			return a, err
		}
		id, err = result.LastInsertId()
		if err != nil {
			return a, err
		}
		a.Revision = 1
	} else {
		if _, err = tx.ExecContext(ctx, "UPDATE articles SET title=?,url=?,published_at=?,cover_media_id=?,revision=revision+1 WHERE id=? AND revision=?", a.Title, a.URL, published, a.CoverMediaID, id, revision); err != nil {
			return a, err
		}
		a.Revision = revision + 1
	}
	a.ID = id
	var affected []int64
	if oldCover.Valid {
		affected = append(affected, oldCover.Int64)
	}
	if a.CoverMediaID != nil {
		affected = append(affected, *a.CoverMediaID)
	}
	if err = media.RefreshReferenceTx(ctx, tx, affected...); err != nil {
		return a, err
	}
	if err = database.Audit(ctx, tx, actor, "article.save", "article", id, before, a); err != nil {
		return a, err
	}
	return a, tx.Commit()
}
func (s *Articles) Delete(ctx context.Context, id, revision, actor int64, confirmed bool) error {
	if !confirmed {
		return apperror.Invalid("删除需要明确确认")
	}
	tx, err := s.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current int64
	var oldCover sql.NullInt64
	err = tx.QueryRowContext(ctx, "SELECT revision,cover_media_id FROM articles WHERE id=?", id).Scan(&current, &oldCover)
	if errors.Is(err, sql.ErrNoRows) {
		return apperror.NotFound()
	}
	if err != nil {
		return err
	}
	if current != revision {
		return apperror.Conflict()
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM articles WHERE id=? AND revision=?", id, revision); err != nil {
		return err
	}
	if oldCover.Valid {
		if err = media.RefreshReferenceTx(ctx, tx, oldCover.Int64); err != nil {
			return err
		}
	}
	if err = database.Audit(ctx, tx, actor, "article.delete", "article", id, map[string]int64{"revision": revision}, nil); err != nil {
		return err
	}
	return tx.Commit()
}
