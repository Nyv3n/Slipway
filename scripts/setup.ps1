# Setup of Slipway: scripts/setup.ps1 [--mode local-oidc|team] [--status] [--redo <step>] [--reset] [--yes] (SETUP.md)
& (Join-Path $PSScriptRoot '../webmcp-kit/tooling/setup/setup.ps1') --root (Join-Path $PSScriptRoot '..') @args
exit $LASTEXITCODE
