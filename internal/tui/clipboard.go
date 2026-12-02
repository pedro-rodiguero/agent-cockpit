package tui

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/pedro-rodiguero/agent-cockpit/internal/quick"
)

// clipboard copies text; tests swap it so they never touch the person's clipboard.
var clipboard = copyToClipboard

// errUnconfirmed means the text went to the terminal with OSC 52, which never says whether it took it:
// many Linux terminals, and the Windows console, ignore it.
var errUnconfirmed = errors.New("sent to the terminal, unconfirmed")

// copyToClipboard hands text to the system clipboard (pbcopy, wl-copy, xclip, xsel, or the Windows
// clipboard) and falls back to asking the terminal with OSC 52, the only way through SSH.
func copyToClipboard(text string) error {
	if runtime.GOOS == "windows" {
		return nativeClipboard(text)
	}
	var last error
	for _, h := range clipboardHelpers(runtime.GOOS, os.Getenv, exec.LookPath) {
		if last = runHelper(text, h[0], h[1:]...); last == nil {
			return nil
		}
	}
	if _, err := os.Stdout.WriteString("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\a"); err != nil {
		return err
	}
	return errUnconfirmed
}

// clipboardHelpers lists the programs that can set the clipboard of the machine cockpit draws on, best
// first. Over SSH there is none: a program there would fill the remote machine's clipboard.
func clipboardHelpers(goos string, env func(string) string, look func(string) (string, error)) [][]string {
	if env("SSH_TTY") != "" || env("SSH_CONNECTION") != "" {
		return nil
	}
	var all [][]string
	switch goos {
	case "darwin":
		all = [][]string{{"pbcopy"}}
	case "windows":
		return nil
	default:
		if env("WAYLAND_DISPLAY") != "" {
			all = append(all, []string{"wl-copy"})
		}
		if env("DISPLAY") != "" {
			all = append(all, []string{"xclip", "-selection", "clipboard"}, []string{"xsel", "--clipboard", "--input"})
		}
	}
	var found [][]string
	for _, h := range all {
		if _, err := look(h[0]); err == nil {
			found = append(found, h)
		}
	}
	return found
}

// runHelper feeds text to a clipboard program without holding its output: xclip and wl-copy leave a
// child behind to serve the clipboard, and waiting on a pipe it inherited would never end.
func runHelper(text, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), quick.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

// copiedNote is the footer message once a copy is done, or handed to the terminal.
func copiedNote(n int, err error) string {
	if !errors.Is(err, errUnconfirmed) {
		return "copied " + itoa(n) + " characters"
	}
	hint := "if paste comes up empty, the terminal ignores OSC 52"
	if runtime.GOOS == "linux" {
		hint = "if paste comes up empty, install wl-clipboard or xclip"
	}
	return "sent " + itoa(n) + " characters to the terminal's clipboard · " + hint
}
