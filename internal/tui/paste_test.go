package tui

import (
	"testing"

	"github.com/pedro-rodiguero/agent-cockpit/internal/mux"
)

// pasteFrom makes ctrl-v and a right click paste text, as they do on Windows.
func pasteFrom(t *testing.T, text string) {
	t.Helper()
	was, read := pasting, clipboardText
	pasting, clipboardText = true, func() (string, error) { return text, nil }
	t.Cleanup(func() { pasting, clipboardText = was, read })
}

func TestCtrlVPastesTheClipboardIntoAPane(t *testing.T) {
	pasteFrom(t, "line one\r\nline two")
	a, fs := appWithPane()
	press(a, "i", "\x16")
	ps := fs.ops(mux.OpPaste)
	if len(ps) != 1 || string(ps[0].Data) != "line one\nline two" || ps[0].ID != "p1" {
		t.Fatalf("pastes sent: %+v", ps)
	}
	if len(fs.ops(mux.OpInput)) != 0 {
		t.Fatalf("ctrl-v also reached the pane as a key: %+v", fs.ops(mux.OpInput))
	}
}

func TestRightClickPastesOnce(t *testing.T) {
	pasteFrom(t, "hello")
	a, fs := appWithPane()
	press(a, "i", "\x1b[<2;5;5M", "\x1b[<2;5;5m")
	if ps := fs.ops(mux.OpPaste); len(ps) != 1 || string(ps[0].Data) != "hello" {
		t.Fatalf("pastes sent: %+v", ps)
	}
}

func TestCtrlVPastesIntoAPrompt(t *testing.T) {
	pasteFrom(t, "Ship it")
	a, _ := appWithPane()
	press(a, "+", "\x16")
	if a.mode != promptMode || string(a.prompt.text) != "Ship it" {
		t.Fatalf("mode %v prompt %q", a.mode, string(a.prompt.text))
	}
}

func TestCtrlVWithAnEmptyClipboardSendsNothing(t *testing.T) {
	pasteFrom(t, "")
	a, fs := appWithPane()
	press(a, "i", "\x16")
	if len(fs.ops(mux.OpPaste))+len(fs.ops(mux.OpInput)) != 0 {
		t.Fatalf("sent %+v %+v", fs.ops(mux.OpPaste), fs.ops(mux.OpInput))
	}
}

// Where the terminal pastes itself, ctrl-v is a key like any other and goes to the agent.
func TestCtrlVIsAKeyWhereTheTerminalPastes(t *testing.T) {
	was := pasting
	pasting = false
	t.Cleanup(func() { pasting = was })
	a, fs := appWithPane()
	press(a, "i", "\x16")
	if in := fs.ops(mux.OpInput); len(in) != 1 || string(in[0].Data) != "\x16" {
		t.Fatalf("pane got %+v", in)
	}
}
