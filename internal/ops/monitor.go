package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
)

type Alert struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
type Notification struct {
	Schema      int       `json:"schema_version"`
	Status      string    `json:"status"`
	InstanceUID string    `json:"instance_uid"`
	ObservedAt  time.Time `json:"observed_at"`
	Alerts      []Alert   `json:"alerts"`
}
type MonitorOptions struct {
	WebhookURL, BearerToken             string
	Repeat, SnapshotMaxAge, CheckMaxAge time.Duration
	WALMaxBytes                         int64
	DiskWarningPercent                  float64
}

func DefaultMonitorOptions() MonitorOptions {
	return MonitorOptions{Repeat: 30 * time.Minute, SnapshotMaxAge: 26 * time.Hour, CheckMaxAge: 26 * time.Hour, WALMaxBytes: 256 << 20, DiskWarningPercent: 80}
}
func (o MonitorOptions) Validate(environment string) error {
	u, e := url.Parse(o.WebhookURL)
	if e != nil || u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "https" && (environment == "production" || u.Scheme != "http")) || strings.ContainsAny(o.BearerToken, "\r\n") {
		return errors.New("valid ALERT_WEBHOOK_URL required (HTTPS in production)")
	}
	if o.Repeat <= 0 || o.SnapshotMaxAge <= 0 || o.CheckMaxAge <= 0 || o.WALMaxBytes <= 0 || math.IsNaN(o.DiskWarningPercent) || math.IsInf(o.DiskWarningPercent, 0) || o.DiskWarningPercent <= 0 || o.DiskWarningPercent >= 100 {
		return errors.New("invalid monitor thresholds")
	}
	return nil
}

type Observation struct {
	State           State
	Alerts          []Alert
	Snapshot, Check *Receipt
	Metrics         ReplicationMetrics
	WALBytes        int64
	DiskUsedPercent float64
}

func Observe(ctx context.Context, c config.Config, replica objectstore.Store) Observation {
	o := Observation{State: State{InstanceUID: "unknown", ReplicaPrefix: c.Backup.Prefix}, Alerts: []Alert{}}
	add := func(code, message string) { o.Alerts = append(o.Alerts, Alert{code, message}) }
	s, e := LoadState(c.StatePath)
	if e != nil {
		add("operations_state_invalid", "运维状态文件不可读或无效")
	} else {
		o.State = s
		if !s.ReplayComplete {
			add("security_replay_incomplete", "安全事件重放未完成")
		}
	}
	db, e := database.Open(c.SQLitePath, false)
	if e != nil {
		add("database_unavailable", "数据库不可访问")
		return o
	}
	defer db.Close()
	if _, e = CheckState(ctx, c, db); e != nil {
		add("database_identity_invalid", "数据库与实例代际不一致")
	}
	if e = db.CheckVersion(ctx); e != nil {
		add("database_schema_invalid", "数据库版本不匹配")
		return o
	}
	o.Snapshot, e = LoadReceipt(c.StatePath, "snapshot", o.State)
	if e != nil {
		add("snapshot_receipt_invalid", "快照回执不可读取")
	}
	o.Check, e = LoadReceipt(c.StatePath, "restore-check", o.State)
	if e != nil {
		add("restore_check_receipt_invalid", "恢复校验回执不可读取")
	}
	if f, e := os.Stat(c.SQLitePath + "-wal"); e == nil {
		o.WALBytes = f.Size()
	} else if !os.IsNotExist(e) {
		add("wal_unavailable", "WAL状态不可读取")
	}
	o.DiskUsedPercent, e = diskUsedPercent(filepath.Dir(c.SQLitePath))
	if e != nil {
		add("disk_usage_unavailable", "磁盘空间不可读取")
	}
	var oldest *int64
	if e = db.Read.QueryRowContext(ctx, "SELECT min(created_at) FROM security_event_outbox WHERE uploaded_at IS NULL").Scan(&oldest); e != nil {
		add("security_events_unavailable", "安全事件状态不可读取")
	} else if oldest != nil && time.Since(time.Unix(*oldest, 0)) > 5*time.Minute {
		add("security_events_pending", "安全事件上传积压超过5分钟")
	}
	if replica == nil {
		add("backup_storage_unavailable", "备份存储未配置")
	} else {
		probe, cancel := context.WithTimeout(ctx, 15*time.Second)
		e = CheckRemoteOwner(probe, replica, o.State)
		cancel()
		if e != nil {
			add("backup_storage_unavailable", "备份存储不可读或实例归属异常")
		}
	}
	o.Metrics = ReadReplicationMetrics(ctx, c.LitestreamMetricsURL, c.SQLitePath)
	if o.Metrics.Status != "available" {
		add("replication_metrics_unavailable", "Litestream指标未配置或不可读取")
	}
	return o
}

type monitorState struct {
	InstanceUID   string    `json:"instance_uid"`
	ReplicaPrefix string    `json:"replica_prefix"`
	LastSent      time.Time `json:"last_sent_at"`
	Codes         string    `json:"codes"`
	SyncErrors    *float64  `json:"sync_errors,omitempty"`
}

func evaluate(o Observation, prev monitorState, opt MonitorOptions, now time.Time) []Alert {
	out := append([]Alert{}, o.Alerts...)
	receipt := func(r *Receipt, kind, label string, maxAge time.Duration) {
		if r == nil {
			out = append(out, Alert{kind + "_missing", label + "尚无当前代际记录"})
			return
		}
		if r.InProgress {
			if now.Sub(r.LastAttempt) > 12*time.Minute {
				out = append(out, Alert{kind + "_abandoned", label + "执行超过12分钟，可能已中断"})
			}
		} else if !r.Succeeded {
			out = append(out, Alert{kind + "_failed", label + "最近执行失败"})
		}
		if r.LastSuccess == nil || now.Sub(*r.LastSuccess) > maxAge {
			out = append(out, Alert{kind + "_stale", label + "最近成功已超期"})
		}
		if r.LastSuccess != nil && r.Snapshot == nil {
			out = append(out, Alert{kind + "_reference_missing", label + "尚无独立远端对象记录"})
		}
	}
	receipt(o.Snapshot, "snapshot", "独立快照", opt.SnapshotMaxAge)
	receipt(o.Check, "restore_check", "恢复校验", opt.CheckMaxAge)
	if o.WALBytes > opt.WALMaxBytes {
		out = append(out, Alert{"wal_large", "SQLite WAL超过告警阈值"})
	}
	if o.DiskUsedPercent >= opt.DiskWarningPercent {
		out = append(out, Alert{"disk_pressure", "数据库磁盘可用空间不足"})
	}
	if o.Metrics.Values["litestream_disk_full"] > 0 {
		out = append(out, Alert{"replication_disk_full", "Litestream报告磁盘已满"})
	}
	if o.Metrics.Values["litestream_compaction_verify_error_count"] > 0 {
		out = append(out, Alert{"replication_integrity_errors", "Litestream累计发现压缩校验错误"})
	}
	if n, ok := o.Metrics.Values["litestream_sync_error_count"]; ok && prev.SyncErrors != nil && n > *prev.SyncErrors {
		out = append(out, Alert{"replication_errors_observed", "本轮观察到Litestream复制错误"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}
func deliver(ctx context.Context, opt MonitorOptions, n Notification) error {
	b, e := json.Marshal(n)
	if e != nil {
		return e
	}
	r, e := http.NewRequestWithContext(ctx, "POST", opt.WebhookURL, bytes.NewReader(b))
	if e != nil {
		return errors.New("invalid alert request")
	}
	r.Header.Set("Content-Type", "application/json")
	if opt.BearerToken != "" {
		r.Header.Set("Authorization", "Bearer "+opt.BearerToken)
	}
	tr := &http.Transport{Proxy: nil}
	defer tr.CloseIdleConnections()
	client := http.Client{Timeout: 10 * time.Second, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, e := client.Do(r)
	if e != nil {
		return errors.New("alert webhook delivery failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return errors.New("alert webhook returned non-2xx status")
	}
	return nil
}
func Monitor(ctx context.Context, c config.Config, opt MonitorOptions, replica objectstore.Store, test bool) (Notification, error) {
	if e := opt.Validate(c.Environment); e != nil {
		return Notification{}, e
	}
	lock, e := Lock(c.StatePath + ".monitor.lock")
	if e != nil {
		return Notification{}, errors.New("monitor state is locked or unavailable")
	}
	defer lock.Close()
	o := Observe(ctx, c, replica)
	return monitorObservation(ctx, c, opt, o, time.Now().UTC(), test)
}
func monitorObservation(ctx context.Context, c config.Config, opt MonitorOptions, o Observation, now time.Time, test bool) (Notification, error) {
	var prev monitorState
	b, e := os.ReadFile(c.StatePath + ".alerts.json")
	if e == nil {
		if e = json.Unmarshal(b, &prev); e != nil {
			return Notification{}, errors.New("invalid monitor state; preserve and inspect alert state file")
		}
	} else if !os.IsNotExist(e) {
		return Notification{}, e
	}
	if prev.InstanceUID != o.State.InstanceUID || prev.ReplicaPrefix != o.State.ReplicaPrefix {
		prev = monitorState{}
	}
	alerts := evaluate(o, prev, opt, now)
	status := "resolved"
	if len(alerts) > 0 {
		status = "firing"
	}
	if test {
		status = "test"
	}
	n := Notification{Schema: 1, Status: status, InstanceUID: o.State.InstanceUID, ObservedAt: now, Alerts: alerts}
	if test {
		return n, deliver(ctx, opt, n)
	}
	codes := []string{}
	for _, a := range alerts {
		codes = append(codes, a.Code)
	}
	fingerprint := strings.Join(codes, ",")
	next := monitorState{InstanceUID: o.State.InstanceUID, ReplicaPrefix: o.State.ReplicaPrefix, LastSent: prev.LastSent, Codes: prev.Codes}
	if count, ok := o.Metrics.Values["litestream_sync_error_count"]; ok {
		next.SyncErrors = &count
	} else {
		next.SyncErrors = prev.SyncErrors
	}
	if prev.LastSent.IsZero() || prev.Codes != fingerprint || (len(alerts) > 0 && now.Sub(prev.LastSent) >= opt.Repeat) {
		if e = deliver(ctx, opt, n); e != nil {
			return n, e
		}
		next.LastSent = now
		next.Codes = fingerprint
	}
	current, e := LoadState(c.StatePath)
	if e == nil && (current.InstanceUID != o.State.InstanceUID || current.ReplicaPrefix != o.State.ReplicaPrefix) {
		return n, errors.New("instance changed during monitoring")
	}
	if e != nil && o.State.InstanceUID != "unknown" {
		return n, errors.New("instance became unavailable during monitoring")
	}
	return n, writeJSONAtomic(c.StatePath+".alerts.json", next)
}
func writeJSONAtomic(path string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".ops-json-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(0600); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), path)
}
