<#
.SYNOPSIS
  Interactive, resumable Docker setup of PublisherMCP on Windows (see SETUP.md).
.DESCRIPTION
  Steps: docker, settings, inputs, images, config, start. Answers and finished steps are kept in
  .cache/setup/state (never the client secret), so a run that failed or was interrupted continues
  where it stopped. Linux: scripts/setup.sh does the same steps.
.PARAMETER Mode
  local:      test instance on http://127.0.0.1:8484 with test people.
  local-oidc: this machine only (http://localhost:8484), sign-in through your real identity
              provider, for example Google.
  team:       real instance behind Caddy with your identity provider.
.PARAMETER Yes
  Do not ask; use the saved answers and the defaults.
.PARAMETER Redo
  Run a finished step again (settings: ask everything again), or all.
.PARAMETER Reset
  Forget saved answers and finished steps, then start over.
.PARAMETER NoStart
  Prepare everything but do not start the containers.
.PARAMETER ContainerInputs
  Prepare the build inputs in containers even if Go, npm or pnpm exist on this machine.
.EXAMPLE
  scripts\setup.cmd            (starts this script; works with script execution disabled)
.EXAMPLE
  scripts\setup.cmd -Redo settings
#>
param(
  [ValidateSet('', 'local', 'local-oidc', 'team')][string]$Mode = '',
  [switch]$Yes,
  [ValidateSet('', 'docker', 'settings', 'inputs', 'images', 'config', 'start', 'all')][string]$Redo = '',
  [switch]$Reset,
  [switch]$NoStart,
  [switch]$ContainerInputs
)

$ErrorActionPreference = 'Stop'
$PnpmVersion = '12.26.0'
$PnpmTgz = "pnpm-exe.linux-x64-musl-$PnpmVersion.tgz"
$SourcePaths = @('cmd', 'internal', 'web', 'go.mod', 'go.sum', 'Dockerfile')

$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root
$Cache = Join-Path $Root '.cache\docker'
$StateDir = Join-Path $Root '.cache\setup'
$StateFile = Join-Path $StateDir 'state'
$Utf8 = New-Object System.Text.UTF8Encoding($false)

# Pick up programs installed after this shell started (for example Docker Desktop by this script).
$env:Path = [Environment]::GetEnvironmentVariable('Path', 'Machine') + ';' + [Environment]::GetEnvironmentVariable('Path', 'User')

# --- Output -------------------------------------------------------------------------------------
function Write-Info([string]$Text) { Write-Host "==> $Text" -ForegroundColor Cyan }
function Write-Ok([string]$Text) { Write-Host "    $Text" -ForegroundColor Green }
function Write-Warn([string]$Text) { Write-Host "    $Text" -ForegroundColor Yellow }

# --- Native programs ----------------------------------------------------------------------------
# Runs a program and fails when it does; its output goes straight to the console.
function Invoke-Native([string]$What, [scriptblock]$Body) {
  & $Body
  if ($LASTEXITCODE -ne 0) { throw "$What failed (exit code $LASTEXITCODE)." }
}
# True when the command line succeeds; all its output is discarded.
function Test-Native([string]$CommandLine) {
  cmd /c "$CommandLine >nul 2>&1"
  return $LASTEXITCODE -eq 0
}
function Test-HostTool([string]$Name) {
  if ($ContainerInputs) { return $false }
  return [bool](Get-Command $Name -ErrorAction SilentlyContinue)
}

# --- Saved state (key=value lines; read as text, never executed) ---------------------------------
$State = @{}
function Read-State {
  $script:State = @{}
  if (Test-Path $StateFile) {
    foreach ($line in [IO.File]::ReadAllLines($StateFile)) {
      $i = $line.IndexOf('=')
      if ($i -gt 0) { $script:State[$line.Substring(0, $i)] = $line.Substring($i + 1) }
    }
  }
}
function Get-Saved([string]$Key) { if ($State.ContainsKey($Key)) { return $State[$Key] } return '' }
function Set-Saved([string]$Key, [string]$Value) {
  $script:State[$Key] = $Value
  New-Item -ItemType Directory -Force $StateDir | Out-Null
  $lines = $State.Keys | Sort-Object | ForEach-Object { "$_=$($State[$_])" }
  [IO.File]::WriteAllLines($StateFile, [string[]]@($lines), $Utf8)
}
function Get-Hash([string]$Text) {
  $sha = [Security.Cryptography.SHA256]::Create()
  $bytes = $sha.ComputeHash([Text.Encoding]::UTF8.GetBytes($Text))
  return ([BitConverter]::ToString($bytes) -replace '-', '').Substring(0, 16).ToLower()
}

# --- Questions ----------------------------------------------------------------------------------
# The saved answer is the default; "-" clears an optional one. $Check returns '' or what is wrong.
function Read-Answer([string]$Key, [string]$Question, [string]$Default = '', [scriptblock]$Check = $null) {
  $saved = Get-Saved $Key
  if ($saved) { $Default = $saved }
  while ($true) {
    if ($Yes) { $answer = $Default }
    else {
      $prompt = "    $Question"
      if ($Default) { $prompt += " [$Default]" }
      $answer = (Read-Host $prompt).Trim()
      if (-not $answer) { $answer = $Default }
      if ($answer -eq '-') { $answer = '' }
    }
    $problem = if ($Check) { & $Check $answer } else { '' }
    if (-not $problem) { break }
    if ($Yes) { throw "No valid saved answer for `"$Key`". Run again without -Yes." }
    Write-Warn $problem
  }
  Set-Saved $Key $answer
  return $answer
}
function Confirm-Step([string]$Question, [bool]$Default) {
  if ($Yes) { return $Default }
  $hint = if ($Default) { '[Y/n]' } else { '[y/N]' }
  $answer = (Read-Host "    $Question $hint").Trim()
  if (-not $answer) { return $Default }
  return $answer -match '^(y|yes)$'
}

$EmailList = '^[^@,\s]+@[^@,\s]+(,[^@,\s]+@[^@,\s]+)*$'
$CheckMode = { param($v) if ($v -notin 'local', 'local-oidc', 'team') { 'Answer local, local-oidc or team.' } }
$CheckHost = { param($v) if ($v -notmatch '^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?\.[A-Za-z]{2,}$') { 'A host name like publisher.example.com, without https://.' } }
$CheckIssuer = { param($v) if ($v -notmatch '^https://\S+$') { 'The issuer URL starts with https://.' } }
$CheckRequired = { param($v) if (-not $v) { 'This value is required.' } }
$CheckEmails = { param($v) if ($v -and $v -notmatch $EmailList) { 'Email addresses, separated by commas, without spaces.' } }
$CheckEmailsRequired = { param($v) if ($v -notmatch $EmailList) { 'At least one email address; several separated by commas, without spaces.' } }
$CheckDomains = { param($v) if ($v -and $v -notmatch '^[A-Za-z0-9.-]+(,[A-Za-z0-9.-]+)*$') { 'Domains like example.com, separated by commas, without spaces.' } }

# --- Steps --------------------------------------------------------------------------------------
$StepNo = 0
$StepTotal = 6
$CurrentStep = ''
# Skipped when the step finished before with the same $Stamp ('' = always run).
function Invoke-SetupStep([string]$Name, [string]$Title, [string]$Stamp, [scriptblock]$Body) {
  $script:StepNo++
  if ($Redo -ne $Name -and $Redo -ne 'all' -and $Stamp -and (Get-Saved "done_$Name") -eq $Stamp) {
    Write-Ok "[$StepNo/$StepTotal] ${Title}: done before, skipped"
    return
  }
  Write-Info "[$StepNo/$StepTotal] $Title"
  $script:CurrentStep = $Name
  & $Body
  $script:CurrentStep = ''
  if ($Stamp) { Set-Saved "done_$Name" $Stamp }
}

function Get-ComposeFile([string]$ForMode) {
  switch ($ForMode) { 'local' { 'compose.dev.yaml' } 'local-oidc' { 'compose.local.yaml' } default { 'compose.yaml' } }
}
function Invoke-Compose { docker compose -f (Get-ComposeFile (Get-Saved 'mode')) @args }

$StepDocker = {
  if ($env:PROCESSOR_ARCHITECTURE -ne 'AMD64') {
    Write-Warn "This machine is $($env:PROCESSOR_ARCHITECTURE); the image is built for linux/amd64 and needs emulation here (slow)."
    if (-not (Confirm-Step 'Continue anyway?' $false)) { throw 'Stopped.' }
  }
  if (Get-Command docker -ErrorAction SilentlyContinue) {
    Write-Ok "Docker is installed: $(docker --version)"
  } else {
    Write-Warn 'Docker is not installed.'
    if (-not (Get-Command winget -ErrorAction SilentlyContinue)) {
      throw 'Install Docker Desktop from https://docs.docker.com/desktop/setup/install/windows-install/, start it once, then run the script again.'
    }
    if (-not (Confirm-Step 'Install Docker Desktop now with winget (winget asks you to accept its terms)?' $true)) {
      throw 'Install Docker Desktop, start it once, then run the script again.'
    }
    Invoke-Native 'winget install Docker.DockerDesktop' { winget install -e --id Docker.DockerDesktop }
    Write-Ok 'Docker Desktop is installed. Start it from the Start menu and finish its first-run steps'
    Write-Ok '(it may ask you to sign out or to install WSL). Then run this script again; it continues here.'
    exit 0
  }
  if (-not (Test-Native 'docker info')) {
    $desktop = Join-Path $env:ProgramFiles 'Docker\Docker\Docker Desktop.exe'
    if ((Test-Path $desktop) -and (Confirm-Step 'Docker is not running. Start Docker Desktop now?' $true)) {
      Start-Process $desktop
      Write-Ok 'Waiting for Docker to start (up to 3 minutes)'
      for ($i = 0; $i -lt 60 -and -not (Test-Native 'docker info'); $i++) { Start-Sleep -Seconds 3 }
    }
    if (-not (Test-Native 'docker info')) { throw 'The Docker daemon does not answer. Start Docker Desktop, wait until it is ready, then run the script again.' }
  }
  Write-Ok 'The Docker daemon answers.'
  foreach ($plugin in 'buildx', 'compose') {
    if (-not (Test-Native "docker $plugin version")) { throw "The Docker $plugin plugin is missing; update Docker Desktop, then run the script again." }
    Write-Ok "docker ${plugin}: $(docker $plugin version | Select-Object -First 1)"
  }
}

function Show-Settings {
  Write-Host "      mode:            $(Get-Saved 'mode')"
  if ((Get-Saved 'mode') -eq 'local') { return }
  if ((Get-Saved 'mode') -eq 'team') { Write-Host "      host name:       $(Get-Saved 'host')" }
  Write-Host "      issuer:          $(Get-Saved 'issuer')"
  Write-Host "      client ID:       $(Get-Saved 'client_id')"
  Write-Host "      allowed emails:  $(Get-Saved 'allowed_emails')"
  Write-Host "      allowed domains: $(Get-Saved 'allowed_domains')"
  Write-Host "      allowed group:   $(Get-Saved 'allowed_group')"
  Write-Host "      admins:          $(Get-Saved 'admin_emails')"
}

$StepSettings = {
  if ($Mode) { Set-Saved 'mode' $Mode }
  if ((Get-Saved 'settings_complete') -eq '1' -and $Redo -notin 'settings', 'all' -and (-not $Mode -or $Mode -eq (Get-Saved 'settings_mode'))) {
    Write-Host '    Saved settings:'
    Show-Settings
    if (Confirm-Step 'Use these settings?' $true) { return }
  }
  Set-Saved 'settings_complete' '0'
  Write-Host '    Enter keeps the value in [brackets]; a single - clears an optional value.'
  if (-not $Mode) {
    Write-Host '    local      = test instance on this machine with test people (Alice, Bob, Carol)'
    Write-Host '    local-oidc = this machine only, sign-in through your real provider (for example Google)'
    Write-Host '    team       = real instance behind Caddy (TLS) with your identity provider'
    $null = Read-Answer 'mode' 'Mode (local/local-oidc/team)' 'local' $CheckMode
  }
  if ((Get-Saved 'mode') -ne 'local') {
    $redirect = 'http://localhost:8484/auth/callback'
    if ((Get-Saved 'mode') -eq 'team') {
      Write-Host ''
      Write-Host '    The address people will open, without https://. Its DNS entry must point at this server.'
      $hostName = Read-Answer 'host' 'Public host name, for example publisher.example.com' '' $CheckHost
      $redirect = "https://$hostName/auth/callback"
    }
    Write-Host ''
    Write-Host '    Sign-in needs an OAuth client at your identity provider. With Google (free):'
    Write-Host '      1. Open https://console.cloud.google.com/apis/credentials and pick or create a project.'
    Write-Host '      2. If Google asks for it, set up the consent screen first: audience "Internal" for a'
    Write-Host '         Google Workspace, otherwise "External" with your own address as test user.'
    Write-Host '      3. Create credentials > OAuth client ID > application type "Web application".'
    Write-Host '      4. Under "Authorised redirect URIs" add exactly:'
    Write-Host "             $redirect" -ForegroundColor White
    Write-Host '      5. Create. Google then shows the Client ID and the Client secret; you need both below.'
    Write-Host '    Other providers (Microsoft Entra ID, Keycloak, Authentik, ...): register a confidential web'
    Write-Host '    client with the same redirect URI and the scopes: openid email profile'
    Write-Host ''
    Write-Host "    Issuer: the provider's base address. For Google keep the default (press Enter)."
    $issuer = Read-Answer 'issuer' 'OpenID Connect issuer URL' 'https://accounts.google.com' $CheckIssuer
    Write-Host ''
    Write-Host "    Client ID: shown at the provider after step 5. Google's ends in .apps.googleusercontent.com"
    $clientId = Read-Answer 'client_id' 'Client ID' '' $CheckRequired
    if ($issuer -match 'accounts\.google\.com' -and $clientId -notmatch '\.apps\.googleusercontent\.com$') {
      Write-Warn 'Google client IDs normally end in .apps.googleusercontent.com; keeping what you entered.'
    }
    Write-Host ''
    Write-Host '    Who may sign in? Fill in at least one of the next three; Enter skips one.'
    Write-Host '      emails:  exact addresses, for example you@gmail.com,colleague@gmail.com'
    Write-Host '      domains: everyone with an address at that domain, for example yourcompany.com'
    Write-Host '               (not gmail.com: that would let every Gmail user in)'
    Write-Host '      group:   one group name; only works if the provider sends a "groups" claim (Google does not)'
    while ($true) {
      $null = Read-Answer 'allowed_emails' 'Allowed emails (comma-separated)' '' $CheckEmails
      $null = Read-Answer 'allowed_domains' 'Allowed email domains (comma-separated)' '' $CheckDomains
      $null = Read-Answer 'allowed_group' 'Allowed provider group' ''
      if ((Get-Saved 'allowed_emails') + (Get-Saved 'allowed_domains') + (Get-Saved 'allowed_group')) { break }
      if ($Yes) { throw 'Nobody is allowed to sign in. Run again without -Yes.' }
      Write-Warn 'Allow at least one email, domain or group, otherwise nobody can sign in.'
    }
    Write-Host ''
    Write-Host '    Administrators manage users, settings and all projects. Use your own address; it must'
    Write-Host '    also be allowed to sign in by the answers above.'
    $admins = Read-Answer 'admin_emails' 'Administrator emails (comma-separated)' '' $CheckEmailsRequired
    if (-not (Get-Saved 'allowed_group')) {
      $allowedEmails = @((Get-Saved 'allowed_emails') -split ',')
      $allowedDomains = @((Get-Saved 'allowed_domains') -split ',')
      foreach ($admin in ($admins -split ',')) {
        if ($allowedEmails -notcontains $admin -and $allowedDomains -notcontains ($admin -replace '^.*@', '')) {
          Write-Warn "$admin is not on the allow-list above and will not be able to sign in. Fix it with -Redo settings."
        }
      }
    }
    Write-Host ''
    Write-Host '    The client secret is asked for in step 5 and stored only in secrets\oidc_client_secret.'
  }
  Set-Saved 'settings_mode' (Get-Saved 'mode')
  Set-Saved 'settings_complete' '1'
}

# The build is offline: its three inputs are prepared here, each only when missing or outdated.
$StepInputs = {
  $pnpmDir = Join-Path $Cache 'pnpm'
  $vendorDir = Join-Path $Cache 'vendor'
  $storeDir = Join-Path $Cache 'pnpm-store'
  New-Item -ItemType Directory -Force $pnpmDir, $vendorDir | Out-Null
  $dockerfile = Get-Content (Join-Path $Root 'Dockerfile')
  $nodeImage = (($dockerfile | Where-Object { $_ -match '^FROM node:' } | Select-Object -First 1) -split '\s+')[1]
  $goImage = (($dockerfile | Where-Object { $_ -match '^FROM golang:' } | Select-Object -First 1) -split '\s+')[1]
  if (-not $nodeImage -or -not $goImage) { throw 'Could not read the base images from the Dockerfile.' }

  # 1. pnpm executable for the image build
  $tgz = Join-Path $pnpmDir $PnpmTgz
  if ((Test-Path $tgz) -and (Get-Item $tgz).Length -gt 0) {
    Write-Ok 'pnpm executable: present'
  } elseif (Test-HostTool 'npm.cmd') {
    Write-Ok 'pnpm executable: fetching with npm of this machine'
    Invoke-Native 'npm pack' { npm.cmd pack "@pnpm/exe.linux-x64-musl@$PnpmVersion" --pack-destination $pnpmDir | Out-Null }
  } else {
    Write-Ok 'pnpm executable: fetching in a container'
    Invoke-Native 'npm pack (container)' {
      docker run --rm -v "${pnpmDir}:/out" $nodeImage sh -c "cd /out && npm pack @pnpm/exe.linux-x64-musl@$PnpmVersion >/dev/null"
    }
  }
  if (-not (Test-Path $tgz)) { throw "The pnpm executable was not downloaded ($tgz)." }
  $sum = (Get-FileHash $tgz -Algorithm SHA256).Hash.ToLower()
  if (-not (Get-Saved 'pnpm_exe_sha256')) {
    Set-Saved 'pnpm_exe_sha256' $sum
    Write-Ok "pnpm executable: sha256 $sum (remembered)"
  } elseif ((Get-Saved 'pnpm_exe_sha256') -ne $sum) {
    throw "The pnpm executable changed since the first run (sha256 $sum). Delete $pnpmDir and run again if that is intended."
  }

  # 2. Go modules (vendor directory)
  $stamp = (Get-FileHash (Join-Path $Root 'go.sum') -Algorithm SHA256).Hash.Substring(0, 16).ToLower()
  if ((Get-Saved 'vendor_stamp') -eq $stamp -and (Test-Path (Join-Path $vendorDir 'modules.txt'))) {
    Write-Ok 'Go modules: up to date'
  } else {
    $vendored = $false
    if (Test-HostTool 'go') {
      $oldFlags = $env:GOFLAGS; $oldToolchain = $env:GOTOOLCHAIN
      $env:GOFLAGS = '-mod=mod'; $env:GOTOOLCHAIN = 'local'
      go mod vendor -o $vendorDir
      $vendored = $LASTEXITCODE -eq 0
      $env:GOFLAGS = $oldFlags; $env:GOTOOLCHAIN = $oldToolchain
      if ($vendored) { Write-Ok 'Go modules: vendored with Go of this machine' }
    }
    if (-not $vendored) {
      Write-Ok 'Go modules: vendoring in a container'
      Invoke-Native 'go mod vendor (container)' {
        # go mod vendor replaces its output directory, so the parent is mounted, not the directory.
        docker run --rm -v "${Root}:/src:ro" -v "${Cache}:/cache" -v publisher-setup-gomod:/go/pkg/mod -w /src `
          -e GOFLAGS=-mod=mod -e GOTOOLCHAIN=local $goImage go mod vendor -o /cache/vendor
      }
    }
    Set-Saved 'vendor_stamp' $stamp
  }

  # 3. pnpm store with the website's packages
  $stamp = (Get-FileHash (Join-Path $Root 'web\pnpm-lock.yaml') -Algorithm SHA256).Hash.Substring(0, 16).ToLower()
  $hostStore = ''
  if ((Test-HostTool 'pnpm.cmd') -and (Test-Path (Join-Path $Root 'web\node_modules'))) {
    $hostStore = "$(pnpm.cmd store path)".Trim()
  }
  if ($hostStore -and (Test-Path $hostStore)) {
    Set-Saved 'store_path' $hostStore
    Write-Ok 'Website packages: using the pnpm store of this machine'
  } elseif ((Get-Saved 'store_stamp') -eq $stamp -and (Test-Path (Join-Path $storeDir 'v11'))) {
    Set-Saved 'store_path' (Join-Path $storeDir 'v11')
    Write-Ok 'Website packages: up to date'
  } else {
    Write-Ok 'Website packages: fetching in a container (as pinned in web/pnpm-lock.yaml)'
    New-Item -ItemType Directory -Force $storeDir | Out-Null
    $fetch = "set -e; mkdir -p /opt/pnpm /work; tar -xzf /pnpmexe/$PnpmTgz -C /opt/pnpm --strip-components=1; cd /work; " +
      'cp /web/package.json /web/pnpm-lock.yaml /web/pnpm-workspace.yaml /web/.npmrc .; ' +
      '/opt/pnpm/pnpm fetch --frozen-lockfile --store-dir /store'
    Invoke-Native 'pnpm fetch (container)' {
      docker run --rm -v "$(Join-Path $Root 'web'):/web:ro" -v "${pnpmDir}:/pnpmexe:ro" -v "${storeDir}:/store" -e CI=true $nodeImage sh -c $fetch
    }
    if (-not (Test-Path (Join-Path $storeDir 'v11'))) { throw "pnpm did not create $storeDir\v11; the Dockerfile expects store version v11." }
    Set-Saved 'store_stamp' $stamp
    Set-Saved 'store_path' (Join-Path $storeDir 'v11')
  }
}

function Get-SourceStamp {
  if (-not (Get-Command git -ErrorAction SilentlyContinue) -or -not (Test-Native 'git rev-parse HEAD')) { return '' }
  $parts = @(git rev-parse HEAD) + @(git status --porcelain -- $SourcePaths) + @(git diff HEAD -- $SourcePaths) + @(Get-Saved 'mode')
  return Get-Hash ($parts -join "`n")
}

$StepImages = {
  $store = Get-Saved 'store_path'
  if (-not $store -or -not (Test-Path $store)) { throw 'The pnpm store is missing; run again with -Redo inputs.' }
  $version = 'dev'
  if ((Get-Command git -ErrorAction SilentlyContinue) -and (Test-Native 'git describe --tags --always --dirty')) {
    $version = "$(git describe --tags --always --dirty)".Trim()
  }
  Write-Ok "Building publisher-mcp:dev (version $version); the first build takes a few minutes"
  Invoke-Native 'docker build' {
    docker buildx build --platform linux/amd64 --load `
      --build-context "vendor=$(Join-Path $Cache 'vendor')" `
      --build-context "pnpmexe=$(Join-Path $Cache 'pnpm')" `
      --build-context "pnpmstore=$store" `
      --build-arg "VERSION=$version" `
      -t publisher-mcp:dev .
  }
  if ((Get-Saved 'mode') -eq 'local') {
    Write-Ok 'Building publisher-devidp:dev (test sign-in provider)'
    Invoke-Native 'docker build (devidp)' {
      docker buildx build --platform linux/amd64 --load --target devidp `
        --build-context "vendor=$(Join-Path $Cache 'vendor')" `
        -t publisher-devidp:dev .
    }
  }
}

$StepConfig = {
  if ((Get-Saved 'mode') -eq 'local') {
    Write-Ok 'Local mode needs no configuration (compose.dev.yaml holds the test settings).'
    return
  }
  $envFile = Join-Path $Root '.env'
  $hostLine = if ((Get-Saved 'mode') -eq 'team') { "PUBLISHER_HOST=$(Get-Saved 'host')" } else { '' }
  $content = @(
    '# Written by scripts/setup.ps1; change values by running it with -Redo settings.'
    $hostLine
    "PUBLISHER_OIDC_ISSUER=$(Get-Saved 'issuer')"
    "PUBLISHER_OIDC_CLIENT_ID=$(Get-Saved 'client_id')"
    "PUBLISHER_ALLOWED_EMAILS=$(Get-Saved 'allowed_emails')"
    "PUBLISHER_ALLOWED_DOMAINS=$(Get-Saved 'allowed_domains')"
    "PUBLISHER_ALLOWED_GROUP=$(Get-Saved 'allowed_group')"
    "PUBLISHER_ADMIN_EMAILS=$(Get-Saved 'admin_emails')"
  ) -join "`n"
  if ((Test-Path $envFile) -and ([IO.File]::ReadAllText($envFile).Trim() -ne $content)) {
    $backup = ".env.backup-$(Get-Date -Format 'yyyyMMdd-HHmmss')"
    Copy-Item $envFile (Join-Path $Root $backup)
    Write-Warn "The existing .env differs; kept a copy as $backup."
  }
  [IO.File]::WriteAllText($envFile, "$content`n", $Utf8)
  Write-Ok 'Wrote .env'

  $secretDir = Join-Path $Root 'secrets'
  $secretFile = Join-Path $secretDir 'oidc_client_secret'
  $hasSecret = (Test-Path $secretFile) -and (Get-Item $secretFile).Length -gt 0
  if ($hasSecret -and -not ($Redo -eq 'config' -and (Confirm-Step 'Replace the saved client secret?' $false))) {
    Write-Ok 'Client secret: present (secrets\oidc_client_secret)'
  } else {
    if ($Yes) { throw 'The client secret is missing. Run again without -Yes, or write it into secrets\oidc_client_secret (one line).' }
    Write-Host "    The client secret is shown next to the client ID at the provider (Google: on the client's"
    Write-Host '    page under "Client secrets"). Paste it and press Enter; nothing is shown while you type.'
    $secure = Read-Host '    Client secret' -AsSecureString
    $pointer = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure)
    try { $secret = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($pointer) }
    finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($pointer) }
    if (-not $secret) { throw 'The client secret is required.' }
    New-Item -ItemType Directory -Force $secretDir | Out-Null
    [IO.File]::WriteAllText($secretFile, "$secret`n", $Utf8)
    # Only the current user, administrators and the system may read the directory (SIDs, because
    # the group names depend on the Windows language).
    Invoke-Native 'icacls' { icacls $secretDir /inheritance:r /grant:r "${env:USERNAME}:(OI)(CI)F" '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' | Out-Null }
    Write-Ok 'Wrote secrets\oidc_client_secret'
  }
}

function Wait-Healthy {
  for ($i = 0; $i -lt 60; $i++) {
    $id = "$(Invoke-Compose ps -q publisher)".Trim()
    if ($id) {
      $status = "$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' $id)".Trim()
      if ($status -eq 'healthy') { return $true }
      if ($status -in 'exited', 'dead') { return $false }
    }
    Start-Sleep -Seconds 2
  }
  return $false
}

$StepStart = {
  if ($NoStart) {
    Write-Ok 'Not starting (-NoStart). Start later by running the script again.'
    return
  }
  # The two local setups share port 8484: stop the other one (its data is kept).
  $other = switch (Get-Saved 'mode') { 'local' { 'compose.local.yaml' } 'local-oidc' { 'compose.dev.yaml' } default { '' } }
  if ($other -and "$(cmd /c "docker compose -f $other ps -q 2>nul")".Trim()) {
    Write-Ok "Stopping the other local setup ($other); its data is kept"
    Invoke-Native 'docker compose down' { docker compose -f $other down }
  }
  Invoke-Native 'docker compose up' { Invoke-Compose up -d }
  Write-Ok 'Waiting for the service to report healthy'
  if (-not (Wait-Healthy)) {
    Invoke-Compose logs --tail 30 publisher
    throw 'The publisher did not become healthy; its last log lines are above (it names every missing or invalid setting).'
  }
}

# --- Run ----------------------------------------------------------------------------------------
try {
  if ($Reset -and (Test-Path $StateFile)) {
    Remove-Item $StateFile
    Write-Ok 'Forgot the saved answers and finished steps.'
  }
  Read-State

  Write-Host 'PublisherMCP setup (Docker). State: .cache\setup\state'
  Invoke-SetupStep 'docker' 'Docker' '' $StepDocker
  Invoke-SetupStep 'settings' 'Settings' '' $StepSettings
  $modeNow = Get-Saved 'mode'
  Invoke-SetupStep 'inputs' 'Build inputs' '' $StepInputs

  $imageStamp = Get-SourceStamp
  if (-not (Test-Native 'docker image inspect publisher-mcp:dev')) { $imageStamp = '' }
  if ($modeNow -eq 'local' -and -not (Test-Native 'docker image inspect publisher-devidp:dev')) { $imageStamp = '' }
  if (-not $imageStamp) { Set-Saved 'done_images' '' }
  Invoke-SetupStep 'images' 'Images' $imageStamp $StepImages

  Invoke-SetupStep 'config' 'Configuration' '' $StepConfig
  Invoke-SetupStep 'start' 'Start' '' $StepStart

  Write-Host ''
  if ($NoStart) {
    Write-Ok 'Everything is prepared.'
  } elseif ($modeNow -eq 'local') {
    Write-Ok 'PublisherMCP runs at http://127.0.0.1:8484'
    Write-Host '    Sign in as Alice (admin), Bob or Carol on the test sign-in page. Never expose this instance.'
    Write-Host '    Logs: docker compose -f compose.dev.yaml logs -f     Stop: docker compose -f compose.dev.yaml down'
  } elseif ($modeNow -eq 'local-oidc') {
    Write-Ok 'PublisherMCP runs at http://localhost:8484'
    Write-Host '    The provider must list this redirect URI: http://localhost:8484/auth/callback'
    Write-Host "    Sign in with one of: $(Get-Saved 'admin_emails')"
    Write-Host '    Logs: docker compose -f compose.local.yaml logs -f     Stop: docker compose -f compose.local.yaml down'
  } else {
    Write-Ok "PublisherMCP runs at https://$(Get-Saved 'host')/"
    Write-Host '    Caddy needs ports 80 and 443 reachable to get the certificate; the first request can take a minute.'
    Write-Host "    Sign in with one of: $(Get-Saved 'admin_emails')"
    Write-Host '    Logs: docker compose logs -f     Stop: docker compose down'
  }
} catch {
  Write-Host ''
  Write-Host "Error: $($_.Exception.Message)" -ForegroundColor Red
  if ($CurrentStep) {
    Write-Host "Stopped in step `"$CurrentStep`". Fix the cause and run the script again: finished steps are skipped." -ForegroundColor Red
  }
  exit 1
}
