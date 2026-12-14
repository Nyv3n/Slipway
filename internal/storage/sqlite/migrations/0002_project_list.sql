-- The project list: personal pins and the index behind the "recently released" order.

-- A person's pin on a project. Only the person ever sees it; it is removed with the account or the
-- project. Visibility is applied whenever pins are read, so a pin on a project the person can no
-- longer read stays hidden and shows again when access returns.
CREATE TABLE project_pin (
    account_id INTEGER NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    project_id INTEGER NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    pinned_at  INTEGER NOT NULL,
    PRIMARY KEY (account_id, project_id)
) STRICT, WITHOUT ROWID;

-- The latest release time of a project as one index seek.
CREATE INDEX version_release_time ON version (project_id, channel_rank, state, published_at);
