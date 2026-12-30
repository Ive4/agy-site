-- ============================================================================
-- DevSite Local Daemon SQLite Schema (v1)
-- Stored at ~/.devsite/local.db (WAL mode)
-- ============================================================================

CREATE TABLE IF NOT EXISTS schema_migrations (
    version     INTEGER PRIMARY KEY,
    name        TEXT    NOT NULL,
    checksum    TEXT    NOT NULL,
    applied_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE IF NOT EXISTS local_projects (
    id                     TEXT    PRIMARY KEY,
    name                   TEXT    NOT NULL,
    dir_path               TEXT    NOT NULL UNIQUE,
    project_slug           TEXT    NOT NULL DEFAULT '',
    remote_url             TEXT    NOT NULL DEFAULT '',
    entry_path             TEXT    NOT NULL DEFAULT 'index.html',
    source_type            TEXT    NOT NULL DEFAULT 'static_dir',
    last_published_version INTEGER NOT NULL DEFAULT 0,
    last_published_url     TEXT    NOT NULL DEFAULT '',
    watching               INTEGER NOT NULL DEFAULT 1 CHECK (watching IN (0, 1)),
    last_opened_at         TEXT    NULL,
    last_published_at      TEXT    NULL,
    created_at             TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_local_projects_opened ON local_projects(last_opened_at DESC, created_at DESC);

CREATE TABLE IF NOT EXISTS local_publish_history (
    id               TEXT    PRIMARY KEY,
    local_project_id TEXT    NOT NULL,
    remote_url       TEXT    NOT NULL,
    project_slug     TEXT    NOT NULL,
    version_num      INTEGER NOT NULL,
    preview_url      TEXT    NOT NULL,
    manifest_sha256  TEXT    NOT NULL,
    status           TEXT    NOT NULL DEFAULT 'succeeded',
    created_at       TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    FOREIGN KEY (local_project_id) REFERENCES local_projects(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_local_publish_history_proj ON local_publish_history(local_project_id, created_at DESC);
