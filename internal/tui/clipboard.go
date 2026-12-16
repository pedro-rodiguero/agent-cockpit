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

// pasting is whether ctrl-v and a right click paste the clipboard, and clipboardText reads it; tests
// swap both.
var (
	pasting       = pasteHere
	clipboardText = readClipboard
)

// mouseRight is a right button press in a mouse report.
const mouseRight = 2

// pasteKey turns ctrl-v or a right click into a paste of the clipboard where cockpit pastes itself
// (see pasteHere), with Windows line ends made \n as a bracketed paste brings them. drop is set when there
// is nothing to paste: ctrl-v must not reach the agent as a key instead.
func (a *App) pasteKey(k key) (_ key, drop bool) {
	ctrlV := k.code == keyCtrl && k.text == "v" && !k.alt
	right := k.code == keyMouse && k.mouse.btn == mouseRight
	if !pasting || !ctrlV && !right {
		return k, false
	}
	if right && k.mouse.release {
		return k, true
	}
	text, err := clipboardText()
	if err != nil {
		a.say("paste failed: " + err.Error())
		return k, true
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return key{code: keyPaste, text: text}, text == ""
}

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
