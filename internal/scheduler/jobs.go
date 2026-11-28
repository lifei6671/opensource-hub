package scheduler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/upstream/github"
	"go.uber.org/zap"
)

var ErrLease = errors.New("synchronization lease lost")

type Service struct {
	DB     *database.DB
	GitHub *github.Client
	Log    *zap.Logger
	Now    func() time.Time
	wake   chan struct{}
}

func New(db *database.DB, client *github.Client, log *zap.Logger) *Service {
	return &Service{DB: db, GitHub: client, Log: log, Now: time.Now, wake: make(chan struct{}, 1)}
}

type Job struct {
	ID              int64      `json:"id"`
	UpstreamID      int64      `json:"upstream_id"`
	Kind            string     `json:"kind"`
	State           string     `json:"state"`
	Attempt         int        `json:"attempt"`
	Priority        int        `json:"priority"`
	NextRunAt       time.Time  `json:"next_run_at"`
	LeaseUntil      *time.Time `json:"lease_until"`
	LastError       string     `json:"last_error"`
	Requests        int64      `json:"request_count"`
	NotModified     int64      `json:"not_modified_count"`
	token, progress string
}
type Progress struct {
	Scan               string `json:"scan"`
	Phase              string `json:"phase"`
	Page               string `json:"page"`
	Owner              string `json:"owner"`
	Repo               string `json:"repo"`
	RepositoryID       string `json:"repository_id"`
	AppID              int64  `json:"app_id"`
	Full               bool   `json:"full"`
	Latest             string `json:"latest"`
	ReleaseID          string `json:"release_id"`
	AfterRelease       string `json:"after_release"`
	AfterAsset         string `json:"after_asset"`
	LocalReleaseID     int64  `json:"local_release_id"`
	MissingAfter       int64  `json:"missing_after"`
	Changed            bool   `json:"changed"`
	InitialPreferredID *int64 `json:"initial_preferred_id"`
}

func (s *Service) now() time.Time { return s.Now().UTC() }
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
func (s *Service) Enqueue(ctx context.Context, appID, revision, actor int64) ([]int64, error) {
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var rev int64
	if e = tx.QueryRowContext(ctx, "SELECT revision FROM apps WHERE id=?", appID).Scan(&rev); errors.Is(e, sql.ErrNoRows) {
		return nil, apperror.NotFound()
	} else if e != nil {
		return nil, e
	}
	if rev != revision {
		return nil, apperror.Conflict()
	}
	rows, e := tx.QueryContext(ctx, "SELECT id FROM app_upstreams WHERE app_id=? AND sync_enabled=1 AND upstream_state<>'withdrawn'", appID)
	if e != nil {
		return nil, e
	}
	var upstreams []int64
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, e
		}
		upstreams = append(upstreams, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if len(upstreams) == 0 {
		return nil, apperror.Invalid("没有可同步的上游仓库")
	}
	ids := []int64{}
	now := s.now().Unix()
	for _, id := range upstreams {
		_, e = tx.ExecContext(ctx, `INSERT INTO sync_jobs(upstream_id,kind,state,next_run_at,created_at,updated_at,priority) VALUES(?,'releases','pending',?,?,?,0) ON CONFLICT DO NOTHING`, id, now, now, now)
		if e != nil {
			return nil, e
		}
		var jobID int64
		if e = tx.QueryRowContext(ctx, "SELECT id FROM sync_jobs WHERE upstream_id=? AND kind='releases' AND state IN ('pending','running','retry_wait')", id).Scan(&jobID); e != nil {
			return nil, e
		}
		if _, e = tx.ExecContext(ctx, `UPDATE sync_jobs SET priority=0,progress_json=CASE WHEN progress_json='{}' THEN '{"full":true}' ELSE progress_json END,next_run_at=CASE WHEN state='pending' THEN ? ELSE next_run_at END WHERE id=?`, now, jobID); e != nil {
			return nil, e
		}
		ids = append(ids, jobID)
	}
	if e = database.Audit(ctx, tx, actor, "sync.request", "app", appID, nil, map[string]any{"job_ids": ids}); e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	s.Wake()
	return ids, nil
}
func (s *Service) Schedule(ctx context.Context) error {
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	now := s.now().Unix()
	if _, e = tx.ExecContext(ctx, `UPDATE sync_jobs SET state=CASE WHEN attempt+1>=5 THEN 'failed' ELSE 'retry_wait' END,attempt=attempt+1,next_run_at=?,lease_until=NULL,lease_token=NULL,last_error='任务租约到期，已回收',updated_at=? WHERE state='running' AND lease_until<=?`, now, now, now); e != nil {
		return e
	}
	for _, kind := range []string{"releases", "repository"} {
		due := "min(next_sync_at,next_full_scan_at)<=?"
		if kind == "repository" {
			due = "coalesce(metadata_checked_at,0)<=?"
		}
		cutoff := now
		if kind == "repository" {
			cutoff -= 86400
		}
		query := `INSERT INTO sync_jobs(upstream_id,kind,state,next_run_at,created_at,updated_at,priority) SELECT id,?,'pending',?,?,?,CASE WHEN next_full_scan_at<=? THEN 30 WHEN EXISTS(SELECT 1 FROM releases r WHERE r.upstream_id=app_upstreams.id AND r.published_at>=?) THEN 10 ELSE 20 END FROM app_upstreams WHERE sync_enabled=1 AND upstream_state<>'withdrawn' AND ` + due + ` AND NOT EXISTS(SELECT 1 FROM sync_jobs j WHERE j.upstream_id=app_upstreams.id AND j.kind=? AND j.state IN ('pending','running','retry_wait')) AND NOT EXISTS(SELECT 1 FROM sync_jobs j WHERE j.upstream_id=app_upstreams.id AND j.kind=? AND j.state='failed' AND j.updated_at>?)`
		if kind == "repository" {
			query += " AND NOT EXISTS(SELECT 1 FROM sync_jobs j WHERE j.upstream_id=app_upstreams.id AND j.kind='releases' AND j.state IN ('pending','running','retry_wait'))"
		}
		if _, e = tx.ExecContext(ctx, query, kind, now, now, now, now, now-86400, cutoff, kind, kind, now-3600); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM sync_logs WHERE created_at<?", now-30*86400); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM sync_jobs WHERE state IN ('success','failed') AND updated_at<?", now-30*86400); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Service) claim(ctx context.Context) (Job, error) {
	var j Job
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return j, e
	}
	defer tx.Rollback()
	now := s.now().Unix()
	var next int64
	e = tx.QueryRowContext(ctx, `SELECT j.id,j.upstream_id,j.kind,j.state,j.attempt,j.priority,j.next_run_at,j.progress_json FROM sync_jobs j JOIN app_upstreams u ON u.id=j.upstream_id WHERE j.state IN ('pending','retry_wait') AND j.next_run_at<=? AND u.sync_enabled=1 AND u.upstream_state<>'withdrawn' ORDER BY j.priority-min(40,(?-j.created_at)/60),j.created_at,j.id LIMIT 1`, now, now).Scan(&j.ID, &j.UpstreamID, &j.Kind, &j.State, &j.Attempt, &j.Priority, &next, &j.progress)
	if e != nil {
		return j, e
	}
	j.token = uuid.NewString()
	if _, e = tx.ExecContext(ctx, "UPDATE sync_jobs SET state='running',lease_token=?,lease_until=?,updated_at=? WHERE id=?", j.token, now+90, now, j.ID); e != nil {
		return j, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE app_upstreams SET sync_status='running' WHERE id=?", j.UpstreamID); e != nil {
		return j, e
	}
	j.State = "running"
	j.NextRunAt = time.Unix(next, 0).UTC()
	return j, tx.Commit()
}
func (s *Service) write(ctx context.Context, j Job, p *Progress, fn func(*sql.Tx) error) error {
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var n int
	now := s.now().Unix()
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM sync_jobs WHERE id=? AND state='running' AND lease_token=? AND lease_until>?", j.ID, j.token, now).Scan(&n); e != nil {
		return e
	}
	if n != 1 {
		return ErrLease
	}
	if fn != nil {
		if e = fn(tx); e != nil {
			return e
		}
	}
	if p != nil {
		b, e := json.Marshal(p)
		if e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE sync_jobs SET progress_json=?,lease_until=CASE WHEN state='running' THEN ? ELSE NULL END,updated_at=? WHERE id=? AND lease_token=?", string(b), now+90, now, j.ID, j.token); e != nil {
			return e
		}
	}
	return tx.Commit()
}
func (s *Service) fail(ctx context.Context, j Job, cause error) error {
	if errors.Is(cause, ErrLease) {
		return cause
	}
	now := s.now()
	delay := []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute, 30 * time.Minute}[min(j.Attempt, 4)] + time.Duration(rand.IntN(10))*time.Second
	state := "retry_wait"
	attempt := j.Attempt + 1
	retry := now.Add(delay)
	var request *github.RequestError
	if errors.As(cause, &request) && request.Status == 429 {
		attempt = j.Attempt
		retry = maxTime(now.Add(time.Second), request.RetryAt)
	} else if attempt >= 5 {
		state = "failed"
	}
	message := cause.Error()
	if len(message) > 1000 {
		message = message[:1000]
	}
	return s.write(ctx, j, nil, func(tx *sql.Tx) error {
		if _, e := tx.ExecContext(ctx, "UPDATE sync_jobs SET state=?,attempt=?,next_run_at=?,lease_token=NULL,lease_until=NULL,last_error=?,updated_at=? WHERE id=?", state, attempt, retry.Unix(), message, now.Unix(), j.ID); e != nil {
			return e
		}
		if _, e := tx.ExecContext(ctx, "UPDATE app_upstreams SET sync_status='failed' WHERE id=?", j.UpstreamID); e != nil {
			return e
		}
		_, e := tx.ExecContext(ctx, "INSERT INTO sync_logs(job_id,outcome,message,created_at) VALUES(?,?,?,?)", j.ID, state, message, now.Unix())
		return e
	})
}
func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
func (s *Service) ProcessOne(ctx context.Context) (bool, error) {
	j, e := s.claim(ctx)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	var p Progress
	if e = json.Unmarshal([]byte(j.progress), &p); e != nil {
		return true, s.fail(ctx, j, e)
	}
	for range 8 {
		stepCtx, cancel := context.WithTimeout(github.WithPriority(ctx, j.Priority), 25*time.Second)
		done, err := s.step(stepCtx, j, &p)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return true, ctx.Err()
			}
			return true, s.fail(ctx, j, err)
		}
		if done {
			return true, nil
		}
	}
	e = s.write(ctx, j, &p, func(tx *sql.Tx) error {
		_, e := tx.ExecContext(ctx, "UPDATE sync_jobs SET state='pending',lease_token=NULL,lease_until=NULL WHERE id=?", j.ID)
		return e
	})
	return true, e
}
func (s *Service) Run(ctx context.Context) {
	nextSchedule := time.Time{}
	for {
		if ctx.Err() != nil {
			return
		}
		if !s.now().Before(nextSchedule) {
			if e := s.Schedule(ctx); e != nil && ctx.Err() == nil {
				s.Log.Error("sync scheduling failed", zap.Error(e))
			}
			nextSchedule = s.now().Add(time.Minute)
		}
		worked, e := s.ProcessOne(ctx)
		if e != nil && ctx.Err() == nil {
			s.Log.Error("sync worker failed", zap.Error(e))
		}
		if worked {
			continue
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-s.wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}
func jitter(id int64, window time.Duration) time.Duration {
	h := fnv.New64a()
	fmt.Fprint(h, id)
	return time.Duration(h.Sum64() % uint64(max(window, time.Second)))
}
