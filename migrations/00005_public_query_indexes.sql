-- +goose Up
-- Cover publication checks/counts without reading each app's Markdown body.
CREATE INDEX apps_public_updated ON apps(visibility,approval_state,updated_at DESC,id DESC);
CREATE INDEX apps_public_featured ON apps(visibility,approval_state,featured,id DESC);
CREATE INDEX apps_public_search ON apps(visibility,approval_state,name,name_zh);
-- Exact alias priority must not lowercase and scan every alias per search.
-- Include alias so substring fallback also remains a covering scan.
CREATE INDEX app_aliases_lower ON app_aliases(lower(alias),app_id,alias);

-- +goose Down
SELECT RAISE(ABORT, 'schema rollback is unsupported; restore into a new database');
