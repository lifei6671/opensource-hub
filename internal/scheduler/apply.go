package scheduler

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/lifei6671/opensource-hub/internal/download"
	releases "github.com/lifei6671/opensource-hub/internal/release"
	"github.com/lifei6671/opensource-hub/internal/security"
	"github.com/lifei6671/opensource-hub/internal/upstream/github"
)

func (s *Service) beginApply(ctx context.Context, j Job, p *Progress) error {
	var body string
	if e := s.DB.Read.QueryRowContext(ctx, "SELECT payload_json FROM sync_stage WHERE job_id=? AND kind='release' AND external_id=?", j.ID, p.ReleaseID).Scan(&body); e != nil {
		return e
	}
	var r github.Release
	if e := json.Unmarshal([]byte(body), &r); e != nil {
		return e
	}
	p.Phase = "apply_assets"
	p.AfterAsset = ""
	var published any
	if r.PublishedAt != nil {
		published = r.PublishedAt.Unix()
	}
	return s.write(ctx, j, p, func(tx *sql.Tx) error {
		var oldTag, oldTitle, oldBody string
		var oldPre bool
		var oldPub sql.NullInt64
		err := tx.QueryRowContext(ctx, "SELECT tag_name,title,changelog_md,prerelease,published_at FROM releases WHERE upstream_id=? AND external_release_id=?", j.UpstreamID, p.ReleaseID).Scan(&oldTag, &oldTitle, &oldBody, &oldPre, &oldPub)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if errors.Is(err, sql.ErrNoRows) || oldTag != r.Tag || oldTitle != r.Name || oldBody != r.Body || oldPre != r.Prerelease || oldPub.Valid != (r.PublishedAt != nil) || (oldPub.Valid && r.PublishedAt != nil && oldPub.Int64 != r.PublishedAt.Unix()) {
			p.Changed = true
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO releases(app_id,upstream_id,external_release_id,tag_name,title,changelog_md,prerelease,upstream_latest,published_at,visibility,synced_at,sync_complete,seen_scan) VALUES(?,?,?,?,?,?,?,?,?,'published',?,0,?) ON CONFLICT(upstream_id,external_release_id) DO UPDATE SET tag_name=excluded.tag_name,title=excluded.title,changelog_md=excluded.changelog_md,prerelease=excluded.prerelease,upstream_latest=excluded.upstream_latest,published_at=excluded.published_at,synced_at=excluded.synced_at,sync_complete=0,seen_scan=excluded.seen_scan,missing_since=NULL,missing_count=0 RETURNING id`, p.AppID, j.UpstreamID, p.ReleaseID, r.Tag, r.Name, r.Body, r.Prerelease, p.ReleaseID == p.Latest, published, s.now().Unix(), p.Scan).Scan(&p.LocalReleaseID); err != nil {
			return err
		}
		if err := security.MatchPendingTx(ctx, tx); err != nil {
			return err
		}
		return s.recommend(ctx, tx, p.AppID)
	})
}
func (s *Service) applyAssets(ctx context.Context, j Job, p *Progress) error {
	rows, e := s.DB.Read.QueryContext(ctx, "SELECT payload_json FROM sync_stage WHERE job_id=? AND kind='asset' AND parent_id=? AND external_id>? ORDER BY external_id LIMIT 200", j.ID, p.ReleaseID, p.AfterAsset)
	if e != nil {
		return e
	}
	list := []github.Asset{}
	for rows.Next() {
		var body string
		var a github.Asset
		if e = rows.Scan(&body); e != nil {
			rows.Close()
			return e
		}
		if e = json.Unmarshal([]byte(body), &a); e != nil {
			rows.Close()
			return e
		}
		list = append(list, a)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	if len(list) == 0 {
		p.Phase = "missing_assets"
		p.MissingAfter = 0
		return s.write(ctx, j, p, nil)
	}
	return s.write(ctx, j, p, func(tx *sql.Tx) error {
		rows, e := tx.QueryContext(ctx, "SELECT id,pattern,platform,architecture,package_type,priority FROM asset_rules WHERE app_id=? AND enabled=1 ORDER BY priority DESC,id", p.AppID)
		if e != nil {
			return e
		}
		rules := []releases.Rule{}
		for rows.Next() {
			var r releases.Rule
			if e = rows.Scan(&r.ID, &r.Pattern, &r.Platform, &r.Architecture, &r.PackageType, &r.Priority); e != nil {
				rows.Close()
				return e
			}
			rules = append(rules, r)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		for _, a := range list {
			var digest any
			checksum := ""
			if strings.HasPrefix(a.Digest, "sha256:") {
				b, e := hex.DecodeString(strings.TrimPrefix(a.Digest, "sha256:"))
				if e != nil || len(b) != 32 {
					return fmt.Errorf("invalid upstream SHA-256")
				}
				digest = hex.EncodeToString(b)
				checksum = "github_digest"
			}
			var id int64
			var oldName, oldURL, oldDigest string
			var size, updated int64
			e := tx.QueryRowContext(ctx, "SELECT id,filename,official_url,coalesce(sha256,''),size_bytes,upstream_updated_at FROM release_assets WHERE release_id=? AND external_asset_id=?", p.LocalReleaseID, string(a.ID)).Scan(&id, &oldName, &oldURL, &oldDigest, &size, &updated)
			newDigest := ""
			if digest != nil {
				newDigest = digest.(string)
			}
			if errors.Is(e, sql.ErrNoRows) {
				p.Changed = true
			}
			if e == nil && (Fingerprint(p.RepositoryID, p.ReleaseID, string(a.ID), oldName, size, oldDigest, updated, oldURL) != Fingerprint(p.RepositoryID, p.ReleaseID, string(a.ID), a.Name, a.Size, newDigest, a.UpdatedAt.Unix(), a.URL)) {
				p.Changed = true
				if e = s.invalidateSources(ctx, tx, p, id, string(a.ID)); e != nil {
					return e
				}
			} else if e != nil && !errors.Is(e, sql.ErrNoRows) {
				return e
			}
			c := releases.Classify(a.Name, rules)
			_, e = tx.ExecContext(ctx, `INSERT INTO release_assets(release_id,external_asset_id,filename,platform,architecture,format,package_type,size_bytes,sha256,checksum_source,official_url,upstream_updated_at,classification_source,visibility,seen_scan) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,'published',?) ON CONFLICT(release_id,external_asset_id) DO UPDATE SET filename=excluded.filename,size_bytes=excluded.size_bytes,sha256=excluded.sha256,checksum_source=excluded.checksum_source,official_url=excluded.official_url,upstream_updated_at=excluded.upstream_updated_at,seen_scan=excluded.seen_scan,missing_count=0,missing_since=NULL,platform=CASE WHEN release_assets.classification_source='manual' THEN release_assets.platform ELSE excluded.platform END,architecture=CASE WHEN release_assets.classification_source='manual' THEN release_assets.architecture ELSE excluded.architecture END,format=CASE WHEN release_assets.classification_source='manual' THEN release_assets.format ELSE excluded.format END,package_type=CASE WHEN release_assets.classification_source='manual' THEN release_assets.package_type ELSE excluded.package_type END,classification_source=CASE WHEN release_assets.classification_source='manual' THEN 'manual' ELSE excluded.classification_source END`, p.LocalReleaseID, string(a.ID), a.Name, c.Platform, c.Architecture, c.Format, c.PackageType, a.Size, digest, checksum, a.URL, a.UpdatedAt.Unix(), c.Source, p.Scan)
			if e != nil {
				return e
			}
			p.AfterAsset = string(a.ID)
			if e = tx.QueryRowContext(ctx, "SELECT id FROM release_assets WHERE release_id=? AND external_asset_id=?", p.LocalReleaseID, string(a.ID)).Scan(&id); e != nil {
				return e
			}
			if e = download.EnsureAssetTx(ctx, tx, id); e != nil {
				return e
			}
		}
		return security.MatchPendingTx(ctx, tx)
	})
}
func (s *Service) invalidateSources(ctx context.Context, tx *sql.Tx, p *Progress, assetID int64, externalID string) error {
	rows, e := tx.QueryContext(ctx, "SELECT d.resource_uid,d.type,d.host,coalesce(d.url_template,''),s.asset_fingerprint FROM asset_sources s JOIN download_providers d ON d.id=s.provider_id WHERE s.asset_id=? AND (s.enabled=1 OR s.approval_state='approved')", assetID)
	if e != nil {
		return e
	}
	events := []security.Event{}
	for rows.Next() {
		var uid, kind, host, template, fingerprint string
		if e = rows.Scan(&uid, &kind, &host, &template, &fingerprint); e != nil {
			rows.Close()
			return e
		}
		r := security.Resource{Kind: "source", RepositoryID: p.RepositoryID, ReleaseID: p.ReleaseID, AssetID: externalID, ProviderUID: uid, Fingerprint: fingerprint, ProviderFingerprint: security.ProviderFingerprint(kind, host, template)}
		events = append(events, security.NewEvent(r, "revoke", "上游文件身份变化，旧来源审核失效"))
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	for _, event := range events {
		if e = security.RestrictTx(ctx, tx, event); e != nil {
			return e
		}
	}
	return nil
}
func Fingerprint(repositoryID, releaseID, assetID, name string, size int64, digest string, updated int64, rawURL string) string {
	return download.Fingerprint(repositoryID, releaseID, assetID, name, size, digest, updated, rawURL)
}

// Missing records need two complete independent scans separated by at least five minutes.
// Each transaction visits at most 200 candidates, with its cursor committed under the lease.
func (s *Service) missingBatch(ctx context.Context, tx *sql.Tx, j Job, p *Progress, releaseID int64) (bool, error) {
	table := "releases"
	where := "upstream_id=?"
	ownerID := j.UpstreamID
	if releaseID > 0 {
		table = "release_assets"
		where = "release_id=?"
		ownerID = releaseID
	}
	idColumn := "external_release_id"
	if releaseID > 0 {
		idColumn = "external_asset_id"
	}
	rows, e := tx.QueryContext(ctx, "SELECT id,"+idColumn+",missing_count,missing_since FROM "+table+" WHERE "+where+" AND id>? AND seen_scan<>? AND upstream_state<>'withdrawn' ORDER BY id LIMIT 200", ownerID, p.MissingAfter, p.Scan)
	if e != nil {
		return false, e
	}
	type candidate struct {
		id       int64
		external string
		count    int
		since    sql.NullInt64
	}
	list := []candidate{}
	for rows.Next() {
		var c candidate
		if e = rows.Scan(&c.id, &c.external, &c.count, &c.since); e != nil {
			rows.Close()
			return false, e
		}
		list = append(list, c)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return false, e
	}
	for _, c := range list {
		if _, e = tx.ExecContext(ctx, "UPDATE "+table+" SET missing_count=missing_count+1,missing_since=coalesce(missing_since,?) WHERE id=?", s.now().Unix(), c.id); e != nil {
			return false, e
		}
		if c.count >= 1 && c.since.Valid && s.now().Unix()-c.since.Int64 >= 300 {
			r := security.Resource{Kind: "release", RepositoryID: p.RepositoryID, ReleaseID: c.external}
			if releaseID > 0 {
				r.Kind = "asset"
				r.ReleaseID = p.ReleaseID
				r.AssetID = c.external
			}
			p.Changed = true
			if e = security.RestrictTx(ctx, tx, security.NewEvent(r, "withdraw", "完整扫描及间隔复核确认上游已移除")); e != nil {
				return false, e
			}
		}
		p.MissingAfter = c.id
	}
	return len(list) < 200, nil
}
func (s *Service) recommend(ctx context.Context, tx *sql.Tx, appID int64) error {
	return releases.RecommendTx(ctx, tx, appID)
}
