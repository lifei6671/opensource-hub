package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
)

const CookieName = "__Host-hub_session"
const Lifetime = 12 * time.Hour

type Session struct {
	AdminID        int64     `json:"-"`
	CSRFToken      string    `json:"csrf_token"`
	ExpiresAt      time.Time `json:"expires_at"`
	hash, csrfHash string
}
type Manager struct {
	db            *database.DB
	passwordSlots chan struct{}
	now           func() time.Time
	passwordHash  string
}

// New binds the sole administrative principal to the configured password.
// The database hash is a cache, never an alternate source of credentials.
func New(db *database.DB, password string) (*Manager, error) {
	if len(password) < 16 || len(password) > 1024 {
		return nil, errors.New("ADMIN_PASSWORD must contain 16–1024 bytes; no default password")
	}
	ctx := context.Background()
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var stored string
	if err = tx.QueryRowContext(ctx, "SELECT password_hash FROM admins WHERE id=1").Scan(&stored); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("administrator principal missing; run ops init")
		}
		return nil, err
	}
	if !VerifyPassword(stored, password) {
		stored, err = HashPassword(password)
		if err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE admins SET password_hash=? WHERE id=1", stored); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM admin_sessions"); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO audit_logs(actor_id,action,entity_type,entity_id,summary,created_at) VALUES(1,'auth.password_configured','admin','1','配置管理密码并撤销旧会话',?)`, time.Now().Unix()); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &Manager{db: db, passwordSlots: make(chan struct{}, 2), now: time.Now, passwordHash: stored}, nil
}
func digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func token() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func unauthorized() error {
	return &apperror.Error{Status: 401, Code: "unauthorized", Message: "请登录管理后台"}
}
func limited() error {
	return &apperror.Error{Status: 429, Code: "login_rate_limited", Message: "登录尝试过于频繁，请稍后重试"}
}

func (m *Manager) reserve(ctx context.Context, clientIP string) error {
	now := m.now().Unix()
	tx, err := m.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM login_attempts WHERE window_start<=?", now-900); err != nil {
		return err
	}
	for key, limit := range map[string]int{"ip/" + digest(clientIP): 5, "global": 30} {
		var n int
		err = tx.QueryRowContext(ctx, `INSERT INTO login_attempts(key,window_start,attempts) VALUES(?,?,1) ON CONFLICT(key) DO UPDATE SET attempts=attempts+1 RETURNING attempts`, key, now).Scan(&n)
		if err != nil {
			return err
		}
		if n > limit {
			return limited()
		}
	}
	return tx.Commit()
}
func (m *Manager) Login(ctx context.Context, password, clientIP, oldCookie string) (Session, *http.Cookie, error) {
	var session Session
	if len(password) > 1024 {
		return session, nil, unauthorized()
	}
	if err := m.reserve(ctx, clientIP); err != nil {
		return session, nil, err
	}
	select {
	case m.passwordSlots <- struct{}{}:
		defer func() { <-m.passwordSlots }()
	default:
		return session, nil, limited()
	}
	if !VerifyPassword(m.passwordHash, password) {
		return session, nil, &apperror.Error{Status: 401, Code: "unauthorized", Message: "密码不正确"}
	}
	const id int64 = 1
	raw, err := token()
	if err != nil {
		return session, nil, err
	}
	csrf, err := token()
	if err != nil {
		return session, nil, err
	}
	expires := m.now().Add(Lifetime).UTC()
	tx, err := m.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return session, nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM admin_sessions WHERE expires_at<=? OR revoked=1", m.now().Unix()); err != nil {
		return session, nil, err
	}
	// Successful login rotates the current cookie and revokes its previous session.
	if previous, _, ok := splitCookie(oldCookie); ok {
		if _, err = tx.ExecContext(ctx, "UPDATE admin_sessions SET revoked=1 WHERE session_hash=?", digest(previous)); err != nil {
			return session, nil, err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO admin_sessions(session_hash,admin_id,csrf_hash,expires_at) VALUES(?,?,?,?)", digest(raw), id, digest(csrf), expires.Unix()); err != nil {
		return session, nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO audit_logs(actor_id,action,entity_type,entity_id,summary,created_at) VALUES(?,'auth.login','admin',?,'管理员登录',?)", id, id, m.now().Unix()); err != nil {
		return session, nil, err
	}
	if err = tx.Commit(); err != nil {
		return session, nil, err
	}
	session = Session{AdminID: id, CSRFToken: csrf, ExpiresAt: expires, hash: digest(raw), csrfHash: digest(csrf)}
	return session, &http.Cookie{Name: CookieName, Value: raw + "." + csrf, Path: "/", MaxAge: int(Lifetime.Seconds()), Expires: expires, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}, nil
}
func splitCookie(cookie string) (string, string, bool) {
	parts := strings.Split(cookie, ".")
	if len(parts) != 2 {
		return "", "", false
	}
	for _, s := range parts {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil || len(b) != 32 {
			return "", "", false
		}
	}
	return parts[0], parts[1], true
}
func (m *Manager) Authenticate(ctx context.Context, cookie string) (Session, error) {
	var s Session
	raw, csrf, ok := splitCookie(cookie)
	if !ok {
		return s, unauthorized()
	}
	var expires int64
	err := m.db.Read.QueryRowContext(ctx, `SELECT admin_id,csrf_hash,expires_at FROM admin_sessions WHERE session_hash=? AND admin_id=1 AND revoked=0 AND expires_at>?`, digest(raw), m.now().Unix()).Scan(&s.AdminID, &s.csrfHash, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return s, unauthorized()
	}
	if err != nil {
		return s, err
	}
	if subtle.ConstantTimeCompare([]byte(digest(csrf)), []byte(s.csrfHash)) != 1 {
		return s, unauthorized()
	}
	s.CSRFToken = csrf
	s.hash = digest(raw)
	s.ExpiresAt = time.Unix(expires, 0).UTC()
	return s, nil
}
func (s Session) CheckCSRF(token string) bool {
	return token != "" && subtle.ConstantTimeCompare([]byte(digest(token)), []byte(s.csrfHash)) == 1
}
func (m *Manager) Logout(ctx context.Context, s Session) error {
	_, err := m.db.Write.ExecContext(ctx, "UPDATE admin_sessions SET revoked=1 WHERE session_hash=?", s.hash)
	return err
}
func ClearCookie() *http.Cookie {
	return &http.Cookie{Name: CookieName, Value: "", Path: "/", MaxAge: -1, Expires: time.Unix(1, 0), Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}
