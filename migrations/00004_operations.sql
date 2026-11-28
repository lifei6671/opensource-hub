-- +goose Up
ALTER TABLE collections ADD COLUMN resource_uid TEXT NOT NULL DEFAULT '';
-- Reserved legacy namespace + complete 64-bit row identity. Re-running this
-- migration on the same historical snapshot must retain restriction targets.
-- New collections use random UUIDs; IDs from unrelated databases never replay
-- together because security events are isolated by the project's R2 prefix.
UPDATE collections SET resource_uid='00000000-0000-4000-'||substr(printf('%016x',id),1,4)||'-'||substr(printf('%016x',id),5,12);
CREATE UNIQUE INDEX collection_uid ON collections(resource_uid);
ALTER TABLE collections ADD COLUMN created_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE collections ADD COLUMN updated_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alternatives ADD COLUMN updated_at INTEGER NOT NULL DEFAULT 0;
CREATE TABLE collection_slug_aliases(slug TEXT PRIMARY KEY NOT NULL,collection_id INTEGER NOT NULL REFERENCES collections(id));
CREATE TABLE alternative_slug_aliases(slug TEXT PRIMARY KEY NOT NULL,alternative_id INTEGER NOT NULL REFERENCES alternatives(id));
ALTER TABLE asset_sources ADD COLUMN health_failures INTEGER NOT NULL DEFAULT 0;
ALTER TABLE asset_sources ADD COLUMN last_check_error TEXT NOT NULL DEFAULT '';
INSERT INTO settings(key,value) VALUES('public_contact','{"revision":1,"contact_label":"反馈与投诉","contact_url":""}') ON CONFLICT(key) DO NOTHING;
-- +goose StatementBegin
CREATE TRIGGER collection_slug_insert BEFORE INSERT ON collections WHEN EXISTS(SELECT 1 FROM collection_slug_aliases WHERE slug=NEW.slug) BEGIN SELECT RAISE(ABORT,'slug reserved'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER collection_slug_update BEFORE UPDATE OF slug ON collections WHEN EXISTS(SELECT 1 FROM collection_slug_aliases WHERE slug=NEW.slug) BEGIN SELECT RAISE(ABORT,'slug reserved'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER collection_alias_insert BEFORE INSERT ON collection_slug_aliases WHEN EXISTS(SELECT 1 FROM collections WHERE slug=NEW.slug) BEGIN SELECT RAISE(ABORT,'slug reserved'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER alternative_slug_insert BEFORE INSERT ON alternatives WHEN EXISTS(SELECT 1 FROM alternative_slug_aliases WHERE slug=NEW.slug) BEGIN SELECT RAISE(ABORT,'slug reserved'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER alternative_slug_update BEFORE UPDATE OF slug ON alternatives WHEN EXISTS(SELECT 1 FROM alternative_slug_aliases WHERE slug=NEW.slug) BEGIN SELECT RAISE(ABORT,'slug reserved'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER alternative_alias_insert BEFORE INSERT ON alternative_slug_aliases WHEN EXISTS(SELECT 1 FROM alternatives WHERE slug=NEW.slug) BEGIN SELECT RAISE(ABORT,'slug reserved'); END;
-- +goose StatementEnd
-- +goose Down
SELECT RAISE(ABORT, 'schema rollback is unsupported; restore into a new database');
