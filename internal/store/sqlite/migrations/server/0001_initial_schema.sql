-- ============================================================================
-- DevSite Remote Server SQLite Schema (v1)
-- Required connection PRAGMAs:
--   PRAGMA foreign_keys = ON;
--   PRAGMA journal_mode = WAL;
--   PRAGMA busy_timeout = 5000;
--   PRAGMA synchronous = NORMAL;
-- ============================================================================

-- 0. Schema migrations table
CREATE TABLE IF NOT EXISTS schema_migrations (
    version     INTEGER PRIMARY KEY,
    name        TEXT    NOT NULL,
    checksum    TEXT    NOT NULL,
    applied_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

-- 1. Prototype projects table
CREATE TABLE IF NOT EXISTS projects (
    id                TEXT PRIMARY KEY,
    slug              TEXT NOT NULL UNIQUE,
    name              TEXT NOT NULL,
    description       TEXT NOT NULL DEFAULT '',
    active_version_id TEXT NULL,
    access_mode       TEXT NOT NULL DEFAULT 'public'
                      CHECK (access_mode IN ('public', 'password', 'token')),
    password_hash     TEXT NULL,
    expires_at        TEXT NULL,
    created_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    FOREIGN KEY (active_version_id) REFERENCES versions(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_projects_updated_at ON projects(updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_projects_expires_at ON projects(expires_at) WHERE expires_at IS NOT NULL;

-- 2. Immutable prototype versions table
CREATE TABLE IF NOT EXISTS versions (
    id              TEXT    PRIMARY KEY,
    project_id      TEXT    NOT NULL,
    version_num     INTEGER NOT NULL CHECK (version_num >= 1),
    label           TEXT    NOT NULL DEFAULT '',
    entry_path      TEXT    NOT NULL DEFAULT 'index.html',
    file_count      INTEGER NOT NULL CHECK (file_count >= 0),
    total_bytes     INTEGER NOT NULL CHECK (total_bytes >= 0),
    manifest_sha256 TEXT    NOT NULL CHECK (length(manifest_sha256) = 64),
    source_type     TEXT    NOT NULL DEFAULT 'static_dir'
                    CHECK (source_type IN ('single_html', 'static_dir', 'axure', 'spa_static', 'zip_archive')),
    changelog       TEXT    NOT NULL DEFAULT '',
    created_at      TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    UNIQUE (project_id, version_num)
);

CREATE INDEX IF NOT EXISTS idx_versions_project_created ON versions(project_id, version_num DESC);
CREATE INDEX IF NOT EXISTS idx_versions_manifest ON versions(project_id, manifest_sha256);

-- 3. CAS content-addressed blobs table
CREATE TABLE IF NOT EXISTS blobs (
    sha256       TEXT    PRIMARY KEY CHECK (length(sha256) = 64),
    size_bytes   INTEGER NOT NULL CHECK (size_bytes >= 0),
    content_type TEXT    NOT NULL DEFAULT 'application/octet-stream',
    storage_key  TEXT    NOT NULL UNIQUE,
    ref_count    INTEGER NOT NULL DEFAULT 0 CHECK (ref_count >= 0),
    created_at   TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_blobs_gc ON blobs(ref_count, created_at) WHERE ref_count = 0;

-- 4. Version file manifest mapping table
CREATE TABLE IF NOT EXISTS version_files (
    version_id   TEXT    NOT NULL,
    rel_path     TEXT    NOT NULL,
    sha256       TEXT    NOT NULL,
    size_bytes   INTEGER NOT NULL CHECK (size_bytes >= 0),
    content_type TEXT    NOT NULL DEFAULT 'application/octet-stream',
    PRIMARY KEY (version_id, rel_path),
    FOREIGN KEY (version_id) REFERENCES versions(id) ON DELETE CASCADE,
    FOREIGN KEY (sha256)     REFERENCES blobs(sha256) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_version_files_sha256 ON version_files(sha256);

-- 5. Independent share links table (/l/<token>)
CREATE TABLE IF NOT EXISTS share_links (
    id            TEXT    PRIMARY KEY,
    project_id    TEXT    NOT NULL,
    version_id    TEXT    NULL,
    token         TEXT    NOT NULL UNIQUE,
    access_mode   TEXT    NOT NULL DEFAULT 'public'
                  CHECK (access_mode IN ('public', 'password', 'token')),
    password_hash TEXT    NULL,
    expires_at    TEXT    NULL,
    view_count    INTEGER NOT NULL DEFAULT 0 CHECK (view_count >= 0),
    revoked_at    TEXT    NULL,
    created_at    TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (version_id) REFERENCES versions(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_share_links_project ON share_links(project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_share_links_active  ON share_links(token) WHERE revoked_at IS NULL;

-- 6. Visitor anchored comments table
CREATE TABLE IF NOT EXISTS comments (
    id          TEXT    PRIMARY KEY,
    project_id  TEXT    NOT NULL,
    version_id  TEXT    NOT NULL,
    page_path   TEXT    NOT NULL DEFAULT '/',
    author_name TEXT    NOT NULL,
    body        TEXT    NOT NULL,
    anchor_x    REAL    NULL CHECK (anchor_x IS NULL OR (anchor_x >= 0.0 AND anchor_x <= 1.0)),
    anchor_y    REAL    NULL CHECK (anchor_y IS NULL OR (anchor_y >= 0.0 AND anchor_y <= 1.0)),
    resolved    INTEGER NOT NULL DEFAULT 0 CHECK (resolved IN (0, 1)),
    created_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (version_id) REFERENCES versions(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_comments_project_version ON comments(project_id, version_id, resolved, created_at DESC);

-- 7. API authentication tokens table
CREATE TABLE IF NOT EXISTS api_tokens (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    token_prefix TEXT NOT NULL,
    token_hash   TEXT NOT NULL UNIQUE,
    scopes       TEXT NOT NULL DEFAULT 'read,publish,comment',
    last_used_at TEXT NULL,
    expires_at   TEXT NULL,
    revoked_at   TEXT NULL,
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_api_tokens_active ON api_tokens(revoked_at, expires_at);

-- 8. Audit logs table
CREATE TABLE IF NOT EXISTS audit_logs (
    id          TEXT PRIMARY KEY,
    action      TEXT NOT NULL,
    actor       TEXT NOT NULL,
    target_type TEXT NOT NULL,
    target_id   TEXT NOT NULL,
    detail_json TEXT NOT NULL DEFAULT '{}',
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON audit_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_target  ON audit_logs(target_type, target_id, created_at DESC);

-- 9. Two-phase incremental publish upload sessions table
CREATE TABLE IF NOT EXISTS upload_sessions (
    id              TEXT    PRIMARY KEY,
    project_slug    TEXT    NOT NULL,
    project_name    TEXT    NOT NULL DEFAULT '',
    auto_create     INTEGER NOT NULL DEFAULT 1 CHECK (auto_create IN (0, 1)),
    source_type     TEXT    NOT NULL DEFAULT 'static_dir'
                    CHECK (source_type IN ('single_html', 'static_dir', 'axure', 'spa_static', 'zip_archive')),
    entry_path      TEXT    NOT NULL DEFAULT 'index.html',
    manifest_sha256 TEXT    NOT NULL CHECK (length(manifest_sha256) = 64),
    files_json      TEXT    NOT NULL,
    total_bytes     INTEGER NOT NULL DEFAULT 0 CHECK (total_bytes >= 0),
    expires_at      TEXT    NOT NULL,
    created_at      TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_upload_sessions_expires ON upload_sessions(expires_at);
