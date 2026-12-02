package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestClipboardHelpersFollowTheDisplay(t *testing.T) {
	all := func(string) (string, error) { return "/usr/bin/x", nil }
	none := func(string) (string, error) { return "", errors.New("not found") }
	only := func(name string) func(string) (string, error) {
		return func(n string) (string, error) {
			if n == name {
				return "/usr/bin/" + n, nil
			}
			return "", errors.New("not found")
		}
	}
	env := func(vars ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(vars); i += 2 {
			m[vars[i]] = vars[i+1]
		}
		return func(k string) string { return m[k] }
	}
	names := func(hs [][]string) []string {
		var out []string
		for _, h := range hs {
			out = append(out, h[0])
		}
		return out
	}
	for _, tc := range []struct {
		name string
		goos string
		env  func(string) string
		look func(string) (string, error)
		want []string
	}{
		{"wayland and X", "linux", env("WAYLAND_DISPLAY", "wayland-0", "DISPLAY", ":0"), all, []string{"wl-copy", "xclip", "xsel"}},
		{"X only", "linux", env("DISPLAY", ":0"), all, []string{"xclip", "xsel"}},
		{"xsel installed", "linux", env("DISPLAY", ":0"), only("xsel"), []string{"xsel"}},
		{"nothing installed", "linux", env("DISPLAY", ":0"), none, nil},
		{"no display", "linux", env(), all, nil},
		{"over ssh", "linux", env("DISPLAY", ":0", "SSH_CONNECTION", "1 2 3 4"), all, nil},
		{"mac", "darwin", env(), all, []string{"pbcopy"}},
		{"mac over ssh", "darwin", env("SSH_TTY", "/dev/ttys001"), all, nil},
	} {
		if got := names(clipboardHelpers(tc.goos, tc.env, tc.look)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A copy only the terminal was asked for must not claim it worked.
func TestCopiedNoteSaysWhenItIsUnconfirmed(t *testing.T) {
	if got := copiedNote(5, nil); got != "copied 5 characters" {
		t.Errorf("confirmed: %q", got)
	}
	if got := copiedNote(5, errUnconfirmed); strings.HasPrefix(got, "copied") || !strings.Contains(got, "if paste comes up empty") {
		t.Errorf("unconfirmed: %q", got)
	}
}
