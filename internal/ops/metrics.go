package ops

import (
	"bufio"
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type ReplicationMetrics struct {
	Status     string             `json:"status"`
	CheckedAt  time.Time          `json:"checked_at"`
	LagSeconds *float64           `json:"replication_lag_seconds"`
	Values     map[string]float64 `json:"values"`
}

var metricDB = regexp.MustCompile(`(?:\{|,)db=("(?:[^"\\]|\\.)*")(?:,|\})`)

// Only the documented scalar samples from the pinned 0.5.18 exposition are
// projected. Replica operation counters have process scope, not database scope.
func ReadReplicationMetrics(ctx context.Context, endpoint, dbPath string) ReplicationMetrics {
	r := ReplicationMetrics{Status: "unconfigured", CheckedAt: time.Now().UTC(), Values: map[string]float64{}}
	if endpoint == "" {
		return r
	}
	r.Status = "unavailable"
	deadline, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(deadline, "GET", endpoint, nil)
	if e != nil {
		return r
	}
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, e := client.Do(req)
	if e != nil {
		return r
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return r
	}
	b, e := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if e != nil || len(b) > 1<<20 {
		return r
	}
	values, e := parseReplicationMetrics(string(b), dbPath)
	if e != nil {
		return r
	}
	r.Status = "available"
	r.Values = values
	// v0.5.18 exposes the local txid, no remote replicated position/lag gauge.
	return r
}
func parseReplicationMetrics(body, path string) (map[string]float64, error) {
	allowed := map[string]bool{"litestream_db_size": true, "litestream_wal_size": true, "litestream_txid": true, "litestream_sync_count": true, "litestream_sync_error_count": true, "litestream_disk_full": true, "litestream_compaction_verify_error_count": true, "litestream_total_wal_bytes": true}
	out := map[string]float64{}
	scanner := bufio.NewScanner(strings.NewReader(body))
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.SplitN(fields[0], "{", 2)[0]
		if !allowed[name] {
			continue
		}
		match := metricDB.FindStringSubmatch(fields[0])
		if len(match) != 2 {
			continue
		}
		label, e := strconv.Unquote(match[1])
		if e != nil || label != path {
			continue
		}
		value, e := strconv.ParseFloat(fields[1], 64)
		if e != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return nil, errors.New("invalid scalar metric")
		}
		out[name] = value
	}
	if e := scanner.Err(); e != nil {
		return nil, e
	}
	if _, ok := out["litestream_txid"]; !ok {
		return nil, errors.New("configured database metrics absent")
	}
	return out, nil
}
