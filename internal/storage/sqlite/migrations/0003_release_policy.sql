-- Release policy per project (FR-094): how and when agents release on their own.

CREATE TABLE release_policy (
    project_id INTEGER PRIMARY KEY REFERENCES project (id) ON DELETE CASCADE,
    trigger    TEXT    NOT NULL CHECK (trigger IN ('manual', 'every_commit', 'version_change')),
    channel    TEXT    NOT NULL CHECK (channel IN ('alpha', 'beta', 'rc', 'release')),
    review     INTEGER NOT NULL CHECK (review IN (0, 1)),
    versioning TEXT    NOT NULL CHECK (versioning IN ('auto', 'build_file')),
    updated_at INTEGER NOT NULL,
    updated_by TEXT    NOT NULL
) STRICT;
