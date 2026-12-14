package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pedro-rodiguero/agent-cockpit/internal/model"
	"github.com/pedro-rodiguero/agent-cockpit/internal/source"
)

// fakeTracker is an external source whose actions log what they were asked to do.
func fakeTracker(t *testing.T) (*source.External, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "cockpit-source-tracker")
	script := `#!/bin/sh
echo "$*" >> "$0.log"
case "$1 $2" in
"done --check") [ "$3" = HALF ] && { echo "HALF: DoD 3/5" >&2; exit 1; }; echo "close $3 in the tracker?";;
"done "*) echo "$2 closed";;
"reopen "*) echo "$2 reopened";;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &source.External{Path: path, Every: time.Hour, Keep: time.Hour, Cache: dir}, path + ".log"
}

// awaitCall waits for the work a goroutine hands back to the loop and runs it, as the loop would.
func awaitCall(t *testing.T, a *App) {
	t.Helper()
	for {
		select {
		case ev := <-a.events:
			if ev.kind == evCall {
				a.handle(ev)
				return
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the source never answered")
		}
	}
}

func appWithSourceTasks(t *testing.T) (*App, string) {
	ext, log := fakeTracker(t)
	a := newTestApp(gridView, 200, 40)
	a.col = &source.Collector{Sources: []source.Source{ext}}
	a.snap.Sessions = []model.Session{
		{ID: "tracker:DONE-1", Agent: "tracker", Name: "Ship the export", State: model.Todo, Group: "Work", Actions: []string{"done", "reopen"}},
		{ID: "tracker:HALF", Agent: "tracker", Name: "Half done", State: model.Todo, Group: "Work", Actions: []string{"done"}},
		{ID: "reviews:RO", Agent: "reviews", Name: "Read only", State: model.Todo, Group: "Work"},
	}
	a.rebuild()
	a.relayout()
	return a, log
}

func TestSpaceClosesASourceTaskThroughItsSource(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the source in this test is a shell script")
	}
	a, log := appWithSourceTasks(t)

	selectSession(t, a, "tracker:DONE-1")
	press(a, " ")
	awaitCall(t, a)
	if a.prompt == nil || a.prompt.kind != promptConfirm || !strings.Contains(a.prompt.label, "close DONE-1 in the tracker?") {
		t.Fatalf("space did not ask the source's question: %+v", a.prompt)
	}
	press(a, "y")
	awaitCall(t, a)
	if !strings.Contains(a.flash.text, "DONE-1 closed · u undoes") {
		t.Errorf("flash = %q", a.flash.text)
	}
	for _, tl := range a.tiles {
		if tl.sess != nil && tl.sess.ID == "tracker:DONE-1" {
			t.Error("the closed task is still listed")
		}
	}
	press(a, "u")
	awaitCall(t, a)
	if a.flash.text != "DONE-1 reopened" {
		t.Errorf("after u: %q", a.flash.text)
	}
	data, _ := os.ReadFile(log)
	if got := strings.TrimSpace(string(data)); got != "done --check DONE-1\ndone DONE-1\nreopen DONE-1" {
		t.Errorf("the source was asked:\n%s", got)
	}
}

func TestSpaceShowsWhyASourceRefuses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the source in this test is a shell script")
	}
	a, log := appWithSourceTasks(t)
	selectSession(t, a, "tracker:HALF")
	press(a, " ")
	awaitCall(t, a)
	if a.prompt != nil || a.flash.text != "HALF: DoD 3/5" {
		t.Fatalf("prompt %+v, flash %q", a.prompt, a.flash.text)
	}
	selectSession(t, a, "tracker:HALF")
	press(a, " ")
	awaitCall(t, a)
	press(a, "n") // nothing to confirm; n is an ordinary key again
	data, _ := os.ReadFile(log)
	if strings.Contains(string(data), "done HALF") {
		t.Errorf("a refused task was closed:\n%s", data)
	}

	// A source that declares no actions keeps its tasks read-only.
	selectSession(t, a, "reviews:RO")
	press(a, " ")
	if !strings.Contains(a.flash.text, "belongs to reviews") {
		t.Errorf("read-only task: %q", a.flash.text)
	}
}
