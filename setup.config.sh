# How the kit's setup script (webmcp-kit/tooling/setup/setup.sh) sets Slipway up. Keep setup.config.psd1 in step.
# Docker network between Caddy and Slipway; Slipway trusts forwarded headers only from it (acme, own-cert).
KIT_PROXY_SUBNET='172.30.53.0/24'
# Port of the development identity provider in local-oidc mode (loopback only; 8496, so it runs beside
# CodeAtlas, which uses the kit default 8495).
KIT_DEVIDP_PORT=8496
# Largest request body Caddy passes on: one uploaded file (SLIPWAY_MAX_FILE_SIZE, default 512 MiB) plus room.
# Raise it together with SLIPWAY_MAX_FILE_SIZE.
KIT_MAX_BODY='600MB'
KIT_SETTINGS=''
