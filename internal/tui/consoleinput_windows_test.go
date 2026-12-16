package tui

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/conpty"
	"golang.org/x/term"
)

const consoleHelperEnv = "COCKPIT_CONSOLE_INPUT_HELPER"

// TestConsoleHelper is the program TestCtrlZDoesNotEndConsoleInput runs on a pseudo-console: it reads
// its console as the dashboard does and copies every byte to a file until a q arrives.
func TestConsoleHelper(t *testing.T) {
	out := os.Getenv(consoleHelperEnv)
	if out == "" {
		t.Skip("run by TestCtrlZDoesNotEndConsoleInput")
	}
	if _, err := term.MakeRaw(int(os.Stdin.Fd())); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	in := inputReader(os.Stdin)
	buf := make([]byte, 64)
	for {
		n, err := in.Read(buf)
		_, _ = f.Write(buf[:n])
		if bytes.IndexByte(buf[:n], 'q') >= 0 || err != nil {
			return
		}
	}
}

// A ctrl-z typed into the dashboard used to end its input: Go reads a console's ctrl-z as the end of
// the file, and no key reached the dashboard after it.
func TestCtrlZDoesNotEndConsoleInput(t *testing.T) {
	out := filepath.Join(t.TempDir(), "keys")
	c, err := conpty.New(80, 24, 0)
	if err != nil {
		t.Fatalf("no pseudo-console, which cockpit needs (Windows 10 1809 and later): %v", err)
	}
	defer c.Close()
	go func() { _, _ = io.Copy(io.Discard, c) }()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), consoleHelperEnv+"="+out)
	_, h, err := c.Spawn(exe, []string{exe, "-test.run=^TestConsoleHelper$"}, &syscall.ProcAttr{Env: env})
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(syscall.Handle(h))
	time.Sleep(time.Second) // the helper puts its console in raw mode before the keys arrive
	for _, k := range []string{"a", "\x1a", "b", "\x1a", "q"} {
		if _, err := c.Write([]byte(k)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if ev, _ := syscall.WaitForSingleObject(syscall.Handle(h), 10000); ev != syscall.WAIT_OBJECT_0 {
		t.Fatal("the helper did not see the q typed after ctrl-z")
	}
	got, _ := os.ReadFile(out)
	if string(got) != "a\x1ab\x1aq" {
		t.Fatalf("the console gave %q", got)
	}
}
