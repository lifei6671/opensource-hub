package github

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestNewestReleaseAssetsUsesPublicationTimeAndAllPages(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.RequestURI() {
		case "/repositories/1/releases?per_page=100":
			w.Header().Set("Link", fmt.Sprintf(`<http://%s/repositories/1/releases?per_page=100&page=2>; rel="next"`, r.Host))
			fmt.Fprint(w, `[{"id":1,"tag_name":"old","published_at":"2026-11-27T00:00:00Z"},{"id":3,"tag_name":"draft","draft":true,"published_at":"2026-11-29T00:00:00Z"}]`)
		case "/repositories/1/releases?per_page=100&page=2":
			fmt.Fprint(w, `[{"id":2,"tag_name":"v2-beta","prerelease":true,"published_at":"2026-11-28T00:00:00Z"}]`)
		case "/repositories/1/releases/2/assets?per_page=100":
			w.Header().Set("Link", fmt.Sprintf(`<http://%s/repositories/1/releases/2/assets?per_page=100&page=2>; rel="next"`, r.Host))
			fmt.Fprint(w, `[{"id":10,"name":"tool-win-setup.exe","size":10,"browser_download_url":"https://github.com/owner/repo/releases/download/v2-beta/tool-win-setup.exe","updated_at":"2026-11-28T00:00:00Z","state":"uploaded"}]`)
		case "/repositories/1/releases/2/assets?per_page=100&page=2":
			fmt.Fprint(w, `[{"id":11,"name":"tool.dmg","size":10,"browser_download_url":"https://github.com/owner/repo/releases/download/v2-beta/tool.dmg","updated_at":"2026-11-28T00:00:00Z","state":"uploaded"}]`)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := New("")
	c.BaseURL = server.URL
	tag, assets, err := c.NewestReleaseAssets(context.Background(), Repository{ID: "1", Owner: "owner", Name: "repo"})
	if err != nil || tag != "v2-beta" || len(assets) != 2 {
		t.Fatalf("tag=%q assets=%v err=%v", tag, assets, err)
	}
	if !reflect.DeepEqual(paths, []string{"/repositories/1/releases?per_page=100", "/repositories/1/releases?per_page=100&page=2", "/repositories/1/releases/2/assets?per_page=100", "/repositories/1/releases/2/assets?per_page=100&page=2"}) {
		t.Fatal(paths)
	}
}

func TestNewestReleaseAssetsFailureDoesNotReturnPartialPlatforms(t *testing.T) {
	for _, invalid := range []string{`not-json`, `[{"id":1,"tag_name":"v1","published_at":"2026-11-28T00:00:00Z"}]`} {
		t.Run(invalid, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/repositories/1/releases" {
					fmt.Fprint(w, invalid)
					return
				}
				http.Error(w, "unavailable", 503)
			}))
			defer server.Close()
			c := New("")
			c.BaseURL = server.URL
			tag, assets, err := c.NewestReleaseAssets(context.Background(), Repository{ID: "1", Owner: "owner", Name: "repo"})
			if err == nil || tag != "" || len(assets) != 0 {
				t.Fatalf("partial result: %q %v %v", tag, assets, err)
			}
		})
	}
	c := New("")
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	if _, _, err := c.NewestReleaseAssets(ctx, Repository{ID: "1"}); err == nil {
		t.Fatal("cancellation ignored")
	}
}

func TestNewestReleaseAssetsNoReleases(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) }))
	defer server.Close()
	c := New("")
	c.BaseURL = server.URL
	tag, assets, err := c.NewestReleaseAssets(context.Background(), Repository{ID: "1"})
	if err != nil || tag != "" || len(assets) != 0 {
		t.Fatalf("%q %v %v", tag, assets, err)
	}
}
