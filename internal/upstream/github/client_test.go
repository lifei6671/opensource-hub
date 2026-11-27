package github

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRepositoryURLBoundary(t *testing.T) {
	for _, raw := range []string{"http://github.com/a/b", "https://user:pass@github.com/a/b", "https://github.com.evil/a/b", "https://github.com/a/b/releases", "https://github.com/a/b?token=x", "https://github.com/a/b#x", "https://127.0.0.1/a/b", "https://github.com:443/a/b"} {
		if _, _, err := ParseRepository(raw); err == nil {
			t.Fatalf("invalid URL accepted %s", raw)
		}
	}
}
func TestRepositoryPrecisionNoReleaseAndMissingLicense(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/owner/repo" {
			t.Error("unexpected release fetch in content import")
		}
		fmt.Fprint(w, `{"id":9007199254740993,"name":"renamed","owner":{"login":"new-owner"},"html_url":"https://github.com/new-owner/renamed","private":false}`)
	}))
	defer server.Close()
	c := New("test-token")
	c.BaseURL = server.URL
	r, err := c.GetRepository(t.Context(), "https://github.com/owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "9007199254740993" || r.Name != "renamed" || r.Owner != "new-owner" || r.License != "" {
		t.Fatalf("invalid repo mapping %+v", r)
	}
}
func TestTokenNeverFollowsCrossOriginRedirect(t *testing.T) {
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = true }))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, 302) }))
	defer server.Close()
	c := New("secret-test-token")
	c.BaseURL = server.URL
	if _, err := c.GetRepository(t.Context(), "https://github.com/owner/repo"); err == nil {
		t.Fatal("redirect accepted")
	}
	if leaked {
		t.Fatal("cross-origin target was contacted")
	}
}

func TestRenamedRepositoryFollowsSameOriginIdentityRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/old/repo" {
			http.Redirect(w, r, "/repositories/42", 301)
			return
		}
		if r.URL.Path != "/repositories/42" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("invalid redirected request")
		}
		fmt.Fprint(w, `{"id":42,"name":"renamed","owner":{"login":"new"},"html_url":"https://github.com/new/renamed"}`)
	}))
	defer server.Close()
	c := New("test-token")
	c.BaseURL = server.URL
	r, err := c.GetRepository(t.Context(), "https://github.com/old/repo")
	if err != nil || r.ID != "42" || r.Name != "renamed" {
		t.Fatalf("rename redirect: %+v %v", r, err)
	}
}
