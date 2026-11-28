package download

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/doyensec/safeurl"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
	"go.uber.org/zap"
)

type Prober struct {
	slots chan struct{}
	do    func(*http.Request) (*http.Response, error)
}

func NewProber() *Prober { return &Prober{slots: make(chan struct{}, 1)} }
func probeHosts(p Provider) []string {
	if p.Type == "official" {
		return []string{"github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com"}
	}
	return []string{p.Host}
}
func validProbeURL(raw string, hosts []string) bool {
	u, e := url.Parse(raw)
	return e == nil && len(raw) <= 8192 && u.Scheme == "https" && u.User == nil && u.Fragment == "" && (u.Port() == "" || u.Port() == "443") && slices.Contains(hosts, u.Hostname())
}
func guardedClient(hosts []string) *safeurl.WrappedClient {
	cfg := safeurl.GetConfigBuilder().SetAllowedHosts(hosts...).SetAllowedSchemes("https").SetAllowedPorts(443).SetTimeout(8 * time.Second).SetCheckRedirect(func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }).SetTransport(&http.Transport{Proxy: nil, DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10, ResponseHeaderTimeout: 5 * time.Second, TLSHandshakeTimeout: 3 * time.Second}).Build()
	cfg.IsIPv6Enabled = true
	return safeurl.Client(cfg)
}
func (p *Prober) head(ctx context.Context, raw string, hosts []string) (bool, string) {
	deadline, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client := guardedClient(hosts)
	defer client.CloseIdleConnections()
	do := client.Do
	if p.do != nil {
		do = p.do
	}
	for hops := 0; hops <= 3; hops++ {
		if !validProbeURL(raw, hosts) {
			return false, "unsafe_destination"
		}
		req, e := http.NewRequestWithContext(deadline, http.MethodHead, raw, nil)
		if e != nil {
			return false, "invalid_destination"
		}
		req.Header.Set("User-Agent", "OpenSource-Hub/health")
		response, e := do(req)
		if e != nil {
			return false, "request_failed"
		}
		code := response.StatusCode
		location := response.Header.Get("Location")
		response.Body.Close()
		if code >= 200 && code < 300 {
			return true, ""
		}
		if code == 301 || code == 302 || code == 303 || code == 307 || code == 308 {
			base, _ := url.Parse(raw)
			next, e := url.Parse(location)
			if e != nil || location == "" || hops == 3 {
				return false, "invalid_redirect"
			}
			raw = base.ResolveReference(next).String()
			continue
		}
		return false, fmt.Sprintf("http_%d", code)
	}
	return false, "redirect_limit"
}
func (s *Service) CheckSource(ctx context.Context, id, revision, actor int64) (ManagedSource, error) {
	p := s.Prober
	if p == nil {
		p = NewProber()
	}
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	default:
		return ManagedSource{}, &apperror.Error{Status: 429, Code: "probe_busy", Message: "已有来源探测正在执行"}
	}
	tx, e := s.DB.Read.BeginTx(ctx, nil)
	if e != nil {
		return ManagedSource{}, e
	}
	defer tx.Rollback()
	src, e := sourceTx(ctx, tx, id)
	if e != nil {
		return src, e
	}
	if revision < 1 || revision != src.Revision {
		return src, apperror.Conflict()
	}
	a, e := identity(ctx, tx, src.AssetID)
	if e != nil {
		return src, e
	}
	provider, e := providerTx(ctx, tx, src.ProviderID)
	if e != nil {
		return src, e
	}
	raw, ok := target(provider, a, src.URL)
	if !ok || raw != src.URL || src.Fingerprint != a.Fingerprint() || src.ProviderRevision != provider.Revision {
		return src, apperror.Conflict()
	}
	if e = tx.Commit(); e != nil {
		return src, e
	}
	success, code := p.head(ctx, raw, probeHosts(provider))
	if ctx.Err() != nil {
		return src, ctx.Err()
	}
	write, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return src, e
	}
	defer write.Rollback()
	current, e := sourceTx(ctx, write, id)
	if e != nil {
		return src, e
	}
	providerNow, e := providerTx(ctx, write, provider.ID)
	if e != nil {
		return src, e
	}
	if current.Revision != src.Revision || current.Fingerprint != src.Fingerprint || providerNow.Revision != provider.Revision {
		return src, apperror.Conflict()
	}
	failures := current.Failures + 1
	health := current.Health
	if success {
		failures = 0
		health = "healthy"
	} else if failures >= 3 {
		health = "degraded"
	}
	failures = min(failures, 1000)
	now := time.Now().Unix()
	if _, e = write.ExecContext(ctx, "UPDATE asset_sources SET health_status=?,checked_at=?,health_failures=?,last_check_error=? WHERE id=?", health, now, failures, code, id); e != nil {
		return src, e
	}
	if _, e = write.ExecContext(ctx, `UPDATE download_providers SET health_status=CASE WHEN EXISTS(SELECT 1 FROM asset_sources WHERE provider_id=? AND provider_revision=? AND enabled=1 AND approval_state='approved' AND health_status='healthy') THEN 'healthy' WHEN EXISTS(SELECT 1 FROM asset_sources WHERE provider_id=? AND provider_revision=? AND enabled=1 AND approval_state='approved' AND health_status='degraded') THEN 'degraded' ELSE 'unknown' END,checked_at=? WHERE id=?`, provider.ID, provider.Revision, provider.ID, provider.Revision, now, provider.ID); e != nil {
		return src, e
	}
	result, e := sourceTx(ctx, write, id)
	if e != nil {
		return src, e
	}
	if actor > 0 {
		if e = database.Audit(ctx, write, actor, "source.check", "source", id, current, result); e != nil {
			return src, e
		}
	}
	return result, write.Commit()
}
func (s *Service) RunHealth(ctx context.Context, log *zap.Logger) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		rows, e := s.DB.Read.QueryContext(ctx, `SELECT s.id,s.revision FROM asset_sources s JOIN download_providers p ON p.id=s.provider_id WHERE s.enabled=1 AND s.approval_state='approved' AND p.enabled=1 AND p.approval_state='approved' AND (s.checked_at IS NULL OR s.checked_at<?) ORDER BY coalesce(s.checked_at,0),s.id LIMIT 5`, time.Now().Add(-15*time.Minute).Unix())
		if e == nil {
			var pending [][2]int64
			for rows.Next() {
				var v [2]int64
				if e = rows.Scan(&v[0], &v[1]); e != nil {
					break
				}
				pending = append(pending, v)
			}
			if e == nil {
				e = rows.Err()
			}
			rows.Close()
			if e == nil {
				for _, v := range pending {
					if _, err := s.CheckSource(ctx, v[0], v[1], 0); err != nil && ctx.Err() == nil {
						log.Warn("source health sample failed", zap.Int64("source_id", v[0]), zap.Error(err))
					}
				}
			}
		}
		if ctx.Err() != nil {
			return
		}
		if e != nil {
			log.Warn("source health queue failed", zap.Error(e))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
