-- +goose Up
CREATE TABLE settings (key TEXT PRIMARY KEY NOT NULL, value TEXT NOT NULL);
CREATE TABLE media (
 id INTEGER PRIMARY KEY, object_key TEXT NOT NULL UNIQUE, sha256 TEXT NOT NULL,
 content_type TEXT NOT NULL, size_bytes INTEGER NOT NULL CHECK(size_bytes>=0),
 width INTEGER NOT NULL CHECK(width>0), height INTEGER NOT NULL CHECK(height>0),
 source_url TEXT NOT NULL DEFAULT '', rights_note TEXT NOT NULL DEFAULT '',
 created_at INTEGER NOT NULL, unreferenced_at INTEGER
);
CREATE TABLE apps (
 id INTEGER PRIMARY KEY, resource_uid TEXT NOT NULL UNIQUE, slug TEXT NOT NULL UNIQUE,
 name TEXT NOT NULL, name_zh TEXT NOT NULL DEFAULT '', tagline TEXT NOT NULL DEFAULT '',
 description_md TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL DEFAULT 'software',
 website_url TEXT NOT NULL DEFAULT '', license TEXT NOT NULL DEFAULT '', license_url TEXT NOT NULL DEFAULT '',
 pricing_type TEXT NOT NULL DEFAULT 'unknown',
 visibility TEXT NOT NULL DEFAULT 'draft' CHECK(visibility IN ('draft','published','hidden','blocked')),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0), featured INTEGER NOT NULL DEFAULT 0 CHECK(featured IN (0,1)),
 preferred_release_id INTEGER, published_at INTEGER, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL,
 FOREIGN KEY(preferred_release_id,id) REFERENCES releases(id,app_id)
);
CREATE INDEX apps_public ON apps(visibility,published_at);
CREATE TABLE app_slug_aliases (slug TEXT PRIMARY KEY NOT NULL, app_id INTEGER NOT NULL REFERENCES apps(id));
CREATE TABLE app_upstreams (
 id INTEGER PRIMARY KEY, app_id INTEGER NOT NULL REFERENCES apps(id), provider TEXT NOT NULL CHECK(provider='github'),
 external_id TEXT NOT NULL, owner TEXT NOT NULL, repository TEXT NOT NULL, repository_url TEXT NOT NULL,
 role TEXT NOT NULL DEFAULT 'primary', stars INTEGER NOT NULL DEFAULT 0 CHECK(stars>=0),
 upstream_state TEXT NOT NULL DEFAULT 'active' CHECK(upstream_state IN ('active','archived','unavailable','withdrawn')),
 sync_enabled INTEGER NOT NULL DEFAULT 1 CHECK(sync_enabled IN (0,1)), next_sync_at INTEGER NOT NULL DEFAULT 0,
 last_success_at INTEGER, sync_status TEXT NOT NULL DEFAULT 'pending' CHECK(sync_status IN ('pending','running','success','failed')),
 UNIQUE(provider,external_id), UNIQUE(id,app_id)
);
CREATE INDEX upstream_due ON app_upstreams(sync_enabled,next_sync_at);
CREATE INDEX upstream_app ON app_upstreams(app_id);
CREATE TABLE app_platforms (app_id INTEGER NOT NULL REFERENCES apps(id), platform TEXT NOT NULL CHECK(platform IN ('windows','macos','linux','android','ios','web','unknown')), PRIMARY KEY(app_id,platform));
CREATE TABLE categories (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES categories(id), slug TEXT NOT NULL UNIQUE, name TEXT NOT NULL, sort_order INTEGER NOT NULL DEFAULT 0, revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0));
CREATE INDEX category_parent ON categories(parent_id);
CREATE TABLE app_categories (app_id INTEGER NOT NULL REFERENCES apps(id), category_id INTEGER NOT NULL REFERENCES categories(id), PRIMARY KEY(app_id,category_id));
CREATE INDEX app_category_category ON app_categories(category_id);
CREATE TABLE tags (id INTEGER PRIMARY KEY, slug TEXT NOT NULL UNIQUE, name TEXT NOT NULL, revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0));
CREATE TABLE app_tags (app_id INTEGER NOT NULL REFERENCES apps(id), tag_id INTEGER NOT NULL REFERENCES tags(id), PRIMARY KEY(app_id,tag_id));
CREATE INDEX app_tag_tag ON app_tags(tag_id);
CREATE TABLE app_aliases (app_id INTEGER NOT NULL REFERENCES apps(id), alias TEXT NOT NULL, PRIMARY KEY(app_id,alias));
CREATE TABLE releases (
 id INTEGER PRIMARY KEY, app_id INTEGER NOT NULL REFERENCES apps(id), upstream_id INTEGER NOT NULL,
 external_release_id TEXT NOT NULL, tag_name TEXT NOT NULL, title TEXT NOT NULL DEFAULT '', changelog_md TEXT NOT NULL DEFAULT '', changelog_zh TEXT NOT NULL DEFAULT '',
 prerelease INTEGER NOT NULL DEFAULT 0 CHECK(prerelease IN (0,1)), upstream_latest INTEGER NOT NULL DEFAULT 0 CHECK(upstream_latest IN (0,1)), published_at INTEGER,
 visibility TEXT NOT NULL DEFAULT 'draft' CHECK(visibility IN ('draft','published','hidden','blocked')),
 upstream_state TEXT NOT NULL DEFAULT 'active' CHECK(upstream_state IN ('active','unavailable','withdrawn')),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0), synced_at INTEGER NOT NULL,
 FOREIGN KEY(upstream_id,app_id) REFERENCES app_upstreams(id,app_id), UNIQUE(upstream_id,external_release_id), UNIQUE(id,app_id)
);
CREATE INDEX release_public ON releases(app_id,visibility,published_at);
CREATE INDEX release_upstream ON releases(upstream_id);
CREATE TABLE release_assets (
 id INTEGER PRIMARY KEY, release_id INTEGER NOT NULL REFERENCES releases(id), external_asset_id TEXT NOT NULL, filename TEXT NOT NULL,
 platform TEXT NOT NULL DEFAULT 'unknown' CHECK(platform IN ('windows','macos','linux','android','ios','web','unknown')),
 architecture TEXT NOT NULL DEFAULT 'unknown' CHECK(architecture IN ('x64','arm64','x86','armv7','universal','unknown')),
 format TEXT NOT NULL DEFAULT '', package_type TEXT NOT NULL DEFAULT 'other' CHECK(package_type IN ('installer','portable','archive','source','checksum','signature','debug','other')),
 size_bytes INTEGER NOT NULL CHECK(size_bytes>=0), sha256 TEXT, checksum_source TEXT NOT NULL DEFAULT '', official_url TEXT NOT NULL,
 upstream_updated_at INTEGER NOT NULL, classification_source TEXT NOT NULL DEFAULT 'unknown' CHECK(classification_source IN ('manual','project_rule','generic_rule','unknown')),
 recommended INTEGER NOT NULL DEFAULT 0 CHECK(recommended IN (0,1)),
 visibility TEXT NOT NULL DEFAULT 'draft' CHECK(visibility IN ('draft','published','hidden','blocked')),
 upstream_state TEXT NOT NULL DEFAULT 'active' CHECK(upstream_state IN ('active','unavailable','withdrawn')),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0), UNIQUE(release_id,external_asset_id)
);
CREATE INDEX asset_public ON release_assets(release_id,visibility);
CREATE TABLE asset_rules (id INTEGER PRIMARY KEY, app_id INTEGER NOT NULL REFERENCES apps(id), priority INTEGER NOT NULL DEFAULT 0, pattern TEXT NOT NULL, platform TEXT NOT NULL, architecture TEXT NOT NULL, package_type TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0,1)), revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0));
CREATE INDEX rule_app ON asset_rules(app_id);
CREATE TABLE download_providers (
 id INTEGER PRIMARY KEY, name TEXT NOT NULL, resource_uid TEXT NOT NULL UNIQUE,
 type TEXT NOT NULL CHECK(type IN ('official','mirror','github_proxy')), host TEXT NOT NULL, url_template TEXT,
 priority INTEGER NOT NULL DEFAULT 0, enabled INTEGER NOT NULL DEFAULT 0 CHECK(enabled IN (0,1)),
 approval_state TEXT NOT NULL DEFAULT 'pending' CHECK(approval_state IN ('pending','approved','rejected')), authorization_note TEXT NOT NULL DEFAULT '',
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0), health_status TEXT NOT NULL DEFAULT 'unknown' CHECK(health_status IN ('unknown','healthy','degraded','unavailable')), checked_at INTEGER
);
CREATE TABLE asset_sources (
 id INTEGER PRIMARY KEY, asset_id INTEGER NOT NULL REFERENCES release_assets(id), provider_id INTEGER NOT NULL REFERENCES download_providers(id), url TEXT NOT NULL,
 enabled INTEGER NOT NULL DEFAULT 0 CHECK(enabled IN (0,1)), approval_state TEXT NOT NULL DEFAULT 'pending' CHECK(approval_state IN ('pending','approved','rejected')),
 asset_fingerprint TEXT NOT NULL, provider_revision INTEGER NOT NULL CHECK(provider_revision>0), revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0),
 health_status TEXT NOT NULL DEFAULT 'unknown' CHECK(health_status IN ('unknown','healthy','degraded','unavailable')), checked_at INTEGER,
 UNIQUE(asset_id,provider_id,url)
);
CREATE INDEX source_provider ON asset_sources(provider_id);
CREATE TABLE app_media (app_id INTEGER NOT NULL REFERENCES apps(id), media_id INTEGER NOT NULL REFERENCES media(id), role TEXT NOT NULL, sort_order INTEGER NOT NULL DEFAULT 0, alt_text TEXT NOT NULL DEFAULT '', PRIMARY KEY(app_id,media_id,role));
CREATE INDEX app_media_media ON app_media(media_id);
CREATE TABLE alternatives (id INTEGER PRIMARY KEY, slug TEXT NOT NULL UNIQUE, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0));
CREATE TABLE app_alternatives (app_id INTEGER NOT NULL REFERENCES apps(id), alternative_id INTEGER NOT NULL REFERENCES alternatives(id), reason TEXT NOT NULL DEFAULT '', PRIMARY KEY(app_id,alternative_id));
CREATE INDEX app_alternative_alternative ON app_alternatives(alternative_id);
CREATE TABLE collections (id INTEGER PRIMARY KEY, slug TEXT NOT NULL UNIQUE, title TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', visibility TEXT NOT NULL DEFAULT 'draft' CHECK(visibility IN ('draft','published','hidden','blocked')), revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0), cover_media_id INTEGER REFERENCES media(id));
CREATE INDEX collection_cover ON collections(cover_media_id);
CREATE TABLE collection_apps (collection_id INTEGER NOT NULL REFERENCES collections(id), app_id INTEGER NOT NULL REFERENCES apps(id), sort_order INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(collection_id,app_id));
CREATE INDEX collection_app_app ON collection_apps(app_id);
CREATE TABLE articles (id INTEGER PRIMARY KEY, title TEXT NOT NULL, url TEXT NOT NULL UNIQUE, published_at INTEGER, cover_media_id INTEGER REFERENCES media(id), revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0));
CREATE INDEX article_cover ON articles(cover_media_id);
CREATE TABLE app_articles (app_id INTEGER NOT NULL REFERENCES apps(id), article_id INTEGER NOT NULL REFERENCES articles(id), sort_order INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(app_id,article_id));
CREATE INDEX app_article_article ON app_articles(article_id);
CREATE TABLE sync_jobs (
 id INTEGER PRIMARY KEY, upstream_id INTEGER NOT NULL REFERENCES app_upstreams(id), kind TEXT NOT NULL,
 state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','running','retry_wait','success','failed')),
 attempt INTEGER NOT NULL DEFAULT 0 CHECK(attempt>=0), next_run_at INTEGER NOT NULL, lease_until INTEGER, lease_token TEXT, last_error TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE INDEX jobs_due ON sync_jobs(state,next_run_at);
CREATE UNIQUE INDEX jobs_active ON sync_jobs(upstream_id,kind) WHERE state IN ('pending','running','retry_wait');
CREATE TABLE sync_http_cache (upstream_id INTEGER NOT NULL REFERENCES app_upstreams(id), request_key TEXT NOT NULL, etag TEXT NOT NULL DEFAULT '', last_modified TEXT NOT NULL DEFAULT '', checked_at INTEGER NOT NULL, PRIMARY KEY(upstream_id,request_key));
CREATE TABLE daily_site_stats (date TEXT NOT NULL, metric TEXT NOT NULL CHECK(metric IN ('page_view','download_click')), count INTEGER NOT NULL DEFAULT 0 CHECK(count>=0), PRIMARY KEY(date,metric));
CREATE TABLE daily_app_stats (date TEXT NOT NULL, app_id INTEGER NOT NULL REFERENCES apps(id), metric TEXT NOT NULL CHECK(metric IN ('page_view','download_click')), count INTEGER NOT NULL DEFAULT 0 CHECK(count>=0), PRIMARY KEY(date,app_id,metric));
CREATE INDEX app_stats_app ON daily_app_stats(app_id);
CREATE TABLE daily_source_stats (date TEXT NOT NULL, source_id INTEGER NOT NULL REFERENCES asset_sources(id), count INTEGER NOT NULL DEFAULT 0 CHECK(count>=0), PRIMARY KEY(date,source_id));
CREATE INDEX source_stats_source ON daily_source_stats(source_id);
CREATE TABLE security_event_outbox (
 event_uid TEXT PRIMARY KEY NOT NULL, resource_key TEXT NOT NULL, action TEXT NOT NULL, reason TEXT NOT NULL, payload_json TEXT NOT NULL,
 created_at INTEGER NOT NULL, uploaded_at INTEGER, attempt INTEGER NOT NULL DEFAULT 0, next_attempt_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX event_upload ON security_event_outbox(uploaded_at,next_attempt_at);
-- Durable unmatched restrictions survive replay and must be checked by P1 import/sync.
CREATE TABLE security_restrictions (event_uid TEXT PRIMARY KEY NOT NULL, resource_key TEXT NOT NULL, payload_json TEXT NOT NULL, matched_at INTEGER);
CREATE INDEX restriction_resource ON security_restrictions(resource_key);
CREATE TABLE admins (id INTEGER PRIMARY KEY CHECK(id=1), username TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE admin_sessions (session_hash TEXT PRIMARY KEY NOT NULL, admin_id INTEGER NOT NULL REFERENCES admins(id), csrf_hash TEXT NOT NULL, expires_at INTEGER NOT NULL, revoked INTEGER NOT NULL DEFAULT 0 CHECK(revoked IN (0,1)));
CREATE INDEX session_admin ON admin_sessions(admin_id);
CREATE TABLE audit_logs (id INTEGER PRIMARY KEY, actor_id INTEGER REFERENCES admins(id), action TEXT NOT NULL, entity_type TEXT NOT NULL, entity_id TEXT NOT NULL, summary TEXT NOT NULL, before_json TEXT NOT NULL DEFAULT '{}', after_json TEXT NOT NULL DEFAULT '{}', created_at INTEGER NOT NULL);
CREATE INDEX audit_time ON audit_logs(created_at);
CREATE VIRTUAL TABLE app_search USING fts5(name, aliases, alternatives, tags, tagline, body, tokenize='unicode61');

-- +goose Down
-- Production schema rollback is deliberately unsupported. Recover into a new database.
SELECT RAISE(ABORT, 'schema rollback is unsupported; restore into a new database');
