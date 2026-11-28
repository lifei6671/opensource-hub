package ops

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestOperationReceiptsRetainSuccessAndFenceRestoredGeneration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s := State{SchemaVersion: 1, InstanceUID: "installed", ReplicaPrefix: "generation/one/"}
	if e := SaveState(path, s); e != nil {
		t.Fatal(e)
	}
	r, e := LoadReceipt(path, "snapshot", s)
	if e != nil || r != nil {
		t.Fatal(r, e)
	}
	if e = RecordOperation(path, "snapshot", s, nil); e != nil {
		t.Fatal(e)
	}
	r, e = LoadReceipt(path, "snapshot", s)
	if e != nil || r == nil || !r.Succeeded || r.LastSuccess == nil {
		t.Fatal(r, e)
	}
	at := *r.LastSuccess
	if e = RecordOperation(path, "snapshot", s, errors.New("secret storage detail")); e != nil {
		t.Fatal(e)
	}
	r, e = LoadReceipt(path, "snapshot", s)
	if e != nil || r.Succeeded || r.LastSuccess == nil || !r.LastSuccess.Equal(at) || r.ErrorCode != "operation_failed" {
		t.Fatal(r, e)
	}
	s.InstanceUID = "restored"
	s.ReplicaPrefix = "generation/two/"
	r, e = LoadReceipt(path, "snapshot", s)
	if e != nil || r != nil {
		t.Fatal("old status inherited", r, e)
	}
	if e = RecordOperation(path, "snapshot", s, nil); e == nil {
		t.Fatal("changed generation recorded stale success")
	}
	if e = RecordOperation(path, "arbitrary/path", s, nil); e == nil {
		t.Fatal("receipt path escaped fixed kinds")
	}
}
func TestReplicationMetricsUsePinnedDatabaseAndNeverInventRemoteLag(t *testing.T) {
	path := `F:\data\app.db`
	metrics := fmt.Sprintf("# HELP ignored help\nlitestream_txid{db=%q} 19\nlitestream_sync_count{db=%q} 7\nlitestream_sync_error_count{db=%q} 1\nlitestream_txid{db=\"other\"} 100\nsecret_metric 991\n", path, path, path)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, metrics) }))
	defer server.Close()
	r := ReadReplicationMetrics(t.Context(), server.URL, path)
	if r.Status != "available" || r.Values["litestream_txid"] != 19 || r.Values["litestream_sync_count"] != 7 || r.LagSeconds != nil || len(r.Values) != 3 {
		t.Fatal(r)
	}
	r = ReadReplicationMetrics(t.Context(), server.URL, "other-unknown")
	if r.Status != "unavailable" || r.LagSeconds != nil || len(r.Values) != 0 {
		t.Fatal(r)
	}
	if r = ReadReplicationMetrics(t.Context(), "", path); r.Status != "unconfigured" {
		t.Fatal(r)
	}
	metrics = strings.Repeat("x", (1<<20)+1)
	if r = ReadReplicationMetrics(t.Context(), server.URL, path); r.Status != "unavailable" {
		t.Fatal("unbounded metrics", r)
	}
	metrics = fmt.Sprintf("litestream_txid{db=%q} NaN\n", path)
	if r = ReadReplicationMetrics(t.Context(), server.URL, path); r.Status != "unavailable" {
		t.Fatal("invalid scalar", r)
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, server.URL, 302) }))
	defer redirect.Close()
	if r = ReadReplicationMetrics(t.Context(), redirect.URL, path); r.Status != "unavailable" {
		t.Fatal("followed operator endpoint redirect", r)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r = ReadReplicationMetrics(ctx, server.URL, path); r.Status != "unavailable" {
		t.Fatal("ignored cancel", r)
	}
}
