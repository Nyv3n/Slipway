// Package service implements the use cases shared by every surface (REST, MCP, website):
// projects, publishing, browsing, guides, lifecycle, settings and listeners.
//
// Allowed imports: internal/domain, internal/auth, internal/config. Storage is reached only through
// interfaces declared in this package. Transports must call into this package, never into storage.
package service
