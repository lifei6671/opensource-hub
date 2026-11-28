package download

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/ops"
	"github.com/lifei6671/opensource-hub/internal/security"
	"go.uber.org/zap"
)

const OfficialUID = "b3f14691-989f-4d18-9090-cf3c4c51cf90"

type Service struct {
	DB     *database.DB
	Config config.Config
	Prober *Prober
}
type Identity struct {
	ID, AppID, ReleaseID, Size, Updated                                               int64
	RepositoryID, ExternalReleaseID, ExternalID, Owner, Repository, Name, URL, Digest string
}

func (a Identity) Fingerprint() string {
	return Fingerprint(a.RepositoryID, a.ExternalReleaseID, a.ExternalID, a.Name, a.Size, a.Digest, a.Updated, a.URL)
}

const identitySQL = `SELECT a.id,r.app_id,r.id,a.size_bytes,a.upstream_updated_at,u.external_id,r.external_release_id,a.external_asset_id,u.owner,u.repository,a.filename,a.official_url,coalesce(a.sha256,'') FROM release_assets a JOIN releases r ON r.id=a.release_id JOIN app_upstreams u ON u.id=r.upstream_id`

func identity(ctx context.Context, tx *sql.Tx, id int64) (Identity, error) {
	var a Identity
	e := tx.QueryRowContext(ctx, identitySQL+" WHERE a.id=?", id).Scan(&a.ID, &a.AppID, &a.ReleaseID, &a.Size, &a.Updated, &a.RepositoryID, &a.ExternalReleaseID, &a.ExternalID, &a.Owner, &a.Repository, &a.Name, &a.URL, &a.Digest)
	return a, e
}
func (a Identity) Resource(p Provider) security.Resource {
	return security.Resource{Kind: "source", RepositoryID: a.RepositoryID, ReleaseID: a.ExternalReleaseID, AssetID: a.ExternalID, ProviderUID: p.UID, Fingerprint: a.Fingerprint(), ProviderFingerprint: security.ProviderFingerprint(p.Type, p.Host, p.Template)}
}

// EnsureAssetTx runs in a bounded sync/reconciliation transaction, never in a public GET.
func EnsureAssetTx(ctx context.Context, tx *sql.Tx, id int64) error {
	a, e := identity(ctx, tx, id)
	if e != nil {
		return e
	}
	providers, e := providersTx(ctx, tx)
	if e != nil {
		return e
	}
	for _, p := range providers {
		if p.Type == "mirror" || !p.Enabled || p.Approval != "approved" {
			continue
		}
		raw, ok := target(p, a, "")
		if !ok {
			continue
		}
		approved, enabled := "pending", false
		if p.Enabled && p.Approval == "approved" && (p.Type == "official" || a.Digest != "") {
			approved = "approved"
			enabled = true
		}
		if p.Type != "official" {
			var replaced bool
			if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM asset_sources WHERE asset_id=? AND provider_id=? AND asset_fingerprint<>?)", a.ID, p.ID, a.Fingerprint()).Scan(&replaced); e != nil {
				return e
			}
			if replaced {
				approved = "pending"
				enabled = false
			}
		}
		// An unchanged source keeps its explicit disable/revocation. Changed identities need a fresh binding.
		_, e = tx.ExecContext(ctx, `INSERT INTO asset_sources(asset_id,provider_id,url,enabled,approval_state,asset_fingerprint,provider_revision) VALUES(?,?,?,?,?,?,?) ON CONFLICT(asset_id,provider_id,url) DO UPDATE SET enabled=excluded.enabled,approval_state=excluded.approval_state,asset_fingerprint=excluded.asset_fingerprint,provider_revision=excluded.provider_revision,revision=asset_sources.revision+1,health_status='unknown',checked_at=NULL WHERE asset_sources.asset_fingerprint<>excluded.asset_fingerprint OR asset_sources.provider_revision<>excluded.provider_revision`, a.ID, p.ID, raw, enabled, approved, a.Fingerprint(), p.Revision)
		if e != nil {
			return e
		}
	}
	return security.MatchPendingTx(ctx, tx)
}
func (s *Service) Reconcile(ctx context.Context, after int64) (int64, error) {
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return after, e
	}
	defer tx.Rollback()
	_, e = tx.ExecContext(ctx, `INSERT INTO download_providers(name,resource_uid,type,host,enabled,approval_state,authorization_note) VALUES('GitHub 官方',?,'official','github.com',1,'approved','已验证的上游 Release Asset') ON CONFLICT(resource_uid) DO NOTHING`, OfficialUID)
	if e != nil {
		return after, e
	}
	rows, e := tx.QueryContext(ctx, "SELECT id FROM release_assets WHERE id>? ORDER BY id LIMIT 200", after)
	if e != nil {
		return after, e
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return after, e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return after, e
	}
	for _, id := range ids {
		if e = EnsureAssetTx(ctx, tx, id); e != nil {
			return after, e
		}
		after = id
	}
	if len(ids) == 0 {
		after = 0
	}
	return after, tx.Commit()
}
func (s *Service) Run(ctx context.Context, log *zap.Logger) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var after int64
	for {
		next, e := s.Reconcile(ctx, after)
		if e != nil {
			if ctx.Err() != nil {
				return
			}
			log.Error("download source reconciliation failed", zap.Error(e))
		} else {
			after = next
		}
		delay := time.Second
		if after == 0 {
			delay = time.Minute
		}
		ticker.Reset(delay)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type Source struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Health      string `json:"health_status"`
	Recommended bool   `json:"recommended"`
	Href        string `json:"href"`
}

const publicAsset = ` JOIN apps app ON app.id=r.app_id WHERE a.id=? AND app.visibility='published' AND app.approval_state='approved' AND r.visibility='published' AND r.upstream_state='active' AND r.sync_complete=1 AND u.upstream_state IN ('active','archived') AND a.visibility='published' AND a.upstream_state='active'`

func publicIdentity(ctx context.Context, tx *sql.Tx, id int64) (Identity, error) {
	var a Identity
	e := tx.QueryRowContext(ctx, identitySQL+publicAsset, id).Scan(&a.ID, &a.AppID, &a.ReleaseID, &a.Size, &a.Updated, &a.RepositoryID, &a.ExternalReleaseID, &a.ExternalID, &a.Owner, &a.Repository, &a.Name, &a.URL, &a.Digest)
	if errors.Is(e, sql.ErrNoRows) {
		return a, apperror.NotFound()
	}
	return a, e
}
func eligible(p Provider, enabled bool, approval, fp string, revision int64, a Identity, raw string) bool {
	expected, ok := target(p, a, raw)
	return ok && expected == raw && p.Enabled && p.Approval == "approved" && enabled && approval == "approved" && revision == p.Revision && fp == a.Fingerprint()
}
func SourcesTx(ctx context.Context, tx *sql.Tx, assetID int64) ([]Source, error) {
	out, err := SourcesForAssetsTx(ctx, tx, []int64{assetID})
	if err != nil {
		return nil, err
	}
	return out[assetID], nil
}

// SourcesForAssetsTx loads one bounded asset page in the caller's snapshot.
// Eligibility, fingerprint and provider checks are identical to a single asset.
func SourcesForAssetsTx(ctx context.Context, tx *sql.Tx, assetIDs []int64) (map[int64][]Source, error) {
	out := make(map[int64][]Source, len(assetIDs))
	if len(assetIDs) == 0 {
		return out, nil
	}
	args := make([]any, len(assetIDs))
	marks := make([]string, len(assetIDs))
	for i, id := range assetIDs {
		args[i] = id
		marks[i] = "?"
		out[id] = []Source{}
	}
	in := " IN (" + strings.Join(marks, ",") + ")"
	rows, e := tx.QueryContext(ctx, identitySQL+strings.Replace(publicAsset, "a.id=?", "a.id"+in, 1), args...)
	if e != nil {
		return nil, e
	}
	identities := make(map[int64]Identity, len(assetIDs))
	for rows.Next() {
		var a Identity
		if e = rows.Scan(&a.ID, &a.AppID, &a.ReleaseID, &a.Size, &a.Updated, &a.RepositoryID, &a.ExternalReleaseID, &a.ExternalID, &a.Owner, &a.Repository, &a.Name, &a.URL, &a.Digest); e != nil {
			rows.Close()
			return nil, e
		}
		identities[a.ID] = a
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if len(identities) != len(out) {
		return nil, apperror.NotFound()
	}
	rows, e = tx.QueryContext(ctx, `SELECT s.asset_id,s.id,s.url,s.enabled,s.approval_state,s.asset_fingerprint,s.provider_revision,s.health_status,p.id,p.name,p.resource_uid,p.type,p.host,coalesce(p.url_template,''),p.priority,p.enabled,p.approval_state,p.authorization_note,p.revision,p.health_status FROM asset_sources s JOIN download_providers p ON p.id=s.provider_id WHERE s.asset_id`+in+` ORDER BY s.asset_id,CASE p.type WHEN 'mirror' THEN 0 WHEN 'github_proxy' THEN 1 ELSE 2 END,p.priority DESC,s.id`, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var assetID int64
		var p Provider
		var item Source
		var raw, approval, fp string
		var enabled bool
		var revision int64
		if e = rows.Scan(&assetID, &item.ID, &raw, &enabled, &approval, &fp, &revision, &item.Health, &p.ID, &p.Name, &p.UID, &p.Type, &p.Host, &p.Template, &p.Priority, &p.Enabled, &p.Approval, &p.Note, &p.Revision, &p.Health); e != nil {
			return nil, e
		}
		a := identities[assetID]
		if !eligible(p, enabled, approval, fp, revision, a, raw) {
			continue
		}
		item.Name = p.Name
		item.Type = p.Type
		item.Recommended = p.Type != "official" && a.Digest != "" && p.Health == "healthy" && item.Health == "healthy"
		item.Href = href(assetID, item.ID)
		out[assetID] = append(out[assetID], item)
	}
	return out, rows.Err()
}
func (s *Service) Resolve(ctx context.Context, assetID, sourceID int64) (string, int64, error) {
	state, e := ops.CheckState(ctx, s.Config, s.DB)
	if e != nil || !state.ReplayComplete || !state.DownloadsEnabled {
		return "", 0, apperror.Unavailable("下载暂未开放，请稍后重试")
	}
	tx, e := s.DB.Read.BeginTx(ctx, nil)
	if e != nil {
		return "", 0, e
	}
	defer tx.Rollback()
	a, e := publicIdentity(ctx, tx, assetID)
	if e != nil {
		return "", 0, e
	}
	var p Provider
	var raw, approval, fp string
	var enabled bool
	var revision int64
	e = tx.QueryRowContext(ctx, `SELECT s.url,s.enabled,s.approval_state,s.asset_fingerprint,s.provider_revision,p.id,p.name,p.resource_uid,p.type,p.host,coalesce(p.url_template,''),p.priority,p.enabled,p.approval_state,p.authorization_note,p.revision,p.health_status FROM asset_sources s JOIN download_providers p ON p.id=s.provider_id WHERE s.id=? AND s.asset_id=?`, sourceID, assetID).Scan(&raw, &enabled, &approval, &fp, &revision, &p.ID, &p.Name, &p.UID, &p.Type, &p.Host, &p.Template, &p.Priority, &p.Enabled, &p.Approval, &p.Note, &p.Revision, &p.Health)
	if errors.Is(e, sql.ErrNoRows) {
		return "", 0, apperror.NotFound()
	}
	if e != nil {
		return "", 0, e
	}
	if !eligible(p, enabled, approval, fp, revision, a, raw) {
		return "", 0, apperror.Forbidden("该下载来源已停用或需要重新审核")
	}
	return raw, a.AppID, tx.Commit()
}
