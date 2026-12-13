//go:build windows

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Win32 constants (winuser.h, shlobj.h, oleidl.h).
const (
	cfHDROP         = 15
	gmemMoveable    = 0x0002
	dropEffectCopy  = 1
	dropFilesHeader = 20 // sizeof(DROPFILES)
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procRegisterClipboardFormatW   = user32.NewProc("RegisterClipboardFormatW")
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procDragQueryFileW             = windows.NewLazySystemDLL("shell32.dll").NewProc("DragQueryFileW")
	procGlobalAlloc                = kernel32.NewProc("GlobalAlloc")
	procGlobalFree                 = kernel32.NewProc("GlobalFree")
	procGlobalLock                 = kernel32.NewProc("GlobalLock")
	procGlobalUnlock               = kernel32.NewProc("GlobalUnlock")
	procRtlMoveMemory              = kernel32.NewProc("RtlMoveMemory")
)

// SetClipboardFile puts one file on the clipboard the way Explorer's "Copy" does: CF_HDROP with the
// absolute path, plus "Preferred DropEffect" = copy, so pasting copies rather than moves it.
func SetClipboardFile(path string) error {
	drop, err := dropFiles(path)
	if err != nil {
		return err
	}
	effect := make([]byte, 4)
	effect[0] = dropEffectCopy
	format, err := registerFormat("Preferred DropEffect")
	if err != nil {
		return err
	}

	// The clipboard belongs to the thread that opened it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openClipboard(); err != nil {
		return err
	}
	defer func() { _, _, _ = procCloseClipboard.Call() }()
	if r, _, e := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("EmptyClipboard: %w", e)
	}
	if err := setData(cfHDROP, drop); err != nil {
		return err
	}
	return setData(format, effect)
}

// dropFiles builds a DROPFILES structure followed by the UTF-16 path list (double NUL terminated).
func dropFiles(path string) ([]byte, error) {
	p, err := windows.UTF16FromString(path) // includes the terminating NUL
	if err != nil {
		return nil, err
	}
	p = append(p, 0) // list terminator
	buf := make([]byte, dropFilesHeader+2*len(p))
	buf[0] = dropFilesHeader // pFiles: offset of the path list
	buf[16] = 1              // fWide: paths are UTF-16
	for i, c := range p {
		binary.LittleEndian.PutUint16(buf[dropFilesHeader+2*i:], c)
	}
	return buf, nil
}

func registerFormat(name string) (uintptr, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	f, _, e := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(n))) // #nosec G103 -- Win32 call takes a string pointer
	if f == 0 {
		return 0, fmt.Errorf("RegisterClipboardFormat(%s): %w", name, e)
	}
	return f, nil
}

// openClipboard retries briefly: another program may hold the clipboard for a moment.
func openClipboard() error {
	var last error
	for range 20 {
		r, _, e := procOpenClipboard.Call(0)
		if r != 0 {
			return nil
		}
		last = e
		time.Sleep(25 * time.Millisecond)
	}
	return fmt.Errorf("OpenClipboard: %w", last)
}

// setData copies data into movable global memory and hands it to the clipboard, which then owns it.
func setData(format uintptr, data []byte) error {
	h, _, e := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if h == 0 {
		return fmt.Errorf("GlobalAlloc: %w", e)
	}
	ptr, _, e := procGlobalLock.Call(h)
	if ptr == 0 {
		_, _, _ = procGlobalFree.Call(h)
		return fmt.Errorf("GlobalLock: %w", e)
	}
	// Copy via RtlMoveMemory: the locked block is addressed by a uintptr, which Go code must not turn
	// back into a pointer.
	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data))) //nolint:errcheck,gosec // returns nothing; G103: Win32 call takes the source pointer
	_, _, _ = procGlobalUnlock.Call(h)
	if r, _, e := procSetClipboardData.Call(format, h); r == 0 {
		_, _, _ = procGlobalFree.Call(h)
		return fmt.Errorf("SetClipboardData: %w", e)
	}
	return nil
}

var errNoFile = errors.New("no file on the clipboard")

// ClipboardFile returns the first file path on the clipboard (used by the round-trip test).
func ClipboardFile() (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if r, _, _ := procIsClipboardFormatAvailable.Call(cfHDROP); r == 0 {
		return "", errNoFile
	}
	if err := openClipboard(); err != nil {
		return "", err
	}
	defer func() { _, _, _ = procCloseClipboard.Call() }()
	h, _, e := procGetClipboardData.Call(cfHDROP)
	if h == 0 {
		return "", fmt.Errorf("GetClipboardData: %w", e)
	}
	n, _, _ := procDragQueryFileW.Call(h, 0, 0, 0)
	if n == 0 {
		return "", errNoFile
	}
	buf := make([]uint16, n+1)
	procDragQueryFileW.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), n+1) //nolint:errcheck,gosec // length known; G103: Win32 call takes the buffer pointer
	return windows.UTF16ToString(buf), nil
}
