package auth

import (
	"github.com/Nyv3n/webmcp-kit/auth/token"
)

// Slipway's own credential kinds; the kit owns sessions, OAuth tokens and device codes.
const (
	// KindDeploy is a per-project deploy token for scripts and CI.
	KindDeploy token.Kind = "deploy"
	// KindUpload authorizes the uploads of one upload session (inside upload links only).
	KindUpload token.Kind = "upload"
	// KindDownload is a single-use download link for the clipboard helper.
	KindDownload token.Kind = "download"
)

// Prefixes make leaked credentials recognizable by secret scanners and let the server reject a
// credential of the wrong kind before any lookup. Anything else, including the pm*_ prefixes of
// Slipway 2.x, is malformed.
var Prefixes = map[token.Kind]string{
	token.KindSession:      "sws_",
	token.KindOAuthAccess:  "swa_",
	token.KindOAuthRefresh: "swr_",
	token.KindOAuthCode:    "swc_",
	token.KindDeviceCode:   "swv_",
	KindDeploy:             "swd_",
	KindUpload:             "swu_",
	KindDownload:           "swl_",
}

// Tokens is Slipway's credential registry.
var Tokens = mustRegistry()

func mustRegistry() *token.Registry {
	r, err := token.NewRegistry(Prefixes)
	if err != nil {
		panic(err)
	}
	return r
}

// Hint returns the display hint of a credential.
func Hint(plain string) string { return token.Hint(plain) }
