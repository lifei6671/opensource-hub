package admin_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/backup"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/security"
	"github.com/lifei6671/opensource-hub/internal/testutil"
)

func TestPreCreationSnapshotCannotBypassRepositoryBanOnReimport(t *testing.T) {
	h := setup(t)
	ctx := t.Context()
	s := h.handler.Catalog
	// This snapshot predates the software, its UUID, and the later restrictive event.
	manifest, err := backup.Export(ctx, s.DB, t.TempDir(), "pre-creation")
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := s.Import(ctx, "https://github.com/owner/repo", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.State(ctx, a.ID, a.Revision, "blocked", false, "Unsafe software", 1); err != nil {
		t.Fatal(err)
	}
	remote := &testutil.Store{}
	if err = security.Flush(ctx, s.DB.Write, remote); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "restored.db")
	if _, err = backup.Extract(ctx, manifest, destination); err != nil {
		t.Fatal(err)
	}
	restored, err := database.Open(destination, false)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if err = restored.Integrity(ctx); err != nil {
		t.Fatal(err)
	}
	if err = security.Replay(ctx, restored.Write, remote); err != nil {
		t.Fatal(err)
	}
	recovered := *s
	recovered.DB = restored
	again, created, err := recovered.Import(ctx, "https://github.com/owner/repo", 1)
	if err != nil || !created || again.ResourceUID == a.ResourceUID || again.Visibility != "blocked" {
		t.Fatalf("reimport bypassed historic ban: %+v %v", again, err)
	}
	_, err = recovered.State(ctx, again.ID, again.Revision, "published", true, "", 1)
	var failure *apperror.Error
	if !errors.As(err, &failure) || failure.Status != 403 {
		t.Fatalf("recovered ban publication: %v", err)
	}
}

func TestImportRenameLongUnicodeAndMultipleUpstreamsPreserveEditorialRevision(t *testing.T) {
	h := setup(t)
	s := h.handler.Catalog
	renamed := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := 42
		name := "repo"
		if strings.Contains(r.URL.Path, "second") {
			id = 43
			name = "second"
		}
		owner := "owner"
		if renamed && id == 42 {
			name = "renamed"
			owner = "new-owner"
		}
		fmt.Fprintf(w, `{"id":%d,"name":%q,"owner":{"login":%q},"html_url":%q,"description":%q,"archived":%t}`, id, name, owner, "https://github.com/"+owner+"/"+name, strings.Repeat("中", 600), renamed)
	}))
	defer server.Close()
	s.GitHub.BaseURL = server.URL
	a, _, err := s.Import(t.Context(), "https://github.com/owner/repo", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(a.Tagline)) != 500 {
		t.Fatal("long upstream description not safely bounded")
	}
	a, err = s.AttachUpstream(t.Context(), a.ID, a.Revision, "https://github.com/owner/second", 1)
	if err != nil || len(a.Upstreams) != 2 {
		t.Fatal("multiple upstreams", err)
	}
	originalRevision := a.Revision
	originalSlug := a.Slug
	renamed = true
	a, created, err := s.Import(t.Context(), "https://github.com/owner/repo", 1)
	if err != nil || created || a.Revision != originalRevision || a.Slug != originalSlug {
		t.Fatalf("rename changed curated content: %+v %v", a, err)
	}
	if a.Upstreams[0].Name != "renamed" || a.Upstreams[0].Owner != "new-owner" || !a.Upstreams[0].Archived {
		t.Fatal("verified rename metadata discarded", a.Upstreams)
	}
	a, err = s.AttachUpstream(t.Context(), a.ID, a.Revision, "https://github.com/new-owner/renamed", 1)
	if err != nil || a.Revision != originalRevision || len(a.Upstreams) != 2 {
		t.Fatal("duplicate association changed editorial revision", err)
	}
}

func TestSnapshotBeforeSecondUpstreamDoesNotConsumeItsFutureBan(t *testing.T) {
	h := setup(t)
	s := h.handler.Catalog
	ctx := t.Context()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := 42
		name := "first"
		if strings.HasSuffix(r.URL.Path, "second") {
			id = 43
			name = "second"
		}
		fmt.Fprintf(w, `{"id":%d,"name":%q,"owner":{"login":"owner"},"html_url":%q}`, id, name, "https://github.com/owner/"+name)
	}))
	defer server.Close()
	s.GitHub.BaseURL = server.URL
	a, _, err := s.Import(ctx, "https://github.com/owner/first", 1)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := backup.Export(ctx, s.DB, t.TempDir(), "before-secondary")
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.AttachUpstream(ctx, a.ID, a.Revision, "https://github.com/owner/second", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.State(ctx, a.ID, a.Revision, "blocked", false, "Unsafe multi-repository app", 1); err != nil {
		t.Fatal(err)
	}
	remote := &testutil.Store{}
	if err = security.Flush(ctx, s.DB.Write, remote); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "restored.db")
	if _, err = backup.Extract(ctx, manifest, path); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = security.Replay(ctx, db.Write, remote); err != nil {
		t.Fatal(err)
	}
	recovered := *s
	recovered.DB = db
	old, err := recovered.Get(ctx, a.ID)
	if err != nil || old.Visibility != "blocked" {
		t.Fatal("UUID restriction did not protect older app", err)
	}
	second, _, err := recovered.Import(ctx, "https://github.com/owner/second", 1)
	if err != nil || second.ID == old.ID || second.Visibility != "blocked" {
		t.Fatalf("secondary repository ban was consumed too early: %+v %v", second, err)
	}
	_, err = recovered.State(ctx, second.ID, second.Revision, "published", true, "", 1)
	var failure *apperror.Error
	if !errors.As(err, &failure) || failure.Status != 403 {
		t.Fatal("secondary app publication bypass", err)
	}
}
