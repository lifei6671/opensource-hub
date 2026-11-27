package auth

import (
	"errors"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"strings"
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
	manager, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	return manager
}
func TestSessionHashesRotationCSRFExpiryAndLogout(t *testing.T) {
	m := fixture(t)
	session, cookie, err := m.Login(t.Context(), "admin", "correct-test-password", "127.0.0.1", "")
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
	_, rotated, err := m.Login(t.Context(), "admin", "correct-test-password", "127.0.0.1", cookie.Value)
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
	_, expiryCookie, err := m.Login(t.Context(), "admin", "correct-test-password", "127.0.0.1", "")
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
		if _, _, err := m.Login(t.Context(), "admin", "wrong-password", "ip", ""); err == nil {
			t.Fatal("wrong password accepted")
		}
	}
	_, _, err := m.Login(t.Context(), "admin", "correct-test-password", "ip", "")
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
