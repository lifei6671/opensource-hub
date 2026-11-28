package scheduler

import (
	"github.com/lifei6671/opensource-hub/internal/download"
	"testing"
	"time"
)

func TestReplacementKeepsThirdPartyPendingUntilFreshManualReview(t *testing.T) {
	f := setup(t)
	d := &download.Service{DB: f.s.DB}
	if _, e := d.Reconcile(t.Context(), 0); e != nil {
		t.Fatal(e)
	}
	name, kind, host, tmpl, note, approval := "Proxy", "github_proxy", "proxy.example.com", "https://proxy.example.com/{official_url}", "terms reviewed", "approved"
	enabled := true
	p, e := d.SaveProvider(t.Context(), 0, 1, download.ProviderInput{Name: &name, Type: &kind, Host: &host, Template: &tmpl, Note: &note, Approval: &approval, Enabled: &enabled, Reviewed: true, Reason: "reviewed"})
	if e != nil {
		t.Fatal(e)
	}
	f.drive(t, f.enqueue(t))
	var assetID, proxyID int64
	if e = f.s.DB.Read.QueryRow("SELECT id FROM release_assets LIMIT 1").Scan(&assetID); e != nil {
		t.Fatal(e)
	}
	if e = f.s.DB.Read.QueryRow("SELECT id FROM asset_sources WHERE asset_id=? AND provider_id=? AND enabled=1 AND approval_state='approved'", assetID, p.ID).Scan(&proxyID); e != nil {
		t.Fatal("new digest binding", e)
	}
	f.mu.Lock()
	f.version = 2
	f.mu.Unlock()
	f.now = f.now.Add(time.Hour)
	f.drive(t, f.enqueue(t))
	list, e := d.ManagedSources(t.Context(), assetID)
	if e != nil {
		t.Fatal(e)
	}
	var revision int64
	for _, v := range list {
		if v.ID == proxyID {
			if v.Enabled || v.Approval != "pending" {
				t.Fatal("replacement restored third-party review", v)
			}
			revision = v.Revision
		}
		if v.ProviderID == 1 && (!v.Enabled || v.Approval != "approved") {
			t.Fatal("official binding not refreshed", v)
		}
	}
	if revision == 0 {
		t.Fatal("replacement source disappeared")
	}
	var revokes int
	if e = f.s.DB.Read.QueryRow("SELECT count(*) FROM security_event_outbox WHERE action='revoke'").Scan(&revokes); e != nil || revokes < 2 {
		t.Fatal("missing immutable old-source revocations", revokes, e)
	}
	if _, e = d.SaveSource(t.Context(), proxyID, 0, 1, download.SourceInput{Revision: revision, Enabled: &enabled, Approval: &approval, Reviewed: true, Reason: "replacement reviewed"}); e != nil {
		t.Fatal(e)
	}
}
