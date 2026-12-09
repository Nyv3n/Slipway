-- Hosted service (FR-102-FR-111): people, sessions, project membership, deploy tokens and project
-- visibility. Secrets (session cookies, deploy tokens) are stored as SHA-256 hashes only.

CREATE TABLE account (
    id            INTEGER PRIMARY KEY,
    subject       TEXT    NOT NULL UNIQUE,          -- issuer + ' ' + sub: the identity
    email         TEXT    NOT NULL,                 -- lowercased; updated on every sign-in
    name          TEXT    NOT NULL,
    admin         INTEGER NOT NULL DEFAULT 0 CHECK (admin IN (0, 1)),
    created_at    INTEGER NOT NULL,
    last_login_at INTEGER NOT NULL,
    disabled_at   INTEGER
) STRICT;
CREATE INDEX account_email ON account (email);

CREATE TABLE session (
    hash         BLOB    PRIMARY KEY CHECK (length(hash) = 32),
    account_id   INTEGER NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
CREATE INDEX session_expires ON session (expires_at);
CREATE INDEX session_account ON session (account_id);

-- A member is either an account (account_id) or a pending invitation by email (FR-106).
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
    created_by   INTEGER REFERENCES account (id),    -- NULL for migrated project tokens
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    last_used_at INTEGER,
    revoked_at   INTEGER
) STRICT;
CREATE INDEX deploy_token_project ON deploy_token (project_id);
CREATE INDEX deploy_token_creator ON deploy_token (created_by) WHERE created_by IS NOT NULL;

ALTER TABLE project ADD COLUMN visibility TEXT NOT NULL DEFAULT 'internal' CHECK (visibility IN ('internal', 'private'));

-- Agents belong to the person who approved them (FR-107).
ALTER TABLE oauth_grant ADD COLUMN account_id INTEGER REFERENCES account (id);
CREATE INDEX oauth_grant_account ON oauth_grant (account_id) WHERE account_id IS NOT NULL;

ALTER TABLE listener ADD COLUMN include_private INTEGER NOT NULL DEFAULT 0 CHECK (include_private IN (0, 1));

-- Per-project audit view for members (FR-105).
ALTER TABLE audit_entry ADD COLUMN project_id INTEGER;
CREATE INDEX audit_entry_project ON audit_entry (project_id, id) WHERE project_id IS NOT NULL;
