//go:build !windows

package tui

// nativeClipboard is only needed on Windows; elsewhere a helper program or OSC 52 does the copy.
func nativeClipboard(string) error { return errUnconfirmed }
