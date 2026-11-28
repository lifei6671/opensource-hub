package editorial

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
	"net/mail"
	"net/url"
	"strings"
)

type Contact struct {
	Revision int64  `json:"revision"`
	Label    string `json:"contact_label"`
	URL      string `json:"contact_url"`
}

func contactTx(ctx context.Context, tx *sql.Tx) (Contact, error) {
	c := Contact{Revision: 1, Label: "反馈与投诉"}
	var raw string
	e := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='public_contact'").Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return c, nil
	}
	if e != nil {
		return c, e
	}
	e = json.Unmarshal([]byte(raw), &c)
	return c, e
}
func (s *Groups) Contact(ctx context.Context) (Contact, error) {
	tx, e := s.DB.Read.BeginTx(ctx, nil)
	if e != nil {
		return Contact{}, e
	}
	defer tx.Rollback()
	c, e := contactTx(ctx, tx)
	if e != nil {
		return c, e
	}
	return c, tx.Commit()
}
func (s *Groups) SaveContact(ctx context.Context, c Contact, actor int64) (Contact, error) {
	c.Label = strings.TrimSpace(c.Label)
	if c.Revision < 1 || c.Label == "" || len(c.Label) > 100 || len(c.URL) > 2000 {
		return c, apperror.Invalid("联系渠道字段无效")
	}
	if c.URL != "" {
		u, e := url.Parse(c.URL)
		if e != nil || u.User != nil || u.Fragment != "" {
			return c, apperror.Invalid("联系地址无效")
		}
		if u.Scheme == "mailto" {
			address, e := mail.ParseAddress(u.Opaque)
			if e != nil || address.Address != u.Opaque || u.RawQuery != "" || strings.ContainsAny(c.URL, "\r\n") {
				return c, apperror.Invalid("邮箱地址无效")
			}
		} else if u.Scheme != "https" || u.Host == "" {
			return c, apperror.Invalid("仅支持HTTPS或邮箱渠道")
		}
	}
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return c, e
	}
	defer tx.Rollback()
	old, e := contactTx(ctx, tx)
	if e != nil {
		return c, e
	}
	if old.Revision != c.Revision {
		return c, apperror.Conflict()
	}
	c.Revision++
	raw, e := json.Marshal(c)
	if e != nil {
		return c, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES('public_contact',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(raw)); e != nil {
		return c, e
	}
	if e = database.Audit(ctx, tx, actor, "contact.save", "settings", 0, old, c); e != nil {
		return c, e
	}
	return c, tx.Commit()
}
