package media

import (
	"context"
	"database/sql"
	"errors"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
	"net/url"
	"time"
)

// RefreshReferenceTx starts the grace period only after the final reference is gone.
func RefreshReferenceTx(ctx context.Context, tx *sql.Tx, ids ...int64) error {
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE media SET unreferenced_at=CASE WHEN EXISTS(SELECT 1 FROM app_media WHERE media_id=?) OR EXISTS(SELECT 1 FROM articles WHERE cover_media_id=?) OR EXISTS(SELECT 1 FROM collections WHERE cover_media_id=?) THEN NULL ELSE coalesce(unreferenced_at,?) END WHERE id=?`, id, id, id, time.Now().Unix(), id); err != nil {
			return err
		}
	}
	return nil
}
func (u *Uploader) List(ctx context.Context, page, size int) ([]Item, int, error) {
	var total int
	if err := u.DB.Read.QueryRowContext(ctx, "SELECT count(*) FROM media WHERE deleted_at IS NULL").Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := u.DB.Read.QueryContext(ctx, "SELECT id FROM media WHERE deleted_at IS NULL ORDER BY id DESC LIMIT ? OFFSET ?", size, (page-1)*size)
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
	list := []Item{}
	for _, id := range ids {
		m, err := u.Get(ctx, id)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, m)
	}
	return list, total, nil
}
func (u *Uploader) Update(ctx context.Context, id, revision, actor int64, rights, source string) (Item, error) {
	var m Item
	if len(rights) > 2000 || len(source) > 2000 {
		return m, apperror.Invalid("图片说明或来源地址过长")
	}
	if source != "" {
		parsed, err := url.Parse(source)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
			return m, apperror.Invalid("图片来源地址无效")
		}
	}
	tx, err := u.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return m, err
	}
	defer tx.Rollback()
	var beforeRights, beforeSource string
	var current int64
	err = tx.QueryRowContext(ctx, "SELECT revision,rights_note,source_url FROM media WHERE id=? AND deleted_at IS NULL", id).Scan(&current, &beforeRights, &beforeSource)
	if errors.Is(err, sql.ErrNoRows) {
		return m, apperror.NotFound()
	}
	if err != nil {
		return m, err
	}
	if current != revision {
		return m, apperror.Conflict()
	}
	if _, err = tx.ExecContext(ctx, "UPDATE media SET rights_note=?,source_url=?,revision=revision+1 WHERE id=? AND revision=?", rights, source, id, revision); err != nil {
		return m, err
	}
	if err = database.Audit(ctx, tx, actor, "media.update", "media", id, map[string]string{"rights_note": beforeRights, "source_url": beforeSource}, map[string]string{"rights_note": rights, "source_url": source}); err != nil {
		return m, err
	}
	if err = tx.Commit(); err != nil {
		return m, err
	}
	return u.Get(ctx, id)
}
func (u *Uploader) Delete(ctx context.Context, id, revision, actor int64, confirmed bool) error {
	if !confirmed {
		return apperror.Invalid("移除图片需要明确确认")
	}
	tx, err := u.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current int64
	err = tx.QueryRowContext(ctx, "SELECT revision FROM media WHERE id=? AND deleted_at IS NULL", id).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return apperror.NotFound()
	}
	if err != nil {
		return err
	}
	if current != revision {
		return apperror.Conflict()
	}
	var n int
	if err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM app_media WHERE media_id=?)+(SELECT count(*) FROM articles WHERE cover_media_id=?)+(SELECT count(*) FROM collections WHERE cover_media_id=?)`, id, id, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return apperror.Forbidden("图片仍被内容引用，请先解除关联")
	}
	if _, err = tx.ExecContext(ctx, "UPDATE media SET deleted_at=?,unreferenced_at=coalesce(unreferenced_at,?),revision=revision+1 WHERE id=? AND revision=?", time.Now().Unix(), time.Now().Unix(), id, revision); err != nil {
		return err
	}
	if err = database.Audit(ctx, tx, actor, "media.remove", "media", id, map[string]int64{"revision": revision}, nil); err != nil {
		return err
	}
	return tx.Commit()
}
