-- ============================================================================
-- DevSite Remote Server SQLite Schema (v2: Collaboration & Handoff Specs)
-- ============================================================================

-- 1. Extend projects with folder organization, tags, demand lifecycle status, and project-level PRD markdown
ALTER TABLE projects ADD COLUMN folder TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN tags_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE projects ADD COLUMN demand_status TEXT NOT NULL DEFAULT 'draft'
    CHECK (demand_status IN ('draft', 'review', 'approved', 'archived'));
ALTER TABLE projects ADD COLUMN spec_markdown TEXT NOT NULL DEFAULT '';

-- 2. Extend comments with spec/review kind, category, threading, highlight box, role, persistence, pin numbering, and updated_at
ALTER TABLE comments ADD COLUMN kind TEXT NOT NULL DEFAULT 'review'
    CHECK (kind IN ('spec', 'review'));
ALTER TABLE comments ADD COLUMN category TEXT NOT NULL DEFAULT 'general'
    CHECK (category IN ('general', 'business_rule', 'interaction', 'api', 'edge_case', 'design', 'question'));
ALTER TABLE comments ADD COLUMN parent_id TEXT NULL REFERENCES comments(id) ON DELETE CASCADE;
ALTER TABLE comments ADD COLUMN anchor_w REAL NULL
    CHECK (anchor_w IS NULL OR (anchor_w >= 0.0 AND anchor_w <= 1.0));
ALTER TABLE comments ADD COLUMN anchor_h REAL NULL
    CHECK (anchor_h IS NULL OR (anchor_h >= 0.0 AND anchor_h <= 1.0));
ALTER TABLE comments ADD COLUMN anchor_label TEXT NOT NULL DEFAULT '';
ALTER TABLE comments ADD COLUMN author_role TEXT NOT NULL DEFAULT 'reviewer'
    CHECK (author_role IN ('pm', 'dev', 'reviewer', 'ai'));
ALTER TABLE comments ADD COLUMN persistent INTEGER NOT NULL DEFAULT 0
    CHECK (persistent IN (0, 1));
ALTER TABLE comments ADD COLUMN pin_number INTEGER NOT NULL DEFAULT 0
    CHECK (pin_number >= 0);
ALTER TABLE comments ADD COLUMN updated_at TEXT NOT NULL DEFAULT '';

-- Backfill updated_at for any pre-existing comments
UPDATE comments SET updated_at = created_at WHERE updated_at = '';

-- 3. Online per-page PRD specifications
CREATE TABLE IF NOT EXISTS page_specs (
    id            TEXT PRIMARY KEY,
    project_id    TEXT NOT NULL,
    page_path     TEXT NOT NULL,
    title         TEXT NOT NULL DEFAULT '',
    spec_markdown TEXT NOT NULL DEFAULT '',
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    UNIQUE (project_id, page_path),
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE
);

-- 4. Outbound webhooks for collaboration notifications
CREATE TABLE IF NOT EXISTS webhooks (
    id          TEXT    PRIMARY KEY,
    name        TEXT    NOT NULL,
    url         TEXT    NOT NULL,
    provider    TEXT    NOT NULL DEFAULT 'generic'
                CHECK (provider IN ('generic', 'feishu', 'wecom', 'dingtalk')),
    events_json TEXT    NOT NULL DEFAULT '["version.published","project.status_changed","comment.created"]',
    secret      TEXT    NOT NULL DEFAULT '',
    enabled     INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

-- 5. Indexes for filtering, threading, inheritance, and page spec lookup
CREATE INDEX IF NOT EXISTS idx_projects_folder ON projects(folder);
CREATE INDEX IF NOT EXISTS idx_projects_demand_status ON projects(demand_status);
CREATE INDEX IF NOT EXISTS idx_comments_parent ON comments(parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_comments_persistent ON comments(project_id, persistent) WHERE persistent = 1;
CREATE INDEX IF NOT EXISTS idx_page_specs_project ON page_specs(project_id, page_path);
