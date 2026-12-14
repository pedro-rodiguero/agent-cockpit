package source

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pedro-rodiguero/agent-cockpit/internal/model"
)

func TestExternal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the sources in this test are shell scripts")
	}
	bin := t.TempDir()
	script := func(name, body string) { executable(t, filepath.Join(bin, name), body) }
	script("cockpit-source-reviews", `echo '[{"id":"pr-7","name":"web","detail":"review requested","quiet":true},{"name":"no id"}]'`)
	script("cockpit-source-broken", `echo "token expired" >&2; exit 1`)
	write(t, filepath.Join(bin, "cockpit-source-not-executable"), "")
	write(t, filepath.Join(bin, "unrelated"), "")

	found := FindExternal(bin)
	var names []string
	for _, e := range found {
		names = append(names, e.Name())
	}
	if got := strings.Join(names, ","); got != "broken,reviews" {
		t.Fatalf("FindExternal = %s", got)
	}

	now := time.Now()
	got, err := found[1].Collect(testCtx(t), &Env{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "reviews:pr-7" || got[0].Agent != "reviews" || got[0].State != model.Inbox || !got[0].Quiet {
		t.Fatalf("first item: %+v", got)
	}
	if got[1].ID != "reviews:1" {
		t.Errorf("generated id = %q", got[1].ID)
	}

	_, err = found[0].Collect(testCtx(t), &Env{Now: now})
	if err == nil || err.Error() != "token expired" {
		t.Errorf("failing source error = %v", err)
	}
}

func TestExternalKeepsLastResultWhileFailing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the sources in this test are shell scripts")
	}
	bin := t.TempDir()
	path := filepath.Join(bin, "cockpit-source-flaky")
	executable(t, path, "test -f \"$0.down\" && exit 1\necho '[{\"id\":\"a\"}]'")
	e := &External{Path: path, Every: time.Second, Keep: time.Minute}
	t0 := time.Now()
	if got, _ := e.Collect(testCtx(t), &Env{Now: t0}); len(got) != 1 {
		t.Fatalf("first run: %v", got)
	}
	write(t, path+".down", "")
	if got, err := e.Collect(testCtx(t), &Env{Now: t0.Add(2 * time.Second)}); len(got) != 1 || err == nil {
		t.Fatalf("while failing: %v, %v", got, err)
	}
	if got, _ := e.Collect(testCtx(t), &Env{Now: t0.Add(2 * time.Minute)}); len(got) != 0 {
		t.Fatalf("after Keep: %v", got)
	}
}

// testCtx ends with the test or after 10 seconds, so a source that hangs fails the test instead of
// stalling the run.
func testCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// executable writes a script and launches it once, so the tests time the source rather than the first
// launch of a new file. macOS vets that first launch, which on a loaded machine took seconds and now and
// then never finished: the process stayed at _dyld_start, for hours once, while the same file started
// at once later. A launch that does not finish is killed and tried again with a new process.
func executable(t *testing.T, path, body string) {
	t.Helper()
	write(t, path, "#!/bin/sh\n"+body+"\n")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		cmd := exec.CommandContext(ctx, path)
		cmd.WaitDelay = time.Second
		_ = cmd.Run()
		late := ctx.Err() != nil
		cancel()
		if !late {
			return
		}
		if attempt == 4 {
			t.Fatalf("%s never finished starting", filepath.Base(path))
		}
	}
}

// runsOf counts the lines a source that logs each run to "<path>.runs" has written.
func runsOf(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path + ".runs")
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(data), "\n")
}

// Two External values with one Cache stand for two cockpit processes: the dashboard and a `cockpit json`.
func TestExternalRunsOncePerEveryAcrossProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the sources in this test are shell scripts")
	}
	path := filepath.Join(t.TempDir(), "cockpit-source-shared")
	executable(t, path, "echo run >> \"$0.runs\"\ntest -f \"$0.down\" && { echo offline >&2; exit 1; }\necho \"[{\\\"id\\\":\\\"n$(wc -l < \"$0.runs\" | tr -d ' ')\\\"}]\"")
	cache := t.TempDir()
	process := func() *External {
		return &External{Path: path, Every: 10 * time.Second, Keep: time.Minute, Cache: cache}
	}
	started := runsOf(t, path)
	t0 := time.Now()

	dashboard := process()
	first, err := dashboard.Collect(testCtx(t), &Env{Now: t0})
	if err != nil || len(first) != 1 {
		t.Fatalf("first run: %v, %v", first, err)
	}
	got, err := process().Collect(testCtx(t), &Env{Now: t0.Add(time.Second)})
	if err != nil || len(got) != 1 || got[0].ID != first[0].ID {
		t.Fatalf("a second process inside Every: %v, %v, want %v", got, err, first)
	}
	if n := runsOf(t, path) - started; n != 1 {
		t.Fatalf("the source ran %d times inside Every, want 1", n)
	}

	// Once Every has passed whichever process asks first runs it, and the other takes its result.
	later, err := process().Collect(testCtx(t), &Env{Now: t0.Add(11 * time.Second)})
	if err != nil || len(later) != 1 || later[0].ID == first[0].ID {
		t.Fatalf("after Every: %v, %v", later, err)
	}
	got, _ = dashboard.Collect(testCtx(t), &Env{Now: t0.Add(12 * time.Second)})
	if len(got) != 1 || got[0].ID != later[0].ID {
		t.Fatalf("the first process kept %v, want the newer %v", got, later)
	}
	if n := runsOf(t, path) - started; n != 2 {
		t.Fatalf("the source ran %d times in two periods, want 2", n)
	}

	// A failure is shared too: a new process neither runs the source again nor loses the last good result.
	write(t, path+".down", "")
	if got, err := process().Collect(testCtx(t), &Env{Now: t0.Add(22 * time.Second)}); err == nil || len(got) != 1 {
		t.Fatalf("the failing run: %v, %v", got, err)
	}
	if got, err := process().Collect(testCtx(t), &Env{Now: t0.Add(23 * time.Second)}); err != nil || len(got) != 1 || got[0].ID != later[0].ID {
		t.Fatalf("a new process after a failure: %v, %v", got, err)
	}
	if n := runsOf(t, path) - started; n != 3 {
		t.Fatalf("the source ran %d times, want 3", n)
	}
}

func TestExternalIgnoresACacheFromTheFuture(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the sources in this test are shell scripts")
	}
	path := filepath.Join(t.TempDir(), "cockpit-source-clock")
	executable(t, path, "echo run >> \"$0.runs\"\necho '[{\"id\":\"a\"}]'")
	cache := t.TempDir()
	started := runsOf(t, path)
	t0 := time.Now()
	ahead := &External{Path: path, Every: 10 * time.Second, Keep: time.Minute, Cache: cache}
	if _, err := ahead.Collect(testCtx(t), &Env{Now: t0.Add(24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	// The clock was set back a day: the time written then must not keep the source from running.
	e := &External{Path: path, Every: 10 * time.Second, Keep: time.Minute, Cache: cache}
	if _, err := e.Collect(testCtx(t), &Env{Now: t0}); err != nil {
		t.Fatal(err)
	}
	if n := runsOf(t, path) - started; n != 2 {
		t.Fatalf("the source ran %d times, want 2", n)
	}
}

func TestExternalActAndExpire(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the sources in this test are shell scripts")
	}
	path := filepath.Join(t.TempDir(), "cockpit-source-tracker")
	executable(t, path, `case "$1 $2" in
"done --check") [ "$3" = BLOCKED ] && { echo "DoD 3/5" >&2; exit 1; }; echo "close $3?";;
"done "*) echo "$2 closed";;
" ") echo run >> "$0.runs"; echo '[{"id":"A-1","state":"todo","actions":["done"]}]';;
*) exit 2;;
esac`)
	e := &External{Path: path, Every: time.Hour, Keep: time.Hour, Cache: t.TempDir()}
	got, err := e.Collect(testCtx(t), &Env{Now: time.Now()})
	if err != nil || len(got) != 1 || !got[0].Can("done") || got[0].Can("reopen") || e.ItemID(got[0].ID) != "A-1" {
		t.Fatalf("collect: %+v, %v", got, err)
	}
	if q, err := e.Act(testCtx(t), "done", "--check", "A-1"); err != nil || q != "close A-1?" {
		t.Fatalf("check: %q, %v", q, err)
	}
	if _, err := e.Act(testCtx(t), "done", "--check", "BLOCKED"); err == nil || err.Error() != "DoD 3/5" {
		t.Fatalf("a refused check: %v, want the source's reason", err)
	}
	if out, err := e.Act(testCtx(t), "done", "A-1"); err != nil || out != "A-1 closed" {
		t.Fatalf("done: %q, %v", out, err)
	}

	// Inside Every the source would not run again; Expire makes the next pass ask it, in every process.
	runs := runsOf(t, path)
	e.Expire()
	other := &External{Path: path, Every: time.Hour, Keep: time.Hour, Cache: e.Cache}
	if _, err := other.Collect(testCtx(t), &Env{Now: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if n := runsOf(t, path) - runs; n != 1 {
		t.Fatalf("after Expire the source ran %d times, want 1", n)
	}
}
