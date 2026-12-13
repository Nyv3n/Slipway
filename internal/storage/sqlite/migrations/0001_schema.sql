-- Slipway 3 baseline. The webmcp-kit reference schema (accounts, allow-list, sessions, OAuth, device
-- requests, audit) is applied first in the same migration; this file adds Slipway's own tables.
-- Times are Unix milliseconds (UTC). STRICT tables enforce column types. Secrets are stored as SHA-256
-- hashes only.

-- Allow-list rules beyond the kit's length check: one lowercased, trimmed address without spaces and
-- one of Slipway's sources.
CREATE TRIGGER allowlist_entry_valid_insert BEFORE INSERT ON allowlist_entry
WHEN NEW.email <> lower(trim(NEW.email)) OR instr(NEW.email, ' ') > 0
  OR length(NEW.email) - length(replace(NEW.email, '@', '')) <> 1
  OR NEW.source NOT IN ('admin', 'bootstrap', 'member')
BEGIN
    SELECT RAISE(ABORT, 'allowlist_entry: email must be one lowercased address; source admin, bootstrap or member');
END;

CREATE TRIGGER allowlist_entry_valid_update BEFORE UPDATE ON allowlist_entry
WHEN NEW.email <> lower(trim(NEW.email)) OR instr(NEW.email, ' ') > 0
  OR length(NEW.email) - length(replace(NEW.email, '@', '')) <> 1
  OR NEW.source NOT IN ('admin', 'bootstrap', 'member')
BEGIN
    SELECT RAISE(ABORT, 'allowlist_entry: email must be one lowercased address; source admin, bootstrap or member');
END;

CREATE TABLE project (
    id           INTEGER PRIMARY KEY,
    name         TEXT    NOT NULL UNIQUE,
    display_name TEXT    NOT NULL,
    description  TEXT    NOT NULL DEFAULT '',
    visibility   TEXT    NOT NULL DEFAULT 'internal' CHECK (visibility IN ('internal', 'private')),
    state        TEXT    NOT NULL CHECK (state IN ('active', 'trashed')),
    trashed_at   INTEGER,
    purge_at     INTEGER,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL
) STRICT;

CREATE TABLE version (
    id             INTEGER PRIMARY KEY,
    project_id     INTEGER NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    version        TEXT    NOT NULL,
    rel            INTEGER NOT NULL,
    maj            INTEGER NOT NULL,
    min            INTEGER NOT NULL,
    channel_rank   INTEGER NOT NULL CHECK (channel_rank BETWEEN 0 AND 3), -- alpha, beta, rc, release
    channel_num    INTEGER NOT NULL CHECK (channel_num >= 0),             -- 0 = no counter
    build          TEXT    NOT NULL DEFAULT '',
    state          TEXT    NOT NULL CHECK (state IN ('published', 'yanked', 'trashed')),
    prior_state    TEXT    CHECK (prior_state IN ('published', 'yanked')), -- state before trashing
    trashed_at     INTEGER,
    purge_at       INTEGER,
    published_at   INTEGER NOT NULL,
    published_by   TEXT    NOT NULL,
    changelog_json TEXT    NOT NULL,
    changelog_md   TEXT    NOT NULL,
    changelog_text TEXT    NOT NULL,
    changelog_html TEXT    NOT NULL DEFAULT '',
    source_commit  TEXT    CHECK (source_commit IS NULL OR (length(source_commit) IN (40, 64) AND source_commit NOT GLOB '*[^0-9a-f]*')),
    source_dirty   INTEGER NOT NULL DEFAULT 0 CHECK (source_dirty IN (0, 1) AND (source_dirty = 0 OR source_commit IS NOT NULL)),
    UNIQUE (project_id, rel, maj, min, channel_rank, channel_num)
) STRICT;

-- Listing newest-first and "latest" queries per project and state.
CREATE INDEX version_order ON version (project_id, state, rel DESC, maj DESC, min DESC, channel_rank DESC, channel_num DESC);
CREATE INDEX version_purge ON version (purge_at) WHERE purge_at IS NOT NULL;
CREATE INDEX version_checkpoint ON version (project_id, published_at DESC) WHERE source_commit IS NOT NULL;

-- Published content (including its source) is immutable; only visibility columns may change.
CREATE TRIGGER version_immutable BEFORE UPDATE ON version
WHEN NEW.project_id IS NOT OLD.project_id OR NEW.version IS NOT OLD.version
  OR NEW.rel IS NOT OLD.rel OR NEW.maj IS NOT OLD.maj OR NEW.min IS NOT OLD.min
  OR NEW.channel_rank IS NOT OLD.channel_rank OR NEW.channel_num IS NOT OLD.channel_num
  OR NEW.build IS NOT OLD.build OR NEW.published_at IS NOT OLD.published_at
  OR NEW.published_by IS NOT OLD.published_by OR NEW.changelog_json IS NOT OLD.changelog_json
  OR NEW.changelog_md IS NOT OLD.changelog_md OR NEW.changelog_text IS NOT OLD.changelog_text
  OR NEW.changelog_html IS NOT OLD.changelog_html
  OR NEW.source_commit IS NOT OLD.source_commit OR NEW.source_dirty IS NOT OLD.source_dirty
BEGIN
    SELECT RAISE(ABORT, 'published version content is immutable');
END;

CREATE TABLE blob (
    sha256     BLOB    PRIMARY KEY CHECK (length(sha256) = 32),
    size       INTEGER NOT NULL CHECK (size >= 0),
    created_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TRIGGER blob_immutable BEFORE UPDATE ON blob
BEGIN
    SELECT RAISE(ABORT, 'blob rows are immutable');
END;

CREATE TABLE file (
    id           INTEGER PRIMARY KEY,
    version_id   INTEGER NOT NULL REFERENCES version (id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    role         TEXT    NOT NULL CHECK (role IN ('primary', 'sources', 'javadoc', 'other')),
    sha256       BLOB    NOT NULL REFERENCES blob (sha256),
    size         INTEGER NOT NULL CHECK (size >= 0),
    content_type TEXT    NOT NULL,
    ordinal      INTEGER NOT NULL,
    UNIQUE (version_id, name)
) STRICT;

CREATE UNIQUE INDEX file_one_primary ON file (version_id) WHERE role = 'primary';
CREATE INDEX file_sha256 ON file (sha256);

CREATE TRIGGER file_immutable BEFORE UPDATE ON file
BEGIN
    SELECT RAISE(ABORT, 'published files are immutable');
END;

CREATE TABLE upload_session (
    id                TEXT    PRIMARY KEY,
    project_id        INTEGER NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    upload_token_hash BLOB    NOT NULL UNIQUE,
    state             TEXT    NOT NULL CHECK (state IN ('open', 'committed', 'aborted', 'expired')),
    created_at        INTEGER NOT NULL,
    expires_at        INTEGER NOT NULL
) STRICT;

CREATE INDEX upload_session_expiry ON upload_session (state, expires_at);

CREATE TABLE staged_file (
    session_id      TEXT    NOT NULL REFERENCES upload_session (id) ON DELETE CASCADE,
    name            TEXT    NOT NULL,
    role            TEXT    NOT NULL CHECK (role IN ('primary', 'sources', 'javadoc', 'other')),
    content_type    TEXT    NOT NULL,
    declared_size   INTEGER NOT NULL CHECK (declared_size >= 0),
    declared_sha256 BLOB    NOT NULL CHECK (length(declared_sha256) = 32),
    sha256          BLOB    REFERENCES blob (sha256), -- set once uploaded and verified
    ordinal         INTEGER NOT NULL,
    PRIMARY KEY (session_id, name)
) STRICT, WITHOUT ROWID;

CREATE INDEX staged_file_sha256 ON staged_file (sha256) WHERE sha256 IS NOT NULL;

CREATE TABLE guide_revision (
    id         INTEGER PRIMARY KEY,
    scope      TEXT    NOT NULL,                  -- 'global' or 'project:<name>'
    rev        INTEGER NOT NULL CHECK (rev >= 1),
    text       TEXT    NOT NULL,
    author     TEXT    NOT NULL,
    note       TEXT    NOT NULL DEFAULT '',
    base_rev   INTEGER NOT NULL CHECK (base_rev >= 0),
    created_at INTEGER NOT NULL,
    UNIQUE (scope, rev)
) STRICT;

CREATE TRIGGER guide_revision_immutable BEFORE UPDATE ON guide_revision
BEGIN
    SELECT RAISE(ABORT, 'guide revisions are immutable');
END;

CREATE TABLE event (
    position    INTEGER PRIMARY KEY AUTOINCREMENT, -- strictly increasing, never reused
    event_id    TEXT    NOT NULL UNIQUE,           -- UUIDv7
    type        TEXT    NOT NULL,
    project     TEXT    NOT NULL,
    version     TEXT,
    occurred_at INTEGER NOT NULL,
    payload     TEXT    NOT NULL
) STRICT;

CREATE TRIGGER event_immutable BEFORE UPDATE ON event
BEGIN
    SELECT RAISE(ABORT, 'events are immutable');
END;

CREATE TABLE listener (
    id              INTEGER PRIMARY KEY,
    name            TEXT    NOT NULL UNIQUE,
    kind            TEXT    NOT NULL CHECK (kind IN ('discord', 'webhook')),
    scope           TEXT    NOT NULL,                 -- 'global' or 'project:<name>'
    enabled         INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    include_private INTEGER NOT NULL DEFAULT 0 CHECK (include_private IN (0, 1)),
    filter_json     TEXT    NOT NULL DEFAULT '{}',
    settings_enc    BLOB    NOT NULL,                 -- AES-256-GCM encrypted settings JSON
    cursor          INTEGER NOT NULL DEFAULT 0,       -- last event position scheduled
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL
) STRICT;

CREATE TABLE delivery (
    id              INTEGER PRIMARY KEY,
    listener_id     INTEGER NOT NULL REFERENCES listener (id) ON DELETE CASCADE,
    event_position  INTEGER NOT NULL REFERENCES event (position),
    status          TEXT    NOT NULL CHECK (status IN ('pending', 'in_flight', 'succeeded', 'failed')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at INTEGER NOT NULL,
    confirmed_at    INTEGER,
    progress        TEXT,
    last_error      TEXT,
    UNIQUE (listener_id, event_position)
) STRICT;

CREATE INDEX delivery_due ON delivery (status, next_attempt_at);

CREATE TABLE delivery_attempt (
    id          INTEGER PRIMARY KEY,
    delivery_id INTEGER NOT NULL REFERENCES delivery (id) ON DELETE CASCADE,
    at          INTEGER NOT NULL,
    duration_ms INTEGER NOT NULL,
    outcome     TEXT    NOT NULL CHECK (outcome IN ('ok', 'http_error', 'network_error', 'timeout', 'rejected')),
    http_status INTEGER,
    summary     TEXT    NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX delivery_attempt_delivery ON delivery_attempt (delivery_id);

CREATE TABLE setting (
    scope TEXT NOT NULL,                           -- 'global' or 'project:<name>'
    key   TEXT NOT NULL,
    value TEXT NOT NULL,
    PRIMARY KEY (scope, key)
) STRICT, WITHOUT ROWID;

-- Release policy per project: how and when agents release on their own.
CREATE TABLE release_policy (
    project_id INTEGER PRIMARY KEY REFERENCES project (id) ON DELETE CASCADE,
    trigger    TEXT    NOT NULL CHECK (length(trigger) BETWEEN 3 AND 40),
    channel    TEXT    NOT NULL CHECK (channel IN ('alpha', 'beta', 'rc', 'release')),
    review     INTEGER NOT NULL CHECK (review IN (0, 1)),
    versioning TEXT    NOT NULL CHECK (versioning IN ('auto', 'build_file')),
    updated_at INTEGER NOT NULL,
    updated_by TEXT    NOT NULL
) STRICT;
CREATE INDEX release_policy_trigger ON release_policy (trigger);

-- Release trigger catalog: custom triggers; built-in ones are defined in code.
CREATE TABLE release_trigger (
    name        TEXT    PRIMARY KEY CHECK (length(name) BETWEEN 3 AND 40),
    description TEXT    NOT NULL CHECK (length(description) BETWEEN 1 AND 200),
    created_at  INTEGER NOT NULL,
    created_by  TEXT    NOT NULL,
    updated_at  INTEGER NOT NULL,
    updated_by  TEXT    NOT NULL
) STRICT, WITHOUT ROWID;

-- A member is either an account (account_id) or a pending invitation by email.
CREATE TABLE project_member (
    id         INTEGER PRIMARY KEY,
    project_id INTEGER NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    account_id INTEGER REFERENCES account (id) ON DELETE CASCADE,
    email      TEXT,
    role       TEXT    NOT NULL CHECK (role IN ('maintainer', 'viewer')),
    added_by   TEXT    NOT NULL,
    added_at   INTEGER NOT NULL,
    expires_at INTEGER,                              -- pending invitations only
    CHECK ((account_id IS NULL) <> (email IS NULL)),
    CHECK ((email IS NULL) = (expires_at IS NULL))
) STRICT;
-- (account_id, project_id) also serves the readable-projects predicate.
CREATE UNIQUE INDEX project_member_account ON project_member (account_id, project_id) WHERE account_id IS NOT NULL;
CREATE UNIQUE INDEX project_member_pending ON project_member (project_id, email) WHERE email IS NOT NULL;
CREATE INDEX project_member_project ON project_member (project_id);
CREATE INDEX project_member_email ON project_member (email) WHERE email IS NOT NULL;

CREATE TABLE deploy_token (
    id           INTEGER PRIMARY KEY,
    project_id   INTEGER NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    name         TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    hash         BLOB    NOT NULL UNIQUE CHECK (length(hash) = 32),
    hint         TEXT    NOT NULL DEFAULT '',
    scope        TEXT    NOT NULL CHECK (scope IN ('read', 'publish')),
    created_by   INTEGER NOT NULL REFERENCES account (id),
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    last_used_at INTEGER,
    revoked_at   INTEGER
) STRICT;
CREATE INDEX deploy_token_project ON deploy_token (project_id);
CREATE INDEX deploy_token_creator ON deploy_token (created_by);

-- Per-project audit view for members: entries about a project are linked to it on insert.
ALTER TABLE audit_entry ADD COLUMN project_id INTEGER;
CREATE INDEX audit_entry_project ON audit_entry (project_id, id) WHERE project_id IS NOT NULL;
