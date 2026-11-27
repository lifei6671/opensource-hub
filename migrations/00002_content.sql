-- +goose Up
ALTER TABLE apps ADD COLUMN approval_state TEXT NOT NULL DEFAULT 'pending' CHECK(approval_state IN ('pending','approved','rejected'));
ALTER TABLE media ADD COLUMN revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0);
ALTER TABLE media ADD COLUMN deleted_at INTEGER;
CREATE TABLE login_attempts (key TEXT PRIMARY KEY NOT NULL, window_start INTEGER NOT NULL, attempts INTEGER NOT NULL CHECK(attempts>0));
CREATE INDEX session_expiry ON admin_sessions(expires_at);

-- Reserve every current and historic slug across both tables.
-- +goose StatementBegin
CREATE TRIGGER app_slug_reserved_insert BEFORE INSERT ON apps
WHEN EXISTS(SELECT 1 FROM app_slug_aliases WHERE slug=NEW.slug)
BEGIN SELECT RAISE(ABORT,'slug is reserved'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER app_slug_reserved_update BEFORE UPDATE OF slug ON apps
WHEN EXISTS(SELECT 1 FROM app_slug_aliases WHERE slug=NEW.slug)
BEGIN SELECT RAISE(ABORT,'slug is reserved'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER alias_slug_reserved BEFORE INSERT ON app_slug_aliases
WHEN EXISTS(SELECT 1 FROM apps WHERE slug=NEW.slug)
BEGIN SELECT RAISE(ABORT,'slug is reserved'); END;
-- +goose StatementEnd

-- +goose Down
SELECT RAISE(ABORT,'schema rollback is unsupported; restore into a new database');
