// Package config reads Slipway's settings from SLIPWAY_* environment variables through the
// webmcp-kit loader: the kit's shared settings plus Slipway's own. There is no config file; secrets may
// come from <NAME>_FILE. Every problem is reported together, including unknown SLIPWAY_* variables.
//
// Allowed imports: the standard library and the kit's config package.
package config
