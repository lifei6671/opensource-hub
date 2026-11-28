package download

import (
	"context"
	"errors"
	"github.com/doyensec/safeurl"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestProbeCannotUnbanAndDoesNotSpendHumanRevision(t *testing.T) {
	s := fixture(t)
	p := NewProber()
	s.Prober = p
	status := 503
	p.do = func(r *http.Request) (*http.Response, error) {
		if r.Method != "HEAD" || r.Header.Get("Authorization") != "" {
			t.Fatal("probe fetched bytes or sent credentials")
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("unused"))}, nil
	}
	_, e := s.SaveSource(t.Context(), 1, 0, 1, SourceInput{Revision: 1, Enabled: ptr(false), Reason: "disabled"})
	if e != nil {
		t.Fatal(e)
	}
	for i := 1; i <= 3; i++ {
		v, e := s.CheckSource(t.Context(), 1, 2, 1)
		if e != nil || v.Enabled || v.Revision != 2 || v.Failures != i {
			t.Fatal(v, e)
		}
		if i == 3 && v.Health != "degraded" {
			t.Fatal(v)
		}
	}
	status = 200
	v, e := s.CheckSource(t.Context(), 1, 2, 1)
	if e != nil || v.Health != "healthy" || v.Failures != 0 || v.Enabled {
		t.Fatal("probe undid stop", v, e)
	}
	p.do = func(*http.Request) (*http.Response, error) {
		if _, e := s.DB.Write.Exec("UPDATE asset_sources SET revision=revision+1,checked_at=NULL WHERE id=1"); e != nil {
			t.Fatal(e)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: http.NoBody}, nil
	}
	if _, e = s.CheckSource(t.Context(), 1, 2, 1); e == nil {
		t.Fatal("stale probe wrote status")
	}
	var checked *int64
	if e = s.DB.Read.QueryRow("SELECT checked_at FROM asset_sources WHERE id=1").Scan(&checked); e != nil || checked != nil {
		t.Fatal(checked, e)
	}
}
func TestHeadRedirectsAreBoundedAndHostChecked(t *testing.T) {
	p := NewProber()
	calls := 0
	p.do = func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://127.0.0.1/admin"}}, Body: http.NoBody}, nil
	}
	ok, code := p.head(t.Context(), "https://github.com/o/r/releases/download/v/file.zip", []string{"github.com"})
	if ok || code != "unsafe_destination" || calls != 1 {
		t.Fatal(ok, code, calls)
	}
	calls = 0
	p.do = func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"/loop"}}, Body: http.NoBody}, nil
	}
	ok, code = p.head(t.Context(), "https://github.com/loop", []string{"github.com"})
	if ok || calls != 4 {
		t.Fatal(ok, code, calls)
	}
	for _, raw := range []string{"http://github.com/file", "https://u:p@github.com/file", "https://github.com:444/file", "https://github.com/file#x", "https://evil.example/file"} {
		if validProbeURL(raw, []string{"github.com"}) {
			t.Fatal("bad destination", raw)
		}
	}
}
func TestGuardChecksActualDialAddressIncludingDNSAndMappedIPv6(t *testing.T) {
	// These hosts are deliberately allowed here to exercise the SDK's dial-time IP guard.
	for _, host := range []string{"localhost", "127.0.0.1", "[::1]", "[::ffff:127.0.0.1]", "169.254.169.254", "[2001:db8::1]"} {
		c := guardedClient([]string{strings.Trim(host, "[]")})
		req, e := http.NewRequestWithContext(context.Background(), "HEAD", "https://"+host+"/", nil)
		if e != nil {
			t.Fatal(e)
		}
		_, e = c.Do(req)
		c.CloseIdleConnections()
		var blocked *safeurl.AllowedIPError
		if !errors.As(e, &blocked) {
			t.Fatalf("%s was not blocked at dial: %v", host, e)
		}
	}
}
