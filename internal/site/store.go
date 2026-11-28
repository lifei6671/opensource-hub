package site

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/download"
	"github.com/lifei6671/opensource-hub/internal/editorial"
)

type Store struct{ DB *database.DB }
type Release struct {
	ID         int64      `json:"id"`
	Tag        string     `json:"tag_name"`
	Title      string     `json:"title"`
	Notes      string     `json:"changelog_html"`
	Prerelease bool       `json:"prerelease"`
	Published  *time.Time `json:"published_at"`
}
type Asset struct {
	ID           int64             `json:"id"`
	Filename     string            `json:"filename"`
	Platform     string            `json:"platform"`
	Architecture string            `json:"architecture"`
	Format       string            `json:"format"`
	PackageType  string            `json:"package_type"`
	Size         int64             `json:"size_bytes"`
	SHA256       *string           `json:"sha256"`
	Recommended  bool              `json:"recommended"`
	Sources      []download.Source `json:"sources"`
}

const visible = ` FROM releases r JOIN apps app ON app.id=r.app_id JOIN app_upstreams u ON u.id=r.upstream_id WHERE app.id=? AND app.visibility='published' AND app.approval_state='approved' AND r.visibility='published' AND r.upstream_state='active' AND r.sync_complete=1 AND u.upstream_state IN ('active','archived')`

func pageValid(page, size int) bool { return page >= 1 && page <= 1000000 && size >= 1 && size <= 100 }
func scanRelease(row interface{ Scan(...any) error }) (Release, error) {
	var v Release
	var published *int64
	var notes, zh string
	e := row.Scan(&v.ID, &v.Tag, &v.Title, &notes, &zh, &v.Prerelease, &published)
	if e != nil {
		return v, e
	}
	if zh != "" {
		notes = zh
	}
	v.Notes, e = editorial.Render(notes)
	if published != nil {
		p := time.Unix(*published, 0).UTC()
		v.Published = &p
	}
	return v, e
}

const releaseColumns = "SELECT r.id,r.tag_name,r.title,r.changelog_md,r.changelog_zh,r.prerelease,r.published_at"

func (s *Store) Releases(ctx context.Context, appID int64, page, size int) ([]Release, int, error) {
	if !pageValid(page, size) {
		return nil, 0, apperror.Invalid("分页参数无效")
	}
	tx, e := s.DB.Read.BeginTx(ctx, nil)
	if e != nil {
		return nil, 0, e
	}
	defer tx.Rollback()
	var total int
	if e = tx.QueryRowContext(ctx, "SELECT count(*)"+visible, appID).Scan(&total); e != nil {
		return nil, 0, e
	}
	rows, e := tx.QueryContext(ctx, releaseColumns+visible+" ORDER BY r.published_at DESC,r.id DESC LIMIT ? OFFSET ?", appID, size, (page-1)*size)
	if e != nil {
		return nil, 0, e
	}
	out := []Release{}
	for rows.Next() {
		v, e := scanRelease(rows)
		if e != nil {
			rows.Close()
			return nil, 0, e
		}
		out = append(out, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, 0, e
	}
	return out, total, tx.Commit()
}
func (s *Store) Release(ctx context.Context, appID, id int64) (Release, error) {
	v, e := scanRelease(s.DB.Read.QueryRowContext(ctx, releaseColumns+visible+" AND r.id=?", appID, id))
	if errors.Is(e, sql.ErrNoRows) {
		e = apperror.NotFound()
	}
	return v, e
}
func (s *Store) Preferred(ctx context.Context, appID int64) (*Release, error) {
	v, e := scanRelease(s.DB.Read.QueryRowContext(ctx, releaseColumns+visible+" AND r.id=app.preferred_release_id", appID))
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	return &v, nil
}
func ValidFilters(platform, architecture string) bool {
	return slices.Contains([]string{"", "windows", "macos", "linux", "android", "ios", "web", "unknown"}, platform) && slices.Contains([]string{"", "x64", "arm64", "x86", "armv7", "universal", "unknown"}, architecture)
}
func (s *Store) Assets(ctx context.Context, appID, releaseID int64, platform, architecture string, page, size int) ([]Asset, int, error) {
	if !ValidFilters(platform, architecture) || !pageValid(page, size) {
		return nil, 0, apperror.Invalid("文件筛选或分页无效")
	}
	tx, e := s.DB.Read.BeginTx(ctx, nil)
	if e != nil {
		return nil, 0, e
	}
	defer tx.Rollback()
	where := visible + " AND r.id=? AND a.visibility='published' AND a.upstream_state='active'"
	args := []any{appID, releaseID}
	if platform != "" {
		where += " AND a.platform=?"
		args = append(args, platform)
	}
	if architecture != "" {
		where += " AND a.architecture=?"
		args = append(args, architecture)
	}
	var total int
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM release_assets a JOIN releases r ON r.id=a.release_id"+where[len(" FROM releases r"):], args...).Scan(&total); e != nil {
		return nil, 0, e
	}
	q := "SELECT a.id,a.filename,a.platform,a.architecture,a.format,a.package_type,a.size_bytes,a.sha256,a.recommended FROM release_assets a JOIN releases r ON r.id=a.release_id" + where[len(" FROM releases r"):] + " ORDER BY a.recommended DESC,a.filename,a.id LIMIT ? OFFSET ?"
	rows, e := tx.QueryContext(ctx, q, append(args, size, (page-1)*size)...)
	if e != nil {
		return nil, 0, e
	}
	out := []Asset{}
	for rows.Next() {
		var a Asset
		if e = rows.Scan(&a.ID, &a.Filename, &a.Platform, &a.Architecture, &a.Format, &a.PackageType, &a.Size, &a.SHA256, &a.Recommended); e != nil {
			rows.Close()
			return nil, 0, e
		}
		out = append(out, a)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, 0, e
	}
	ids := make([]int64, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	sources, e := download.SourcesForAssetsTx(ctx, tx, ids)
	if e != nil {
		return nil, 0, e
	}
	for i := range out {
		out[i].Sources = sources[out[i].ID]
	}
	return out, total, tx.Commit()
}
