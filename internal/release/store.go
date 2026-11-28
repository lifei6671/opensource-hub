package release

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/security"
)

type Store struct{ DB *database.DB }
type Record struct {
	ID            int64      `json:"id"`
	AppID         int64      `json:"app_id"`
	UpstreamID    int64      `json:"upstream_id"`
	ExternalID    string     `json:"external_release_id"`
	Tag           string     `json:"tag_name"`
	Title         string     `json:"title"`
	Changelog     string     `json:"changelog_md"`
	ChangelogZH   string     `json:"changelog_zh"`
	Prerelease    bool       `json:"prerelease"`
	Latest        bool       `json:"upstream_latest"`
	PublishedAt   *time.Time `json:"published_at"`
	Visibility    string     `json:"visibility"`
	UpstreamState string     `json:"upstream_state"`
	Revision      int64      `json:"revision"`
	SyncedAt      time.Time  `json:"synced_at"`
	Complete      bool       `json:"sync_complete"`
}
type AssetRecord struct {
	ID         int64  `json:"id"`
	ReleaseID  int64  `json:"release_id"`
	ExternalID string `json:"external_asset_id"`
	Filename   string `json:"filename"`
	Classification
	Size           int64     `json:"size_bytes"`
	SHA256         *string   `json:"sha256"`
	ChecksumSource string    `json:"checksum_source"`
	OfficialURL    string    `json:"official_url"`
	UpdatedAt      time.Time `json:"upstream_updated_at"`
	Recommended    bool      `json:"recommended"`
	Visibility     string    `json:"visibility"`
	UpstreamState  string    `json:"upstream_state"`
	Revision       int64     `json:"revision"`
}
type scanner interface{ Scan(...any) error }

const releaseColumns = "id,app_id,upstream_id,external_release_id,tag_name,title,changelog_md,changelog_zh,prerelease,upstream_latest,published_at,visibility,upstream_state,revision,synced_at,sync_complete"

func scanRelease(row scanner) (Record, error) {
	var r Record
	var pub sql.NullInt64
	var synced int64
	e := row.Scan(&r.ID, &r.AppID, &r.UpstreamID, &r.ExternalID, &r.Tag, &r.Title, &r.Changelog, &r.ChangelogZH, &r.Prerelease, &r.Latest, &pub, &r.Visibility, &r.UpstreamState, &r.Revision, &synced, &r.Complete)
	if errors.Is(e, sql.ErrNoRows) {
		return r, apperror.NotFound()
	}
	if pub.Valid {
		v := time.Unix(pub.Int64, 0).UTC()
		r.PublishedAt = &v
	}
	r.SyncedAt = time.Unix(synced, 0).UTC()
	return r, e
}
func (s *Store) Get(ctx context.Context, id int64) (Record, error) {
	return scanRelease(s.DB.Read.QueryRowContext(ctx, "SELECT "+releaseColumns+" FROM releases WHERE id=?", id))
}
func (s *Store) List(ctx context.Context, appID int64, page, size int) ([]Record, int, error) {
	var total int
	if e := s.DB.Read.QueryRowContext(ctx, "SELECT count(*) FROM releases WHERE app_id=?", appID).Scan(&total); e != nil {
		return nil, 0, e
	}
	rows, e := s.DB.Read.QueryContext(ctx, "SELECT "+releaseColumns+" FROM releases WHERE app_id=? ORDER BY published_at DESC,id DESC LIMIT ? OFFSET ?", appID, size, (page-1)*size)
	if e != nil {
		return nil, 0, e
	}
	defer rows.Close()
	list := []Record{}
	for rows.Next() {
		r, e := scanRelease(rows)
		if e != nil {
			return nil, 0, e
		}
		list = append(list, r)
	}
	return list, total, rows.Err()
}

const assetColumns = "id,release_id,external_asset_id,filename,platform,architecture,format,package_type,classification_source,size_bytes,sha256,checksum_source,official_url,upstream_updated_at,recommended,visibility,upstream_state,revision"

func scanAsset(row scanner) (AssetRecord, error) {
	var a AssetRecord
	var updated int64
	e := row.Scan(&a.ID, &a.ReleaseID, &a.ExternalID, &a.Filename, &a.Platform, &a.Architecture, &a.Format, &a.PackageType, &a.Source, &a.Size, &a.SHA256, &a.ChecksumSource, &a.OfficialURL, &updated, &a.Recommended, &a.Visibility, &a.UpstreamState, &a.Revision)
	if errors.Is(e, sql.ErrNoRows) {
		return a, apperror.NotFound()
	}
	a.UpdatedAt = time.Unix(updated, 0).UTC()
	return a, e
}
func (s *Store) Asset(ctx context.Context, id int64) (AssetRecord, error) {
	return scanAsset(s.DB.Read.QueryRowContext(ctx, "SELECT "+assetColumns+" FROM release_assets WHERE id=?", id))
}
func (s *Store) Assets(ctx context.Context, releaseID int64, page, size int) ([]AssetRecord, int, error) {
	var total int
	if e := s.DB.Read.QueryRowContext(ctx, "SELECT count(*) FROM release_assets WHERE release_id=?", releaseID).Scan(&total); e != nil {
		return nil, 0, e
	}
	rows, e := s.DB.Read.QueryContext(ctx, "SELECT "+assetColumns+" FROM release_assets WHERE release_id=? ORDER BY id LIMIT ? OFFSET ?", releaseID, size, (page-1)*size)
	if e != nil {
		return nil, 0, e
	}
	defer rows.Close()
	list := []AssetRecord{}
	for rows.Next() {
		a, e := scanAsset(rows)
		if e != nil {
			return nil, 0, e
		}
		list = append(list, a)
	}
	return list, total, rows.Err()
}

type Patch struct {
	Revision    int64   `json:"revision"`
	Visibility  *string `json:"visibility"`
	ChangelogZH *string `json:"changelog_zh"`
	Preferred   *bool   `json:"preferred"`
	AppRevision int64   `json:"app_revision"`
	Reviewed    bool    `json:"reviewed"`
	Reason      string  `json:"reason"`
}

func transition(before string, next *string, reviewed bool, reason string) (string, error) {
	if next == nil {
		return before, nil
	}
	if *next != "draft" && *next != "published" && *next != "hidden" && *next != "blocked" {
		return "", apperror.Invalid("公开状态无效")
	}
	if len(reason) > 2000 {
		return "", apperror.Invalid("原因过长")
	}
	if *next == "blocked" && strings.TrimSpace(reason) == "" {
		return "", apperror.Invalid("封禁需要原因")
	}
	if before == "blocked" && *next != "blocked" && (*next != "draft" || !reviewed || strings.TrimSpace(reason) == "") {
		return "", apperror.Forbidden("解除封禁须明确复核和原因，且仅回到草稿")
	}
	return *next, nil
}
func (s *Store) Patch(ctx context.Context, id, actor int64, in Patch) (Record, error) {
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return Record{}, e
	}
	defer tx.Rollback()
	before, e := scanRelease(tx.QueryRowContext(ctx, "SELECT "+releaseColumns+" FROM releases WHERE id=?", id))
	if e != nil {
		return before, e
	}
	if in.Revision < 1 {
		return before, apperror.Invalid("请提供revision")
	}
	if before.Revision != in.Revision {
		return before, apperror.Conflict()
	}
	next, e := transition(before.Visibility, in.Visibility, in.Reviewed, in.Reason)
	if e != nil {
		return before, e
	}
	notes := before.ChangelogZH
	if in.ChangelogZH != nil {
		notes = *in.ChangelogZH
	}
	if len(notes) > 200000 {
		return before, apperror.Invalid("更新说明过长")
	}
	if in.Visibility != nil && next == "published" && (before.UpstreamState != "active" || !before.Complete) {
		return before, apperror.Forbidden("上游版本不可用或尚未完整同步")
	}
	blocking := next == "blocked" && before.Visibility != "blocked"
	stored := next
	if blocking {
		stored = before.Visibility
	}
	if _, e = tx.ExecContext(ctx, "UPDATE releases SET changelog_zh=?,visibility=?,revision=revision+CASE WHEN ? THEN 0 ELSE 1 END WHERE id=? AND revision=?", notes, stored, blocking, id, in.Revision); e != nil {
		return before, e
	}
	if next == "blocked" && before.Visibility != "blocked" {
		var repo string
		if e = tx.QueryRowContext(ctx, "SELECT external_id FROM app_upstreams WHERE id=?", before.UpstreamID).Scan(&repo); e != nil {
			return before, e
		}
		if e = security.RestrictTx(ctx, tx, security.NewEvent(security.Resource{Kind: "release", RepositoryID: repo, ReleaseID: before.ExternalID}, "block", in.Reason)); e != nil {
			return before, e
		}
	}
	if in.Preferred != nil {
		if in.AppRevision < 1 {
			return before, apperror.Invalid("请提供当前软件app_revision")
		}
		if *in.Preferred && (next != "published" || before.UpstreamState != "active" || !before.Complete) {
			return before, apperror.Invalid("只能推荐完整且公开可用的版本")
		}
		var choice any
		if *in.Preferred {
			var state string
			if e = tx.QueryRowContext(ctx, "SELECT upstream_state FROM app_upstreams WHERE id=?", before.UpstreamID).Scan(&state); e != nil {
				return before, e
			}
			if state != "active" && state != "archived" {
				return before, apperror.Forbidden("上游仓库不可用")
			}
			choice = id
		}
		result, e := tx.ExecContext(ctx, "UPDATE apps SET preferred_release_id=?,preferred_release_override_id=?,revision=revision+1 WHERE id=? AND revision=?", choice, choice, before.AppID, in.AppRevision)
		if e != nil {
			return before, e
		}
		n, e := result.RowsAffected()
		if e != nil {
			return before, e
		}
		if n != 1 {
			return before, apperror.Conflict()
		}
	}
	if e = RecommendTx(ctx, tx, before.AppID); e != nil {
		return before, e
	}
	if e = database.Audit(ctx, tx, actor, "release.update", "release", id, before, in); e != nil {
		return before, e
	}
	if e = tx.Commit(); e != nil {
		return before, e
	}
	return s.Get(ctx, id)
}

type AssetPatch struct {
	Revision     int64   `json:"revision"`
	Platform     *string `json:"platform"`
	Architecture *string `json:"architecture"`
	Format       *string `json:"format"`
	PackageType  *string `json:"package_type"`
	Recommended  *bool   `json:"recommended"`
	Visibility   *string `json:"visibility"`
	Reviewed     bool    `json:"reviewed"`
	Reason       string  `json:"reason"`
}

func ValidClassification(c Classification) bool {
	return slices.Contains([]string{"windows", "macos", "linux", "android", "ios", "web", "unknown"}, c.Platform) && slices.Contains([]string{"x64", "arm64", "x86", "armv7", "universal", "unknown"}, c.Architecture) && slices.Contains([]string{"installer", "portable", "archive", "source", "checksum", "signature", "debug", "other"}, c.PackageType) && len(c.Format) <= 30
}
func (s *Store) PatchAsset(ctx context.Context, id, actor int64, in AssetPatch) (AssetRecord, error) {
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return AssetRecord{}, e
	}
	defer tx.Rollback()
	a, e := scanAsset(tx.QueryRowContext(ctx, "SELECT "+assetColumns+" FROM release_assets WHERE id=?", id))
	if e != nil {
		return a, e
	}
	before := a
	if in.Revision < 1 {
		return a, apperror.Invalid("请提供revision")
	}
	if a.Revision != in.Revision {
		return a, apperror.Conflict()
	}
	if in.Platform != nil {
		a.Platform = *in.Platform
	}
	if in.Architecture != nil {
		a.Architecture = *in.Architecture
	}
	if in.Format != nil {
		a.Format = *in.Format
	}
	if in.PackageType != nil {
		a.PackageType = *in.PackageType
	}
	if !ValidClassification(a.Classification) {
		return a, apperror.Invalid("文件分类无效")
	}
	if in.Platform != nil || in.Architecture != nil || in.Format != nil || in.PackageType != nil {
		a.Source = "manual"
	}
	next, e := transition(a.Visibility, in.Visibility, in.Reviewed, in.Reason)
	if e != nil {
		return a, e
	}
	if in.Visibility != nil && next == "published" && a.UpstreamState != "active" {
		return a, apperror.Forbidden("文件已撤回或不可用")
	}
	if in.Recommended != nil {
		a.Recommended = *in.Recommended
	}
	if next != "published" || a.UpstreamState != "active" || slices.Contains([]string{"checksum", "signature", "debug", "source"}, a.PackageType) {
		a.Recommended = false
	}
	if in.Recommended != nil && *in.Recommended && (next != "published" || a.UpstreamState != "active" || a.PackageType == "checksum" || a.PackageType == "signature" || a.PackageType == "debug" || a.PackageType == "source") {
		return a, apperror.Invalid("该文件不能作为推荐安装包")
	}
	blocking := next == "blocked" && before.Visibility != "blocked"
	stored := next
	if blocking {
		stored = before.Visibility
	}
	if _, e = tx.ExecContext(ctx, "UPDATE release_assets SET platform=?,architecture=?,format=?,package_type=?,classification_source=?,recommended=?,recommendation_manual=CASE WHEN ? THEN 1 ELSE recommendation_manual END,visibility=?,revision=revision+CASE WHEN ? THEN 0 ELSE 1 END WHERE id=? AND revision=?", a.Platform, a.Architecture, a.Format, a.PackageType, a.Source, a.Recommended, in.Recommended != nil, stored, blocking, id, in.Revision); e != nil {
		return a, e
	}
	var appID int64
	var repo, externalRelease string
	if e = tx.QueryRowContext(ctx, "SELECT r.app_id,u.external_id,r.external_release_id FROM releases r JOIN app_upstreams u ON u.id=r.upstream_id WHERE r.id=?", a.ReleaseID).Scan(&appID, &repo, &externalRelease); e != nil {
		return a, e
	}
	if next == "blocked" && before.Visibility != "blocked" {
		if e = security.RestrictTx(ctx, tx, security.NewEvent(security.Resource{Kind: "asset", RepositoryID: repo, ReleaseID: externalRelease, AssetID: a.ExternalID}, "block", in.Reason)); e != nil {
			return a, e
		}
	}
	if e = RecommendTx(ctx, tx, appID); e != nil {
		return a, e
	}
	if e = database.Audit(ctx, tx, actor, "asset.update", "asset", id, before, in); e != nil {
		return a, e
	}
	if e = tx.Commit(); e != nil {
		return a, e
	}
	return s.Asset(ctx, id)
}

type RuleRecord struct {
	ID           int64  `json:"id"`
	AppID        int64  `json:"app_id"`
	Pattern      string `json:"pattern"`
	Platform     string `json:"platform"`
	Architecture string `json:"architecture"`
	PackageType  string `json:"package_type"`
	Priority     int    `json:"priority"`
	Enabled      bool   `json:"enabled"`
	Revision     int64  `json:"revision"`
}

func (s *Store) Rules(ctx context.Context, appID int64) ([]RuleRecord, error) {
	rows, e := s.DB.Read.QueryContext(ctx, "SELECT id,app_id,pattern,platform,architecture,package_type,priority,enabled,revision FROM asset_rules WHERE app_id=? ORDER BY priority DESC,id", appID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	list := []RuleRecord{}
	for rows.Next() {
		var r RuleRecord
		if e = rows.Scan(&r.ID, &r.AppID, &r.Pattern, &r.Platform, &r.Architecture, &r.PackageType, &r.Priority, &r.Enabled, &r.Revision); e != nil {
			return nil, e
		}
		list = append(list, r)
	}
	return list, rows.Err()
}
func (s *Store) SaveRule(ctx context.Context, id, revision, actor int64, r RuleRecord) (RuleRecord, error) {
	if len(r.Pattern) == 0 || len(r.Pattern) > 500 || r.Priority < -1000 || r.Priority > 1000 || !ValidClassification(Classification{Platform: r.Platform, Architecture: r.Architecture, PackageType: r.PackageType}) {
		return r, apperror.Invalid("项目规则字段无效")
	}
	if _, e := regexp.Compile(r.Pattern); e != nil {
		return r, apperror.Invalid("规则正则表达式无效")
	}
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return r, e
	}
	defer tx.Rollback()
	var before any
	if id > 0 {
		var rev int64
		var appID int64
		if e = tx.QueryRowContext(ctx, "SELECT app_id,revision FROM asset_rules WHERE id=?", id).Scan(&appID, &rev); errors.Is(e, sql.ErrNoRows) {
			return r, apperror.NotFound()
		} else if e != nil {
			return r, e
		}
		if rev != revision {
			return r, apperror.Conflict()
		}
		r.AppID = appID
		var old RuleRecord
		if e = tx.QueryRowContext(ctx, "SELECT id,app_id,pattern,platform,architecture,package_type,priority,enabled,revision FROM asset_rules WHERE id=?", id).Scan(&old.ID, &old.AppID, &old.Pattern, &old.Platform, &old.Architecture, &old.PackageType, &old.Priority, &old.Enabled, &old.Revision); e != nil {
			return r, e
		}
		before = old
		if _, e = tx.ExecContext(ctx, "UPDATE asset_rules SET pattern=?,platform=?,architecture=?,package_type=?,priority=?,enabled=?,revision=revision+1 WHERE id=? AND revision=?", r.Pattern, r.Platform, r.Architecture, r.PackageType, r.Priority, r.Enabled, id, revision); e != nil {
			return r, e
		}
		r.ID = id
		r.Revision = revision + 1
	} else {
		result, e := tx.ExecContext(ctx, "INSERT INTO asset_rules(app_id,pattern,platform,architecture,package_type,priority,enabled) VALUES(?,?,?,?,?,?,?)", r.AppID, r.Pattern, r.Platform, r.Architecture, r.PackageType, r.Priority, r.Enabled)
		if e != nil {
			return r, e
		}
		r.ID, e = result.LastInsertId()
		if e != nil {
			return r, e
		}
		r.Revision = 1
	}
	if e = database.Audit(ctx, tx, actor, "rule.save", "asset_rule", r.ID, before, r); e != nil {
		return r, e
	}
	return r, tx.Commit()
}
func (s *Store) DeleteRule(ctx context.Context, id, revision, actor int64, confirmed bool) error {
	if !confirmed {
		return apperror.Invalid("删除规则需要确认")
	}
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	result, e := tx.ExecContext(ctx, "DELETE FROM asset_rules WHERE id=? AND revision=?", id, revision)
	if e != nil {
		return e
	}
	n, e := result.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return apperror.Conflict()
	}
	if e = database.Audit(ctx, tx, actor, "rule.delete", "asset_rule", id, map[string]any{"revision": revision}, nil); e != nil {
		return e
	}
	return tx.Commit()
}
