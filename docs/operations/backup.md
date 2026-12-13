# Backup and restore

Everything Slipway keeps lives in its data directory (`SLIPWAY_DATA_DIR`, the `data` volume in
`compose.yaml`) plus the secret key (`SLIPWAY_SECRET_KEY_FILE`, by default `secret.key` in the data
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

With Docker Compose, mount a host directory and run the command in a one-off container of the image:

```powershell
docker compose run --rm -v ${PWD}/backup-2026-12-14:/backup slipway backup /backup
```

The container runs as a non-root user: the host directory must be writable for it (or absent, then
Docker creates it). A backup holds the secret key and every credential hash: store it like a secret.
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
docker compose stop slipway
docker compose run --rm -v ${PWD}/backup-2026-12-14:/backup:ro slipway restore /backup
docker compose up -d slipway
```

`docker compose run` uses the `data` volume; remove the old volume first (`docker compose down`, then
`docker volume rm <project>_data`) or point the service at a new one. A backup from a newer Slipway is
refused; restore it with that version. One from an older Slipway 3.x is migrated at the next start.
