package security

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
)

// Resource uses stable local UUIDs or GitHub platform IDs; never SQLite row IDs.
type Resource struct {
	Kind                string `json:"kind"`
	UID                 string `json:"uid,omitempty"`
	RepositoryID        string `json:"repository_id,omitempty"`
	ReleaseID           string `json:"release_id,omitempty"`
	AssetID             string `json:"asset_id,omitempty"`
	ProviderUID         string `json:"provider_uid,omitempty"`
	Fingerprint         string `json:"fingerprint,omitempty"`
	ProviderFingerprint string `json:"provider_fingerprint,omitempty"`
}

func ProviderFingerprint(kind, host, template string) string {
	b, _ := json.Marshal([]string{kind, host, template})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (r Resource) Key() string {
	b, _ := json.Marshal(r)
	h := sha256.Sum256(b)
	return r.Kind + "/" + hex.EncodeToString(h[:])
}
func (r Resource) Validate() error {
	validID := func(s string) bool {
		if s == "" {
			return false
		}
		for _, c := range s {
			if c < '0' || c > '9' {
				return false
			}
		}
		return true
	}
	validUUID := func(s string) bool { _, err := uuid.Parse(s); return err == nil }
	switch r.Kind {
	case "app", "provider", "collection":
		if !validUUID(r.UID) {
			return errors.New("resource UUID required")
		}
		if r.Kind == "app" && r.RepositoryID != "" && !validID(r.RepositoryID) {
			return errors.New("invalid GitHub repository identity")
		}
	case "upstream", "release", "asset", "source":
		if !validID(r.RepositoryID) {
			return errors.New("GitHub repository ID required")
		}
		if r.Kind != "upstream" && !validID(r.ReleaseID) {
			return errors.New("GitHub release ID required")
		}
		if (r.Kind == "asset" || r.Kind == "source") && !validID(r.AssetID) {
			return errors.New("GitHub asset ID required")
		}
		if r.Kind == "source" && (!validUUID(r.ProviderUID) || len(r.Fingerprint) != 64 || len(r.ProviderFingerprint) != 64) {
			return errors.New("source provider UUID, asset and provider configuration fingerprints required")
		}
	default:
		return errors.New("unknown security resource")
	}
	return nil
}

type Event struct {
	EventUID      string   `json:"event_uid"`
	SchemaVersion int      `json:"schema_version"`
	ResourceKey   string   `json:"resource_key"`
	Resource      Resource `json:"resource"`
	Action        string   `json:"action"`
	Reason        string   `json:"reason"`
	CreatedAt     int64    `json:"created_at"`
	OldState      string   `json:"old_state,omitempty"`
	NewState      string   `json:"new_state"`
}

func NewEvent(r Resource, action, reason string) Event {
	return Event{EventUID: uuid.NewString(), SchemaVersion: 1, ResourceKey: r.Key(), Resource: r, Action: action, Reason: reason, CreatedAt: time.Now().Unix(), NewState: map[string]string{"block": "blocked", "withdraw": "withdrawn", "disable": "disabled", "revoke": "rejected"}[action]}
}
func (e Event) Validate() error {
	if err := e.Resource.Validate(); err != nil {
		return err
	}
	if _, err := uuid.Parse(e.EventUID); err != nil {
		return err
	}
	if e.SchemaVersion != 1 || e.ResourceKey != e.Resource.Key() || e.Reason == "" || len(e.Reason) > 2000 || e.CreatedAt <= 0 {
		return errors.New("invalid security event")
	}
	want := map[string]string{"block": "blocked", "withdraw": "withdrawn", "disable": "disabled", "revoke": "rejected"}[e.Action]
	if want == "" || e.NewState != want {
		return errors.New("only restrictive events may be replayed")
	}
	kind := e.Resource.Kind
	if (e.Action == "block" && (kind != "app" && kind != "release" && kind != "asset" && kind != "collection")) || (e.Action == "withdraw" && (kind != "upstream" && kind != "release" && kind != "asset")) || ((e.Action == "disable" || e.Action == "revoke") && (kind != "provider" && kind != "source")) {
		return errors.New("action does not apply to resource")
	}
	return nil
}

// Restrict commits local restrictions, audit and outbox atomically, without network I/O.
func Restrict(ctx context.Context, db *sql.DB, e Event) error {
	if err := e.Validate(); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = RestrictTx(ctx, tx, e); err != nil {
		return err
	}
	return tx.Commit()
}

// RestrictTx lets a revision-checked management operation share its atomic commit.
func RestrictTx(ctx context.Context, tx *sql.Tx, e Event) error {
	if err := e.Validate(); err != nil {
		return err
	}
	var err error
	// Capture the previous state in the same transaction as the restriction.
	// On a retry, retain the first event's state rather than observing our own update.
	var previousJSON string
	if err = tx.QueryRowContext(ctx, "SELECT payload_json FROM security_restrictions WHERE event_uid=?", e.EventUID).Scan(&previousJSON); err == nil {
		var previous Event
		if err = json.Unmarshal([]byte(previousJSON), &previous); err != nil {
			return err
		}
		if e.OldState == "" {
			e.OldState = previous.OldState
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		if e.OldState, err = currentState(ctx, tx, e); err != nil {
			return err
		}
	} else {
		return err
	}
	if err = ReplayTx(ctx, tx, e); err != nil {
		return err
	}
	b, _ := json.Marshal(e)
	_, err = tx.ExecContext(ctx, `INSERT INTO security_event_outbox(event_uid,resource_key,action,reason,payload_json,created_at) VALUES(?,?,?,?,?,?) ON CONFLICT(event_uid) DO NOTHING`, e.EventUID, e.ResourceKey, e.Action, e.Reason, string(b), e.CreatedAt)
	if err != nil {
		return err
	}
	return nil
}

func ReplayTx(ctx context.Context, tx *sql.Tx, e Event) error {
	if err := e.Validate(); err != nil {
		return err
	}
	b, _ := json.Marshal(e)
	var existing string
	err := tx.QueryRowContext(ctx, "SELECT payload_json FROM security_restrictions WHERE event_uid=?", e.EventUID).Scan(&existing)
	if err == nil && existing != string(b) {
		return errors.New("security event UID content mismatch")
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO security_restrictions(event_uid,resource_key,payload_json) VALUES(?,?,?) ON CONFLICT(event_uid) DO NOTHING", e.EventUID, e.ResourceKey, string(b)); err != nil {
		return err
	}
	var matched sql.NullInt64
	if err = tx.QueryRowContext(ctx, "SELECT matched_at FROM security_restrictions WHERE event_uid=?", e.EventUID).Scan(&matched); err != nil {
		return err
	}
	if matched.Valid {
		return nil
	}
	n, err := apply(ctx, tx, e)
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	if _, err = tx.ExecContext(ctx, "UPDATE security_restrictions SET matched_at=? WHERE event_uid=?", time.Now().Unix(), e.EventUID); err != nil {
		return err
	}
	before, _ := json.Marshal(map[string]string{"state": e.OldState})
	_, err = tx.ExecContext(ctx, "INSERT INTO audit_logs(action,entity_type,entity_id,summary,before_json,after_json,created_at) VALUES(?,?,?,?,?,?,?)", "security."+e.Action, e.Resource.Kind, e.ResourceKey, e.Reason, string(before), string(b), time.Now().Unix())
	return err
}

func target(r Resource) (string, string, []any) {
	var table, where string
	args := []any{}
	switch r.Kind {
	case "app":
		table = "apps"
		where = "resource_uid=?"
		args = append(args, r.UID)
		if r.RepositoryID != "" {
			// Repository events remain pending until that repository is actually present.
			// A separate UUID-only event protects older snapshots of the original app.
			where = "id IN (SELECT app_id FROM app_upstreams WHERE provider='github' AND external_id=?)"
			args = []any{r.RepositoryID}
		}
	case "collection":
		table = "collections"
		where = "resource_uid=?"
		args = append(args, r.UID)
	case "provider":
		table = "download_providers"
		where = "resource_uid=?"
		args = append(args, r.UID)
	case "upstream":
		table = "app_upstreams"
		where = "provider='github' AND external_id=?"
		args = append(args, r.RepositoryID)
	case "release":
		table = "releases"
		where = "upstream_id IN (SELECT id FROM app_upstreams WHERE provider='github' AND external_id=?) AND external_release_id=?"
		args = append(args, r.RepositoryID, r.ReleaseID)
	case "asset", "source":
		assetWhere := `release_id IN (SELECT r.id FROM releases r JOIN app_upstreams u ON u.id=r.upstream_id WHERE u.provider='github' AND u.external_id=? AND r.external_release_id=?) AND external_asset_id=?`
		args = append(args, r.RepositoryID, r.ReleaseID, r.AssetID)
		if r.Kind == "asset" {
			table = "release_assets"
			where = assetWhere
		} else {
			table = "asset_sources"
			where = "asset_id IN (SELECT id FROM release_assets WHERE " + assetWhere + ") AND provider_id IN (SELECT id FROM download_providers WHERE resource_uid=?) AND asset_fingerprint=?"
			args = append(args, r.ProviderUID, r.Fingerprint)
		}
	}
	return table, where, args
}

func currentState(ctx context.Context, tx *sql.Tx, e Event) (string, error) {
	table, where, args := target(e.Resource)
	field := map[string]string{"block": "visibility", "withdraw": "upstream_state", "disable": "CASE enabled WHEN 1 THEN 'enabled' ELSE 'disabled' END", "revoke": "approval_state"}[e.Action]
	var state string
	err := tx.QueryRowContext(ctx, "SELECT "+field+" FROM "+table+" WHERE "+where, args...).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return "not_present", nil
	}
	return state, err
}

func apply(ctx context.Context, tx *sql.Tx, e Event) (int64, error) {
	r := e.Resource
	if r.Kind == "source" {
		var kind, host, template string
		err := tx.QueryRowContext(ctx, "SELECT type,host,coalesce(url_template,'') FROM download_providers WHERE resource_uid=?", r.ProviderUID).Scan(&kind, &host, &template)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		if ProviderFingerprint(kind, host, template) != r.ProviderFingerprint {
			return 0, nil
		}
	}
	table, where, args := target(r)
	set := ""
	switch e.Action {
	case "block":
		set = "visibility='blocked',revision=revision+1"
	case "withdraw":
		set = "upstream_state='withdrawn'"
	case "disable":
		set = "enabled=0,revision=revision+1"
	case "revoke":
		set = "enabled=0,approval_state='rejected',revision=revision+1"
	}
	result, err := tx.ExecContext(ctx, "UPDATE "+table+" SET "+set+" WHERE "+where, args...)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		return n, err
	}
	// Restrictions must invalidate recommendations and published search rows immediately.
	if _, err = tx.ExecContext(ctx, `UPDATE apps SET preferred_release_id=NULL WHERE preferred_release_id IN (SELECT r.id FROM releases r JOIN app_upstreams u ON u.id=r.upstream_id WHERE r.visibility<>'published' OR r.upstream_state<>'active' OR u.upstream_state IN ('unavailable','withdrawn'))`); err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM app_search WHERE rowid IN (SELECT id FROM apps WHERE visibility<>'published')")
	return n, err
}

// MatchPendingTx is called after P1 creates a stable resource and before publication.
func MatchPendingTx(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT payload_json FROM security_restrictions WHERE matched_at IS NULL")
	if err != nil {
		return err
	}
	var events []Event
	for rows.Next() {
		var b string
		var e Event
		if err = rows.Scan(&b); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal([]byte(b), &e); err != nil {
			rows.Close()
			return err
		}
		events = append(events, e)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, e := range events {
		if err = ReplayTx(ctx, tx, e); err != nil {
			return err
		}
	}
	return nil
}

func Flush(ctx context.Context, db *sql.DB, store objectstore.Store) error {
	rows, err := db.QueryContext(ctx, "SELECT event_uid,payload_json,attempt FROM security_event_outbox WHERE uploaded_at IS NULL AND next_attempt_at<=? ORDER BY created_at,event_uid LIMIT 100", time.Now().Unix())
	if err != nil {
		return err
	}
	type pending struct {
		uid, payload string
		attempt      int
	}
	var items []pending
	for rows.Next() {
		var p pending
		if err = rows.Scan(&p.uid, &p.payload, &p.attempt); err != nil {
			rows.Close()
			return err
		}
		items = append(items, p)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	var failures []error
	for _, p := range items {
		if err = objectstore.PutBytes(ctx, store, p.uid+".json", []byte(p.payload), "application/json"); err != nil {
			shift := min(p.attempt, 6)
			delay := min(30<<shift, 1800)
			_, updateErr := db.ExecContext(ctx, "UPDATE security_event_outbox SET attempt=attempt+1,next_attempt_at=? WHERE event_uid=?", time.Now().Unix()+int64(delay), p.uid)
			failures = append(failures, errors.Join(fmt.Errorf("security event upload %s: %w", p.uid, err), updateErr))
			continue
		}
		if _, err = db.ExecContext(ctx, "UPDATE security_event_outbox SET uploaded_at=? WHERE event_uid=?", time.Now().Unix(), p.uid); err != nil {
			return err
		}
	}
	return errors.Join(failures...)
}

// Replay lists all pages; any unreadable or invalid event keeps the caller's gate closed.
func Replay(ctx context.Context, db *sql.DB, store objectstore.Store) error {
	return store.List(ctx, "", func(key string) error {
		if !strings.HasSuffix(key, ".json") {
			return fmt.Errorf("unexpected security object: %s", key)
		}
		r, err := store.Get(ctx, key)
		if err != nil {
			return err
		}
		b, readErr := io.ReadAll(io.LimitReader(r, 64*1024+1))
		closeErr := r.Close()
		if err = errors.Join(readErr, closeErr); err != nil {
			return err
		}
		if len(b) > 64*1024 {
			return errors.New("security event too large")
		}
		var e Event
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if err = dec.Decode(&e); err != nil {
			return err
		}
		if err = e.Validate(); err != nil {
			return err
		}
		if key != e.EventUID+".json" {
			return errors.New("event object key/UID mismatch")
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err = ReplayTx(ctx, tx, e); err != nil {
			return err
		}
		return tx.Commit()
	})
}
