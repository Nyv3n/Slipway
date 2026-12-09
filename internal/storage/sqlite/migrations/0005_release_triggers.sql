-- Release trigger catalog (FR-098, FR-099): custom triggers; built-in ones are defined in code.

CREATE TABLE release_trigger (
    name        TEXT    PRIMARY KEY CHECK (length(name) BETWEEN 3 AND 40),
    description TEXT    NOT NULL CHECK (length(description) BETWEEN 1 AND 200),
    created_at  INTEGER NOT NULL,
    created_by  TEXT    NOT NULL,
    updated_at  INTEGER NOT NULL,
    updated_by  TEXT    NOT NULL
) STRICT, WITHOUT ROWID;

-- A policy names any catalog trigger now; recreate the table without the fixed list.
CREATE TABLE release_policy_new (
    project_id INTEGER PRIMARY KEY REFERENCES project (id) ON DELETE CASCADE,
    trigger    TEXT    NOT NULL CHECK (length(trigger) BETWEEN 3 AND 40),
    channel    TEXT    NOT NULL CHECK (channel IN ('alpha', 'beta', 'rc', 'release')),
    review     INTEGER NOT NULL CHECK (review IN (0, 1)),
    versioning TEXT    NOT NULL CHECK (versioning IN ('auto', 'build_file')),
    updated_at INTEGER NOT NULL,
    updated_by TEXT    NOT NULL
) STRICT;

INSERT INTO release_policy_new SELECT project_id, trigger, channel, review, versioning, updated_at, updated_by FROM release_policy;
DROP TABLE release_policy;
ALTER TABLE release_policy_new RENAME TO release_policy;
CREATE INDEX release_policy_trigger ON release_policy (trigger);
