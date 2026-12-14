# Slipway

A small self-hosted service for a team that publishes, versions and indexes build artifacts (for
example plugin jars) together with human-written changelogs. Coding agents publish through MCP;
people sign in with the organization's identity provider to browse and download on the website;
Discord channels and webhooks are notified of new versions.

One Go binary serves, behind a TLS-terminating reverse proxy:

| Surface | Path | For |
|---|---|---|
| MCP (Streamable HTTP, stateless) | `/mcp` | agents: register a project, publish, yank, read the rules |
| REST API | `/api/v1` | everything the website, scripts and servers do; OpenAPI at `/api/v1/openapi.json` |
| Website | `/` | browsing, downloads, members, deploy tokens, changelog guide, admin screens |

Data lives in one volume: a SQLite database, content-addressed files (identical files are stored
once) and the key that encrypts listener secrets.

## Contents

- [Hosting for a team](#hosting-for-a-team)
- [People, projects and roles](#people-projects-and-roles)
- [Connect an agent](#connect-an-agent)
- [Servers and CI: deploy tokens](#servers-and-ci-deploy-tokens)
- [Clipboard helper (Windows)](#clipboard-helper-windows)
- [Configuration](#configuration)
- [Security notes](#security-notes)
- [Building from source](#building-from-source)

## Hosting for a team

**Setup:** [SETUP.md](SETUP.md) describes the script that builds the image offline, asks for the settings,
writes `.env`, `secrets/` and `deploy/compose.yaml` and starts Slipway, on Windows and Linux. It has a
`local-oidc` mode to try Slipway on one machine and a `team` mode for your provider and a public address.

You need a server with Docker, an address people open (with the TLS mode `acme`: a DNS name pointing at the
server, ports 80 and 443 reachable) and an OpenID Connect provider (Google Workspace, Microsoft Entra ID,
Keycloak, Authentik, ...):

1. **Register Slipway at your provider** as a web application (confidential client) with the
   redirect URI `https://<your host>/auth/callback` and the scopes `openid email profile`. Note the
   issuer URL, client ID and client secret. The provider must report verified email addresses
   (`email_verified`).
2. **Run the setup** in `team` mode: `scripts\setup.cmd --mode team` or `sh scripts/setup.sh --mode team`. It
   asks for the address, issuer, client ID, the admin emails (everyone else is added on the People screen
   later), the TLS mode and the client secret.
3. **Sign in** at `https://<your host>/` as an admin. The service refuses to start and names every missing or
   invalid setting; see `docker compose -f deploy/compose.yaml --env-file .env logs app`.

With `acme` and `own-cert` only Caddy is reachable from outside; it forwards the client address, which
Slipway trusts from the Docker network only (with `own-proxy`, from your proxy only). Health: `GET /api/v1/healthz` (process up) and
`GET /api/v1/readyz` (database reachable); `slipway healthcheck` checks liveness and `slipway healthcheck -ready` readiness on this machine.

**Backups.** `slipway backup <dir>` writes a consistent copy of the database, every blob (hash-checked)
and the secret key while Slipway runs; `slipway restore <dir>` puts it into an empty data directory.
See [docs/operations/backup.md](docs/operations/backup.md) for the Docker Compose commands.

**Updating.** Pull the new source (and submodule), then `--redo images` and `--redo start` with the setup script;
database migrations run at start.
Slipway 3.0.0 starts on a fresh data volume: it refuses a data directory written by Slipway 2.x or
another application ("Slipway 3.0.0 needs a fresh data volume") and leaves it unchanged.

**Break-glass admin token.** For emergencies when sign-in is broken, send the token in
`SLIPWAY_ADMIN_TOKEN` (or `_FILE`, at least 32 characters) as `Authorization: Bearer ...` to the REST API or
MCP endpoint. The setup script generates one into `secrets/admin_token`; keep it offline, or turn it off with
`SLIPWAY_ADMIN_TOKEN_DISABLED=true`.

## People, projects and roles

- **Sign-in.** Only people on the allow-list can sign in; they get an account at the first sign-in.
  Admins come from `SLIPWAY_ADMIN_EMAILS` and manage the list under **People**: add people by
  email, make others admins, disable or remove people (ending their sessions, agents and the deploy
  tokens they created at once) and see projects that lost their last maintainer. Sessions last
  8 hours idle and 7 days at most by default (`SLIPWAY_SESSION_IDLE`, `SLIPWAY_SESSION_MAX`).
- **Projects** are *internal* (every signed-in person reads them) or *private* (members and admins
  only; private projects, their versions and events are invisible to everyone else). Whoever
  registers a project becomes its maintainer.
- **Roles.** *Viewers* read; *maintainers* also publish, yank and delete versions, change the
  release policy, project changelog rules, visibility, members and deploy tokens. Maintainers add
  people on the allow-list by email (an admin may add someone and allow them to sign in in one step);
  someone who has not signed in yet is invited for 30 days. Every project keeps at
  least one maintainer. Admins can do everything, including global settings, listeners, the global
  changelog rules, trash and the full audit log; every project shows its own history to its readers.

## Connect an agent

```powershell
claude mcp add --transport http --scope user slipway https://slipway.example.com/mcp
```

The endpoint requires authorization (OAuth, as the MCP specification defines). The first time,
Claude Code shows the server as needing authentication: run `/mcp`, choose **slipway** →
**Authenticate**. Your browser opens the **Connect an agent** page; sign in and click **Allow**.
The agent then acts with *your* rights, limited to the requested scope (`read` or `publish`): it
publishes only to projects you maintain. Claude Code stores and refreshes the tokens itself; agents
never see a secret. Your agents are listed on your account page (click your name), where you
revoke them.

Then, in a project folder, ask the agent for example: *"Register this project with Slipway and
publish the built jar as 1.0.0-beta.1."* The server's instructions and tools tell the agent the
workflow:

1. `handshake` registers the project once; you become its maintainer. Right after it, the agent asks
   you once how releases should work (the release policy: when, which channel, changelog approval,
   versioning), stores your answers and adds a short release block to the project's `CLAUDE.md`.
   From then on it checks the policy after each commit and releases on its own when the policy says
   so. "When" is a trigger from a shared catalog (`every_commit`, `feature_complete`,
   `version_change`, `git_tag`, `manual`); if none fits your rule, the agent proposes a new one,
   adds it after you confirm, and every project can use it. **Settings → Release triggers** shows
   who added each trigger and where it is used.
2. `changelog_guide` returns the layered changelog guide (default + global + project rules);
   `preview_changelog` validates and renders the changelog for you to accept.
3. `publish_prepare` returns one upload link per file with ready `curl.exe` and PowerShell commands;
   the agent runs them, then `publish_commit` publishes atomically and returns the version URL.

Versions follow `<release>.<major>.<minor>[-alpha|-beta|-rc[.<n>]][+<build>]`; the rules are served
as MCP resources (`slipway://rules/versioning`, `…/changelog-format`, `…/workflow`) and at
`/api/v1/rules/{topic}`. Invalid versions are rejected with the broken rule and a suggestion.

Other tools: `validate_version`, `get_rules`, `list_projects`, `list_versions`, `get_version`,
`yank_version`, `unyank_version`, `delete_version` (to the trash, restorable), `restore_version`,
`update_changelog_guide`, `release_policy`, `set_release_policy`, `list_release_triggers` and
`add_release_trigger`.

## Servers and CI: deploy tokens

Maintainers create deploy tokens on the project page (**Deploy tokens**): a name, the scope
(`read`: list and download this project's versions; `publish`: also publish) and an expiry of 1-365
days (default 90). The token (`swd_...`) is shown once. Use it with the REST API:

```powershell
curl.exe -H "Authorization: Bearer $env:SLIPWAY_TOKEN" https://slipway.example.com/api/v1/projects/my-plugin/versions
curl.exe -OJ -H "Authorization: Bearer $env:SLIPWAY_TOKEN" https://slipway.example.com/api/v1/projects/my-plugin/versions/1.2.0/files/my-plugin-1.2.0.jar
```

Tokens work only for their project and only on REST; revoke them on the project page.

### A script asks for its own token (device sign-in)

A script on a machine without a browser can ask for a deploy token instead of being given one
(OAuth 2.0 device authorization, RFC 8628). It starts with the `slipway-cli` client, optionally
naming the project and the access it needs:

```powershell
curl.exe -d client_id=slipway-cli -d scope=publish -d project=my-plugin https://slipway.example.com/oauth/device/authorize
```

The answer holds a `device_code` (keep it), a `user_code` such as `WDJB-MJHT` and a link
(`https://slipway.example.com/device?code=WDJB-MJHT`). A maintainer of the project opens the link,
signs in, picks the project, the access (no more than the script asked for), a token name and a
lifetime, and approves. Meanwhile the script asks every `interval` seconds (5):

```powershell
curl.exe -d grant_type=urn:ietf:params:oauth:grant-type:device_code -d client_id=slipway-cli -d device_code=$env:DEVICE_CODE https://slipway.example.com/oauth/token
```

Until the approval it gets `authorization_pending` (or `slow_down` when it asks too often); then,
once, `{"access_token": "swd_...", "token_type": "Bearer", "scope": "publish", "project": "my-plugin", ...}`.
A denied request answers `access_denied`, an expired one (after 10 minutes) `expired_token`. The token is a
normal deploy token: listed on the project page, revoked there, audited as `credential.issue` with `via: device`.

## Clipboard helper (Windows)

Optional. With it, "Copy file" on a version page puts the file itself on the clipboard, so it can be
pasted into Explorer, Discord or a server panel.

```powershell
go build -trimpath -ldflags "-H windowsgui" -o bin/slipway-clip.exe ./cmd/slipway-clip
.\bin\slipway-clip.exe install     # per user, no admin rights; "uninstall" removes it
```

It registers the `slipway://` link scheme under `HKCU`. Set your server's address once in
`%APPDATA%\Slipway\clip.json`, for example `{"base_url": "https://slipway.example.com"}`;
the helper fetches only from there, never from a host in the link. On "Copy file" the website asks
for a download link that works once, for 60 seconds, with your rights, and hands it to the helper.
Downloads are verified against the SHA-256 in the link and the server's ETag; the last 10 files are
cached in `%LOCALAPPDATA%\Slipway\clip-cache`, the log is `%LOCALAPPDATA%\Slipway\clip.log`.

## Configuration

Settings come from environment variables only; a secret can also come from a file named by the same
variable with `_FILE` appended (Docker secrets). There is no configuration file. Unknown `SLIPWAY_*`
variables refuse start, and every problem is reported at once. `slipway check-config` checks the
settings and the data directory the same way without starting the server. The first five rows are
required.

| Environment variable | Default | Meaning |
|---|---|---|
| `SLIPWAY_PUBLIC_URL` | — | the service's URL, `https://...` (`http://` only on loopback for development); base of every link and the only accepted `Host` besides loopback names |
| `SLIPWAY_OIDC_ISSUER` | `https://accounts.google.com` | OpenID Connect issuer URL |
| `SLIPWAY_OIDC_CLIENT_ID` | — | client ID at the provider |
| `SLIPWAY_OIDC_CLIENT_SECRET` / `_FILE` | — | client secret, or a file containing it |
| `SLIPWAY_OIDC_SWITCH_PROMPT` | `select_account` | how sign-in asks the provider for its account chooser after a sign-out, on "Switch account" and on "Use another account": `select_account`, or `login` for providers that ignore it |
| `SLIPWAY_ADMIN_EMAILS` | — | initial admins (full addresses, comma-separated); they may sign in from the start, everyone else is added on the People screen |
| `SLIPWAY_TRUSTED_PROXIES` | — (required unless the public URL is loopback) | addresses/CIDRs of the TLS proxy whose `X-Forwarded-For`/`-Proto` are believed |
| `SLIPWAY_SESSION_IDLE` / `_MAX` | `8h` / `168h` | website session lifetimes (idle ≥ 1m, max ≥ idle, at most 90 days) |
| `SLIPWAY_LISTEN_ADDR` | `0.0.0.0:8484` | listen address inside the container |
| `SLIPWAY_DATA_DIR` | `/data` | database, files, key |
| `SLIPWAY_SECRET_KEY_FILE` | `<data dir>/secret.key` | key that encrypts stored secrets; created on first start |
| `SLIPWAY_MAX_FILE_SIZE` | `536870912` (512 MiB) | default size limit per file; overridable in settings |
| `SLIPWAY_UPLOAD_TTL` | `1h` | how long an upload session stays open (≥ 1m) |
| `SLIPWAY_RATE_LIMIT` | `20` | requests per second per client address (uploads not counted) |
| `SLIPWAY_RATE_LIMIT_BURST` | `40` | burst size, ≥ rate limit |
| `SLIPWAY_RATE_LIMIT_STRICT` | `10` | requests per minute per client address on sign-in and token endpoints |
| `SLIPWAY_AUDIT_RETENTION_DAYS` | `365` | how long audit entries are kept |
| `SLIPWAY_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` (JSON logs on stdout) |
| `SLIPWAY_LOG_EMAILS` | `true` | whether log lines may name people by email |
| `SLIPWAY_ADMIN_TOKEN` / `_FILE` | unset | optional break-glass admin token (≥ 32 characters) |
| `SLIPWAY_ADMIN_TOKEN_DISABLED` | `false` | ignore a configured break-glass token |

Runtime settings are changed on the website (Settings, admins) or via `PUT /api/v1/settings`,
globally and per project (a project value wins over the global one, which wins over the default):

| Setting | Default | Meaning |
|---|---|---|
| `max_file_size` | `SLIPWAY_MAX_FILE_SIZE` | largest single file of a publish |
| `keep_last.alpha` / `.beta` / `.rc` / `.release` | `0` (keep all) | versions kept per channel |
| `auto_prune` | `false` | on publish, move versions beyond `keep_last` to the trash |
| `trash_days` | `14` | how long trashed versions and projects stay restorable (1–3650) |

Background jobs: expired upload sessions (every minute), trash purge (every 5 minutes), expired
sessions and invitations, removal of unreferenced file content (every 15 minutes, after a 1 h grace
period) and of content orphaned by a crash (at start and every 6 hours).

## Security notes

- **Everything needs a caller.** Every request except health checks needs a signed-in person, an
  agent, a deploy token or the break-glass token; private projects answer `404` to everyone else.
  Requests with a foreign `Host` are refused. Website requests that change something must come
  from Slipway's own origin and carry the session's CSRF token (`X-CSRF-Token`, from `GET /api/v1/me`).
- **Sessions** are server-side, in an `HttpOnly`, `Secure`, `SameSite=Lax` `__Host-` cookie; the
  sign-in uses state, nonce and PKCE, verifies the ID token's signature, issuer, audience and
  expiry, requires a verified email and then checks the allow-list.
- **Tokens.** Every credential carries a prefix naming its kind: session `sws_`, deploy `swd_`, upload
  `swu_`, download link `swl_`, OAuth access `swa_`, refresh `swr_`, code `swc_`, device code `swv_`.
  Anything else (also the `pm*_` tokens of Slipway 2.x) is refused as malformed. They are 256-bit random values; only their SHA-256 hashes are stored (download links only in memory).
- **Agents never handle secrets.** The MCP endpoint is authorized with OAuth 2.1 (authorization code
  with PKCE S256, dynamic client registration for loopback or https redirect URIs, tokens bound to
  the MCP endpoint, access tokens for 1 hour, refresh tokens rotated on every use; reusing an old one
  revokes the agent). An agent acts with its approver's current rights within its scope.
- **Listener secrets** (Discord webhook URLs, webhook signing secrets) are encrypted at rest with
  AES-256-GCM using `<data dir>/secret.key`, never returned by the API and masked in the website.
  Global listeners skip private projects unless set to include them.
- **Webhooks** are signed per the Standard Webhooks scheme (`webhook-id`, `webhook-timestamp`,
  `webhook-signature`); verify signatures in receivers.
- **Content integrity.** Uploads are hashed while streaming and must match the declared SHA-256; files
  are stored by content hash and served with `ETag` and `Repr-Digest`.
- **Audit log.** Every change (publishes, lifecycle actions, members, tokens, settings, listener
  changes) is recorded with actor and time (Audit log for admins, History on each project page).
- **Crash safety.** Publishing is atomic: a crash or full disk at any step leaves no partial versions
  and loses no events; leftovers are cleaned at start.
  The database uses WAL with `synchronous=NORMAL`: a process crash loses nothing that was
  acknowledged, a power loss may lose the last moments before it.
- **Supply chain.** All dependencies are pinned to exact versions (Go modules in `go.mod`/`go.sum`,
  npm packages exact in `web/package.json` with a frozen lockfile and a 7-day minimum release age,
  container images by digest). The image builds without network access.

## Building from source

Only development needs these toolchains; building and running the image needs just Docker (SETUP.md). Install
them from their official sources (download links and checksums are on each project's release page):

| Tool | Version |
|---|---|
| Go | 1.27.4 (`GOTOOLCHAIN=local`) |
| Node.js | 26.14.0 (website only) |
| pnpm | 12.26.0 |
| Docker images | `node:26.14.0-alpine3.25`, `golang:1.27.4-trixie`, `gcr.io/distroless/static-debian13:nonroot` and `caddy:2.11.9-alpine`, all by digest in the kit's templates (`webmcp-kit/docker/`); every pin with its hash in `MANIFEST.md` |

After reviewing the pinned lists, fetch dependencies once (hash-checked against `go.sum` and `pnpm-lock.yaml`):

```powershell
git submodule update --init   # webmcp-kit, pinned to a tag
go mod download
pnpm install --frozen-lockfile
```

Then the image builds offline with the kit's task runner, which is what the setup script runs. It prepares the
build inputs (Go vendor directory, pnpm store, the pnpm executable checked against `pnpm-lock.yaml`) with these
tools when they are installed in the pinned versions, otherwise in throwaway containers of the pinned `golang` and
`node` images (`-ContainerInputs` forces the containers). It renders the Dockerfile from
`webmcp-kit/docker/Dockerfile.tmpl` with `tasks.config.sh` into `.cache/docker/` and builds `slipway:local`:

```powershell
sh webmcp-kit/tooling/tasks.sh docker
```

Without Docker: `pnpm --dir web build` builds the website into `web/dist`, then
`go build -tags embedweb -o bin/slipway.exe ./cmd/slipway` embeds it into one binary.

Layout: `cmd/` (server, clipboard helper), `internal/domain` (pure rules), `internal/service`
(use cases), `internal/storage` (SQLite, blob store), `internal/transport` (REST, MCP, website),
`internal/events` (outbox dispatcher, Discord, webhooks, SSE), `internal/sweeper` (background jobs),
`web/` (Svelte 5 website).

Vulnerability scans query online databases, so they are run by hand before a release:
`govulncheck ./...` and `pnpm audit`.
