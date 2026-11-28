package release

import (
	"context"
	"database/sql"
)

func RecommendTx(ctx context.Context, tx *sql.Tx, appID int64) error {
	if _, e := tx.ExecContext(ctx, `UPDATE release_assets SET recommended=0 WHERE (visibility<>'published' OR upstream_state<>'active' OR package_type IN ('checksum','signature','debug','source')) AND release_id IN (SELECT id FROM releases WHERE app_id=?)`, appID); e != nil {
		return e
	}
	if _, e := tx.ExecContext(ctx, `UPDATE apps SET preferred_release_override_id=NULL WHERE id=? AND preferred_release_override_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM releases r JOIN app_upstreams u ON u.id=r.upstream_id WHERE r.id=apps.preferred_release_override_id AND r.app_id=apps.id AND r.visibility='published' AND r.upstream_state='active' AND u.upstream_state IN ('active','archived'))`, appID); e != nil {
		return e
	}
	if _, e := tx.ExecContext(ctx, `UPDATE apps SET preferred_release_id=CASE WHEN preferred_release_override_id IS NOT NULL THEN (SELECT r.id FROM releases r JOIN app_upstreams u ON u.id=r.upstream_id WHERE r.id=apps.preferred_release_override_id AND r.app_id=apps.id AND r.visibility='published' AND r.upstream_state='active' AND r.sync_complete=1 AND u.upstream_state IN ('active','archived')) ELSE (SELECT r.id FROM releases r JOIN app_upstreams u ON u.id=r.upstream_id WHERE r.app_id=apps.id AND u.role='primary' AND u.upstream_state IN ('active','archived') AND r.prerelease=0 AND r.sync_complete=1 AND r.visibility='published' AND r.upstream_state='active' ORDER BY r.upstream_latest DESC,r.published_at DESC,r.id DESC LIMIT 1) END WHERE id=?`, appID); e != nil {
		return e
	}
	_, e := tx.ExecContext(ctx, `UPDATE release_assets SET recommended=CASE WHEN platform<>'unknown' AND architecture<>'unknown' AND package_type IN ('installer','portable') AND visibility='published' AND upstream_state='active' THEN 1 ELSE 0 END WHERE recommendation_manual=0 AND release_id IN (SELECT id FROM releases WHERE app_id=?)`, appID)
	return e
}
