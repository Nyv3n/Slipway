-- Switch from the single-user version (T172, contracts/hosted-mode.md). Project tokens become
-- 'publish' deploy tokens that expire after 90 days, agent grants without an owner are revoked and
-- the stored admin credential (generated or copied from the environment) is removed: the break-glass
-- token is only read from the environment now. The pending maintainer membership for the first
-- admin email needs the configuration, so it is added at startup (AdoptSingleUserData) while the
-- marker setting exists. The project token columns stay (SQLite cannot drop a UNIQUE column without
-- rebuilding the table) but are cleared and no longer read.

INSERT INTO deploy_token (project_id, name, hash, hint, scope, created_by, created_at, expires_at)
SELECT id, 'migrated project token', token_hash, token_hint, 'publish', NULL,
       CAST(unixepoch('subsec') * 1000 AS INTEGER),
       CAST(unixepoch('subsec') * 1000 AS INTEGER) + 90 * 86400000
FROM project WHERE token_hash IS NOT NULL;

UPDATE project SET token_hash = NULL, token_hint = '' WHERE token_hash IS NOT NULL OR token_hint <> '';

UPDATE oauth_grant SET revoked_at = CAST(unixepoch('subsec') * 1000 AS INTEGER)
WHERE account_id IS NULL AND revoked_at IS NULL;

DELETE FROM oauth_code WHERE account_id IS NULL;

DROP TABLE admin_credential;

INSERT INTO setting (scope, key, value)
SELECT 'system', 'accounts_migration', 'pending' WHERE EXISTS (SELECT 1 FROM project);
