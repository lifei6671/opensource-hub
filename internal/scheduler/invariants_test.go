package scheduler

import (
	"database/sql"
	releases "github.com/lifei6671/opensource-hub/internal/release"
	"testing"
	"time"
)

func TestResyncNeverPointsAtIncompleteReleaseAndRestoresManualChoice(t *testing.T) {
	t.Parallel()
	for _, manual := range []bool{false, true} {
		t.Run(map[bool]string{false: "automatic", true: "manual"}[manual], func(t *testing.T) {
			f := setup(t)
			f.drive(t, f.enqueue(t))
			var original int64
			if e := f.s.DB.Read.QueryRow("SELECT preferred_release_id FROM apps WHERE id=1").Scan(&original); e != nil {
				t.Fatal(e)
			}
			rev := int64(1)
			if manual {
				yes := true
				store := releases.Store{DB: f.s.DB}
				if _, e := store.Patch(t.Context(), original, 1, releases.Patch{Revision: 1, Preferred: &yes, AppRevision: 1}); e != nil {
					t.Fatal(e)
				}
				rev = 2
			}
			ids, e := f.s.Enqueue(t.Context(), 1, rev, 1)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = f.s.ProcessOne(t.Context()); e != nil {
				t.Fatal(e)
			}
			var preferred, intent sql.NullInt64
			var complete bool
			if e = f.s.DB.Read.QueryRow("SELECT preferred_release_id,preferred_release_override_id FROM apps WHERE id=1").Scan(&preferred, &intent); e != nil {
				t.Fatal(e)
			}
			if e = f.s.DB.Read.QueryRow("SELECT sync_complete FROM releases WHERE id=?", original).Scan(&complete); e != nil || complete || preferred.Valid {
				t.Fatal("incomplete release remained effective recommendation", complete, preferred, e)
			}
			if manual && (!intent.Valid || intent.Int64 != original) {
				t.Fatal("manual choice was lost while staging")
			}
			f.drive(t, ids[0])
			if e = f.s.DB.Read.QueryRow("SELECT preferred_release_id FROM apps WHERE id=1").Scan(&preferred); e != nil || !preferred.Valid || preferred.Int64 != original {
				t.Fatal("completed recommendation not restored", preferred, e)
			}
		})
	}
}
func TestPrivateResponseCannotWithdrawDifferentRepositoryIdentity(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.private = true
	f.repoID = 43
	id := f.enqueue(t)
	if _, e := f.s.ProcessOne(t.Context()); e != nil {
		t.Fatal(e)
	}
	var state string
	if e := f.s.DB.Read.QueryRow("SELECT upstream_state FROM app_upstreams WHERE id=1").Scan(&state); e != nil || state != "active" {
		t.Fatal("private response for another ID withdrew original", state, e)
	}
	var events int
	if e := f.s.DB.Read.QueryRow("SELECT count(*) FROM security_event_outbox").Scan(&events); e != nil || events != 0 {
		t.Fatal("wrong stable identity emitted restriction", events, e)
	}
	var job string
	if e := f.s.DB.Read.QueryRow("SELECT state FROM sync_jobs WHERE id=?", id).Scan(&job); e != nil || job != "retry_wait" {
		t.Fatal("identity mismatch did not retain last valid data", job, e)
	}
}
func TestFullScanDuePreemptsLongRegularIntervalAndCleansActiveJobLogs(t *testing.T) {
	t.Parallel()
	f := setup(t)
	now := f.now.Unix()
	if _, e := f.s.DB.Write.Exec("UPDATE app_upstreams SET next_sync_at=?,next_full_scan_at=?,metadata_checked_at=?", now+7*86400, now-1, now); e != nil {
		t.Fatal(e)
	}
	if e := f.s.Schedule(t.Context()); e != nil {
		t.Fatal(e)
	}
	var id int64
	if e := f.s.DB.Read.QueryRow("SELECT id FROM sync_jobs WHERE kind='releases' AND state='pending'").Scan(&id); e != nil {
		t.Fatal("weekly reconciliation missed behind regular interval", e)
	}
	if _, e := f.s.DB.Write.Exec("INSERT INTO sync_logs(job_id,outcome,message,created_at) VALUES(?,'retry_wait','old quota log',?)", id, now-31*86400); e != nil {
		t.Fatal(e)
	}
	f.now = f.now.Add(time.Second)
	if e := f.s.Schedule(t.Context()); e != nil {
		t.Fatal(e)
	}
	var n int
	if e := f.s.DB.Read.QueryRow("SELECT count(*) FROM sync_logs").Scan(&n); e != nil || n != 0 {
		t.Fatal("active job logs bypassed retention", n, e)
	}
}
