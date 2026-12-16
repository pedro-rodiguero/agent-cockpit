//go:build !windows

package tui

// nativeClipboard is only needed on Windows; elsewhere a helper program or OSC 52 does the copy.
func nativeClipboard(string) error { return errUnconfirmed }

// pasteHere says whether ctrl-v and a right click paste the clipboard themselves. Elsewhere the
// terminal pastes, as a bracketed paste.
const pasteHere = false

func readClipboard() (string, error) { return "", errUnconfirmed }
