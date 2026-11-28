package scheduler

import (
	"context"
	"math"
	"time"
)

func (s *Service) Jobs(ctx context.Context, page, size int) ([]Job, int, error) {
	var total int
	if e := s.DB.Read.QueryRowContext(ctx, "SELECT count(*) FROM sync_jobs").Scan(&total); e != nil {
		return nil, 0, e
	}
	rows, e := s.DB.Read.QueryContext(ctx, "SELECT id,upstream_id,kind,state,attempt,priority,next_run_at,lease_until,last_error,request_count,not_modified_count FROM sync_jobs ORDER BY id DESC LIMIT ? OFFSET ?", size, (page-1)*size)
	if e != nil {
		return nil, 0, e
	}
	defer rows.Close()
	list := []Job{}
	for rows.Next() {
		var j Job
		var next int64
		var lease *int64
		if e = rows.Scan(&j.ID, &j.UpstreamID, &j.Kind, &j.State, &j.Attempt, &j.Priority, &next, &lease, &j.LastError, &j.Requests, &j.NotModified); e != nil {
			return nil, 0, e
		}
		j.NextRunAt = time.Unix(next, 0).UTC()
		if lease != nil {
			v := time.Unix(*lease, 0).UTC()
			j.LeaseUntil = &v
		}
		list = append(list, j)
	}
	return list, total, rows.Err()
}

type QueueState struct {
	Pending              int     `json:"pending"`
	Running              int     `json:"running"`
	RetryWait            int     `json:"retry_wait"`
	Failed               int     `json:"failed"`
	EstimatedSeconds     int64   `json:"estimated_seconds"`
	SampleRequestsPerJob float64 `json:"sample_requests_per_job"`
}

func (s *Service) Queue(ctx context.Context) (QueueState, error) {
	var q QueueState
	var releases, metadata int
	var earliest *int64
	e := s.DB.Read.QueryRowContext(ctx, `SELECT coalesce(sum(state='pending'),0),coalesce(sum(state='running'),0),coalesce(sum(state='retry_wait'),0),coalesce(sum(state='failed'),0),coalesce(sum(state IN ('pending','running','retry_wait') AND kind='releases'),0),coalesce(sum(state IN ('pending','running','retry_wait') AND kind='repository'),0),min(CASE WHEN state IN ('pending','retry_wait') THEN next_run_at END) FROM sync_jobs`).Scan(&q.Pending, &q.Running, &q.RetryWait, &q.Failed, &releases, &metadata, &earliest)
	if e != nil {
		return q, e
	}
	if e = s.DB.Read.QueryRowContext(ctx, "SELECT coalesce(avg(request_count),4) FROM (SELECT request_count FROM sync_jobs WHERE kind='releases' AND state='success' AND request_count>0 ORDER BY id DESC LIMIT 30)").Scan(&q.SampleRequestsPerJob); e != nil {
		return q, e
	}
	if releases+metadata > 0 {
		q.EstimatedSeconds = int64(math.Ceil((float64(releases)*q.SampleRequestsPerJob + float64(metadata)) / s.GitHub.RequestsPerSecond()))
		wait := s.GitHub.Metrics().BlockedUntil.Sub(s.now())
		if earliest != nil {
			wait = max(wait, time.Unix(*earliest, 0).Sub(s.now()))
		}
		if wait > 0 {
			q.EstimatedSeconds += int64(wait.Seconds())
		}
	}
	return q, nil
}
