#!/bin/sh
# Setup of Slipway: sh scripts/setup.sh [--mode local-oidc|team] [--status] [--redo <step>] [--reset] [--yes] [--container-inputs] (SETUP.md)
cd "$(dirname "$0")/.." && exec sh webmcp-kit/tooling/setup/setup.sh "$@"
