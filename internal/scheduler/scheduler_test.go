package scheduler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/backup"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/security"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"github.com/lifei6671/opensource-hub/internal/upstream/github"
	"go.uber.org/zap"
	"path/filepath"
)

type fixture struct {
	s            *Service
	mu           sync.Mutex
	version      int
	latestID     int
	repoStatus   int
	repoID       int
	private      bool
	badDigest    bool
	quota        bool
	failPage     bool
	removed      bool
	assetMissing bool
	large        bool
	calls        map[string]int
	now          time.Time
	server       *httptest.Server
}

func setup(t *testing.T) *fixture {
	t.Helper()
	db := testutil.DB(t)
	if _, e := db.Write.Exec("INSERT INTO admins VALUES(1,'admin','test-only',0); INSERT INTO apps(id,resource_uid,slug,name,tagline,visibility,approval_state,created_at,updated_at) VALUES(1,'test-app','app','Curated title','Curated brief','published','approved',0,0); INSERT INTO app_upstreams(id,app_id,provider,external_id,owner,repository,repository_url) VALUES(1,1,'github','42','o','r','https://github.com/o/r')"); e != nil {
		t.Fatal(e)
	}
	f := &fixture{version: 1, latestID: 100, repoID: 42, calls: map[string]int{}, now: time.Now().UTC()}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	client := github.New("")
	client.BaseURL = f.server.URL
	f.s = New(db, client, zap.NewNop())
	f.s.Now = func() time.Time { return f.now }
	return f
}
func (f *fixture) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[r.URL.RequestURI()]++
	if f.failPage && r.URL.Query().Get("page") == "2" {
		w.WriteHeader(503)
		return
	}
	if (r.URL.Path == "/repos/o/r" || r.URL.Path == "/repositories/42") && f.repoStatus != 0 {
		w.WriteHeader(f.repoStatus)
		return
	}
	if f.quota {
		w.Header().Set("X-RateLimit-Limit", "100")
		w.Header().Set("X-RateLimit-Remaining", "20")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
	}
	etag := fmt.Sprintf(`"%d-%s"`, f.version, r.URL.RequestURI())
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(304)
		return
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/repos/o/r", "/repositories/42":
		fmt.Fprintf(w, `{"id":%d,"name":"r","owner":{"login":"o"},"html_url":"https://github.com/o/r","stargazers_count":123,"private":%t}`, f.repoID, f.private)
	case "/repos/o/r/releases/latest", "/repositories/42/releases/latest":
		if f.removed {
			w.WriteHeader(404)
			return
		}
		fmt.Fprintf(w, `{"id":%d,"tag_name":"release-name","name":"Upstream title","prerelease":false}`, f.latestID)
	case "/repos/o/r/releases", "/repositories/42/releases":
		if f.failPage || r.URL.Query().Get("page") == "2" {
			if r.URL.Query().Get("page") == "1" {
				w.Header().Set("Link", fmt.Sprintf(`<%s%s?per_page=20&page=2>; rel="next"`, f.server.URL, r.URL.Path))
				fmt.Fprint(w, `[{"id":100,"tag_name":"release-name","name":"First","published_at":"2026-01-02T00:00:00Z"}]`)
			} else {
				fmt.Fprint(w, `[{"id":101,"tag_name":"preview","prerelease":true}]`)
			}
			return
		}
		if f.removed {
			fmt.Fprint(w, `[]`)
			return
		}
		fmt.Fprintf(w, `[{"id":%d,"tag_name":"release-name","name":"Title %d","body":"Notes %d","published_at":"2026-01-02T00:00:00Z"}]`, f.latestID, f.version, f.version)
	default:
		if strings.HasSuffix(r.URL.Path, "/assets") {
			if f.assetMissing {
				fmt.Fprint(w, `[]`)
				return
			}
			assets := []map[string]any{}
			n := 1
			if f.large {
				n = 250
			}
			page := r.URL.Query().Get("page")
			start, end := 0, n
			if f.large {
				start = 0
				if page == "2" {
					start = 100
				} else if page == "3" {
					start = 200
				}
				end = min(start+100, n)
				if end < n {
					w.Header().Set("Link", fmt.Sprintf(`<%s%s?per_page=100&page=%d>; rel="next"`, f.server.URL, r.URL.Path, end/100+1))
				}
			}
			digest := "sha256:" + strings.Repeat(fmt.Sprintf("%x", f.version), 64)
			if f.badDigest {
				digest = "sha256:invalid"
			}
			parts := strings.Split(r.URL.Path, "/")
			rid, _ := strconv.ParseInt(parts[len(parts)-2], 10, 64)
			for i := start; i < end; i++ {
				assets = append(assets, map[string]any{"id": 9007199254740993 + (rid-100)*1000 + int64(i), "name": fmt.Sprintf("tool-win-x64-setup-%d.exe", i), "size": 100 + f.version, "digest": digest, "browser_download_url": fmt.Sprintf("https://github.com/o/r/releases/download/release-name/tool-win-x64-setup-%d.exe", i), "updated_at": fmt.Sprintf("2026-01-%02dT00:00:00Z", f.version), "state": "uploaded"})
			}
			json.NewEncoder(w).Encode(assets)
			return
		}
		w.WriteHeader(404)
	}
}
func (f *fixture) enqueue(t *testing.T) int64 {
	t.Helper()
	ids, e := f.s.Enqueue(t.Context(), 1, 1, 1)
	if e != nil {
		t.Fatal(e)
	}
	return ids[0]
}
func (f *fixture) drive(t *testing.T, id int64) {
	t.Helper()
	for range 200 {
		var state, errText string
		var next int64
		if e := f.s.DB.Read.QueryRow("SELECT state,last_error,next_run_at FROM sync_jobs WHERE id=?", id).Scan(&state, &errText, &next); e != nil {
			t.Fatal(e)
		}
		if state == "success" {
			return
		}
		if state == "failed" || (state == "retry_wait" && next > f.now.Unix()) {
			t.Fatalf("job %s: %s", state, errText)
		}
		worked, e := f.s.ProcessOne(t.Context())
		if e != nil || !worked {
			t.Fatalf("drive %t: %v", worked, e)
		}
	}
	t.Fatal("job did not finish")
}
func TestSyncConditionalIdempotencyManualEditsAndReplacement(t *testing.T) {
	t.Parallel()
	f := setup(t)
	id := f.enqueue(t)
	f.drive(t, id)
	var assetID int64
	var digest string
	if e := f.s.DB.Read.QueryRow("SELECT id,sha256 FROM release_assets WHERE external_asset_id='9007199254740993'").Scan(&assetID, &digest); e != nil {
		t.Fatal(e)
	}
	if digest != strings.Repeat("1", 64) {
		t.Fatal("upstream digest lost")
	}
	var preferred, revision int64
	var name string
	f.s.DB.Read.QueryRow("SELECT preferred_release_id,revision,name FROM apps WHERE id=1").Scan(&preferred, &revision, &name)
	if preferred < 1 || revision != 1 || name != "Curated title" {
		t.Fatal("automatic sync changed editorial content or recommendation")
	}
	id = f.enqueue(t)
	f.drive(t, id)
	var n int
	f.s.DB.Read.QueryRow("SELECT count(*) FROM release_assets").Scan(&n)
	if n != 1 || f.s.GitHub.Metrics().NotModified == 0 {
		t.Fatal("repeated conditional sync duplicated or skipped cache", n)
	}
	uid := uuid.NewString()
	fingerprint := strings.Repeat("a", 64)
	if _, e := f.s.DB.Write.Exec("INSERT INTO download_providers(id,name,resource_uid,type,host,enabled,approval_state) VALUES(1,'Test',?,'github_proxy','proxy.example',1,'approved'); INSERT INTO asset_sources(asset_id,provider_id,url,enabled,approval_state,asset_fingerprint,provider_revision) VALUES(?,1,'https://proxy.example/file',1,'approved',?,1); UPDATE release_assets SET classification_source='manual',platform='ios',architecture='universal',format='custom',recommended=0,recommendation_manual=1,revision=9", uid, assetID, fingerprint); e != nil {
		t.Fatal(e)
	}
	f.mu.Lock()
	f.version = 2
	f.mu.Unlock()
	id = f.enqueue(t)
	f.drive(t, id)
	var platform, arch, format string
	var assetRevision int64
	f.s.DB.Read.QueryRow("SELECT platform,architecture,format,revision FROM release_assets WHERE id=?", assetID).Scan(&platform, &arch, &format, &assetRevision)
	if platform != "ios" || arch != "universal" || format != "custom" || assetRevision != 9 {
		t.Fatal("sync overwrote manual classification")
	}
	f.s.DB.Read.QueryRow("SELECT count(*) FROM asset_sources WHERE enabled=1 OR approval_state='approved'").Scan(&n)
	if n != 0 {
		t.Fatal("replacement retained old source approval")
	}
	f.s.DB.Read.QueryRow("SELECT count(*) FROM security_event_outbox WHERE action='revoke'").Scan(&n)
	if n != 1 {
		t.Fatal("replacement did not create durable restriction")
	}
}
func TestInterruptedPaginationResumesWithoutWithdrawal(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.mu.Lock()
	f.failPage = true
	f.mu.Unlock()
	id := f.enqueue(t)
	if _, e := f.s.ProcessOne(t.Context()); e != nil {
		t.Fatal(e)
	}
	var progress string
	f.s.DB.Read.QueryRow("SELECT progress_json FROM sync_jobs WHERE id=?", id).Scan(&progress)
	var saved Progress
	if e := json.Unmarshal([]byte(progress), &saved); e != nil {
		t.Fatal(e)
	}
	pageURL, e := url.Parse(saved.Page)
	if e != nil || pageURL.Query().Get("page") != "2" {
		t.Fatal("pagination checkpoint lost", progress)
	}
	var n int
	f.s.DB.Read.QueryRow("SELECT count(*) FROM releases").Scan(&n)
	if n != 0 {
		t.Fatal("failed scan published partially staged data")
	}
	f.mu.Lock()
	first := f.calls["/repositories/42/releases?per_page=20&page=1"]
	f.failPage = false
	f.mu.Unlock()
	if first == 0 {
		t.Fatal("release collection was not fetched by verified repository ID")
	}
	// A persisted job from the named-route implementation must resume page 2.
	saved.Page = strings.Replace(saved.Page, "/repositories/42/", "/repos/o/r/", 1)
	legacyProgress, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.DB.Write.Exec("UPDATE sync_jobs SET progress_json=? WHERE id=?", string(legacyProgress), id); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Hour)
	f.drive(t, id)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls["/repositories/42/releases?per_page=20&page=1"] != first {
		t.Fatal("resume restarted completed page")
	}
	f.s.DB.Read.QueryRow("SELECT count(*) FROM releases WHERE sync_complete=1").Scan(&n)
	if n != 2 {
		t.Fatal("resumed scan incomplete", n)
	}
}
func TestMissingNeedsCompleteSeparatedRecheck(t *testing.T) {
	t.Parallel()
	f := setup(t)
	id := f.enqueue(t)
	f.drive(t, id)
	f.mu.Lock()
	f.removed = true
	f.version = 2
	f.mu.Unlock()
	id = f.enqueue(t)
	f.drive(t, id)
	var state string
	f.s.DB.Read.QueryRow("SELECT upstream_state FROM releases WHERE external_release_id='100'").Scan(&state)
	if state != "active" {
		t.Fatal("first absence caused withdrawal")
	}
	f.now = f.now.Add(301 * time.Second)
	id = f.enqueue(t)
	f.drive(t, id)
	f.s.DB.Read.QueryRow("SELECT upstream_state FROM releases WHERE external_release_id='100'").Scan(&state)
	if state != "withdrawn" {
		t.Fatal("confirmed absence retained release", state)
	}
	var n int
	f.s.DB.Read.QueryRow("SELECT count(*) FROM security_event_outbox WHERE action='withdraw'").Scan(&n)
	if n != 1 {
		t.Fatal("withdrawal missing durable event")
	}
}
func TestFencingAndExpiredLease(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.enqueue(t)
	old, e := f.s.claim(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	f.now = f.now.Add(91 * time.Second)
	if e = f.s.Schedule(t.Context()); e != nil {
		t.Fatal(e)
	}
	fresh, e := f.s.claim(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	if fresh.ID != old.ID || fresh.token == old.token {
		t.Fatal("lease not reclaimed")
	}
	if e = f.s.write(t.Context(), old, nil, func(tx *sql.Tx) error { _, e := tx.Exec("UPDATE apps SET name='stale'"); return e }); !errors.Is(e, ErrLease) {
		t.Fatal("expired writer accepted", e)
	}
}
func TestAssetPagesAndBoundedBatches(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.large = true
	id := f.enqueue(t)
	f.drive(t, id)
	var n int
	f.s.DB.Read.QueryRow("SELECT count(*) FROM release_assets").Scan(&n)
	if n != 250 {
		t.Fatal("assets truncated", n)
	}
	f.s.DB.Read.QueryRow("SELECT count(*) FROM sync_stage").Scan(&n)
	if n != 0 {
		t.Fatal("completed staging not reclaimed")
	}
}

func TestPendingStableRestrictionsAppliedBeforeNewMetadataCommits(t *testing.T) {
	t.Parallel()
	f := setup(t)
	events := []security.Event{security.NewEvent(security.Resource{Kind: "release", RepositoryID: "42", ReleaseID: "100"}, "block", "historic ban"), security.NewEvent(security.Resource{Kind: "asset", RepositoryID: "42", ReleaseID: "100", AssetID: "9007199254740993"}, "withdraw", "historic removal")}
	tx, e := f.s.DB.Write.BeginTx(t.Context(), nil)
	if e != nil {
		t.Fatal(e)
	}
	for _, event := range events {
		if e = security.ReplayTx(t.Context(), tx, event); e != nil {
			tx.Rollback()
			t.Fatal(e)
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	f.drive(t, f.enqueue(t))
	var visibility, state string
	if e = f.s.DB.Read.QueryRow("SELECT r.visibility,a.upstream_state FROM releases r JOIN release_assets a ON a.release_id=r.id").Scan(&visibility, &state); e != nil || visibility != "blocked" || state != "withdrawn" {
		t.Fatal("sync bypassed recovered restriction", visibility, state, e)
	}
}
func TestSnapshotPreservesStagingAndResumeCursor(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.failPage = true
	id := f.enqueue(t)
	if _, e := f.s.ProcessOne(t.Context()); e != nil {
		t.Fatal(e)
	}
	manifest, e := backup.Export(t.Context(), f.s.DB, t.TempDir(), "p1-sync")
	if e != nil {
		t.Fatal(e)
	}
	target := filepath.Join(t.TempDir(), "restored.db")
	if _, e = backup.Extract(t.Context(), manifest, target); e != nil {
		t.Fatal(e)
	}
	db, e := database.Open(target, false)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = db.Integrity(t.Context()); e != nil {
		t.Fatal(e)
	}
	f.s.DB = db
	f.mu.Lock()
	f.failPage = false
	f.mu.Unlock()
	f.now = f.now.Add(time.Hour)
	f.drive(t, id)
	var n int
	if e = db.Read.QueryRow("SELECT count(*) FROM releases WHERE sync_complete=1").Scan(&n); e != nil || n != 2 {
		t.Fatal("snapshot did not resume staged pages", n, e)
	}
}

func TestLatestChangesClearUnscannedOldLatestAndPreserveValidDataOnBadDigest(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.drive(t, f.enqueue(t))
	f.mu.Lock()
	f.latestID = 200
	f.version = 2
	f.mu.Unlock()
	id := f.enqueue(t)
	if _, e := f.s.DB.Write.Exec("UPDATE sync_jobs SET progress_json='{}' WHERE id=?", id); e != nil {
		t.Fatal(e)
	} // ordinary polling, not a historical full scan
	f.drive(t, id)
	var external string
	if e := f.s.DB.Read.QueryRow("SELECT r.external_release_id FROM apps a JOIN releases r ON r.id=a.preferred_release_id WHERE a.id=1").Scan(&external); e != nil || external != "200" {
		t.Fatal("old unscanned latest retained preference", external, e)
	}
	f.mu.Lock()
	f.badDigest = true
	f.version = 3
	f.mu.Unlock()
	id = f.enqueue(t)
	for range 10 {
		if _, e := f.s.ProcessOne(t.Context()); e != nil {
			t.Fatal(e)
		}
		var state string
		f.s.DB.Read.QueryRow("SELECT state FROM sync_jobs WHERE id=?", id).Scan(&state)
		if state == "retry_wait" {
			break
		}
	}
	var complete bool
	var title string
	if e := f.s.DB.Read.QueryRow("SELECT sync_complete,title FROM releases WHERE external_release_id='200'").Scan(&complete, &title); e != nil || !complete || title != "Title 2" {
		t.Fatal("bad upstream asset replaced last valid release", complete, title, e)
	}
}
func TestQuotaDefersJobWithoutSpendingRetryAndManualImportSharesBudget(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.quota = true
	id := f.enqueue(t)
	if _, e := f.s.DB.Write.Exec("UPDATE sync_jobs SET priority=30 WHERE id=?", id); e != nil {
		t.Fatal(e)
	}
	if _, e := f.s.ProcessOne(t.Context()); e != nil {
		t.Fatal(e)
	}
	var state string
	var attempt int
	var requests int64
	if e := f.s.DB.Read.QueryRow("SELECT state,attempt,request_count FROM sync_jobs WHERE id=?", id).Scan(&state, &attempt, &requests); e != nil || state != "retry_wait" || attempt != 0 || requests != 1 {
		t.Fatal("quota deferral spent retries or requests", state, attempt, requests, e)
	}
	if _, e := f.s.GitHub.GetRepository(t.Context(), "https://github.com/o/r"); e != nil {
		t.Fatal("reserved manual budget unavailable", e)
	}
	if f.s.GitHub.Metrics().Requests != 2 {
		t.Fatal("manual import bypassed shared accounting")
	}
}
func TestRepeatedRepository404AndExplicitPrivateBecomeDurableRestrictions(t *testing.T) {
	t.Parallel()
	for _, private := range []bool{false, true} {
		t.Run(fmt.Sprint(private), func(t *testing.T) {
			f := setup(t)
			id := f.enqueue(t)
			f.private = private
			if !private {
				f.repoStatus = 404
			}
			if _, e := f.s.ProcessOne(t.Context()); e != nil {
				t.Fatal(e)
			}
			if !private {
				var state string
				f.s.DB.Read.QueryRow("SELECT upstream_state FROM app_upstreams WHERE id=1").Scan(&state)
				if state != "active" {
					t.Fatal("first404 withdrew repository")
				}
				f.now = f.now.Add(301 * time.Second)
				if _, e := f.s.ProcessOne(t.Context()); e != nil {
					t.Fatal(e)
				}
			}
			var state string
			if e := f.s.DB.Read.QueryRow("SELECT upstream_state FROM app_upstreams WHERE id=1").Scan(&state); e != nil || state != "withdrawn" {
				t.Fatal("confirmed inaccessible repository not restricted", state, e)
			}
			var n int
			if e := f.s.DB.Read.QueryRow("SELECT count(*) FROM security_event_outbox WHERE action='withdraw'").Scan(&n); e != nil || n != 1 {
				t.Fatal("upstream restriction not durable", n, e)
			}
			_ = id
		})
	}
}
func TestPermissionsStopAfterFiveAttemptsWithoutWithdrawingData(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.repoStatus = 403
	id := f.enqueue(t)
	for i := 1; i <= 5; i++ {
		if _, e := f.s.ProcessOne(t.Context()); e != nil {
			t.Fatal(e)
		}
		var attempt int
		var state string
		var next int64
		if e := f.s.DB.Read.QueryRow("SELECT attempt,state,next_run_at FROM sync_jobs WHERE id=?", id).Scan(&attempt, &state, &next); e != nil || attempt != i {
			t.Fatal("retry counter", attempt, e)
		}
		if i < 5 && state != "retry_wait" || i == 5 && state != "failed" {
			t.Fatal("unbounded retries", state)
		}
		f.now = time.Unix(next+1, 0).UTC()
	}
	var state string
	if e := f.s.DB.Read.QueryRow("SELECT upstream_state FROM app_upstreams WHERE id=1").Scan(&state); e != nil || state != "active" {
		t.Fatal("permission error withdrew repository", state, e)
	}
}
func TestApplyBatchesKeepReleaseIncompleteUntilAllAssetsCommit(t *testing.T) {
	t.Parallel()
	f := setup(t)
	id := f.enqueue(t)
	j, e := f.s.claim(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	p := Progress{Scan: uuid.NewString(), Phase: "begin_apply", RepositoryID: "42", AppID: 1, ReleaseID: "100"}
	tx, e := f.s.DB.Write.BeginTx(t.Context(), nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec("INSERT INTO sync_stage(job_id,kind,external_id,payload_json) VALUES(?,'release','100','{\"id\":100,\"tag_name\":\"tag\"}')", id); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 250; i++ {
		a := github.Asset{ID: github.ID(strconv.Itoa(i + 1)), Name: fmt.Sprintf("tool-%d.zip", i), URL: fmt.Sprintf("https://github.com/o/r/releases/download/tag/tool-%d.zip", i), UpdatedAt: time.Now().UTC(), State: "uploaded"}
		b, _ := json.Marshal(a)
		if _, e = tx.Exec("INSERT INTO sync_stage(job_id,kind,external_id,parent_id,payload_json) VALUES(?,'asset',?,'100',?)", id, string(a.ID), string(b)); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	if e = f.s.beginApply(t.Context(), j, &p); e != nil {
		t.Fatal(e)
	}
	started := time.Now()
	if e = f.s.applyAssets(t.Context(), j, &p); e != nil {
		t.Fatal(e)
	}
	t.Log("200-file write batch wall time:", time.Since(started))
	var n int
	var complete bool
	if e = f.s.DB.Read.QueryRow("SELECT count(*) FROM release_assets").Scan(&n); e != nil || n != 200 {
		t.Fatal("first batch did not stop at200", n, e)
	}
	f.s.DB.Read.QueryRow("SELECT sync_complete FROM releases").Scan(&complete)
	if complete {
		t.Fatal("partial release marked complete")
	}
	if e = f.s.applyAssets(t.Context(), j, &p); e != nil {
		t.Fatal(e)
	}
	f.s.DB.Read.QueryRow("SELECT count(*) FROM release_assets").Scan(&n)
	if n != 250 {
		t.Fatal("second batch", n)
	}
}
