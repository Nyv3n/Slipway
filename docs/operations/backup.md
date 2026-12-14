# Backup and restore

Everything Slipway keeps lives in its data directory (`SLIPWAY_DATA_DIR`, the `data` volume in
the compose file the setup writes, `deploy/compose.yaml`) plus the secret key (`SLIPWAY_SECRET_KEY_FILE`, by default `secret.key` in the data
directory):

| Part | What it is |
|---|---|
| `slipway.db` (with `-wal` and `-shm`) | projects, versions, changelogs, people, sessions, agents, deploy tokens, listeners, audit log |
| `blobs/` | the uploaded files, stored once per SHA-256 |
| `secret.key` | encrypts stored secrets (listener settings). Without it they cannot be read |

## Back up (while Slipway runs)

```text
slipway backup <dir>
```

`<dir>` must be empty or absent. Slipway writes:

- `slipway.db`: a consistent copy of the database, made while the service keeps serving and
  checked with `PRAGMA integrity_check`;
- `blobs/`: every blob, each checked against its SHA-256 while it is copied;
- `secret.key`;
- `MANIFEST.json`: `created_at`, `schema_version`, `versions`, `files`, `blobs` and `bytes`.

With the compose file the setup writes, mount a host directory and run the command in a one-off container of the image:

```powershell
docker compose -f deploy/compose.yaml --env-file .env run --rm --no-deps -v ${PWD}/backup-2026-12-14:/backup app backup /backup
```

The container runs as user 65532: create the host directory first and make it writable for that user. A backup holds the secret key and every credential hash: store it like a secret.
Blobs written during the backup are either complete in it or not yet referenced, so the copy is consistent.

## Restore

```text
slipway restore <dir>
```

The data directory must be empty or absent, and the secret key file must not exist yet. Slipway checks
`MANIFEST.json`, the database (integrity check, a Slipway 3 database that this version can open) and every
blob's hash, then puts the files in place. If anything fails, the data directory is left empty and the
command exits 1 naming the first problem. Exit 0 means the instance can start.

With Docker Compose, restore into a fresh volume while the service is stopped:

```powershell
docker compose -f deploy/compose.yaml --env-file .env stop app
docker compose -f deploy/compose.yaml --env-file .env run --rm --no-deps -v ${PWD}/backup-2026-12-14:/backup:ro app restore /backup
docker compose -f deploy/compose.yaml --env-file .env up -d
```

`docker compose run` uses the `data` volume; remove the old volume first (`docker compose -f deploy/compose.yaml --env-file .env down`,
then `docker volume rm slipway_data`) or point the service at a new one. A backup from a newer Slipway is
refused; restore it with that version. One from an older Slipway 3.x is migrated at the next start.
