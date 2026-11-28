package tui

import (
	"testing"
	"time"

	"github.com/pedro-rodiguero/agent-cockpit/internal/mux"
)

func TestWindowSequencesDecode(t *testing.T) {
	for seq, want := range map[string]keyCode{"\x1b[I": keyWindowFront, "\x1b[O": keyWindowBehind, "\x1b[1O": keyWindowHidden} {
		var d keyDecoder
		keys := d.feed([]byte(seq))
		if len(keys) != 1 || keys[0].code != want {
			t.Errorf("%q decoded as %+v", seq, keys)
		}
	}
}

func TestHiddenWindowDrawsNothing(t *testing.T) {
	a := newTestApp(listView, 120, 30)
	now := time.Now()
	a.lastDraw = now.Add(-time.Hour)

	a.handle(event{kind: evInput, data: []byte("\x1b[1O")})
	if a.window != windowHidden || a.frameDue(now) {
		t.Fatalf("hidden: window %v, frame due %v", a.window, a.frameDue(now))
	}
	if !a.lastInput.IsZero() {
		t.Fatal("the window moving counted as the person acting")
	}

	a.handle(event{kind: evInput, data: []byte("\x1b[O")})
	a.lastDraw = now.Add(-200 * time.Millisecond)
	if a.frameDue(now) {
		t.Fatal("behind other windows, frames come every behindFrame, not every quietFrame")
	}
	if !a.frameDue(now.Add(behindFrame)) {
		t.Fatal("behind other windows, a frame is due after behindFrame")
	}

	a.handle(event{kind: evInput, data: []byte("\x1b[I")})
	if a.window != windowFront || !a.frameDue(now) {
		t.Fatal("in front, the usual rate")
	}
}

func TestShownWindowGetsAFrameAtOnce(t *testing.T) {
	a := newTestApp(listView, 120, 30)
	a.handle(event{kind: evInput, data: []byte("\x1b[1O")})
	a.dirty, a.lastDraw = false, time.Now()
	a.handle(event{kind: evInput, data: []byte("\x1b[O")})
	if !a.dirty || !a.frameDue(time.Now()) {
		t.Fatal("a window coming back into view should be drawn on the next tick")
	}
}

func TestWindowSequencesNeverReachAPane(t *testing.T) {
	a, fs := appWithPane()
	press(a, "\r") // typing into the pane
	press(a, "a\x1b[1Ob\x1b[I")
	in := fs.ops(mux.OpInput)
	if len(in) != 1 || string(in[0].Data) != "ab" {
		t.Fatalf("the pane received %+v", in)
	}
	if a.mode != insertMode || a.window != windowFront {
		t.Fatalf("mode %v window %v", a.mode, a.window)
	}
}
