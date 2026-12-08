//go:build windows

// Command publisher-clip is the optional Windows clipboard helper (contracts/clipboard-helper.md):
// the website's "Copy file" button opens a publishermcp://copy link, and the helper downloads that
// file from the configured local service, verifies its SHA-256 and puts the file itself on the
// clipboard, ready to paste into Explorer, Discord or an upload field.
//
// Build without a console window:
//
//	go build -ldflags "-H windowsgui" -o bin/publisher-clip.exe ./cmd/publisher-clip
//
// Usage:
//
//	publisher-clip.exe install     register the link handler for the current user
//	publisher-clip.exe uninstall   remove it
//	publisher-clip.exe "publishermcp://copy?..."   (called by Windows for a link)
//
// Config: %APPDATA%\PublisherMCP\clip.json, e.g. {"base_url": "http://127.0.0.1:8484"}.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const maxLogSize = 1 << 20

func main() {
	if len(os.Args) != 2 {
		message("PublisherMCP clipboard helper", "Usage:\n  publisher-clip.exe install\n  publisher-clip.exe uninstall", false)
		os.Exit(2)
	}
	switch arg := os.Args[1]; arg {
	case "install":
		exe, err := Install()
		if err != nil {
			message("PublisherMCP clipboard helper", "Installation failed: "+err.Error(), true)
			os.Exit(1)
		}
		message("PublisherMCP clipboard helper", "Installed for the current user.\n\nThe website's \"Copy file\" buttons now use:\n"+exe+
			"\n\nKeep the file at this location, or run install again after moving it.", false)
	case "uninstall":
		if err := Uninstall(); err != nil {
			message("PublisherMCP clipboard helper", "Uninstall failed: "+err.Error(), true)
			os.Exit(1)
		}
		message("PublisherMCP clipboard helper", "Removed. \"Copy file\" links no longer open the helper.", false)
	default:
		os.Exit(copyLink(arg))
	}
}

// copyLink handles one link. Invalid links are ignored with a log line only (a web page could
// trigger them); real failures also show a message, since the user just clicked the button.
func copyLink(raw string) int {
	logger, closeLog := openLog()
	defer closeLog()
	l, err := ParseLink(raw)
	if err != nil {
		logger.Printf("ignored link: %v", err)
		return 2
	}
	appData, _ := os.UserConfigDir()  // %APPDATA%
	localData, _ := os.UserCacheDir() // %LOCALAPPDATA%
	cfg, err := LoadConfig(filepath.Join(appData, "PublisherMCP", "clip.json"))
	if err != nil {
		logger.Printf("config: %v", err)
		message("PublisherMCP: copy failed", err.Error(), true)
		return 1
	}
	cacheDir := filepath.Join(localData, "PublisherMCP", "clip-cache")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	client := &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse // never follow a redirect away from the configured service
	}}
	path, err := Fetch(ctx, client, cfg.BaseURL, cacheDir, l)
	if err != nil {
		logger.Printf("fetch %s %s %s: %v", l.Project, l.Version, l.File, err)
		message("PublisherMCP: copy failed", fmt.Sprintf("Could not get %s from %s:\n%v", l.File, cfg.BaseURL, err), true)
		return 1
	}
	if err := SetClipboardFile(path); err != nil {
		logger.Printf("clipboard: %v", err)
		message("PublisherMCP: copy failed", "Could not use the clipboard: "+err.Error(), true)
		return 1
	}
	if err := PruneCache(cacheDir, l.SHA256); err != nil {
		logger.Printf("prune cache: %v", err)
	}
	logger.Printf("copied %s %s %s", l.Project, l.Version, l.File)
	return 0
}

// openLog appends to %LOCALAPPDATA%\PublisherMCP\clip.log, starting over when it exceeds 1 MiB.
func openLog() (*log.Logger, func()) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return log.New(os.Stderr, "", log.LstdFlags), func() {}
	}
	dir = filepath.Join(dir, "PublisherMCP")
	_ = os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, "clip.log")
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if fi, err := os.Stat(path); err == nil && fi.Size() > maxLogSize {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o600) // #nosec G304 -- the helper's own log file
	if err != nil {
		return log.New(os.Stderr, "", log.LstdFlags), func() {}
	}
	return log.New(f, "", log.LstdFlags), func() { _ = f.Close() }
}

var procMessageBoxW = user32.NewProc("MessageBoxW")

// message shows a message box (the helper has no console when built with -H windowsgui).
func message(title, text string, isError bool) {
	const mbOK, mbIconError, mbIconInfo = 0x0, 0x10, 0x40
	icon := uintptr(mbIconInfo)
	if isError {
		icon = mbIconError
	}
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(strings.ReplaceAll(text, "\x00", ""))
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), mbOK|icon) //nolint:errcheck,gosec // UI only; G103: Win32 call takes string pointers
}
