# PublisherMCP

A small self-hosted service that publishes, versions and indexes build artifacts (for example plugin
jars) together with human-written changelogs. Coding agents publish through MCP; people browse and
download on the local website; Discord channels and webhooks are notified of new versions.

One Go binary serves:

| Surface | Path | For |
|---|---|---|
| MCP (Streamable HTTP, stateless) | `/mcp` | agents: register a project, publish, yank, read the rules |
| REST API | `/api/v1` | everything the website and scripts do; OpenAPI at `/api/v1/openapi.json` |
| Website | `/` | browsing, downloads, changelog guide, admin screens |

Data lives in one directory: a SQLite database, content-addressed files (identical files are stored
once), the generated admin token and the key that encrypts listener secrets.

## Contents

- [Run with Docker](#run-with-docker)
- [Connect an agent](#connect-an-agent)
- [Usage statistics (optional)](#usage-statistics-optional)
- [Clipboard helper (Windows)](#clipboard-helper-windows)
- [Configuration](#configuration)
- [Security notes](#security-notes)
- [Building from source](#building-from-source)
- [Development](#development)

## Run with Docker

```powershell
powershell -ExecutionPolicy Bypass -File ./scripts/dev.ps1 docker
docker run -d --name publisher -p 127.0.0.1:8484:8484 -v publisher-data:/data publisher-mcp:dev
docker logs publisher
```

The image build is fully offline; see [Building from source](#building-from-source) for its inputs.
The image is `linux/amd64`, distroless, runs as user 65532 and keeps all state in the `/data` volume.

On the first start the service generates an admin token and prints it **once** in the log; it is also
written to `/data/admin-token.txt` (mode 0600). Sign in on the website with it to manage settings,
listeners and projects. Rotate it under Settings → Admin token (the old token stops working at once
and the file is removed), or supply your own with `PUBLISHER_ADMIN_TOKEN` / `PUBLISHER_ADMIN_TOKEN_FILE`.

Open http://127.0.0.1:8484/. Health: `GET /api/v1/healthz` (process up), `GET /api/v1/readyz`
(database reachable); the image's `HEALTHCHECK` runs `/publisher healthcheck`.

Publish the port on loopback only (`127.0.0.1:8484:8484`) unless you deliberately want remote access;
see [Security notes](#security-notes).

## Connect an agent

```powershell
claude mcp add --transport http --scope user publisher http://127.0.0.1:8484/mcp
```

The endpoint requires authorization (OAuth, as the MCP specification defines). The first time,
Claude Code shows the server as needing authentication: run `/mcp`, choose **publisher** →
**Authenticate**. Your browser opens the publisher's **Connect an agent** page; sign in with the
admin token and click **Allow**. Claude Code stores the tokens and refreshes them itself; agents
never see or store a secret. Connected agents are listed under **Settings → Connected agents**,
where you can revoke them. Clients without OAuth can send an admin or project token as
`Authorization: Bearer …` instead.

Then, in a project folder, ask the agent for example: *"Register this project with the publisher and
publish the built jar as 1.0.0-beta.1."* The server's instructions and tools tell the agent the
workflow:

1. `handshake` registers the project once. On an OAuth connection no token is involved; the tools
   take the project name. Right after it, the agent asks you once how releases should work (the
   release policy: when, which channel, changelog approval, versioning), stores your answers and
   adds a short release block to the project's `CLAUDE.md`. From then on it checks the policy after
   each commit and releases on its own when the policy says so. "When" is a trigger from a shared
   catalog (`every_commit`, `feature_complete`, `version_change`, `git_tag`, `manual`); if none fits
   your rule, the agent proposes a new one, adds it after you confirm, and every project can use it.
   **Settings → Release triggers** shows who added each trigger and where it is used.
2. `changelog_guide` returns the layered changelog guide (default + global + project rules);
   `preview_changelog` validates and renders the changelog for you to accept.
3. `publish_prepare` returns one upload link per file with ready `curl.exe` and PowerShell commands;
   the agent runs them, then `publish_commit` publishes atomically and returns the version URL.

Versions follow `<release>.<major>.<minor>[-alpha|-beta|-rc[.<n>]][+<build>]`; the rules are served
as MCP resources (`publisher://rules/versioning`, `…/changelog-format`, `…/workflow`) and at
`/api/v1/rules/{topic}`. Invalid versions are rejected with the broken rule and a suggestion.

Other tools: `validate_version`, `get_rules`, `list_projects`, `list_versions`, `get_version`,
`yank_version`, `unyank_version`, `delete_version` (to the trash, restorable), `restore_version` and
`update_changelog_guide`.

## Usage statistics (optional)

An optional module shows what the automation costs: tokens and estimated cost per day, per model
and **per release**, the share of all cost spent on releases, and the publisher's tool calls. MCP
carries no token usage, so the numbers come from Claude Code's own telemetry export.

1. Start the publisher with `PUBLISHER_STATS=on` (Docker: add `-e PUBLISHER_STATS=on`).
2. Open **Stats** on the website (admin) and click **Create ingest token**. Merge the shown `env`
   block into `~/.claude/settings.json` (Claude Code ignores these variables in a project's
   settings) and restart Claude Code:

   ```json
   {
     "env": {
       "CLAUDE_CODE_ENABLE_TELEMETRY": "1",
       "OTEL_LOGS_EXPORTER": "otlp",
       "OTEL_EXPORTER_OTLP_LOGS_PROTOCOL": "http/json",
       "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT": "http://127.0.0.1:8484/otlp/v1/logs",
       "OTEL_EXPORTER_OTLP_LOGS_HEADERS": "Authorization=Bearer pms_..."
     }
   }
   ```

**What is measured.** Every model request (tokens, estimated cost, model, duration), tool results
and prompt times are stored as numbers per session; prompt and tool content are not sent by Claude
Code's defaults and never stored. A release is counted from the agent's release check
(`release_policy`) before it until its next prompt after `publish_commit`, in the session matched
by time to the publisher's own record of that call; it is measured a few minutes after publishing.
Costs are Claude Code's estimates at API prices: on a subscription you are not billed per token.
Keep `OTEL_LOG_TOOL_DETAILS` off; it is not needed. The ingest token can only send statistics.

**Data and removal.** Statistics live in `<data dir>/stats.db` (raw records 90 days, daily totals
and per-release figures kept). To turn the module off, drop `PUBLISHER_STATS`; to remove it from
the code, delete `internal/stats`, its block in `internal/app/app.go`, the `Stats` config field,
`web/src/routes/Stats.svelte`, `web/src/components/CostChart.svelte`, `web/src/lib/stats.ts` with
its route and nav entry, and `stats.db`.

## Clipboard helper (Windows)

Optional. With it, "Copy file" on a version page puts the file itself on the clipboard, so it can be
pasted into Explorer, Discord or a server panel.

```powershell
go build -trimpath -ldflags "-H windowsgui" -o bin/publisher-clip.exe ./cmd/publisher-clip
.\bin\publisher-clip.exe install     # per user, no admin rights; "uninstall" removes it
```

It registers the `publishermcp://` link scheme under `HKCU`. The server address comes only from its
own config, `%APPDATA%\PublisherMCP\clip.json` (`{"base_url": "http://127.0.0.1:8484"}` is the
default), never from the link. Downloads are verified against the SHA-256 in the link and the
server's ETag; the last 10 files are cached in `%LOCALAPPDATA%\PublisherMCP\clip-cache`, the log is
`%LOCALAPPDATA%\PublisherMCP\clip.log`.

## Configuration

Everything has a safe default; the service starts with no configuration. Precedence: environment
variable > JSON file > default. The JSON file is `PUBLISHER_CONFIG` or `<data dir>/publisher.json`
(optional; unknown keys are rejected).

| Environment variable | JSON key | Default | Meaning |
|---|---|---|---|
| `PUBLISHER_LISTEN_ADDR` | `listen_addr` | `0.0.0.0:8484` | listen address inside the container |
| `PUBLISHER_DATA_DIR` | `data_dir` | `/data` | database, files, keys |
| `PUBLISHER_ALLOWED_HOSTS` | `allowed_hosts` | `127.0.0.1,localhost,::1` | accepted `Host` names (DNS-rebinding protection); add names for remote access |
| `PUBLISHER_PUBLIC_BASE_URL` | `public_base_url` | — | base URL for links shared outside this machine (Discord, webhooks) |
| `PUBLISHER_LOCAL_BASE_URL` | `local_base_url` | — | overrides the request-derived base URL of upload links |
| `PUBLISHER_MAX_FILE_SIZE` | `max_file_size` | `536870912` (512 MiB) | default size limit per file; overridable in settings |
| `PUBLISHER_UPLOAD_TTL` | `upload_ttl` | `1h` | how long an upload session stays open (≥ 1m) |
| `PUBLISHER_RATE_LIMIT` | `rate_limit` | `20` | requests per second per client address (uploads not counted) |
| `PUBLISHER_RATE_BURST` | `rate_burst` | `40` | burst size, ≥ rate limit |
| `PUBLISHER_STATS` | `stats` | `off` | `on` enables the optional usage statistics module |
| `PUBLISHER_LOG_LEVEL` | `log_level` | `info` | `debug`, `info`, `warn`, `error` (JSON logs on stdout) |
| `PUBLISHER_ADMIN_TOKEN` | — | generated | admin token (≥ 32 characters); environment only |
| `PUBLISHER_ADMIN_TOKEN_FILE` | — | — | file containing the admin token (Docker secrets); environment only |

Runtime settings are changed on the website (Settings) or via `PUT /api/v1/settings`, globally and
per project (a project value wins over the global one, which wins over the default):

| Setting | Default | Meaning |
|---|---|---|
| `max_file_size` | `PUBLISHER_MAX_FILE_SIZE` | largest single file of a publish |
| `keep_last.alpha` / `.beta` / `.rc` / `.release` | `0` (keep all) | versions kept per channel |
| `auto_prune` | `false` | on publish, move versions beyond `keep_last` to the trash |
| `trash_days` | `14` | how long trashed versions and projects stay restorable (1–3650) |

Background jobs: expired upload sessions (every minute), trash purge (every 5 minutes), removal
of unreferenced file content (every 15 minutes, after a 1 h grace period) and of content orphaned by
a crash (at start and every 6 hours).

## Security notes

- **Local only by default.** The container listens on all interfaces inside its network namespace,
  so publish the port on `127.0.0.1`. Requests whose `Host` is not in `PUBLISHER_ALLOWED_HOSTS` are
  rejected; unsafe cross-origin requests are refused. For remote access, put a TLS-terminating
  reverse proxy in front and add its host name to the allow-list.
- **Tokens.** Admin (`pma_`), project (`pmp_`) and upload (`pmu_`) tokens are 256-bit random values;
  only their SHA-256 hashes are stored. Project tokens act only on their own project. Lost project
  tokens are not recoverable: the admin rotates them. Reads need no token.
- **Agents never handle secrets.** The MCP endpoint is authorized with OAuth 2.1 (authorization code
  with PKCE S256, dynamic client registration for loopback or https redirect URIs, tokens bound to
  the MCP endpoint, access tokens for 1 hour, refresh tokens rotated on every use; reusing an old one
  revokes the agent). Approving an agent requires the admin; agents can publish and manage projects
  but not settings, listeners or tokens. OAuth tokens are stored as SHA-256 hashes.
- **Keep `.publisher/` out of version control** if you use project tokens; the handshake tells
  token-based agents to add it to `.gitignore`.
- **Listener secrets** (Discord webhook URLs, webhook signing secrets) are encrypted at rest with
  AES-256-GCM using `<data dir>/secret.key`, never returned by the API and masked in the website.
  Back up `secret.key` together with the database, or listeners must be re-entered.
- **Webhooks** are signed per the Standard Webhooks scheme (`webhook-id`, `webhook-timestamp`,
  `webhook-signature`); verify signatures in receivers.
- **Content integrity.** Uploads are hashed while streaming and must match the declared SHA-256; files
  are stored by content hash and served with `ETag` and `Repr-Digest`.
- **Audit log.** Every change (publishes, lifecycle actions, settings, token rotations, listener
  changes) is recorded with actor and time (Audit log on the website, `GET /api/v1/audit`).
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
| Docker images | `node:26.14.0-alpine3.25`, `golang:1.27.4-trixie`, `gcr.io/distroless/static-debian13:nonroot`, all by digest in the `Dockerfile` |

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
powershell -ExecutionPolicy Bypass -File ./scripts/dev.ps1 docker   # image publisher-mcp:dev
```

Without Docker: `dev.ps1 web` builds the website into `web/dist`, then
`go build -tags embedweb -o bin/publisher.exe ./cmd/publisher` embeds it into one binary; run it with
`PUBLISHER_DATA_DIR` pointing at a writable folder.

## Development

```powershell
powershell -ExecutionPolicy Bypass -File ./scripts/dev.ps1 demo-reset   # demo data on http://127.0.0.1:8485/
```

The demo seeds five projects (one with 1,000 versions) through the real API; its admin token is
`demo-admin-token-not-a-secret-0123456789` (demo only). Targets of `scripts/dev.ps1`: `all`, `build`,
`test`, `bench`, `lint`, `fmt`, `web`, `web-check`, `web-test`, `demo`, `demo-reset`, `docker`.

Layout: `cmd/` (server, demo, clipboard helper), `internal/domain` (pure rules), `internal/service`
(use cases), `internal/storage` (SQLite, blob store), `internal/transport` (REST, MCP, website),
`internal/events` (outbox dispatcher, Discord, webhooks, SSE), `internal/sweeper` (background jobs),
`web/` (Svelte 5 website), `tests/` (contract and integration tests), `specs/` (specification, plan,
contracts, tasks).

Vulnerability scans query online databases, so they are run by hand before a release:
`govulncheck ./...` and `pnpm --dir web audit`.
