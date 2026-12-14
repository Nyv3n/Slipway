# How the kit's setup script (webmcp-kit/tooling/setup/setup.ps1) sets Slipway up. Keep setup.config.sh in step.
@{
  # Docker network between Caddy and Slipway; Slipway trusts forwarded headers only from it (acme, own-cert).
  ProxySubnet = '172.30.53.0/24'
  # Port of the development identity provider in local-oidc mode (loopback only; 8496, so it runs beside
  # CodeAtlas, which uses the kit default 8495).
  DevidpPort  = 8496
  # Largest request body Caddy passes on: one uploaded file (SLIPWAY_MAX_FILE_SIZE, default 512 MiB) plus room.
  # Raise it together with SLIPWAY_MAX_FILE_SIZE.
  MaxBody     = '600MB'
  Settings    = @()
}
