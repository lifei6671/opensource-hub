package scheduler

import (
	"fmt"
	"testing"
	"time"
)

func TestFullScanRefreshesTerminalLinkAndLegacyCacheDoesNotSendValidator(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.failPage = true
	id := f.enqueue(t)
	j, e := f.s.claim(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.DB.Write.Exec("INSERT INTO sync_http_cache(upstream_id,request_key,etag,checked_at) VALUES(1,'/repos/o/r',?,0)", `"1-/repos/o/r"`); e != nil {
		t.Fatal(e)
	}
	page, e := f.s.fetch(t.Context(), j, "/repos/o/r", false)
	if e != nil || page.NotModified {
		t.Fatal("legacy cache without body sent conditional validator", e)
	}
	key := "/repos/o/r/releases?per_page=20&page=1"
	etag := fmt.Sprintf(`"1-%s"`, key)
	if _, e = f.s.DB.Write.Exec("INSERT INTO sync_http_cache(upstream_id,request_key,etag,checked_at,body,next_key) VALUES(1,?,?,0,?,'')", key, etag, []byte(`[{"id":100,"tag_name":"release-name","name":"First","published_at":"2026-01-02T00:00:00Z"}]`)); e != nil {
		t.Fatal(e)
	}
	page, e = f.s.fetch(t.Context(), j, key, true)
	if e != nil || page.NotModified || page.Next == "" {
		t.Fatal("full scan reused stale terminal link", page.Next, e)
	}
	_ = id
}
func TestUnchangedSynchronizationKeepsTimestampAndAccountsActualRequests(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.drive(t, f.enqueue(t))
	var before, after, revision int64
	if e := f.s.DB.Read.QueryRow("SELECT updated_at FROM apps WHERE id=1").Scan(&before); e != nil {
		t.Fatal(e)
	}
	f.now = f.now.Add(time.Hour)
	f.drive(t, f.enqueue(t))
	if e := f.s.DB.Read.QueryRow("SELECT updated_at,revision FROM apps WHERE id=1").Scan(&after, &revision); e != nil || before != after || revision != 1 {
		t.Fatal("unchanged polling changed editorial state", before, after, revision, e)
	}
	var requests, notModified int64
	if e := f.s.DB.Read.QueryRow("SELECT sum(request_count),sum(not_modified_count) FROM sync_jobs").Scan(&requests, &notModified); e != nil || requests != int64(f.s.GitHub.Metrics().Requests) || notModified == 0 {
		t.Fatal("job accounting diverged from shared HTTP calls", requests, notModified, e)
	}
	q, e := f.s.Queue(t.Context())
	if e != nil || q.Pending != 0 || q.EstimatedSeconds != 0 || q.SampleRequestsPerJob <= 0 {
		t.Fatal("queue estimate", q, e)
	}
}
func TestSchedulingPrioritiesAndThirtyDayCleanup(t *testing.T) {
	t.Parallel()
	f := setup(t)
	now := f.now.Unix()
	if _, e := f.s.DB.Write.Exec("UPDATE app_upstreams SET metadata_checked_at=?,next_full_scan_at=?; INSERT INTO releases(app_id,upstream_id,external_release_id,tag_name,published_at,synced_at) VALUES(1,1,'1','recent',?,0)", now, now+86400, now); e != nil {
		t.Fatal(e)
	}
	if e := f.s.Schedule(t.Context()); e != nil {
		t.Fatal(e)
	}
	var id int64
	var priority int
	if e := f.s.DB.Read.QueryRow("SELECT id,priority FROM sync_jobs").Scan(&id, &priority); e != nil || priority != 10 {
		t.Fatal("recent-release priority", priority, e)
	}
	if _, e := f.s.DB.Write.Exec("INSERT INTO sync_stage(job_id,kind,external_id,payload_json) VALUES(?,'release','1','{}'); INSERT INTO sync_logs(job_id,outcome,message,created_at) VALUES(?,'success','old',0); UPDATE sync_jobs SET state='success',updated_at=? WHERE id=?", id, id, now-31*86400, id); e != nil {
		t.Fatal(e)
	}
	if e := f.s.Schedule(t.Context()); e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"sync_stage", "sync_logs"} {
		var n int
		if e := f.s.DB.Read.QueryRow("SELECT count(*) FROM " + table).Scan(&n); e != nil || n != 0 {
			t.Fatal("retention left child rows", table, n, e)
		}
	}
}
