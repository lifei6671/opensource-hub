package github

import (
	"context"
	"errors"
	"golang.org/x/time/rate"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestConditionalHeadersPaginationAndPermissionVersusQuota(t *testing.T) {
	mode := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case 0:
			if r.Header.Get("If-None-Match") != `"v1"` || r.Header.Get("Authorization") != "Bearer test" {
				t.Error("missing conditional/auth headers")
			}
			w.WriteHeader(304)
		case 1:
			w.WriteHeader(403)
			w.Write([]byte(`{"message":"Resource not accessible"}`))
		case 2:
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(429)
		default:
			w.Header().Set("Link", `<https://evil.example/repos/o/r/releases?page=2>; rel="next"`)
			w.Write([]byte(`[]`))
		}
	}))
	defer server.Close()
	c := New("test")
	c.BaseURL = server.URL
	c.limiter = rate.NewLimiter(rate.Inf, 1)
	page, e := c.Fetch(t.Context(), "/repos/o/r/releases?per_page=20&page=1", `"v1"`, "")
	if e != nil || !page.NotModified || c.Metrics().NotModified != 1 {
		t.Fatal("304", e)
	}
	mode = 1
	_, e = c.Fetch(t.Context(), "/repos/o/r/releases", "", "")
	var response *RequestError
	if !errors.As(e, &response) || response.Status != 403 || !c.Metrics().BlockedUntil.IsZero() {
		t.Fatal("permission error treated as rate quota", e)
	}
	mode = 3
	if _, e = c.Fetch(t.Context(), "/repos/o/r/releases", "", ""); e == nil {
		t.Fatal("untrusted pagination accepted")
	}
	mode = 2
	_, e = c.Fetch(t.Context(), "/repos/o/r/releases", "", "")
	if !errors.As(e, &response) || response.Status != 429 || !response.RetryAt.After(time.Now()) {
		t.Fatal("retry-after lost", e)
	}
	before := c.Metrics().Requests
	if _, e = c.Fetch(t.Context(), "/repos/o/r/releases", "", ""); e == nil || c.Metrics().Requests != before {
		t.Fatal("blocked request reached network")
	}
}
func TestQuotaReservationAndPriorityAdmission(t *testing.T) {
	c := New("")
	c.metrics = Metrics{Limit: 100, Remaining: 20, Reset: time.Now().Add(time.Hour)}
	if e := c.budget(WithPriority(t.Context(), History)); e == nil {
		t.Fatal("bulk consumed reserve")
	}
	if e := c.budget(WithPriority(t.Context(), Manual)); e != nil {
		t.Fatal(e)
	}
	c.metrics.Remaining = 5
	if e := c.budget(WithPriority(t.Context(), Automatic)); e == nil {
		t.Fatal("automatic consumed last5 percent")
	}
	release, e := c.acquire(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	order := make(chan int, 2)
	var wg sync.WaitGroup
	for _, p := range []int{History, Manual} {
		wg.Go(func() {
			done, e := c.acquire(WithPriority(t.Context(), p))
			if e != nil {
				t.Error(e)
				return
			}
			order <- p
			done()
		})
	}
	deadline := time.Now().Add(time.Second)
	for {
		c.mu.Lock()
		n := len(c.waiters)
		c.mu.Unlock()
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("queue did not fill")
		}
		time.Sleep(time.Millisecond)
	}
	release()
	wg.Wait()
	if first := <-order; first != Manual {
		t.Fatal("manual request did not take priority", first)
	}
	release, e = c.acquire(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e = c.acquire(ctx); !errors.Is(e, context.Canceled) {
		t.Fatal("canceled request retained")
	}
	release()
	if c.Metrics().Queued != 0 {
		t.Fatal("canceled admission leaked")
	}
}

func TestBudgetDeferralReleasesAdmissionForManualRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`[]`)) }))
	defer server.Close()
	c := New("")
	c.BaseURL = server.URL
	c.limiter = rate.NewLimiter(rate.Inf, 1)
	c.metrics = Metrics{Limit: 60, Remaining: 4, Reset: time.Now().Add(90 * time.Second)}
	c.lastRequest = time.Now()
	started := time.Now()
	_, err := c.Fetch(WithPriority(t.Context(), Automatic), "/repos/o/r/releases", "", "")
	var deferred *RequestError
	if !errors.As(err, &deferred) || deferred.Status != 429 || time.Since(started) > time.Second || c.Metrics().Requests != 0 {
		t.Fatal("budget wait occupied request admission", err)
	}
	if _, err = c.Fetch(WithPriority(t.Context(), Manual), "/repos/o/r/releases", "", ""); err != nil || time.Since(started) > time.Second {
		t.Fatal("manual request blocked behind deferred automatic work", err)
	}
}

func TestNumericRepositoryRedirectsAndAssetPagination(t *testing.T) {
	var host string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/o/r/releases" {
			http.Redirect(w, r, "/repositories/42/releases?per_page=1&page=1", 301)
			return
		}
		if r.URL.Path == "/repos/o/r/releases/100/assets" {
			http.Redirect(w, r, "/repositories/42/releases/100/assets?per_page=1&page=1", 301)
			return
		}
		if r.URL.Query().Get("page") == "1" {
			w.Header().Set("Link", `<`+host+r.URL.Path+`?per_page=1&page=2>; rel="next"`)
		}
		w.Write([]byte(`[]`))
	}))
	defer server.Close()
	host = server.URL
	c := New("")
	c.BaseURL = server.URL
	c.limiter = rate.NewLimiter(rate.Inf, 1)
	for _, path := range []string{"/repos/o/r/releases?per_page=1&page=1", "/repos/o/r/releases/100/assets?per_page=1&page=1"} {
		page, err := c.Fetch(t.Context(), path, "", "")
		if err != nil || !strings.HasPrefix(page.Next, "/repositories/42/") {
			t.Fatal("valid numeric repository redirect rejected", page.Next, err)
		}
		if _, err = c.Fetch(t.Context(), page.Next, "", ""); err != nil {
			t.Fatal(err)
		}
	}
}
