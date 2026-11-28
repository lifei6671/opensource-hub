package ops

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMonitorDeliveryRetryTransitionsAndDeduplication(t *testing.T) {
	c, _, _ := scheduledFixture(t)
	s, _ := LoadState(c.StatePath)
	now := time.Now().UTC()
	r := &Receipt{Succeeded: true, LastSuccess: &now, Snapshot: &SnapshotReference{Manifest: "test.db.gz.json", SHA256: strings.Repeat("a", 64)}}
	o := Observation{State: s, Snapshot: r, Check: r, Metrics: ReplicationMetrics{Values: map[string]float64{"litestream_sync_error_count": 0}}}
	var received []Notification
	status := 503
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer private-token" {
			t.Error("missing bearer")
		}
		var n Notification
		if e := json.NewDecoder(req.Body).Decode(&n); e != nil {
			t.Error(e)
		}
		received = append(received, n)
		w.WriteHeader(status)
	}))
	defer server.Close()
	opt := DefaultMonitorOptions()
	opt.WebhookURL = server.URL + "/secret-path"
	opt.BearerToken = "private-token"
	run := func(at time.Time, test bool) error {
		_, e := monitorObservation(t.Context(), c, opt, o, at, test)
		return e
	}
	if e := run(now, false); e == nil || strings.Contains(e.Error(), "secret") {
		t.Fatal(e)
	}
	if _, e := os.Stat(c.StatePath + ".alerts.json"); !os.IsNotExist(e) {
		t.Fatal("failed send advanced state", e)
	}
	status = 204
	if e := run(now, false); e != nil {
		t.Fatal(e)
	}
	if e := run(now.Add(time.Minute), false); e != nil {
		t.Fatal(e)
	}
	if len(received) != 2 || received[1].Status != "resolved" {
		t.Fatal(received)
	}
	o.WALBytes = opt.WALMaxBytes + 1
	if e := run(now.Add(2*time.Minute), false); e != nil {
		t.Fatal(e)
	}
	if e := run(now.Add(3*time.Minute), false); e != nil {
		t.Fatal(e)
	}
	if len(received) != 3 || received[2].Status != "firing" {
		t.Fatal(received)
	}
	if e := run(now.Add(33*time.Minute), false); e != nil {
		t.Fatal(e)
	}
	if len(received) != 4 {
		t.Fatal("no repeat", received)
	}
	o.WALBytes = 0
	if e := run(now.Add(34*time.Minute), false); e != nil {
		t.Fatal(e)
	}
	before, _ := os.ReadFile(c.StatePath + ".alerts.json")
	if e := run(now.Add(35*time.Minute), true); e != nil {
		t.Fatal(e)
	}
	after, _ := os.ReadFile(c.StatePath + ".alerts.json")
	if string(before) != string(after) || len(received) != 6 || received[4].Status != "resolved" || received[5].Status != "test" {
		t.Fatal(received)
	}
}

func TestMonitorThresholdsInterruptedJobsAndErrorCounter(t *testing.T) {
	now := time.Now().UTC()
	past := now.Add(-27 * time.Hour)
	attempt := now.Add(-13 * time.Minute)
	zero := 0.0
	r := &Receipt{Succeeded: false, InProgress: true, LastAttempt: attempt, LastSuccess: &past}
	o := Observation{Snapshot: r, Check: &Receipt{Succeeded: false}, WALBytes: 300 << 20, DiskUsedPercent: 85, Metrics: ReplicationMetrics{Values: map[string]float64{"litestream_sync_error_count": 2, "litestream_disk_full": 1, "litestream_compaction_verify_error_count": 1}}}
	a := evaluate(o, monitorState{SyncErrors: &zero}, DefaultMonitorOptions(), now)
	codes := map[string]bool{}
	for _, v := range a {
		codes[v.Code] = true
	}
	for _, code := range []string{"snapshot_abandoned", "snapshot_stale", "snapshot_reference_missing", "restore_check_failed", "restore_check_stale", "wal_large", "disk_pressure", "replication_disk_full", "replication_integrity_errors", "replication_errors_observed"} {
		if !codes[code] {
			t.Error("missing", code)
		}
	}
	if codes["snapshot_failed"] {
		t.Fatal("running shown failed")
	}
	r.LastAttempt = now
	r.LastSuccess = &now
	r.Snapshot = &SnapshotReference{}
	o.Check = r
	o.WALBytes = 0
	o.DiskUsedPercent = 0
	o.Metrics.Values = map[string]float64{"litestream_sync_error_count": 0}
	two := 2.0
	if a = evaluate(o, monitorState{SyncErrors: &two}, DefaultMonitorOptions(), now); len(a) != 0 {
		t.Fatal("counter reset or running alerted", a)
	}
}

func TestMonitorRejectsRedirectAndInvalidOptions(t *testing.T) {
	hits := 0
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 307) }))
	defer redirect.Close()
	opt := DefaultMonitorOptions()
	opt.WebhookURL = redirect.URL
	if e := opt.Validate("development"); e != nil {
		t.Fatal(e)
	}
	if e := opt.Validate("production"); e == nil {
		t.Fatal("production plaintext accepted")
	}
	if e := deliver(t.Context(), opt, Notification{}); e == nil || hits != 0 {
		t.Fatal("followed redirect", e, hits)
	}
	opt.DiskWarningPercent = math.NaN()
	if e := opt.Validate("development"); e == nil {
		t.Fatal("NaN accepted")
	}
}

func TestMonitorDoesNotAcknowledgeChangedGeneration(t *testing.T) {
	c, _, _ := scheduledFixture(t)
	s, _ := LoadState(c.StatePath)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { os.Remove(c.StatePath); w.WriteHeader(204) }))
	defer server.Close()
	opt := DefaultMonitorOptions()
	opt.WebhookURL = server.URL
	if _, e := monitorObservation(t.Context(), c, opt, Observation{State: s}, time.Now(), false); e == nil {
		t.Fatal("changed generation accepted")
	}
	if _, e := os.Stat(c.StatePath + ".alerts.json"); !os.IsNotExist(e) {
		t.Fatal("changed generation acknowledged", e)
	}
}
