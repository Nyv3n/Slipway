//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// Per-user registration of the publishermcp: URL scheme (no admin rights needed).
const classKey = `Software\Classes\` + Scheme

// Install registers this executable as the handler of publishermcp: links for the current user.
func Install() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	set := func(path, name, value string) error {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
		if err != nil {
			return fmt.Errorf(`HKCU\%s: %w`, path, err)
		}
		defer func() { _ = k.Close() }()
		return k.SetStringValue(name, value)
	}
	steps := []struct{ path, name, value string }{
		{classKey, "", "URL:PublisherMCP copy file"},
		{classKey, "URL Protocol", ""},
		{classKey + `\DefaultIcon`, "", `"` + exe + `",0`},
		{classKey + `\shell\open\command`, "", `"` + exe + `" "%1"`},
	}
	for _, s := range steps {
		if err := set(s.path, s.name, s.value); err != nil {
			return "", err
		}
	}
	return exe, nil
}

// Uninstall removes the registration (and nothing else).
func Uninstall() error {
	for _, k := range []string{classKey + `\shell\open\command`, classKey + `\shell\open`, classKey + `\shell`,
		classKey + `\DefaultIcon`, classKey} {
		if err := registry.DeleteKey(registry.CURRENT_USER, k); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf(`HKCU\%s: %w`, k, err)
		}
	}
	return nil
}
