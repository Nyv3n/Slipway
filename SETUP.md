# Setting up Slipway

Slipway runs in Docker. One script prepares everything and starts it. You can stop it at any point and run it
again: it continues with the first step that is not done yet.

| | Windows | Linux, macOS |
|---|---|---|
| Run it | `scripts\setup.cmd` (starts `scripts\setup.ps1`, also where running scripts is disabled) | `sh scripts/setup.sh` |

Run it from the repository folder. Options are the same on both: `--mode`, `--status`, `--redo <step>`,
`--reset`, `--yes`, `--container-inputs` (below).

## Before you start

- This repository with its `webmcp-kit` submodule (`git clone --recurse-submodules`), on the kit tag that
  `MANIFEST.md` names. The setup checks this first.
- A 64-bit x86 machine with Docker (Engine or Desktop) and the Compose plugin. That is all: the image is built
  for `linux/amd64`, and Go, Node.js and pnpm are needed only for development
  ([README, "Building from source"](README.md#building-from-source)).
- The image build itself is offline from three pinned inputs: the Go modules, the website's packages (pnpm store)
  and the pnpm executable for the image. The setup prepares any that are missing: with Go, npm and pnpm on the
  machine in the pinned versions it uses them, otherwise a throwaway container of the pinned `golang` or `node`
  image, with network for that step only. Every input is checked against `go.sum` or `pnpm-lock.yaml`.
  `--container-inputs` always uses the containers.

## Two modes

- **`local-oidc`**: everything on this machine at `http://127.0.0.1:8484`, with the development identity
  provider at `http://127.0.0.1:8496` and its test people (Alice is the admin). For trying Slipway out;
  never expose it.
- **`team`**: your OpenID Connect provider (Google Workspace, Microsoft Entra ID, Keycloak, Authentik, ...) and a
  public address. Register Slipway at the provider first as a web application (confidential client) with the
  redirect URI `<address>/auth/callback` and the scopes `openid email profile`; the provider must report verified
  email addresses (`email_verified`). Details per provider:
  [webmcp-kit/docs/ops/idp-registration.md](webmcp-kit/docs/ops/idp-registration.md).

The team mode asks for the TLS mode:

| TLS mode | What you get |
|---|---|
| `acme` | Caddy in front of Slipway gets and renews the certificate (ports 80 and 443 reachable, DNS pointing at the server) |
| `own-cert` | Caddy with your certificate and key files |
| `own-proxy` | your own reverse proxy terminates TLS; Slipway's port is published on an address you choose and trusts forwarded headers only from your proxy |
| `localhost` | plain HTTP on this machine's loopback only |

More on the proxy modes: [webmcp-kit/docs/ops/proxy-tls.md](webmcp-kit/docs/ops/proxy-tls.md).

## What the script does

| Step | What happens |
|---|---|
| `kit` | checks the `webmcp-kit` submodule (present, clean, on the tag `MANIFEST.md` names); runs every time |
| `docker` | checks that Docker and Docker Compose answer |
| `settings` | asks for the address, provider, client ID, admin emails and TLS mode; writes `.env`, `deploy/compose.yaml` and, for `acme` and `own-cert`, `deploy/Caddyfile` |
| `secrets` | asks for the client secret (`secrets/oidc_client_secret`) and generates the break-glass token (`secrets/admin_token`) |
| `images` | prepares the build inputs that are missing (above), then builds `slipway:local` offline (in `local-oidc` mode also `slipway-devidp:local`) |
| `check` | runs `slipway check-config` in the image with the written settings; runs every time |
| `start` | `docker compose up -d`, then waits until Slipway reports ready |

The progress is in `.setup-state.json`. `.env` and `secrets/` are readable by you only; the client secret never
appears in `.env`.

## Options

| Option | Meaning |
|---|---|
| `--mode local-oidc` / `--mode team` | choose the mode (asked on the first run otherwise) |
| `--status` | show the mode and which steps are done |
| `--redo <step>` | run one step again, e.g. `--redo settings` to change the address or the admins, `--redo secrets` to replace the client secret, `--redo images` after pulling new source |
| `--reset` | remove `.env`, `secrets/`, the generated deploy files and the progress; the data volume stays |
| `--yes` | ask nothing: values come from the environment under the names `.env` uses (for automation) |
| `--container-inputs` | prepare the build inputs in containers of the pinned images even when Go, npm and pnpm are installed |

## After the setup

- Open the address and sign in as an administrator. Add everyone else on the People screen.
- Logs: `docker compose -f deploy/compose.yaml --env-file .env logs -f`
- Stop: `docker compose -f deploy/compose.yaml --env-file .env down` (the data volume stays)
- Start again: `docker compose -f deploy/compose.yaml --env-file .env up -d` (or run the setup again)
- If Slipway does not start, `check-config` and its log name every missing or invalid setting.
- Keep `secrets/admin_token` offline; it is the break-glass admin token (README, "Hosting for a team"). To turn it
  off, set `SLIPWAY_ADMIN_TOKEN_DISABLED=true` in `.env` and run `--redo start`.
- Backups: [docs/operations/backup.md](docs/operations/backup.md).

Next: [connect an agent](README.md#connect-an-agent) and
[create deploy tokens for servers and CI](README.md#servers-and-ci-deploy-tokens).

## Troubleshooting

| What you see | What to do |
|---|---|
| `check-kit:` and a fix-it message | the submodule is missing, changed or on another tag; do what the message says |
| "Docker is not running or not installed" | start Docker (Docker Desktop, or `sudo systemctl start docker`), wait until `docker info` works, run again |
| the `images` step fails on a missing input | prepare the offline inputs as in [README, "Building from source"](README.md#building-from-source), then `--redo images` |
| "port is already allocated" in the `start` step | another program uses port 80, 443 or 8484; stop it and run again |
| the browser shows a certificate error (`acme`) | DNS does not point at the server yet, or ports 80 and 443 are not reachable; `docker compose -f deploy/compose.yaml --env-file .env logs caddy` |
| "Access not granted" after sign-in | the account is not on the allow-list; an admin adds it on the People screen |
