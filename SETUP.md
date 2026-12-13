# Setting up Slipway

Slipway runs in Docker. One script prepares everything and starts it; you can stop it at any
point and run it again, it continues where it stopped.

| | Windows | Linux |
|---|---|---|
| Script | `scripts\setup.ps1`, started by `scripts\setup.cmd` | `scripts/setup.sh` |
| Run it | `scripts\setup.cmd` | `bash scripts/setup.sh` |

On Windows the `.cmd` file starts the PowerShell script, also where running scripts is disabled; it
passes every option on (`scripts\setup.cmd -Redo settings`).

Run it from the repository folder. You get Slipway at `https://<your host>/`, behind Caddy with
TLS, with sign-in through your identity provider.

## Before you start

- This repository on the machine with its `webmcp-kit` submodule (`git clone --recurse-submodules`, or a copy of
  the folder including `webmcp-kit/`).
- A 64-bit x86 machine. The image is built for `linux/amd64`; on ARM it only runs emulated.
- Internet access during setup, for the base images and the pinned dependencies.
- Docker is the only program needed. If it is missing the script offers to install it:
  Docker Desktop through `winget` on Windows, Docker Engine through Docker's official script
  (`https://get.docker.com`, needs `sudo`) on Linux. Programs that are already there are used as
  they are and never reinstalled.

Then:

1. A server with ports 80 and 443 reachable from the internet, and a DNS name pointing at it.
   Caddy uses them to get the TLS certificate.
2. An OpenID Connect provider (Google Workspace, Microsoft Entra ID, Keycloak, Authentik, ...).
   Register Slipway there as a web application (confidential client) with
   - the redirect URI `https://<your host>/auth/callback`
   - the scopes `openid email profile`

   and note the **issuer URL**, the **client ID** and the **client secret**. To allow people by
   group, the provider must put a `groups` claim into the ID token.
3. A decision on who may sign in (exact emails, whole email domains, one provider group) and who
   is an administrator.

## What the script does

| Step | What happens | Skipped when |
|---|---|---|
| 1. `docker` | checks Docker, its daemon and the Buildx and Compose plugins; offers to install or start Docker | never (the check is quick); nothing present is installed again |
| 2. `settings` | asks for the host name, issuer, client ID, allow-list and admins | answers are saved: it shows them and asks only "Use these settings?" |
| 3. `inputs` | prepares the three inputs of the offline image build: the pnpm executable, the Go modules, the website's packages | each input separately, when present and its lock file is unchanged |
| 4. `images` | builds `slipway:dev` | the image exists and the source is unchanged |
| 5. `config` | writes `.env` and `secrets/oidc_client_secret` | the client secret is asked only when the file is missing |
| 6. `start` | `docker compose up -d`, then waits until the service reports healthy | never (starting twice changes nothing) |

Things worth knowing:

- **Build inputs.** If Go, npm or pnpm are installed on the machine (with the website's packages
  installed), the script uses them. Otherwise it fetches the same pinned versions inside the
  Docker base images, so nothing but Docker has to be installed. Everything goes to
  `.cache/docker/`.
- **Saved answers and checkpoints** are in `.cache/setup/state`, a plain `key=value` file. The
  client secret is never written there. It exists only in `secrets/oidc_client_secret`.
- **An existing `.env`** that differs is copied to `.env.backup-<date>-<time>` before it is
  replaced.
- **After a failure** the script names the step it stopped in. Fix the cause and run it again.

## Options

| Windows | Linux | Meaning |
|---|---|---|
| `-Yes` | `--yes` | ask nothing; use the saved answers and the defaults |
| `-Redo <step>` | `--redo <step>` | run a step again: `docker`, `settings`, `inputs`, `images`, `config`, `start` or `all` |
| `-Reset` | `--reset` | forget all saved answers and checkpoints |
| `-NoStart` | `--no-start` | prepare everything but do not start the containers |
| `-ContainerInputs` | `--container-inputs` | prepare the build inputs in containers even if Go, npm or pnpm are installed |

Common cases:

| You want to | Run the script with |
|---|---|
| change a setting (host, allow-list, admins) | `-Redo settings` / `--redo settings` |
| replace the client secret | `-Redo config` / `--redo config` |
| update after pulling new source | no option: the changed source is rebuilt and restarted |
| force a rebuild | `-Redo images` / `--redo images` |
| start over | `-Reset` / `--reset` |

## After the setup

- Open `https://<your host>/` and sign in with an administrator's account. The first request can
  take a minute while Caddy gets the certificate.
- Logs: `docker compose logs -f`
- Stop: `docker compose down`
- If Slipway does not start, its log names every missing or invalid setting.
- The script leaves `compose.yaml` untouched. To pin the Caddy image by digest, see
  [README, "Hosting for a team"](README.md#hosting-for-a-team), which also covers backups,
  updates and the break-glass admin token.

Next: [connect an agent](README.md#connect-an-agent) and
[create deploy tokens for servers and CI](README.md#servers-and-ci-deploy-tokens).

## Troubleshooting

| What you see | What to do |
|---|---|
| "The Docker daemon does not answer" | start Docker Desktop (Windows) or `sudo systemctl start docker` (Linux), wait until `docker info` works, run the script again |
| Windows: Docker Desktop was just installed | start it once and finish its first-run steps (it may ask you to sign out or to install WSL), then run the script again |
| Linux: "using sudo for this run" | your user is not in the `docker` group; the script works with `sudo`. To avoid it: `sudo usermod -aG docker $USER`, then sign in again |
| WSL: "Docker is not available in this WSL distribution" | Docker Desktop, Settings, Resources, WSL integration: enable the distribution |
| "port is already allocated" in the start step | another program uses port 80 or 443; stop it and run the script again |
| "The pnpm executable changed since the first run" | the downloaded file differs from the one of the first run; if you did not replace it yourself, do not continue. Otherwise delete `.cache/docker/pnpm` and run again |
| the build fails in the "Images" step | run again with `-ContainerInputs` / `--container-inputs`, which rebuilds the inputs from the lock files instead of using the machine's own tools |
| the browser shows a certificate error | DNS does not point at the server yet, or ports 80 and 443 are not reachable; check `docker compose logs caddy` |
| "Access not granted" after sign-in | the account is not on the allow-list; run the script with `-Redo settings` / `--redo settings` |

## Doing it by hand

The script only automates what the [README](README.md#hosting-for-a-team) describes: build the
image (see [README, "Building from source"](README.md#building-from-source)), write `.env` from
`.env.example`, put the client secret into `secrets/oidc_client_secret`, `docker compose up -d`.
