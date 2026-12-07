//go:build !embedweb

// Package webui embeds the built website (web/dist) when compiled with `-tags embedweb`. Without the
// tag (tests, quick builds) no website is embedded and a fallback page is served.
package webui

import "io/fs"

// FS returns nil: the website is not embedded in this build.
func FS() fs.FS { return nil }
