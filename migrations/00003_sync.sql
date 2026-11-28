-- +goose Up
ALTER TABLE app_upstreams ADD COLUMN metadata_checked_at INTEGER;
ALTER TABLE app_upstreams ADD COLUMN next_full_scan_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE app_upstreams ADD COLUMN unavailable_since INTEGER;
ALTER TABLE app_upstreams ADD COLUMN unavailable_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE apps ADD COLUMN preferred_release_override_id INTEGER REFERENCES releases(id);
UPDATE apps SET preferred_release_override_id=preferred_release_id WHERE preferred_release_id IS NOT NULL;
ALTER TABLE sync_jobs ADD COLUMN priority INTEGER NOT NULL DEFAULT 20;
ALTER TABLE sync_jobs ADD COLUMN progress_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE sync_jobs ADD COLUMN request_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sync_jobs ADD COLUMN not_modified_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sync_http_cache ADD COLUMN body BLOB;
ALTER TABLE sync_http_cache ADD COLUMN next_key TEXT NOT NULL DEFAULT '';
CREATE TABLE sync_stage (
 job_id INTEGER NOT NULL REFERENCES sync_jobs(id) ON DELETE CASCADE,
 kind TEXT NOT NULL CHECK(kind IN ('release','asset')), external_id TEXT NOT NULL,
 parent_id TEXT NOT NULL DEFAULT '', payload_json TEXT NOT NULL,
 PRIMARY KEY(job_id,kind,external_id)
);
CREATE INDEX stage_parent ON sync_stage(job_id,kind,parent_id,external_id);
ALTER TABLE releases ADD COLUMN sync_complete INTEGER NOT NULL DEFAULT 1 CHECK(sync_complete IN (0,1));
ALTER TABLE releases ADD COLUMN seen_scan TEXT NOT NULL DEFAULT '';
ALTER TABLE releases ADD COLUMN missing_since INTEGER;
ALTER TABLE releases ADD COLUMN missing_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE release_assets ADD COLUMN seen_scan TEXT NOT NULL DEFAULT '';
ALTER TABLE release_assets ADD COLUMN missing_since INTEGER;
ALTER TABLE release_assets ADD COLUMN missing_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE release_assets ADD COLUMN recommendation_manual INTEGER NOT NULL DEFAULT 0 CHECK(recommendation_manual IN (0,1));
CREATE TABLE sync_logs (
 id INTEGER PRIMARY KEY, job_id INTEGER NOT NULL REFERENCES sync_jobs(id) ON DELETE CASCADE,
 outcome TEXT NOT NULL, message TEXT NOT NULL, created_at INTEGER NOT NULL
);
CREATE INDEX sync_log_time ON sync_logs(created_at);

-- +goose Down
SELECT RAISE(ABORT, 'schema rollback is unsupported; restore into a new database');
