package security

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/testutil"
)

func TestLocalRestrictionSurvivesRemoteFailureAndIsIdempotent(t *testing.T) {
	db := testutil.DB(t)
	uid := uuid.NewString()
	ctx := t.Context()
	if _, err := db.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,visibility,created_at,updated_at) VALUES(1,?,'app','App','published',0,0)`, uid); err != nil {
		t.Fatal(err)
	}
	e := NewEvent(Resource{Kind: "app", UID: uid}, "block", "security review")
	if err := Restrict(ctx, db.Write, e); err != nil {
		t.Fatal(err)
	}
	if err := Restrict(ctx, db.Write, e); err != nil {
		t.Fatal(err)
	}
	store := &testutil.Store{PutErr: errors.New("remote unavailable")}
	if err := Flush(ctx, db.Write, store); err == nil {
		t.Fatal("upload error hidden")
	}
	var visibility string
	var revision, pending, attempt int
	if err := db.Read.QueryRow("SELECT visibility,revision FROM apps WHERE id=1").Scan(&visibility, &revision); err != nil {
		t.Fatal(err)
	}
	if visibility != "blocked" || revision != 2 {
		t.Fatalf("local restriction %s revision=%d", visibility, revision)
	}
	var payload, before string
	if err := db.Read.QueryRow("SELECT payload_json FROM security_event_outbox WHERE event_uid=?", e.EventUID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var stored Event
	if err := json.Unmarshal([]byte(payload), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.OldState != "published" || stored.NewState != "blocked" {
		t.Fatal("old/new state missing from durable event")
	}
	if err := db.Read.QueryRow("SELECT before_json FROM audit_logs WHERE action='security.block'").Scan(&before); err != nil || before != `{"state":"published"}` {
		t.Fatalf("before audit=%s err=%v", before, err)
	}
	if err := db.Read.QueryRow("SELECT count(*),max(attempt) FROM security_event_outbox WHERE uploaded_at IS NULL").Scan(&pending, &attempt); err != nil {
		t.Fatal(err)
	}
	if pending != 1 || attempt != 1 {
		t.Fatal("outbox not retained for retry")
	}
	store.PutErr = nil
	if _, err := db.Write.Exec("UPDATE security_event_outbox SET next_attempt_at=0"); err != nil {
		t.Fatal(err)
	}
	if err := Flush(ctx, db.Write, store); err != nil {
		t.Fatal(err)
	}
	if len(store.Objects) != 1 {
		t.Fatal("event not uploaded")
	}
	if err := Replay(ctx, db.Write, store); err != nil {
		t.Fatal(err)
	}
	if err := db.Read.QueryRow("SELECT revision FROM apps WHERE id=1").Scan(&revision); err != nil || revision != 2 {
		t.Fatalf("duplicate replay changed revision %d %v", revision, err)
	}
}

func TestGitHubRestrictionAndSourceConfigurationIdentity(t *testing.T) {
	db := testutil.DB(t)
	ctx := t.Context()
	appUID, providerUID := uuid.NewString(), uuid.NewString()
	fingerprint := strings.Repeat("a", 64)
	queries := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO apps(id,resource_uid,slug,name,visibility,created_at,updated_at) VALUES(1,?,'app','App','published',0,0)`, []any{appUID}},
		{`INSERT INTO app_upstreams(id,app_id,external_id,provider,owner,repository,repository_url) VALUES(1,1,'100','github','owner','repo','https://github.com/owner/repo')`, nil},
		{`INSERT INTO releases(id,app_id,upstream_id,external_release_id,tag_name,visibility,synced_at) VALUES(1,1,1,'200','v1','published',0)`, nil},
		{`INSERT INTO release_assets(id,release_id,external_asset_id,filename,size_bytes,official_url,upstream_updated_at,visibility) VALUES(1,1,'300','app.zip',10,'https://github.com/owner/repo/releases/download/v1/app.zip',0,'published')`, nil},
		{`INSERT INTO download_providers(id,name,resource_uid,type,host,url_template,enabled,approval_state) VALUES(1,'proxy',?,'github_proxy','proxy.example.com','https://proxy.example.com/{official_url}',1,'approved')`, []any{providerUID}},
		{`INSERT INTO asset_sources(id,asset_id,provider_id,url,enabled,approval_state,asset_fingerprint,provider_revision) VALUES(1,1,1,'https://proxy.example.com/file',1,'approved',?,1)`, []any{fingerprint}},
		{`UPDATE apps SET preferred_release_id=1 WHERE id=1`, nil},
	}
	for _, q := range queries {
		if _, err := db.Write.ExecContext(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	r := Resource{Kind: "source", RepositoryID: "100", ReleaseID: "200", AssetID: "300", ProviderUID: providerUID, Fingerprint: fingerprint, ProviderFingerprint: ProviderFingerprint("github_proxy", "old.example.com", "old")}
	if err := Restrict(ctx, db.Write, NewEvent(r, "revoke", "old provider configuration")); err != nil {
		t.Fatal(err)
	}
	var enabled int
	if err := db.Read.QueryRow("SELECT enabled FROM asset_sources WHERE id=1").Scan(&enabled); err != nil || enabled != 1 {
		t.Fatal("changed provider configuration incorrectly matched")
	}
	r.ProviderFingerprint = ProviderFingerprint("github_proxy", "proxy.example.com", "https://proxy.example.com/{official_url}")
	if err := Restrict(ctx, db.Write, NewEvent(r, "revoke", "unsafe source")); err != nil {
		t.Fatal(err)
	}
	if err := db.Read.QueryRow("SELECT enabled FROM asset_sources WHERE id=1").Scan(&enabled); err != nil || enabled != 0 {
		t.Fatal("matching source not revoked")
	}
	if err := Restrict(ctx, db.Write, NewEvent(Resource{Kind: "release", RepositoryID: "100", ReleaseID: "200"}, "withdraw", "withdrawn release")); err != nil {
		t.Fatal(err)
	}
	var recommendations int
	if err := db.Read.QueryRow("SELECT count(*) FROM apps WHERE preferred_release_id IS NOT NULL").Scan(&recommendations); err != nil || recommendations != 0 {
		t.Fatal("withdrawn release remains recommended")
	}
	if err := Restrict(ctx, db.Write, NewEvent(Resource{Kind: "provider", UID: providerUID}, "disable", "operator disabled")); err != nil {
		t.Fatal(err)
	}
}

func TestStableIdentityUnmatchedAndReusedSQLiteID(t *testing.T) {
	db := testutil.DB(t)
	oldUID := uuid.NewString()
	currentUID := uuid.NewString()
	ctx := t.Context()
	if _, err := db.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,visibility,created_at,updated_at) VALUES(1,?,'other','Other','published',0,0)`, currentUID); err != nil {
		t.Fatal(err)
	}
	e := NewEvent(Resource{Kind: "app", UID: oldUID}, "block", "historic ban")
	b, _ := json.Marshal(e)
	store := &testutil.Store{Objects: map[string][]byte{e.EventUID + ".json": b}}
	if err := Replay(ctx, db.Write, store); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := db.Read.QueryRow("SELECT visibility FROM apps WHERE id=1").Scan(&state); err != nil || state != "published" {
		t.Fatal("reused SQLite ID was restricted")
	}
	if _, err := db.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,visibility,created_at,updated_at) VALUES(2,?,'original','Original','published',0,0)`, oldUID); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = MatchPendingTx(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = db.Read.QueryRow("SELECT visibility FROM apps WHERE id=2").Scan(&state); err != nil || state != "blocked" {
		t.Fatal("unmatched historical restriction bypassed")
	}
	e.Action = "enable"
	e.NewState = "approved"
	if err = e.Validate(); err == nil {
		t.Fatal("unban accepted")
	}
}

func TestMalformedEventAndUIDConflictFail(t *testing.T) {
	db := testutil.DB(t)
	e := NewEvent(Resource{Kind: "app", UID: uuid.NewString()}, "block", "ban")
	if err := Restrict(t.Context(), db.Write, e); err != nil {
		t.Fatal(err)
	}
	e.Reason = "changed"
	if err := Restrict(t.Context(), db.Write, e); err == nil {
		t.Fatal("event UID overwrite accepted")
	}
	store := &testutil.Store{Objects: map[string][]byte{"bad.json": []byte(`{"schema_version":99}`)}}
	if err := Replay(t.Context(), db.Write, store); err == nil {
		t.Fatal("invalid event accepted")
	}
}
