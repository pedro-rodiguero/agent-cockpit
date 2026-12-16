package tui

import (
	"fmt"
	"io"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// Windows sends no signal when a window changes size, so the dashboard looks.
var resizeSignals []os.Signal

func isResize(os.Signal) bool { return false }

const resizePoll = 250 * time.Millisecond

// pollResize posts a resize whenever the window's size is no longer the one last seen.
func (a *App) pollResize() (stop func()) {
	done := make(chan struct{})
	a.goSafe(func() {
		w, h := a.scr.size()
		t := time.NewTicker(resizePoll)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if nw, nh := a.scr.size(); nw != w || nh != h {
					w, h = nw, nh
					a.post(event{kind: evResize})
				}
			}
		}
	})
	return func() { close(done) }
}

const utf8CodePage = 65001

// inputReader is where the dashboard reads keys. Reading a console through os.Stdin ends at ctrl-z: Go
// takes it for the end of the input, as DOS did, so the first ctrl-z (which zooms the pane being typed
// into) stopped the dashboard from reading any key after it. A console is read here with ReadConsoleW,
// which hands every key over, ctrl-z included.
func inputReader(in *os.File) io.Reader {
	h := windows.Handle(in.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return in // not a console: a pipe or a file has no ctrl-z to lose
	}
	return &consoleReader{h: h}
}

type consoleReader struct {
	h       windows.Handle
	units   [4096]uint16
	text    []byte
	pending uint16 // a high surrogate whose low half the next read brings
}

func (r *consoleReader) Read(p []byte) (int, error) {
	for len(r.text) == 0 {
		var n uint32
		if err := windows.ReadConsole(r.h, &r.units[0], uint32(len(r.units)), &n, nil); err != nil {
			return 0, err
		}
		r.text = appendUTF16(r.text[:0], &r.pending, r.units[:n])
	}
	n := copy(p, r.text)
	r.text = r.text[n:]
	return n, nil
}

// prepareConsole makes the console take escape sequences and UTF-8 on its output, which the older
// console host does only when asked, and returns what puts it back.
//
// It also turns QuickEdit off on the input. With it on, the older console host takes every click for
// the start of a text selection and stops the program's output until the selection ends: the dashboard
// would freeze at the first click, keys and all. The input's mode needs no restoring here: leaving raw
// mode puts all of it back.
func prepareConsole(in, out *os.File) (restore func()) {
	var inMode uint32
	if hin := windows.Handle(in.Fd()); windows.GetConsoleMode(hin, &inMode) == nil {
		inMode = inMode&^windows.ENABLE_QUICK_EDIT_MODE | windows.ENABLE_EXTENDED_FLAGS | windows.ENABLE_MOUSE_INPUT
		_ = windows.SetConsoleMode(hin, inMode)
	}
	h := windows.Handle(out.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return func() {}
	}
	cp, _ := windows.GetConsoleOutputCP()
	_ = windows.SetConsoleMode(h, mode|windows.ENABLE_PROCESSED_OUTPUT|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING|windows.DISABLE_NEWLINE_AUTO_RETURN)
	_ = windows.SetConsoleOutputCP(utf8CodePage)
	return func() {
		_ = windows.SetConsoleMode(h, mode)
		if cp != 0 {
			_ = windows.SetConsoleOutputCP(cp)
		}
	}
}

// stopProcess ends pid and returns once it is gone, so the resumed copy never runs next to the old one.
// Windows has no signal that asks a console program to leave, so the process is terminated.
func stopProcess(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(pid))
	if err == windows.ERROR_INVALID_PARAMETER {
		return nil // no such process: it already ended
	} else if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if err := windows.TerminateProcess(h, 1); err != nil && err != windows.ERROR_ACCESS_DENIED {
		return err
	}
	if ev, _ := windows.WaitForSingleObject(h, uint32(stopGrace/time.Millisecond)); ev != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("pid %d still running", pid)
	}
	return nil
}
