package auth

import (
	"errors"
	"fmt"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"strings"
	"sync"
	"testing"
	"time"
)

func fixture(t *testing.T) *Manager {
	t.Helper()
	db := testutil.DB(t)
	hash, err := HashPassword("correct-test-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Write.Exec("INSERT INTO admins VALUES(1,'admin',?,0)", hash); err != nil {
		t.Fatal(err)
	}
	manager, err := New(db, "correct-test-password")
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func TestConfiguredPasswordRotationAndRestart(t *testing.T) {
	m := fixture(t)
	_, cookie, err := m.Login(t.Context(), "correct-test-password", "ip", "")
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := New(m.db, "correct-test-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = restarted.Authenticate(t.Context(), cookie.Value); err != nil {
		t.Fatal("same password restart revoked session", err)
	}
	for _, password := range []string{"", "too-short", strings.Repeat("x", 1025)} {
		if _, err = New(m.db, password); err == nil {
			t.Fatal("invalid configured password accepted")
		}
	}
	if _, err = restarted.Authenticate(t.Context(), cookie.Value); err != nil {
		t.Fatal("invalid configuration changed sessions", err)
	}
	rotated, err := New(m.db, "replacement-test-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rotated.Authenticate(t.Context(), cookie.Value); err == nil {
		t.Fatal("old session survived password change")
	}
	if _, _, err = rotated.Login(t.Context(), "correct-test-password", "ip", ""); err == nil {
		t.Fatal("old password accepted")
	}
	if _, _, err = rotated.Login(t.Context(), "replacement-test-password", "ip", ""); err != nil {
		t.Fatal(err)
	}
	var attempts int
	if err = m.db.Read.QueryRow("SELECT attempts FROM login_attempts WHERE key=?", "ip/"+digest("ip")).Scan(&attempts); err != nil || attempts != 3 {
		t.Fatal("password change reset throttling", attempts, err)
	}
}

func TestBootstrapPrincipalRequiresConfiguration(t *testing.T) {
	db := testutil.DB(t)
	if _, err := New(db, "correct-test-password"); err == nil {
		t.Fatal("missing principal accepted")
	}
	if _, err := db.Write.Exec("INSERT INTO admins VALUES(1,'legacy-name','',0)"); err != nil {
		t.Fatal(err)
	}
	m, err := New(db, "correct-test-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = m.Login(t.Context(), "correct-test-password", "ip", ""); err != nil {
		t.Fatal(err)
	}
	var hash string
	if err = db.Read.QueryRow("SELECT password_hash FROM admins WHERE id=1").Scan(&hash); err != nil || !VerifyPassword(hash, "correct-test-password") {
		t.Fatal("configuration was not hashed", err)
	}
}

func TestRateLimitPersistsAcrossRestartAndExpires(t *testing.T) {
	m := fixture(t)
	for range 5 {
		_, _, err := m.Login(t.Context(), "incorrect", "ip", "")
		var application *apperror.Error
		if !errors.As(err, &application) || application.Status != 401 {
			t.Fatal(err)
		}
	}
	m, err := New(m.db, "correct-test-password")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = m.Login(t.Context(), "correct-test-password", "ip", "")
	var application *apperror.Error
	if !errors.As(err, &application) || application.Status != 429 {
		t.Fatal("restart bypassed limit", err)
	}
	var start int64
	if err = m.db.Read.QueryRow("SELECT window_start FROM login_attempts WHERE key=?", "ip/"+digest("ip")).Scan(&start); err != nil {
		t.Fatal(err)
	}
	m.now = func() time.Time { return time.Unix(start+900, 0) }
	if _, _, err = m.Login(t.Context(), "correct-test-password", "ip", ""); err != nil {
		t.Fatal("window failed to expire", err)
	}
}

func TestConcurrentIPAndGlobalRateLimits(t *testing.T) {
	m := fixture(t)
	var wg sync.WaitGroup
	results := make(chan error, 40)
	for range 40 {
		wg.Go(func() { results <- m.reserve(t.Context(), "ip") })
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
			continue
		}
		var application *apperror.Error
		if !errors.As(err, &application) || application.Status != 429 {
			t.Fatal(err)
		}
	}
	if accepted != 5 {
		t.Fatalf("concurrent requests reserved %d attempts, want 5", accepted)
	}
	for i := range 25 {
		if err := m.reserve(t.Context(), fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.reserve(t.Context(), "new-ip"); err == nil {
		t.Fatal("global cap bypassed")
	}
	var attempts int
	if err := m.db.Read.QueryRow("SELECT attempts FROM login_attempts WHERE key='global'").Scan(&attempts); err != nil || attempts != 30 {
		t.Fatal(attempts, err)
	}
}

func TestPasswordVerificationConcurrencyBound(t *testing.T) {
	m := fixture(t)
	m.passwordSlots <- struct{}{}
	m.passwordSlots <- struct{}{}
	_, _, err := m.Login(t.Context(), "correct-test-password", "ip", "")
	var application *apperror.Error
	if !errors.As(err, &application) || application.Status != 429 {
		t.Fatal("verification concurrency limit bypassed", err)
	}
}
func TestSessionHashesRotationCSRFExpiryAndLogout(t *testing.T) {
	m := fixture(t)
	session, cookie, err := m.Login(t.Context(), "correct-test-password", "127.0.0.1", "")
	if err != nil {
		t.Fatal(err)
	}
	if !cookie.Secure || !cookie.HttpOnly || cookie.Path != "/" || cookie.SameSite != 2 {
		t.Fatal("insecure session cookie")
	}
	var stored, csrf string
	if err = m.db.Read.QueryRow("SELECT session_hash,csrf_hash FROM admin_sessions").Scan(&stored, &csrf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cookie.Value, stored) || csrf == session.CSRFToken {
		t.Fatal("plaintext session material stored")
	}
	authenticated, err := m.Authenticate(t.Context(), cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	if !authenticated.CheckCSRF(session.CSRFToken) || authenticated.CheckCSRF("forged") {
		t.Fatal("CSRF not bound to session")
	}
	_, rotated, err := m.Login(t.Context(), "correct-test-password", "127.0.0.1", cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Authenticate(t.Context(), cookie.Value); err == nil {
		t.Fatal("old session survived rotation")
	}
	current, err := m.Authenticate(t.Context(), rotated.Value)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Logout(t.Context(), current); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Authenticate(t.Context(), rotated.Value); err == nil {
		t.Fatal("logged out session accepted")
	}
	_, expiryCookie, err := m.Login(t.Context(), "correct-test-password", "127.0.0.1", "")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	m.now = func() time.Time { return now.Add(13 * time.Hour) }
	if _, err = m.Authenticate(t.Context(), expiryCookie.Value); err == nil {
		t.Fatal("expired session accepted")
	}
}
func TestInvalidCredentialsAndPersistentLoginLimit(t *testing.T) {
	m := fixture(t)
	for range 5 {
		if _, _, err := m.Login(t.Context(), "wrong-password", "ip", ""); err == nil {
			t.Fatal("wrong password accepted")
		}
	}
	_, _, err := m.Login(t.Context(), "correct-test-password", "ip", "")
	var application *apperror.Error
	if !errors.As(err, &application) || application.Status != 429 {
		t.Fatalf("limit missing %v", err)
	}
	if VerifyPassword("bad-format", "correct-test-password") {
		t.Fatal("invalid PHC hash accepted")
	}
	if _, err = m.Authenticate(t.Context(), "forged.cookie"); err == nil {
		t.Fatal("forged cookie accepted")
	}
}
