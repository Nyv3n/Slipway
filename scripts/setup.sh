#!/usr/bin/env bash
# Interactive, resumable Docker setup of PublisherMCP on Linux (see SETUP.md).
# Windows: scripts/setup.ps1 does the same steps.
#
#   bash scripts/setup.sh [--mode local|local-oidc|team] [--yes] [--redo STEP|all] [--reset]
#                         [--no-start] [--container-inputs]
#
# Answers and finished steps are kept in .cache/setup/state (never the client secret), so a run
# that failed or was interrupted continues where it stopped.
set -euo pipefail

PNPM_VERSION=12.26.0
PNPM_TGZ="pnpm-exe.linux-x64-musl-${PNPM_VERSION}.tgz"
SOURCE_PATHS=(cmd internal web go.mod go.sum Dockerfile)
STEPS="docker settings inputs images config start"

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
CACHE="$ROOT/.cache/docker"
STATE_DIR="$ROOT/.cache/setup"
STATE="$STATE_DIR/state"

MODE="" YES=0 REDO="" RESET=0 NO_START=0 CONTAINER_INPUTS=0

usage() {
  cat <<'EOF'
Sets up PublisherMCP with Docker. Steps: docker, settings, inputs, images, config, start.

  --mode MODE          local:      test instance on http://127.0.0.1:8484 with test people
                       local-oidc: this machine only (http://localhost:8484), sign-in through
                                   your real identity provider, for example Google
                       team:       real instance behind Caddy with your identity provider
  --yes                do not ask; use the saved answers and the defaults
  --redo STEP|all      run a finished step again (settings: ask everything again)
  --reset              forget saved answers and finished steps, then start over
  --no-start           prepare everything but do not start the containers
  --container-inputs   prepare the build inputs in containers even if Go, npm or pnpm exist here
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --mode) MODE="${2:-}"; shift 2 ;;
    --yes | -y) YES=1; shift ;;
    --redo) REDO="${2:-}"; shift 2 ;;
    --reset) RESET=1; shift ;;
    --no-start) NO_START=1; shift ;;
    --container-inputs) CONTAINER_INPUTS=1; shift ;;
    -h | --help) usage; exit 0 ;;
    *) echo "Unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
done
case "$MODE" in "" | local | local-oidc | team) ;; *) echo "--mode must be local, local-oidc or team" >&2; exit 2 ;; esac
case " $STEPS all " in *" ${REDO:-all} "*) ;; *) echo "--redo must be one of: $STEPS all" >&2; exit 2 ;; esac

# --- Output -------------------------------------------------------------------------------------
if [ -t 1 ]; then C_B=$'\033[36m' C_G=$'\033[32m' C_Y=$'\033[33m' C_R=$'\033[31m' C_0=$'\033[0m'; else C_B="" C_G="" C_Y="" C_R="" C_0=""; fi
info() { printf '%s==> %s%s\n' "$C_B" "$*" "$C_0"; }
ok() { printf '%s    %s%s\n' "$C_G" "$*" "$C_0"; }
warn() { printf '%s    %s%s\n' "$C_Y" "$*" "$C_0" >&2; }
die() { printf '%sError: %s%s\n' "$C_R" "$*" "$C_0" >&2; exit 1; }

CURRENT_STEP=""
on_exit() {
  local code=$?
  if [ "$code" -ne 0 ] && [ -n "$CURRENT_STEP" ]; then
    printf '\n%sStopped in step "%s". Fix the cause and run the script again: finished steps are skipped.%s\n' "$C_R" "$CURRENT_STEP" "$C_0" >&2
  fi
}
trap on_exit EXIT

# --- Saved state (key=value lines; read as text, never executed) ---------------------------------
state_get() {
  [ -f "$STATE" ] || return 0
  local line
  while IFS= read -r line; do
    case "$line" in "$1="*) printf '%s' "${line#*=}"; return 0 ;; esac
  done <"$STATE"
}
state_set() {
  mkdir -p "$STATE_DIR"
  { if [ -f "$STATE" ]; then grep -v "^$1=" "$STATE" || true; fi; printf '%s=%s\n' "$1" "$2"; } >"$STATE.tmp"
  mv "$STATE.tmp" "$STATE"
}
hash_stdin() { sha256sum | cut -c1-16; }

# --- Questions ----------------------------------------------------------------------------------
ANSWER=""
# ask KEY QUESTION DEFAULT [VALIDATOR]: the saved answer is the default; "-" clears an optional one.
ask() {
  local key=$1 question=$2 default validator=${4:-} answer
  default=$(state_get "$key")
  [ -n "$default" ] || default=${3:-}
  while :; do
    if [ "$YES" = 1 ]; then
      answer=$default
    else
      read -r -p "    $question${default:+ [$default]}: " answer || die "No input. Use --yes to accept the saved answers."
      [ -n "$answer" ] || answer=$default
      [ "$answer" != "-" ] || answer=""
    fi
    if [ -z "$validator" ] || "$validator" "$answer"; then break; fi
    [ "$YES" = 0 ] || die "No valid saved answer for \"$key\". Run again without --yes."
  done
  state_set "$key" "$answer"
  ANSWER=$answer
}
# confirm QUESTION DEFAULT(y|n)
confirm() {
  local answer hint="[Y/n]"
  [ "$2" = y ] || hint="[y/N]"
  if [ "$YES" = 1 ]; then [ "$2" = y ]; return; fi
  read -r -p "    $1 $hint: " answer || die "No input."
  case "${answer:-$2}" in y | Y | yes | Yes) return 0 ;; *) return 1 ;; esac
}

v_mode() { case "$1" in local | local-oidc | team) return 0 ;; esac; warn "Answer local, local-oidc or team."; return 1; }
v_host() { [[ "$1" =~ ^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?\.[A-Za-z]{2,}$ ]] || { warn "A host name like publisher.example.com, without https://."; return 1; }; }
v_issuer() { [[ "$1" =~ ^https://[^[:space:]]+$ ]] || { warn "The issuer URL starts with https://."; return 1; }; }
v_required() { [ -n "$1" ] || { warn "This value is required."; return 1; }; }
v_emails() { [[ -z "$1" || "$1" =~ ^[^@,[:space:]]+@[^@,[:space:]]+(,[^@,[:space:]]+@[^@,[:space:]]+)*$ ]] || { warn "Email addresses, separated by commas, without spaces."; return 1; }; }
v_emails_required() { v_required "$1" && v_emails "$1"; }
v_domains() { [[ -z "$1" || "$1" =~ ^[A-Za-z0-9.-]+(,[A-Za-z0-9.-]+)*$ ]] || { warn "Domains like example.com, separated by commas, without spaces."; return 1; }; }

# --- Steps --------------------------------------------------------------------------------------
STEP_NO=0
STEP_TOTAL=$(echo "$STEPS" | wc -w)
# step NAME TITLE STAMP FUNCTION: skipped when it finished before with the same STAMP ("" = always run).
step() {
  local name=$1 title=$2 stamp=$3 fn=$4
  STEP_NO=$((STEP_NO + 1))
  if [ "$REDO" != "$name" ] && [ "$REDO" != all ] && [ -n "$stamp" ] && [ "$(state_get "done_$name")" = "$stamp" ]; then
    ok "[$STEP_NO/$STEP_TOTAL] $title: done before, skipped"
    return 0
  fi
  info "[$STEP_NO/$STEP_TOTAL] $title"
  CURRENT_STEP=$name
  "$fn"
  CURRENT_STEP=""
  if [ -n "$stamp" ]; then state_set "done_$name" "$stamp"; fi
}

DOCKER=(docker)
d() { "${DOCKER[@]}" "$@"; }
compose_file() { case "$1" in local) echo compose.dev.yaml ;; local-oidc) echo compose.local.yaml ;; *) echo compose.yaml ;; esac; }
dc() { d compose -f "$(compose_file "$(state_get mode)")" "$@"; }
# A tool of this machine counts only when it is a Linux one (under WSL, Windows tools are on PATH too).
host_tool() {
  [ "$CONTAINER_INPUTS" = 0 ] || return 1
  local path
  path=$(command -v "$1" 2>/dev/null) || return 1
  case "$path" in /mnt/*) return 1 ;; esac
}

install_docker() {
  if grep -qi microsoft /proc/version 2>/dev/null; then
    die "Docker is not available in this WSL distribution. In Docker Desktop open Settings > Resources > WSL integration, enable this distribution, then run the script again."
  fi
  warn "Docker is not installed."
  confirm "Install Docker Engine now with Docker's official script (https://get.docker.com, needs sudo)?" y ||
    die "Install Docker Engine with the Buildx and Compose plugins (https://docs.docker.com/engine/install/), then run the script again."
  mkdir -p "$STATE_DIR"
  local script="$STATE_DIR/get-docker.sh"
  if command -v curl >/dev/null; then curl -fsSL https://get.docker.com -o "$script"
  elif command -v wget >/dev/null; then wget -qO "$script" https://get.docker.com
  else die "Neither curl nor wget is installed; install one of them or Docker itself, then run the script again."; fi
  sudo sh "$script"
  if confirm "Add $USER to the docker group, so docker works without sudo after your next login?" y; then
    sudo usermod -aG docker "$USER"
  fi
}

need_plugin() {
  d "$1" version >/dev/null 2>&1 && { ok "docker $1: $(d "$1" version | head -n 1)"; return 0; }
  warn "The Docker $1 plugin is missing."
  if command -v apt-get >/dev/null && confirm "Install it with apt-get (needs sudo)?" y; then
    sudo apt-get install -y "docker-$1-plugin" || sudo apt-get install -y "docker-$1" || true
  fi
  d "$1" version >/dev/null 2>&1 || die "Install the Docker $1 plugin (package docker-$1-plugin), then run the script again."
}

step_docker() {
  [ "$(uname -s)" = Linux ] || die "This script is for Linux. On Windows run scripts/setup.ps1."
  if [ "$(uname -m)" != x86_64 ]; then
    warn "This machine is $(uname -m); the image is built for linux/amd64 and needs emulation here (slow)."
    confirm "Continue anyway?" n || die "Stopped."
  fi
  if command -v docker >/dev/null; then ok "Docker is installed: $(docker --version)"; else install_docker; fi
  if ! docker info >/dev/null 2>&1; then
    if command -v systemctl >/dev/null && ! systemctl is-active --quiet docker 2>/dev/null; then
      warn "The Docker service is not running; starting it (needs sudo)."
      sudo systemctl start docker || true
    fi
    if ! docker info >/dev/null 2>&1; then
      if sudo docker info >/dev/null 2>&1; then
        warn "Your user may not use Docker directly; using sudo for this run."
        DOCKER=(sudo docker)
      else
        die "The Docker daemon does not answer. Start Docker, check with \"docker info\", then run the script again."
      fi
    fi
  fi
  ok "The Docker daemon answers."
  need_plugin buildx
  need_plugin compose
}

settings_summary() {
  echo "      mode:            $(state_get mode)"
  [ "$(state_get mode)" != local ] || return 0
  [ "$(state_get mode)" != team ] || echo "      host name:       $(state_get host)"
  echo "      issuer:          $(state_get issuer)"
  echo "      client ID:       $(state_get client_id)"
  echo "      allowed emails:  $(state_get allowed_emails)"
  echo "      allowed domains: $(state_get allowed_domains)"
  echo "      allowed group:   $(state_get allowed_group)"
  echo "      admins:          $(state_get admin_emails)"
}

step_settings() {
  if [ -n "$MODE" ]; then state_set mode "$MODE"; fi
  if [ "$(state_get settings_complete)" = 1 ] && [ "$REDO" != settings ] && [ "$REDO" != all ] &&
    { [ -z "$MODE" ] || [ "$MODE" = "$(state_get settings_mode)" ]; }; then
    echo "    Saved settings:"
    settings_summary
    if confirm "Use these settings?" y; then return 0; fi
  fi
  state_set settings_complete 0
  echo "    Enter keeps the value in [brackets]; a single - clears an optional value."
  if [ -z "$MODE" ]; then
    echo "    local      = test instance on this machine with test people (Alice, Bob, Carol)"
    echo "    local-oidc = this machine only, sign-in through your real provider (for example Google)"
    echo "    team       = real instance behind Caddy (TLS) with your identity provider"
    ask mode "Mode (local/local-oidc/team)" local v_mode
  fi
  if [ "$(state_get mode)" != local ]; then
    local redirect="http://localhost:8484/auth/callback" admin
    if [ "$(state_get mode)" = team ]; then
      echo
      echo "    The address people will open, without https://. Its DNS entry must point at this server."
      ask host "Public host name, for example publisher.example.com" "" v_host
      redirect="https://$ANSWER/auth/callback"
    fi
    cat <<EOF

    Sign-in needs an OAuth client at your identity provider. With Google (free):
      1. Open https://console.cloud.google.com/apis/credentials and pick or create a project.
      2. If Google asks for it, set up the consent screen first: audience "Internal" for a
         Google Workspace, otherwise "External" with your own address as test user.
      3. Create credentials > OAuth client ID > application type "Web application".
      4. Under "Authorised redirect URIs" add exactly:
             $redirect
      5. Create. Google then shows the Client ID and the Client secret; you need both below.
    Other providers (Microsoft Entra ID, Keycloak, Authentik, ...): register a confidential web
    client with the same redirect URI and the scopes: openid email profile

    Issuer: the provider's base address. For Google keep the default (press Enter).
EOF
    ask issuer "OpenID Connect issuer URL" "https://accounts.google.com" v_issuer
    echo
    echo "    Client ID: shown at the provider after step 5. Google's ends in .apps.googleusercontent.com"
    ask client_id "Client ID" "" v_required
    if [[ "$(state_get issuer)" == *accounts.google.com* && "$ANSWER" != *.apps.googleusercontent.com ]]; then
      warn "Google client IDs normally end in .apps.googleusercontent.com; keeping what you entered."
    fi
    cat <<'EOF'

    Who may sign in? Fill in at least one of the next three; Enter skips one.
      emails:  exact addresses, for example you@gmail.com,colleague@gmail.com
      domains: everyone with an address at that domain, for example yourcompany.com
               (not gmail.com: that would let every Gmail user in)
      group:   one group name; only works if the provider sends a "groups" claim (Google does not)
EOF
    while :; do
      ask allowed_emails "Allowed emails (comma-separated)" "" v_emails
      ask allowed_domains "Allowed email domains (comma-separated)" "" v_domains
      ask allowed_group "Allowed provider group" ""
      [ -z "$(state_get allowed_emails)$(state_get allowed_domains)$(state_get allowed_group)" ] || break
      [ "$YES" = 0 ] || die "Nobody is allowed to sign in. Run again without --yes."
      warn "Allow at least one email, domain or group, otherwise nobody can sign in."
    done
    echo
    echo "    Administrators manage users, settings and all projects. Use your own address; it must"
    echo "    also be allowed to sign in by the answers above."
    ask admin_emails "Administrator emails (comma-separated)" "" v_emails_required
    if [ -z "$(state_get allowed_group)" ]; then
      for admin in ${ANSWER//,/ }; do
        if [[ ",$(state_get allowed_emails)," != *",$admin,"* && ",$(state_get allowed_domains)," != *",${admin#*@},"* ]]; then
          warn "$admin is not on the allow-list above and will not be able to sign in. Fix it with --redo settings."
        fi
      done
    fi
    echo
    echo "    The client secret is asked for in step 5 and stored only in secrets/oidc_client_secret."
  fi
  state_set settings_mode "$(state_get mode)"
  state_set settings_complete 1
}

# The build is offline: its three inputs are prepared here, each only when missing or outdated.
step_inputs() {
  mkdir -p "$CACHE/pnpm" "$CACHE/vendor"
  local node_image go_image owner stamp sum
  node_image=$(awk '/^FROM node:/ {print $2; exit}' Dockerfile)
  go_image=$(awk '/^FROM golang:/ {print $2; exit}' Dockerfile)
  [ -n "$node_image" ] && [ -n "$go_image" ] || die "Could not read the base images from the Dockerfile."
  owner="$(id -u):$(id -g)"

  # 1. pnpm executable for the image build
  if [ -s "$CACHE/pnpm/$PNPM_TGZ" ]; then
    ok "pnpm executable: present"
  elif host_tool npm; then
    ok "pnpm executable: fetching with npm of this machine"
    (cd "$CACHE/pnpm" && npm pack "@pnpm/exe.linux-x64-musl@$PNPM_VERSION" >/dev/null)
  else
    ok "pnpm executable: fetching in a container"
    d run --rm -v "$CACHE/pnpm:/out" "$node_image" sh -c \
      "cd /out && npm pack @pnpm/exe.linux-x64-musl@$PNPM_VERSION >/dev/null && (chown $owner /out/* 2>/dev/null || true)"
  fi
  [ -s "$CACHE/pnpm/$PNPM_TGZ" ] || die "The pnpm executable was not downloaded ($CACHE/pnpm/$PNPM_TGZ)."
  sum=$(sha256sum "$CACHE/pnpm/$PNPM_TGZ" | cut -d' ' -f1)
  if [ -z "$(state_get pnpm_exe_sha256)" ]; then
    state_set pnpm_exe_sha256 "$sum"
    ok "pnpm executable: sha256 $sum (remembered)"
  elif [ "$(state_get pnpm_exe_sha256)" != "$sum" ]; then
    die "The pnpm executable changed since the first run (sha256 $sum). Delete $CACHE/pnpm and run again if that is intended."
  fi

  # 2. Go modules (vendor directory)
  stamp=$(hash_stdin <go.sum)
  if [ "$(state_get vendor_stamp)" = "$stamp" ] && [ -f "$CACHE/vendor/modules.txt" ]; then
    ok "Go modules: up to date"
  else
    if host_tool go && GOFLAGS=-mod=mod GOTOOLCHAIN=local go mod vendor -o "$CACHE/vendor"; then
      ok "Go modules: vendored with Go of this machine"
    else
      ok "Go modules: vendoring in a container"
      # go mod vendor replaces its output directory, so the parent is mounted, not the directory.
      d run --rm -v "$ROOT:/src:ro" -v "$CACHE:/cache" -v publisher-setup-gomod:/go/pkg/mod -w /src \
        -e GOFLAGS=-mod=mod -e GOTOOLCHAIN=local "$go_image" sh -c \
        "go mod vendor -o /cache/vendor && (chown -R $owner /cache/vendor 2>/dev/null || true)"
    fi
    state_set vendor_stamp "$stamp"
  fi

  # 3. pnpm store with the website's packages
  stamp=$(hash_stdin <web/pnpm-lock.yaml)
  if host_tool pnpm && [ -d web/node_modules ] && [ -d "$(pnpm store path 2>/dev/null)" ]; then
    state_set store_path "$(pnpm store path)"
    ok "Website packages: using the pnpm store of this machine"
  elif [ "$(state_get store_stamp)" = "$stamp" ] && [ -d "$CACHE/pnpm-store/v11" ]; then
    state_set store_path "$CACHE/pnpm-store/v11"
    ok "Website packages: up to date"
  else
    ok "Website packages: fetching in a container (as pinned in web/pnpm-lock.yaml)"
    mkdir -p "$CACHE/pnpm-store"
    d run --rm -v "$ROOT/web:/web:ro" -v "$CACHE/pnpm:/pnpmexe:ro" -v "$CACHE/pnpm-store:/store" -e CI=true "$node_image" sh -c "
      set -e
      mkdir -p /opt/pnpm /work
      tar -xzf /pnpmexe/$PNPM_TGZ -C /opt/pnpm --strip-components=1
      cd /work
      cp /web/package.json /web/pnpm-lock.yaml /web/pnpm-workspace.yaml /web/.npmrc .
      /opt/pnpm/pnpm fetch --frozen-lockfile --store-dir /store
      chown -R $owner /store 2>/dev/null || true"
    [ -d "$CACHE/pnpm-store/v11" ] || die "pnpm did not create $CACHE/pnpm-store/v11; the Dockerfile expects store version v11."
    state_set store_stamp "$stamp"
    state_set store_path "$CACHE/pnpm-store/v11"
  fi
}

source_stamp() {
  git rev-parse HEAD >/dev/null 2>&1 || return 0
  { git rev-parse HEAD; git status --porcelain -- "${SOURCE_PATHS[@]}"; git diff HEAD -- "${SOURCE_PATHS[@]}"; state_get mode; } | hash_stdin
}

step_images() {
  local version store
  store=$(state_get store_path)
  [ -d "$store" ] || die "The pnpm store is missing; run again with --redo inputs."
  version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
  ok "Building publisher-mcp:dev (version $version); the first build takes a few minutes"
  d buildx build --platform linux/amd64 --load \
    --build-context "vendor=$CACHE/vendor" \
    --build-context "pnpmexe=$CACHE/pnpm" \
    --build-context "pnpmstore=$store" \
    --build-arg "VERSION=$version" \
    -t publisher-mcp:dev .
  if [ "$(state_get mode)" = local ]; then
    ok "Building publisher-devidp:dev (test sign-in provider)"
    d buildx build --platform linux/amd64 --load --target devidp \
      --build-context "vendor=$CACHE/vendor" \
      -t publisher-devidp:dev .
  fi
}

env_content() {
  cat <<EOF
# Written by scripts/setup.sh; change values by running it with --redo settings.
$([ "$(state_get mode)" != team ] || echo "PUBLISHER_HOST=$(state_get host)")
PUBLISHER_OIDC_ISSUER=$(state_get issuer)
PUBLISHER_OIDC_CLIENT_ID=$(state_get client_id)
PUBLISHER_ALLOWED_EMAILS=$(state_get allowed_emails)
PUBLISHER_ALLOWED_DOMAINS=$(state_get allowed_domains)
PUBLISHER_ALLOWED_GROUP=$(state_get allowed_group)
PUBLISHER_ADMIN_EMAILS=$(state_get admin_emails)
EOF
}

step_config() {
  if [ "$(state_get mode)" = local ]; then
    ok "Local mode needs no configuration (compose.dev.yaml holds the test settings)."
    return 0
  fi
  if [ -f .env ] && [ "$(cat .env)" != "$(env_content)" ]; then
    local backup=".env.backup-$(date +%Y%m%d-%H%M%S)"
    cp .env "$backup"
    warn "The existing .env differs; kept a copy as $backup."
  fi
  env_content >.env
  ok "Wrote .env"

  local secret_file=secrets/oidc_client_secret secret
  if [ -s "$secret_file" ] && ! { [ "$REDO" = config ] && confirm "Replace the saved client secret?" n; }; then
    ok "Client secret: present ($secret_file)"
  else
    [ "$YES" = 0 ] || die "The client secret is missing. Run again without --yes, or write it into $secret_file (one line)."
    echo "    The client secret is shown next to the client ID at the provider (Google: on the client's"
    echo "    page under \"Client secrets\"). Paste it and press Enter; nothing is shown while you type."
    read -r -s -p "    Client secret: " secret || die "No input."
    echo
    [ -n "$secret" ] || die "The client secret is required."
    mkdir -p secrets
    chmod 700 secrets
    printf '%s\n' "$secret" >"$secret_file"
    # The container's user (65532) must be able to read the mounted file; the directory keeps
    # other users of this machine out.
    chmod 644 "$secret_file"
    ok "Wrote $secret_file"
  fi
}

wait_healthy() {
  local id status _
  for _ in $(seq 1 60); do
    id=$(dc ps -q publisher 2>/dev/null || true)
    status=starting
    if [ -n "$id" ]; then
      status=$(d inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$id" 2>/dev/null || echo starting)
    fi
    case "$status" in healthy) return 0 ;; exited | dead) return 1 ;; esac
    sleep 2
  done
  return 1
}

step_start() {
  if [ "$NO_START" = 1 ]; then
    ok "Not starting (--no-start). Start later by running the script again."
    return 0
  fi
  # The two local setups share port 8484: stop the other one (its data is kept).
  local other=""
  case "$(state_get mode)" in local) other=compose.local.yaml ;; local-oidc) other=compose.dev.yaml ;; esac
  if [ -n "$other" ] && [ -n "$(d compose -f "$other" ps -q 2>/dev/null || true)" ]; then
    ok "Stopping the other local setup ($other); its data is kept"
    d compose -f "$other" down
  fi
  dc up -d
  ok "Waiting for the service to report healthy"
  if ! wait_healthy; then
    dc logs --tail 30 publisher >&2 || true
    die "The publisher did not become healthy; its last log lines are above (it names every missing or invalid setting)."
  fi
}

# --- Run ----------------------------------------------------------------------------------------
if [ "$RESET" = 1 ]; then
  rm -f "$STATE"
  ok "Forgot the saved answers and finished steps."
fi

echo "PublisherMCP setup (Docker). State: ${STATE#"$ROOT"/}"
step docker "Docker" "" step_docker
step settings "Settings" "" step_settings

MODE_NOW=$(state_get mode)
step inputs "Build inputs" "" step_inputs

IMAGE_STAMP=$(source_stamp)
d image inspect publisher-mcp:dev >/dev/null 2>&1 || IMAGE_STAMP=""
if [ "$MODE_NOW" = local ]; then d image inspect publisher-devidp:dev >/dev/null 2>&1 || IMAGE_STAMP=""; fi
[ -n "$IMAGE_STAMP" ] || state_set done_images ""
step images "Images" "$IMAGE_STAMP" step_images

step config "Configuration" "" step_config
step start "Start" "" step_start

echo
if [ "$NO_START" = 1 ]; then
  ok "Everything is prepared."
elif [ "$MODE_NOW" = local ]; then
  ok "PublisherMCP runs at http://127.0.0.1:8484"
  echo "    Sign in as Alice (admin), Bob or Carol on the test sign-in page. Never expose this instance."
  echo "    Logs: docker compose -f compose.dev.yaml logs -f     Stop: docker compose -f compose.dev.yaml down"
elif [ "$MODE_NOW" = local-oidc ]; then
  ok "PublisherMCP runs at http://localhost:8484"
  echo "    The provider must list this redirect URI: http://localhost:8484/auth/callback"
  echo "    Sign in with one of: $(state_get admin_emails)"
  echo "    Logs: docker compose -f compose.local.yaml logs -f     Stop: docker compose -f compose.local.yaml down"
else
  ok "PublisherMCP runs at https://$(state_get host)/"
  echo "    Caddy needs ports 80 and 443 reachable to get the certificate; the first request can take a minute."
  echo "    Sign in with one of: $(state_get admin_emails)"
  echo "    Logs: docker compose logs -f     Stop: docker compose down"
fi
