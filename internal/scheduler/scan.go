package scheduler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/security"
	"github.com/lifei6671/opensource-hub/internal/upstream/github"
)

func (s *Service) fetch(ctx context.Context, j Job, key string, fullCollection bool) (github.Page, error) {
	var cache github.Page
	err := s.DB.Read.QueryRowContext(ctx, "SELECT body,etag,last_modified,next_key FROM sync_http_cache WHERE upstream_id=? AND request_key=?", j.UpstreamID, key).Scan(&cache.Body, &cache.ETag, &cache.LastModified, &cache.Next)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return cache, err
	}
	// Complete collection scans must refresh pagination links, including a newly added tail page.
	// A 304 body alone cannot prove that a cached terminal page is still terminal.
	etag, modified := cache.ETag, cache.LastModified
	if len(cache.Body) == 0 {
		etag = ""
		modified = ""
	}
	if fullCollection {
		etag = ""
		modified = ""
	}
	page, err := s.GitHub.Fetch(ctx, key, etag, modified)
	if page.Requests > 0 && ctx.Err() == nil {
		if e := s.write(ctx, j, nil, func(tx *sql.Tx) error {
			_, e := tx.ExecContext(ctx, "UPDATE sync_jobs SET request_count=request_count+?,not_modified_count=not_modified_count+? WHERE id=?", page.Requests, page.NotModified, j.ID)
			return e
		}); e != nil {
			return page, e
		}
	}
	if err != nil {
		return page, err
	}
	if page.NotModified {
		if fullCollection {
			return page, fmt.Errorf("unexpected304 for an unconditional full collection scan")
		}
		if cache.Body == nil {
			return page, fmt.Errorf("304 has no matching committed cache")
		}
		cache.NotModified = true
		return cache, nil
	}
	return page, nil
}
func (s *Service) cache(ctx context.Context, tx *sql.Tx, j Job, key string, page github.Page) error {
	_, e := tx.ExecContext(ctx, `INSERT INTO sync_http_cache(upstream_id,request_key,etag,last_modified,checked_at,body,next_key) VALUES(?,?,?,?,?,?,?) ON CONFLICT(upstream_id,request_key) DO UPDATE SET etag=excluded.etag,last_modified=excluded.last_modified,checked_at=excluded.checked_at,body=excluded.body,next_key=excluded.next_key`, j.UpstreamID, key, page.ETag, page.LastModified, s.now().Unix(), page.Body, page.Next)
	return e
}
func base(p *Progress) string {
	return "/repositories/" + p.RepositoryID
}
func (s *Service) step(ctx context.Context, j Job, p *Progress) (bool, error) {
	if p.Scan == "" {
		var next int64
		if e := s.DB.Read.QueryRowContext(ctx, "SELECT u.app_id,u.external_id,u.owner,u.repository,u.next_full_scan_at,a.preferred_release_id FROM app_upstreams u JOIN apps a ON a.id=u.app_id WHERE u.id=?", j.UpstreamID).Scan(&p.AppID, &p.RepositoryID, &p.Owner, &p.Repo, &next, &p.InitialPreferredID); e != nil {
			return false, e
		}
		p.Scan = uuid.NewString()
		p.Full = p.Full || next <= s.now().Unix()
		p.Phase = "repository"
		return false, s.write(ctx, j, p, nil)
	}
	// Resume named-route checkpoints through the already verified repository ID.
	// GitHub emits numeric collection URLs in Link even for named-route requests.
	legacy := "/repos/" + url.PathEscape(p.Owner) + "/" + url.PathEscape(p.Repo)
	if strings.HasPrefix(p.Page, legacy+"/releases") {
		p.Page = base(p) + strings.TrimPrefix(p.Page, legacy)
	}
	switch p.Phase {
	case "repository":
		key := "/repositories/" + p.RepositoryID
		page, e := s.fetch(ctx, j, key, false)
		if e != nil {
			var response *github.RequestError
			if errors.As(e, &response) && response.Status == 404 {
				return s.repositoryMissing(ctx, j, p, e)
			}
			return false, e
		}
		var flags struct {
			ID      github.ID `json:"id"`
			Private bool      `json:"private"`
		}
		if e = json.Unmarshal(page.Body, &flags); e != nil {
			return false, e
		}
		if string(flags.ID) != p.RepositoryID {
			return false, fmt.Errorf("repository identity changed")
		}
		if flags.Private {
			return s.repositoryWithdraw(ctx, j, p, "已验证仓库转为私有")
		}
		repo, e := github.DecodeRepository(page.Body)
		if e != nil {
			return false, e
		}
		if repo.ID != p.RepositoryID {
			return false, fmt.Errorf("repository identity changed")
		}
		p.Owner = repo.Owner
		p.Repo = repo.Name
		p.Phase = "latest"
		if j.Kind == "repository" {
			p.Phase = "finish_repository"
		}
		return false, s.write(ctx, j, p, func(tx *sql.Tx) error {
			state := "active"
			if repo.Archived {
				state = "archived"
			}
			if _, e := tx.ExecContext(ctx, "UPDATE app_upstreams SET owner=?,repository=?,repository_url=?,stars=?,upstream_state=CASE WHEN upstream_state='withdrawn' THEN upstream_state ELSE ? END,metadata_checked_at=?,unavailable_since=NULL,unavailable_count=0 WHERE id=?", repo.Owner, repo.Name, repo.URL, repo.Stars, state, s.now().Unix(), j.UpstreamID); e != nil {
				return e
			}
			return s.cache(ctx, tx, j, key, page)
		})
	case "latest":
		key := base(p) + "/releases/latest"
		page, e := s.fetch(ctx, j, key, false)
		var response *github.RequestError
		if e != nil && !(errors.As(e, &response) && response.Status == 404) {
			return false, e
		}
		p.Latest = ""
		if e == nil {
			var r github.Release
			if e = json.Unmarshal(page.Body, &r); e != nil || r.ID == "" || r.Draft || r.Prerelease {
				return false, fmt.Errorf("invalid latest release")
			}
			p.Latest = string(r.ID)
		}
		p.Phase = "releases"
		p.Page = base(p) + "/releases?per_page=20&page=1"
		return false, s.write(ctx, j, p, func(tx *sql.Tx) error {
			if page.Body != nil {
				if _, err := tx.ExecContext(ctx, "UPDATE releases SET upstream_latest=CASE WHEN external_release_id=? THEN 1 ELSE 0 END WHERE upstream_id=?", p.Latest, j.UpstreamID); err != nil {
					return err
				}
				return s.cache(ctx, tx, j, key, page)
			}
			return nil
		})
	case "releases":
		key := p.Page
		page, e := s.fetch(ctx, j, key, p.Full)
		if e != nil {
			return false, e
		}
		list, e := github.DecodeReleases(page.Body)
		if e != nil {
			return false, e
		}
		p.Page = page.Next
		if !p.Full {
			p.Page = ""
		}
		if p.Page == "" {
			p.Phase = "assets"
		}
		return false, s.write(ctx, j, p, func(tx *sql.Tx) error {
			for _, r := range list {
				if r.Draft {
					continue
				}
				b, e := json.Marshal(r)
				if e != nil {
					return e
				}
				if _, e = tx.ExecContext(ctx, "INSERT INTO sync_stage(job_id,kind,external_id,payload_json) VALUES(?,'release',?,?) ON CONFLICT DO UPDATE SET payload_json=excluded.payload_json", j.ID, string(r.ID), string(b)); e != nil {
					return e
				}
			}
			return s.cache(ctx, tx, j, key, page)
		})
	case "assets":
		if p.ReleaseID == "" {
			e := s.DB.Read.QueryRowContext(ctx, "SELECT external_id FROM sync_stage WHERE job_id=? AND kind='release' AND external_id>? ORDER BY external_id LIMIT 1", j.ID, p.AfterRelease).Scan(&p.ReleaseID)
			if errors.Is(e, sql.ErrNoRows) {
				p.Phase = "finish"
				return false, s.write(ctx, j, p, nil)
			}
			if e != nil {
				return false, e
			}
			p.Page = base(p) + "/releases/" + p.ReleaseID + "/assets?per_page=100&page=1"
			return false, s.write(ctx, j, p, nil)
		}
		key := p.Page
		page, e := s.fetch(ctx, j, key, true)
		if e != nil {
			return false, e
		}
		list, e := github.DecodeAssets(page.Body, p.Owner, p.Repo)
		if e != nil {
			return false, e
		}
		p.Page = page.Next
		if p.Page == "" {
			p.Phase = "begin_apply"
		}
		return false, s.write(ctx, j, p, func(tx *sql.Tx) error {
			for _, a := range list {
				if a.State != "uploaded" {
					continue
				}
				b, e := json.Marshal(a)
				if e != nil {
					return e
				}
				if _, e = tx.ExecContext(ctx, "INSERT INTO sync_stage(job_id,kind,external_id,parent_id,payload_json) VALUES(?,'asset',?,?,?) ON CONFLICT DO UPDATE SET parent_id=excluded.parent_id,payload_json=excluded.payload_json", j.ID, string(a.ID), p.ReleaseID, string(b)); e != nil {
					return e
				}
			}
			return s.cache(ctx, tx, j, key, page)
		})
	case "begin_apply":
		return false, s.beginApply(ctx, j, p)
	case "apply_assets":
		return false, s.applyAssets(ctx, j, p)
	case "missing_assets":
		return false, s.write(ctx, j, p, func(tx *sql.Tx) error {
			done, e := s.missingBatch(ctx, tx, j, p, p.LocalReleaseID)
			if e != nil {
				return e
			}
			if done {
				if _, e = tx.ExecContext(ctx, "UPDATE releases SET sync_complete=1 WHERE id=?", p.LocalReleaseID); e != nil {
					return e
				}
				if e = s.recommend(ctx, tx, p.AppID); e != nil {
					return e
				}
				p.AfterRelease = p.ReleaseID
				p.ReleaseID = ""
				p.AfterAsset = ""
				p.LocalReleaseID = 0
				p.Phase = "assets"
			}
			return nil
		})
	case "finish":
		if p.Full {
			p.Phase = "missing_releases"
			p.MissingAfter = 0
			return false, s.write(ctx, j, p, nil)
		}
		return true, s.finish(ctx, j, p)
	case "missing_releases":
		return false, s.write(ctx, j, p, func(tx *sql.Tx) error {
			done, e := s.missingBatch(ctx, tx, j, p, 0)
			if done {
				p.Phase = "complete"
			}
			return e
		})
	case "complete", "finish_repository":
		return true, s.finish(ctx, j, p)
	default:
		return false, fmt.Errorf("invalid persisted synchronization phase")
	}
}
func (s *Service) repositoryMissing(ctx context.Context, j Job, p *Progress, cause error) (bool, error) {
	var count int
	var since sql.NullInt64
	if e := s.DB.Read.QueryRowContext(ctx, "SELECT unavailable_count,unavailable_since FROM app_upstreams WHERE id=?", j.UpstreamID).Scan(&count, &since); e != nil {
		return false, e
	}
	if count > 0 && since.Valid && s.now().Unix()-since.Int64 >= 300 {
		return s.repositoryWithdraw(ctx, j, p, "仓库连续两次独立核对不可访问，间隔至少5分钟")
	}
	if e := s.write(ctx, j, p, func(tx *sql.Tx) error {
		_, e := tx.ExecContext(ctx, "UPDATE app_upstreams SET unavailable_count=unavailable_count+1,unavailable_since=coalesce(unavailable_since,?) WHERE id=?", s.now().Unix(), j.UpstreamID)
		return e
	}); e != nil {
		return false, e
	}
	return false, cause
}
func (s *Service) repositoryWithdraw(ctx context.Context, j Job, p *Progress, reason string) (bool, error) {
	return true, s.write(ctx, j, nil, func(tx *sql.Tx) error {
		event := security.NewEvent(security.Resource{Kind: "upstream", RepositoryID: p.RepositoryID}, "withdraw", reason)
		if e := security.RestrictTx(ctx, tx, event); e != nil {
			return e
		}
		if _, e := tx.ExecContext(ctx, "UPDATE sync_jobs SET state='failed',last_error=?,lease_token=NULL,lease_until=NULL,updated_at=? WHERE id=?", reason, s.now().Unix(), j.ID); e != nil {
			return e
		}
		_, e := tx.ExecContext(ctx, "UPDATE app_upstreams SET sync_status='failed' WHERE id=?", j.UpstreamID)
		return e
	})
}
func (s *Service) finish(ctx context.Context, j Job, p *Progress) error {
	return s.write(ctx, j, nil, func(tx *sql.Tx) error {
		if j.Kind == "releases" {
			var before, after sql.NullInt64
			if p.InitialPreferredID != nil {
				before = sql.NullInt64{Int64: *p.InitialPreferredID, Valid: true}
			}
			if e := s.recommend(ctx, tx, p.AppID); e != nil {
				return e
			}
			if e := tx.QueryRowContext(ctx, "SELECT preferred_release_id FROM apps WHERE id=?", p.AppID).Scan(&after); e != nil {
				return e
			}
			if p.Changed || before != after {
				if _, e := tx.ExecContext(ctx, "UPDATE apps SET updated_at=? WHERE id=?", s.now().Unix(), p.AppID); e != nil {
					return e
				}
			}
		}
		now := s.now()
		if j.Kind == "releases" {
			var archived string
			var featured int
			var published sql.NullInt64
			if e := tx.QueryRowContext(ctx, "SELECT u.upstream_state,a.featured,(SELECT max(published_at) FROM releases WHERE upstream_id=u.id AND sync_complete=1) FROM app_upstreams u JOIN apps a ON a.id=u.app_id WHERE u.id=?", j.UpstreamID).Scan(&archived, &featured, &published); e != nil {
				return e
			}
			interval := 6 * time.Hour
			if featured == 1 {
				interval = time.Hour
			}
			if published.Valid && published.Int64 < now.Add(-90*24*time.Hour).Unix() {
				interval = 24 * time.Hour
			}
			if published.Valid && published.Int64 < now.Add(-365*24*time.Hour).Unix() {
				interval = 72 * time.Hour
			}
			if archived == "archived" {
				interval = 7 * 24 * time.Hour
			}
			fullNext := int64(0)
			if p.Full {
				fullNext = now.Add(6*24*time.Hour + jitter(j.UpstreamID, 24*time.Hour)).Unix()
			}
			var missing int
			if e := tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM releases WHERE upstream_id=? AND missing_count>0 AND upstream_state<>'withdrawn')+(SELECT count(*) FROM release_assets a JOIN releases r ON r.id=a.release_id WHERE r.upstream_id=? AND a.missing_count>0 AND a.upstream_state<>'withdrawn')", j.UpstreamID, j.UpstreamID).Scan(&missing); e != nil {
				return e
			}
			if missing > 0 {
				interval = 5 * time.Minute
				fullNext = now.Add(interval).Unix()
			}
			if _, e := tx.ExecContext(ctx, "UPDATE app_upstreams SET sync_status='success',last_success_at=?,next_sync_at=?,next_full_scan_at=CASE WHEN ?>0 THEN ? ELSE next_full_scan_at END WHERE id=?", now.Unix(), now.Add(interval+jitter(j.UpstreamID, interval/10)).Unix(), fullNext, fullNext, j.UpstreamID); e != nil {
				return e
			}
		} else {
			if _, e := tx.ExecContext(ctx, "UPDATE app_upstreams SET sync_status='success' WHERE id=?", j.UpstreamID); e != nil {
				return e
			}
		}
		if _, e := tx.ExecContext(ctx, "UPDATE sync_jobs SET state='success',lease_token=NULL,lease_until=NULL,last_error='',updated_at=? WHERE id=?", now.Unix(), j.ID); e != nil {
			return e
		}
		if _, e := tx.ExecContext(ctx, "DELETE FROM sync_stage WHERE job_id=?", j.ID); e != nil {
			return e
		}
		_, e := tx.ExecContext(ctx, "INSERT INTO sync_logs(job_id,outcome,message,created_at) VALUES(?,'success',?,?)", j.ID, fmt.Sprintf("scan=%s full=%t", p.Scan, p.Full), now.Unix())
		return e
	})
}
