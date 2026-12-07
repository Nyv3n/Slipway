// Package blob implements the SHA-256 content-addressed file store with staging and garbage
// collection. All I/O is streamed; whole files are never held in memory.
//
// Allowed imports: standard library only.
package blob
