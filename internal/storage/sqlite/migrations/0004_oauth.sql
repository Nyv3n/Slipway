-- OAuth for the MCP endpoint (FR-096, FR-097): registered clients, authorization codes and
-- approved agents (grants). Tokens and codes are stored as SHA-256 hashes only.

CREATE TABLE oauth_client (
    id            TEXT    PRIMARY KEY,
    name          TEXT    NOT NULL,
    redirect_uris TEXT    NOT NULL, -- JSON array
    created_at    INTEGER NOT NULL
) STRICT;

CREATE TABLE oauth_code (
    code_hash    BLOB    PRIMARY KEY,
    client_id    TEXT    NOT NULL REFERENCES oauth_client (id) ON DELETE CASCADE,
    redirect_uri TEXT    NOT NULL,
    challenge    TEXT    NOT NULL,
    resource     TEXT    NOT NULL,
    scope        TEXT    NOT NULL,
    approved_by  TEXT    NOT NULL,
    expires_at   INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE oauth_grant (
    id                 INTEGER PRIMARY KEY,
    client_id          TEXT    NOT NULL REFERENCES oauth_client (id) ON DELETE CASCADE,
    client_name        TEXT    NOT NULL,
    resource           TEXT    NOT NULL,
    scope              TEXT    NOT NULL,
    approved_by        TEXT    NOT NULL,
    created_at         INTEGER NOT NULL,
    last_used_at       INTEGER NOT NULL,
    revoked_at         INTEGER,
    access_hash        BLOB    NOT NULL UNIQUE,
    access_expires_at  INTEGER NOT NULL,
    refresh_hash       BLOB    NOT NULL UNIQUE,
    refresh_expires_at INTEGER NOT NULL,
    prev_refresh_hash  BLOB    UNIQUE -- the refresh token rotated away last; presenting it again revokes the grant
) STRICT;
