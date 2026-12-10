# PublisherMCP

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
- [Development](#development)

## Hosting for a team

**Quick start:** [SETUP.md](SETUP.md) describes an interactive script for Windows and Linux that does
the steps below (and a local test instance) with Docker alone. The rest of this section is the
same setup by hand.

You need a server with Docker, a DNS name pointing at it (ports 80 and 443 reachable, so Caddy can
get a certificate) and an OpenID Connect provider (Google Workspace, Microsoft Entra ID, Keycloak,
Authentik, ...).

1. **Register PublisherMCP at your provider** as a web application (confidential client) with the
   redirect URI `https://<your host>/auth/callback` and the scopes `openid email profile`. Note the
   issuer URL, client ID and client secret. To allow people by group, make the provider put a
   `groups` claim into the ID token (or set `PUBLISHER_OIDC_GROUPS_CLAIM`).
2. **Build the image** (offline, see [Building from source](#building-from-source)) and copy it to
   the server, or build there:
   ```powershell
   powershell -ExecutionPolicy Bypass -File ./scripts/dev.ps1 docker
   ```
3. **Configure**: copy `.env.example` to `.env` and fill in the host name, issuer, client ID, the
   allow-list (emails, domains and/or one group) and at least one admin email. Put the client secret
   into `secrets/oidc_client_secret` (one line, readable only by you).
4. **Pin the proxy image.** `compose.yaml` uses Caddy 2.11.9 (all 2026 advisories fixed). Pull it
   once and pin its digest in `compose.yaml`:
   ```powershell
   docker pull caddy:2.11.9-alpine
   docker image inspect --format "{{index .RepoDigests 0}}" caddy:2.11.9-alpine
   ```
5. **Start**: `docker compose up -d`, then open `https://<your host>/` and sign in as an admin. The
   service refuses to start and names every missing or invalid setting; see `docker compose logs`.

Only Caddy is reachable from outside; it adds HSTS and forwards the client address, which the
publisher trusts from the Docker network only. Health: `GET /api/v1/healthz` (process up) and
`GET /api/v1/readyz` (database reachable); the image's `HEALTHCHECK` runs `/publisher healthcheck`.

**Backups.** Everything is in the `publisher_data` volume: `publisher.db` (with `-wal`/`-shm`),
`blobs/` and `secret.key` (needed to read listener secrets). For a consistent copy, stop the
publisher briefly (`docker compose stop publisher`), copy the volume, start it again; or copy the
database online with `sqlite3 publisher.db ".backup backup.db"` and then `blobs/` and `secret.key`.
Restore by putting the files back into an empty volume.

**Updating.** Build the new image, `docker compose up -d`; database migrations run at start.
Data from the earlier single-user version is adopted on the first start: projects stay internal
and get a pending maintainer invitation for the first admin email, and old project tokens keep
working for 90 days as `publish` deploy tokens (replace them under Deploy tokens).

**Break-glass admin token.** For emergencies when sign-in is broken you can set
`PUBLISHER_ADMIN_TOKEN` (or `_FILE`, at least 32 characters) and send it as
`Authorization: Bearer ...` to the REST API or MCP endpoint. It is never generated; leave it unset
normally, or set `PUBLISHER_ADMIN_TOKEN_DISABLED=true`.

## People, projects and roles

- **Sign-in.** Anyone on the allow-list gets an account at the first sign-in; admins come from
  `PUBLISHER_ADMIN_EMAILS` and can make others admins under **Users**, where they also disable
  people (ending their sessions and agents at once) and see projects that lost their last
  maintainer. Sessions last 12 hours idle, 7 days at most.
- **Projects** are *internal* (every signed-in person reads them) or *private* (members and admins
  only; private projects, their versions and events are invisible to everyone else). Whoever
  registers a project becomes its maintainer.
- **Roles.** *Viewers* read; *maintainers* also publish, yank and delete versions, change the
  release policy, project changelog rules, visibility, members and deploy tokens. Maintainers add
  people by email; someone who has not signed in yet is invited for 30 days. Every project keeps at
  least one maintainer. Admins can do everything, including global settings, listeners, the global
  changelog rules, trash and the full audit log; every project shows its own history to its readers.

## Connect an agent

```powershell
claude mcp add --transport http --scope user publisher https://publisher.example.com/mcp
```

The endpoint requires authorization (OAuth, as the MCP specification defines). The first time,
Claude Code shows the server as needing authentication: run `/mcp`, choose **publisher** →
**Authenticate**. Your browser opens the **Connect an agent** page; sign in and click **Allow**.
The agent then acts with *your* rights, limited to the requested scope (`read` or `publish`): it
publishes only to projects you maintain. Claude Code stores and refreshes the tokens itself; agents
never see a secret. Your agents are listed on your account page (click your name), where you
revoke them.

Then, in a project folder, ask the agent for example: *"Register this project with the publisher and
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
as MCP resources (`publisher://rules/versioning`, `…/changelog-format`, `…/workflow`) and at
`/api/v1/rules/{topic}`. Invalid versions are rejected with the broken rule and a suggestion.

Other tools: `validate_version`, `get_rules`, `list_projects`, `list_versions`, `get_version`,
`yank_version`, `unyank_version`, `delete_version` (to the trash, restorable), `restore_version`,
`update_changelog_guide`, `release_policy`, `set_release_policy`, `list_release_triggers` and
`add_release_trigger`.

## Servers and CI: deploy tokens

Maintainers create deploy tokens on the project page (**Deploy tokens**): a name, the scope
(`read`: list and download this project's versions; `publish`: also publish) and an expiry of 1-365
days (default 90). The token (`pmd_...`) is shown once. Use it with the REST API:

```powershell
curl.exe -H "Authorization: Bearer $env:PUBLISHER_TOKEN" https://publisher.example.com/api/v1/projects/my-plugin/versions
curl.exe -OJ -H "Authorization: Bearer $env:PUBLISHER_TOKEN" https://publisher.example.com/api/v1/projects/my-plugin/versions/1.2.0/files/my-plugin-1.2.0.jar
```

Tokens work only for their project and only on REST; revoke them on the project page.

## Clipboard helper (Windows)

Optional. With it, "Copy file" on a version page puts the file itself on the clipboard, so it can be
pasted into Explorer, Discord or a server panel.

```powershell
go build -trimpath -ldflags "-H windowsgui" -o bin/publisher-clip.exe ./cmd/publisher-clip
.\bin\publisher-clip.exe install     # per user, no admin rights; "uninstall" removes it
```

It registers the `publishermcp://` link scheme under `HKCU`. Set your server's address once in
`%APPDATA%\PublisherMCP\clip.json`, for example `{"base_url": "https://publisher.example.com"}`;
the helper fetches only from there, never from a host in the link. On "Copy file" the website asks
for a download link that works once, for 60 seconds, with your rights, and hands it to the helper.
Downloads are verified against the SHA-256 in the link and the server's ETag; the last 10 files are
cached in `%LOCALAPPDATA%\PublisherMCP\clip-cache`, the log is `%LOCALAPPDATA%\PublisherMCP\clip.log`.

## Configuration

Precedence: environment variable > JSON file > default. The JSON file is `PUBLISHER_CONFIG` or
`<data dir>/publisher.json` (optional; unknown keys are rejected; secrets are environment or file
only). The first five rows are required.

| Environment variable | JSON key | Default | Meaning |
|---|---|---|---|
| `PUBLISHER_PUBLIC_BASE_URL` | `public_base_url` | — | the service's URL, `https://...` (`http://` only on loopback for development); base of every link and the only accepted `Host` besides loopback names |
| `PUBLISHER_OIDC_ISSUER` | `oidc_issuer` | — | OpenID Connect issuer URL |
| `PUBLISHER_OIDC_CLIENT_ID` | `oidc_client_id` | — | client ID at the provider |
| `PUBLISHER_OIDC_CLIENT_SECRET` / `_FILE` | — | — | client secret, or a file containing it (Docker secrets) |
| `PUBLISHER_ALLOWED_EMAILS` / `_DOMAINS` / `_GROUP` | `allowed_emails` / `allowed_domains` / `allowed_group` | — | who may sign in (at least one; comma-separated) |
| `PUBLISHER_ADMIN_EMAILS` | `admin_emails` | — | initial admins (at least one) |
| `PUBLISHER_OIDC_GROUPS_CLAIM` | `oidc_groups_claim` | `groups` | ID token claim checked against the allowed group |
| `PUBLISHER_TRUSTED_PROXIES` | `trusted_proxies` | loopback, `172.16.0.0/12` | addresses/CIDRs whose `X-Forwarded-For`/`-Proto` are believed |
| `PUBLISHER_SESSION_IDLE` / `_MAX` | `session_idle` / `session_max` | `12h` / `168h` | website session lifetimes |
| `PUBLISHER_LISTEN_ADDR` | `listen_addr` | `0.0.0.0:8484` | listen address inside the container |
| `PUBLISHER_DATA_DIR` | `data_dir` | `/data` | database, files, key |
| `PUBLISHER_MAX_FILE_SIZE` | `max_file_size` | `536870912` (512 MiB) | default size limit per file; overridable in settings |
| `PUBLISHER_UPLOAD_TTL` | `upload_ttl` | `1h` | how long an upload session stays open (≥ 1m) |
| `PUBLISHER_RATE_LIMIT` | `rate_limit` | `20` | requests per second per client address (uploads not counted) |
| `PUBLISHER_RATE_BURST` | `rate_burst` | `40` | burst size, ≥ rate limit |
| `PUBLISHER_LOG_LEVEL` | `log_level` | `info` | `debug`, `info`, `warn`, `error` (JSON logs on stdout) |
| `PUBLISHER_ADMIN_TOKEN` / `_FILE` | — | unset | optional break-glass admin token (≥ 32 characters) |
| `PUBLISHER_ADMIN_TOKEN_DISABLED` | — | `false` | ignore a configured break-glass token |

Runtime settings are changed on the website (Settings, admins) or via `PUT /api/v1/settings`,
globally and per project (a project value wins over the global one, which wins over the default):

| Setting | Default | Meaning |
|---|---|---|
| `max_file_size` | `PUBLISHER_MAX_FILE_SIZE` | largest single file of a publish |
| `keep_last.alpha` / `.beta` / `.rc` / `.release` | `0` (keep all) | versions kept per channel |
| `auto_prune` | `false` | on publish, move versions beyond `keep_last` to the trash |
| `trash_days` | `14` | how long trashed versions and projects stay restorable (1–3650) |

Background jobs: expired upload sessions (every minute), trash purge (every 5 minutes), expired
sessions and invitations, removal of unreferenced file content (every 15 minutes, after a 1 h grace
period) and of content orphaned by a crash (at start and every 6 hours).

## Security notes

- **Everything needs a caller.** Every request except health checks needs a signed-in person, an
  agent, a deploy token or the break-glass token; private projects answer `404` to everyone else.
  Requests with a foreign `Host` and unsafe cross-origin requests are refused.
- **Sessions** are server-side, in an `HttpOnly`, `Secure`, `SameSite=Lax` `__Host-` cookie; the
  sign-in uses state, nonce and PKCE, and verifies the ID token's signature, issuer, audience and
  expiry before checking the allow-list.
- **Tokens.** Session, deploy (`pmd_`), upload (`pmu_`), download-link (`pml_`) and OAuth tokens are
  256-bit random values; only their SHA-256 hashes are stored (download links only in memory).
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
  and loses no events; leftovers are cleaned at start (tested in `tests/integration/faults_test.go`).
  The database uses WAL with `synchronous=NORMAL`: a process crash loses nothing that was
  acknowledged, a power loss may lose the last moments before it.
- **Supply chain.** All dependencies are pinned to exact versions (Go modules in `go.mod`/`go.sum`,
  npm packages exact in `web/package.json` with a frozen lockfile and a 7-day minimum release age,
  container images by digest). The image builds without network access.

## Building from source

Toolchains are installed by you from their official sources; the exact versions, download links and
checksums are in [research.md → Pinned versions](specs/001-artifact-publisher/research.md#pinned-versions-to-be-installed-by-the-user):

| Tool | Version |
|---|---|
| Go | 1.27.4 (`GOTOOLCHAIN=local`) |
| Node.js | 26.14.0 (website only) |
| pnpm | 12.26.0 |
| golangci-lint | 2.15.0 |
| Docker images | `node:26.14.0-alpine3.25`, `golang:1.27.4-trixie`, `gcr.io/distroless/static-debian13:nonroot`, all by digest in the `Dockerfile`; `caddy:2.11.9-alpine` in `compose.yaml` |

After reviewing the pinned lists, fetch dependencies once:

```powershell
go mod download
pnpm --dir web install --frozen-lockfile
New-Item -ItemType Directory -Force .cache/docker/pnpm
npm pack @pnpm/exe.linux-x64-musl@12.26.0 --pack-destination .cache/docker/pnpm   # for the image build
```

Then everything builds offline:

```powershell
powershell -ExecutionPolicy Bypass -File ./scripts/dev.ps1 all      # fmt, vet, lint, tests, web checks, builds
powershell -ExecutionPolicy Bypass -File ./scripts/dev.ps1 docker   # images publisher-mcp:dev and publisher-devidp:dev
```

Without Docker: `dev.ps1 web` builds the website into `web/dist`, then
`go build -tags embedweb -o bin/publisher.exe ./cmd/publisher` embeds it into one binary.

## Development

Locally, a development identity provider replaces the real one: it lists fixed test people (Alice
is the admin; Bob, Carol, and Mallory, who is not on the allow-list) and signs you in as the one you
pick. It only listens on loopback; never expose it.

```powershell
powershell -ExecutionPolicy Bypass -File ./scripts/dev.ps1 demo-reset   # all in one, demo data on http://127.0.0.1:8485/
powershell -ExecutionPolicy Bypass -File ./scripts/dev.ps1 devidp       # terminal 1: provider on http://127.0.0.1:8495
powershell -ExecutionPolicy Bypass -File ./scripts/dev.ps1 serve        # terminal 2: the real server on http://127.0.0.1:8484
powershell -ExecutionPolicy Bypass -File ./scripts/dev.ps1 docker-up    # both images (after dev.ps1 docker), compose.dev.yaml
```

The demo seeds five projects (one with 1,000 versions) through the real API, signed in as Alice.
Targets of `scripts/dev.ps1`: `all`, `build`, `test`, `bench`, `lint`, `fmt`, `web`, `web-check`,
`web-test`, `demo`, `demo-reset`, `devidp`, `serve`, `docker`, `docker-up`.

Layout: `cmd/` (server, demo, development identity provider, clipboard helper), `internal/domain` (pure rules), `internal/service`
(use cases), `internal/storage` (SQLite, blob store), `internal/transport` (REST, MCP, website),
`internal/events` (outbox dispatcher, Discord, webhooks, SSE), `internal/sweeper` (background jobs),
`web/` (Svelte 5 website), `tests/` (contract and integration tests), `specs/` (specification, plan,
contracts, tasks).

Vulnerability scans query online databases, so they are run by hand before a release:
`govulncheck ./...` and `pnpm --dir web audit`.
