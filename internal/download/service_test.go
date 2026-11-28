package download

import (
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/ops"
	"github.com/lifei6671/opensource-hub/internal/security"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) *Service {
	t.Helper()
	db := testutil.DB(t)
	_, e := db.Write.Exec(`INSERT INTO admins(id,username,password_hash,created_at) VALUES(1,'test','test-only',1); INSERT INTO settings VALUES('instance_uid','test'),('replica_prefix','test');
 INSERT INTO apps(id,resource_uid,slug,name,visibility,approval_state,created_at,updated_at) VALUES(1,'8ad13229-97c2-4879-bc79-301ff0f0b14f','tool','Tool','published','approved',1,1);
 INSERT INTO app_upstreams(id,app_id,provider,external_id,owner,repository,repository_url,role,next_sync_at) VALUES(1,1,'github','9007199254740993','owner','repo','https://github.com/owner/repo','primary',1);
 INSERT INTO releases(id,app_id,upstream_id,external_release_id,tag_name,visibility,synced_at) VALUES(1,1,1,'9007199254740995','v1','published',1);
 INSERT INTO release_assets(id,release_id,external_asset_id,filename,size_bytes,official_url,upstream_updated_at,visibility,sha256) VALUES(1,1,'9007199254740997','tool-win-x64.exe',123,'https://github.com/owner/repo/releases/download/v1/tool-win-x64.exe',1,'published',NULL);`)
	if e != nil {
		t.Fatal(e)
	}
	c := config.Config{StatePath: filepath.Join(t.TempDir(), "state.json"), Backup: config.Storage{Prefix: "test"}}
	if e = ops.SaveState(c.StatePath, ops.State{SchemaVersion: 1, InstanceUID: "test", ReplicaPrefix: "test", ReplayComplete: true, DownloadsEnabled: true}); e != nil {
		t.Fatal(e)
	}
	s := &Service{DB: db, Config: c}
	if _, e = s.Reconcile(t.Context(), 0); e != nil {
		t.Fatal(e)
	}
	return s
}
func ptr[T any](v T) *T { return &v }

func TestBatchSourcesRetainIdentityAndLiveApprovalChecks(t *testing.T) {
	s := fixture(t)
	if _, e := s.DB.Write.Exec(`INSERT INTO release_assets(id,release_id,external_asset_id,filename,size_bytes,official_url,upstream_updated_at,visibility) VALUES(2,1,'second','second.zip',10,'https://github.com/owner/repo/releases/download/v1/second.zip',1,'published')`); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Reconcile(t.Context(), 0); e != nil {
		t.Fatal(e)
	}
	query := func() (map[int64][]Source, error) {
		tx, e := s.DB.Read.BeginTx(t.Context(), nil)
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		return SourcesForAssetsTx(t.Context(), tx, []int64{2, 1})
	}
	got, e := query()
	if e != nil || len(got[1]) != 1 || len(got[2]) != 1 || got[1][0].Href != "/download/1/1" || got[2][0].Href != "/download/2/2" {
		t.Fatal(got, e)
	}
	if _, e = s.DB.Write.Exec("UPDATE release_assets SET size_bytes=11 WHERE id=2"); e != nil {
		t.Fatal(e)
	}
	got, e = query()
	if e != nil || len(got[1]) != 1 || len(got[2]) != 0 {
		t.Fatal("stale fingerprint exposed", got, e)
	}
	if _, e = s.DB.Write.Exec("UPDATE download_providers SET enabled=0"); e != nil {
		t.Fatal(e)
	}
	got, e = query()
	if e != nil || len(got[1]) != 0 || len(got[2]) != 0 {
		t.Fatal("disabled provider exposed", got, e)
	}
	if _, e = s.DB.Write.Exec("UPDATE release_assets SET visibility='hidden' WHERE id=2"); e != nil {
		t.Fatal(e)
	}
	if _, e = query(); e == nil {
		t.Fatal("hidden asset identity accepted")
	}
}
func TestDownloadRealtimeStateAndNoResurrection(t *testing.T) {
	s := fixture(t)
	raw, app, e := s.Resolve(t.Context(), 1, 1)
	if e != nil || app != 1 || raw != "https://github.com/owner/repo/releases/download/v1/tool-win-x64.exe" {
		t.Fatal(raw, app, e)
	}
	tests := []struct{ q, undo string }{{"UPDATE apps SET visibility='draft'", "UPDATE apps SET visibility='published'"}, {"UPDATE apps SET approval_state='pending'", "UPDATE apps SET approval_state='approved'"}, {"UPDATE releases SET sync_complete=0", "UPDATE releases SET sync_complete=1"}, {"UPDATE release_assets SET upstream_state='withdrawn'", "UPDATE release_assets SET upstream_state='active'"}, {"UPDATE app_upstreams SET upstream_state='withdrawn'", "UPDATE app_upstreams SET upstream_state='active'"}, {"UPDATE download_providers SET enabled=0", "UPDATE download_providers SET enabled=1"}, {"UPDATE release_assets SET size_bytes=124", "UPDATE release_assets SET size_bytes=123"}}
	for _, test := range tests {
		if _, e = s.DB.Write.Exec(test.q); e != nil {
			t.Fatal(e)
		}
		if _, _, e = s.Resolve(t.Context(), 1, 1); e == nil {
			t.Fatal("stale source allowed", test.q)
		}
		if _, e = s.DB.Write.Exec(test.undo); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = s.SaveSource(t.Context(), 1, 0, 1, SourceInput{Revision: 1, Enabled: ptr(false), Reason: "stop unsafe file"}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Reconcile(t.Context(), 0); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.Resolve(t.Context(), 1, 1); e == nil {
		t.Fatal("reconcile undid disable")
	}
	var n int
	if e = s.DB.Read.QueryRow("SELECT count(*) FROM security_event_outbox").Scan(&n); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	state, e := ops.LoadState(s.Config.StatePath)
	if e != nil {
		t.Fatal(e)
	}
	state.DownloadsEnabled = false
	if e = ops.SaveState(s.Config.StatePath, state); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.Resolve(t.Context(), 1, 1); e == nil {
		t.Fatal("restore gate bypass")
	}
}
func TestProviderReviewDigestAndConfigurationInvalidation(t *testing.T) {
	s := fixture(t)
	p, e := s.SaveProvider(t.Context(), 0, 1, ProviderInput{Name: ptr("Reviewed proxy"), Type: ptr("github_proxy"), Host: ptr("proxy.example.com"), Template: ptr("https://proxy.example.com/{official_url}")})
	if e != nil {
		t.Fatal(e)
	}
	if p.Enabled || p.Approval != "pending" {
		t.Fatal(p)
	}
	p, e = s.SaveProvider(t.Context(), p.ID, 1, ProviderInput{Revision: p.Revision, Enabled: ptr(true), Approval: ptr("approved"), Reviewed: true, Note: ptr("operator verified terms"), Reason: "reviewed"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Reconcile(t.Context(), 0); e != nil {
		t.Fatal(e)
	}
	list, e := s.ManagedSources(t.Context(), 1)
	if e != nil || len(list) != 2 {
		t.Fatal(list, e)
	}
	v := list[1]
	if v.Enabled || v.Approval != "pending" {
		t.Fatal("digestless auto enable", v)
	}
	v, e = s.SaveSource(t.Context(), v.ID, 0, 1, SourceInput{Revision: v.Revision, Enabled: ptr(true), Approval: ptr("approved"), Reviewed: true, Reason: "individually checked without digest"})
	if e != nil {
		t.Fatal(e)
	}
	if raw, _, e := s.Resolve(t.Context(), 1, v.ID); e != nil || !strings.HasPrefix(raw, "https://proxy.example.com/https://github.com/") {
		t.Fatal(raw, e)
	}
	p, e = s.SaveProvider(t.Context(), p.ID, 1, ProviderInput{Revision: p.Revision, Host: ptr("other.example.com"), Template: ptr("https://other.example.com/{official_url}"), Reason: "provider moved"})
	if e != nil {
		t.Fatal(e)
	}
	if p.Enabled || p.Approval != "pending" {
		t.Fatal("config retained old review", p)
	}
	if _, _, e = s.Resolve(t.Context(), 1, v.ID); e == nil {
		t.Fatal("old provider config allowed")
	}
	// Replay stable provider restrictions after historical restoration cannot be undone by source reconciliation.
	e = security.Restrict(t.Context(), s.DB.Write, security.NewEvent(security.Resource{Kind: "provider", UID: p.UID}, "disable", "provider unsafe"))
	if e != nil {
		t.Fatal(e)
	}
}
func TestFixedDestinationsAndEncoding(t *testing.T) {
	a := Identity{Owner: "owner", Repository: "repo", Name: "软件 arm64.zip", URL: "https://github.com/owner/repo/releases/download/v%201/%E8%BD%AF%E4%BB%B6%20arm64.zip"}
	p := Provider{Type: "github_proxy", Host: "proxy.example.com", Template: "https://proxy.example.com/{official_url}"}
	v, ok := target(p, a, "")
	if !ok || !strings.HasSuffix(v, a.URL) {
		t.Fatal("raw template double encoded", v)
	}
	p.Template = "https://proxy.example.com/{official_url_encoded}"
	v, ok = target(p, a, "")
	if !ok || !strings.Contains(v, "%2520") {
		t.Fatal("encoded placeholder wrong", v)
	}
	for _, bad := range []string{"http://proxy.example.com/{official_url}", "https://evil.example/{official_url}", "https://proxy.example.com/?url={official_url}", "https://u:p@proxy.example.com/{official_url}", "https://proxy.example.com/{official_url}/{official_url}", "https://proxy.example.com/{official_url}#x"} {
		p.Template = bad
		if _, ok := target(p, a, ""); ok {
			t.Fatal("bad template accepted", bad)
		}
	}
	for _, bad := range []string{"127.0.0.1", "[::1]", "localhost", "test.local", "example.com:443", "example.com.", "EXAMPLE.com"} {
		if validHost(bad) {
			t.Fatal("bad host accepted", bad)
		}
	}
	a.URL = "https://github.com/owner/repo/releases/download/v1/file.zip?token=secret"
	p = Provider{Type: "official", Host: "github.com"}
	if _, ok := target(p, a, ""); ok {
		t.Fatal("untrusted official URL")
	}
}

func TestOfficialIdentityIsReservedAndReplacementRequiresFreshReview(t *testing.T) {
	s := fixture(t)
	if _, e := s.SaveProvider(t.Context(), 1, 1, ProviderInput{Revision: 1, Type: ptr("mirror"), Host: ptr("mirror.example.com"), Reason: "change"}); e == nil {
		t.Fatal("reserved official provider changed type")
	}
	if _, e := s.DB.Write.Exec("UPDATE release_assets SET sha256=? WHERE id=1", strings.Repeat("a", 64)); e != nil {
		t.Fatal(e)
	}
	p, e := s.SaveProvider(t.Context(), 0, 1, ProviderInput{Name: ptr("Proxy"), Type: ptr("github_proxy"), Host: ptr("proxy.example.com"), Template: ptr("https://proxy.example.com/{official_url}"), Enabled: ptr(true), Approval: ptr("approved"), Reviewed: true, Note: ptr("terms checked"), Reason: "review"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Reconcile(t.Context(), 0); e != nil {
		t.Fatal(e)
	}
	list, e := s.ManagedSources(t.Context(), 1)
	if e != nil {
		t.Fatal(e)
	}
	v := list[1]
	if _, _, e = s.Resolve(t.Context(), 1, v.ID); e != nil {
		t.Fatal("first binding should use approved provider", e)
	}
	for _, q := range []string{"UPDATE release_assets SET size_bytes=size_bytes+1 WHERE id=1", "UPDATE release_assets SET official_url='https://github.com/owner/repo/releases/download/v2/tool-win-x64.exe' WHERE id=1"} {
		if _, e = s.DB.Write.Exec(q); e != nil {
			t.Fatal(e)
		}
		if _, e = s.Reconcile(t.Context(), 0); e != nil {
			t.Fatal(e)
		}
		list, e = s.ManagedSources(t.Context(), 1)
		if e != nil {
			t.Fatal(e)
		}
		for _, candidate := range list {
			if candidate.ProviderID == p.ID && candidate.Fingerprint != v.Fingerprint && (candidate.Enabled || candidate.Approval != "pending") {
				t.Fatal("replacement auto-approved", candidate)
			}
		}
	}
	current, e := s.ManagedSources(t.Context(), 1)
	if e != nil {
		t.Fatal(e)
	}
	official := current[0]
	if _, e = s.SaveSource(t.Context(), 1, 0, 1, SourceInput{Revision: official.Revision, ProviderID: p.ID}); e == nil {
		t.Fatal("silently ignored provider switch")
	}
	if _, e = s.SaveSource(t.Context(), 1, 0, 1, SourceInput{Revision: official.Revision, URL: ptr("https://evil.example/file")}); e == nil {
		t.Fatal("silently ignored arbitrary official URL")
	}
	latest := current[len(current)-1]
	if latest.ProviderID != p.ID {
		t.Fatal("expected last replacement proxy", latest)
	}
	latest, e = s.SaveSource(t.Context(), latest.ID, 0, 1, SourceInput{Revision: latest.Revision, Enabled: ptr(true), Approval: ptr("approved"), Reviewed: true, Reason: "replacement bytes reviewed"})
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.Resolve(t.Context(), 1, latest.ID); e != nil {
		t.Fatal("fresh manual review should work", e)
	}
}

func TestProviderStopDoesNotPreventFileStop(t *testing.T) {
	s := fixture(t)
	if _, e := s.SaveProvider(t.Context(), 1, 1, ProviderInput{Revision: 1, Enabled: ptr(false), Reason: "provider temporarily stopped"}); e != nil {
		t.Fatal(e)
	}
	sources, e := s.ManagedSources(t.Context(), 1)
	if e != nil {
		t.Fatal(e)
	}
	stopped, e := s.SaveSource(t.Context(), sources[0].ID, 0, 1, SourceInput{Revision: sources[0].Revision, Enabled: ptr(false), Reason: "also stop this file"})
	if e != nil || stopped.Enabled {
		t.Fatal("provider stop must allow stricter file restriction", stopped, e)
	}
	if _, e = s.SaveSource(t.Context(), stopped.ID, 0, 1, SourceInput{Revision: stopped.Revision, Enabled: ptr(true), Reviewed: true, Reason: "cannot bypass provider stop"}); e == nil {
		t.Fatal("provider stop bypassed")
	}
}

func TestPendingHistoricalRestrictionReturnsActualSavedState(t *testing.T) {
	s := fixture(t)
	name, kind, host, note, approved := "Mirror", "mirror", "mirror.example.com", "author permission checked", "approved"
	enabled := true
	p, e := s.SaveProvider(t.Context(), 0, 1, ProviderInput{Name: &name, Type: &kind, Host: &host, Note: &note, Approval: &approved, Enabled: &enabled, Reviewed: true, Reason: "reviewed"})
	if e != nil {
		t.Fatal(e)
	}
	tx, e := s.DB.Write.BeginTx(t.Context(), nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	a, e := identity(t.Context(), tx, 1)
	if e != nil {
		t.Fatal(e)
	}
	event := security.NewEvent(a.Resource(p), "disable", "historical mirror restriction")
	if e = security.ReplayTx(t.Context(), tx, event); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	raw := "https://mirror.example.com/tool.exe"
	v, e := s.SaveSource(t.Context(), 0, 1, 1, SourceInput{ProviderID: p.ID, URL: &raw, Enabled: &enabled, Approval: &approved, Reviewed: true, Reason: "candidate created"})
	if e != nil {
		t.Fatal(e)
	}
	if v.Enabled || v.Revision != 2 {
		t.Fatal("response did not reflect matched restriction", v)
	}
	var after string
	if e = s.DB.Read.QueryRow("SELECT after_json FROM audit_logs WHERE action='source.save' ORDER BY id DESC LIMIT 1").Scan(&after); e != nil || !strings.Contains(after, `"enabled":false`) {
		t.Fatal("audit saved a pre-restriction state", after, e)
	}
}
