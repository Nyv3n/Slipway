//go:build !windows

// Command slipway-clip is the Windows clipboard helper; on other systems it only explains that.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "slipway-clip is a Windows-only helper; use the website's Download button instead.")
	os.Exit(2)
}
