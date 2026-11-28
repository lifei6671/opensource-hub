package catalog

import (
	"context"
	"database/sql"
	"errors"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/security"
	"github.com/lifei6671/opensource-hub/internal/upstream/github"
	"time"
)

func (s *Service) AttachUpstream(ctx context.Context, id, revision int64, raw string, actor int64) (App, error) {
	repo, err := s.GitHub.GetRepository(ctx, raw)
	if err != nil {
		return App{}, err
	}
	tx, err := s.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return App{}, err
	}
	defer tx.Rollback()
	before, err := load(ctx, tx, id)
	if err != nil {
		return App{}, err
	}
	if before.Revision != revision {
		return App{}, apperror.Conflict()
	}
	var ownerID int64
	err = tx.QueryRowContext(ctx, "SELECT app_id FROM app_upstreams WHERE provider='github' AND external_id=?", repo.ID).Scan(&ownerID)
	if err == nil {
		if ownerID != id {
			return App{}, apperror.Conflict()
		}
		if err = refreshUpstreamTx(ctx, tx, repo, actor); err != nil {
			return App{}, err
		}
		if err = tx.Commit(); err != nil {
			return App{}, err
		}
		return s.Get(ctx, id)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return App{}, err
	}
	state := "active"
	if repo.Archived {
		state = "archived"
	}
	role := "primary"
	if len(before.Upstreams) > 0 {
		role = "secondary"
	}
	now := time.Now().Unix()
	result, err := tx.ExecContext(ctx, "INSERT INTO app_upstreams(app_id,provider,external_id,owner,repository,repository_url,role,stars,upstream_state,next_sync_at) VALUES(?,'github',?,?,?,?,?,?,?,?)", id, repo.ID, repo.Owner, repo.Name, repo.URL, role, repo.Stars, state, now)
	if err != nil {
		return App{}, err
	}
	upstreamID, err := result.LastInsertId()
	if err != nil {
		return App{}, err
	}
	priority := github.Recent
	if github.Priority(ctx) >= github.History {
		priority = github.History
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO sync_jobs(upstream_id,kind,state,next_run_at,created_at,updated_at,priority) VALUES(?,'releases','pending',?,?,?,?)", upstreamID, now, now, now, priority); err != nil {
		return App{}, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE apps SET revision=revision+1,updated_at=? WHERE id=? AND revision=?", now, id, revision); err != nil {
		return App{}, err
	}
	if err = security.MatchPendingTx(ctx, tx); err != nil {
		return App{}, err
	}
	if err = Audit(ctx, tx, actor, "app.upstream.add", "app", id, before.Upstreams, repo); err != nil {
		return App{}, err
	}
	if err = tx.Commit(); err != nil {
		return App{}, err
	}
	return s.Get(ctx, id)
}

// A verified identity refresh touches only upstream-owned fields, never editorial revision.
func refreshUpstreamTx(ctx context.Context, tx *sql.Tx, repo github.Repository, actor int64) error {
	var id int64
	var before github.Repository
	var state string
	if err := tx.QueryRowContext(ctx, "SELECT id,external_id,owner,repository,repository_url,stars,upstream_state FROM app_upstreams WHERE provider='github' AND external_id=?", repo.ID).Scan(&id, &before.ID, &before.Owner, &before.Name, &before.URL, &before.Stars, &state); err != nil {
		return err
	}
	before.Archived = state == "archived"
	newState := "active"
	if repo.Archived {
		newState = "archived"
	}
	if state == "withdrawn" {
		newState = state
	}
	if _, err := tx.ExecContext(ctx, "UPDATE app_upstreams SET owner=?,repository=?,repository_url=?,stars=?,upstream_state=? WHERE id=?", repo.Owner, repo.Name, repo.URL, repo.Stars, newState, id); err != nil {
		return err
	}
	return Audit(ctx, tx, actor, "upstream.refresh", "upstream", id, before, repo)
}
