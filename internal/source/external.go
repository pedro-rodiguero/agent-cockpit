package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pedro-rodiguero/agent-cockpit/internal/model"
)

// ExternalPrefix is the name prefix of executables that cockpit runs as sources.
const ExternalPrefix = "cockpit-source-"

// External runs an executable that prints a JSON array of sessions on stdout. It lets anything that is
// not a coding agent (an issue tracker, a review queue, a team inbox) appear in cockpit without living in
// this repository. See docs/sources.md for the contract.
//
// The program runs at most once per Every; between runs, and when a run fails, the last good result is
// reused until it is older than Keep. That keeps a slow or offline backend from stalling the dashboard,
// which collects every couple of seconds.
type External struct {
	Path  string
	Every time.Duration
	Keep  time.Duration
	// Cache, when set, is a folder where the last result and the time of the next run are kept, so every
	// cockpit process shares them. The menu bar app runs `cockpit json` every few seconds, a new process
	// each time: without the folder each of those ran every source again, whatever Every says.
	Cache string

	mu      sync.Mutex
	last    []model.Session
	lastOK  time.Time
	nextRun time.Time
}

// Name is the part of the executable name after ExternalPrefix.
func (e *External) Name() string {
	return strings.TrimPrefix(programName(filepath.Base(e.Path)), ExternalPrefix)
}

func (e *External) Collect(ctx context.Context, env *Env) ([]model.Session, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if env.Now.Before(e.nextRun) || e.ranElsewhere(env.Now) {
		return e.cached(env.Now), nil
	}
	e.nextRun = env.Now.Add(e.Every)
	e.share() // before the run: a process that looks while it lasts waits for this one's result
	got, err := e.run(ctx)
	if err != nil {
		return e.cached(env.Now), err
	}
	e.last, e.lastOK = got, env.Now
	e.share()
	return got, nil
}

// externalRuns is what cockpit processes tell each other about one source, in a file in External.Cache.
type externalRuns struct {
	Next     time.Time       `json:"next"`     // no process runs the program before this
	OK       time.Time       `json:"ok"`       // when Sessions were read
	Sessions []model.Session `json:"sessions"` // the last good result
}

func (e *External) sharedPath() string {
	return filepath.Join(e.Cache, "source-"+e.Name()+".json")
}

// ranElsewhere takes over the last good result another process left, when it is newer than this one's,
// and reports whether that process ran the program recently enough that this one should not.
func (e *External) ranElsewhere(now time.Time) bool {
	if e.Cache == "" {
		return false
	}
	data, err := os.ReadFile(e.sharedPath())
	if err != nil {
		return false
	}
	var st externalRuns
	if json.Unmarshal(data, &st) != nil {
		return false
	}
	if st.OK.After(e.lastOK) {
		e.last, e.lastOK = st.Sessions, st.OK
	}
	// A time further ahead than Every was written by a clock that has since been set back.
	if !now.Before(st.Next) || st.Next.Sub(now) > e.Every {
		return false
	}
	e.nextRun = st.Next
	return true
}

// share writes down the last good result and when the program may run next. A cache that cannot be
// written costs extra runs, nothing else, so errors are ignored.
func (e *External) share() {
	if e.Cache == "" {
		return
	}
	data, err := json.Marshal(externalRuns{Next: e.nextRun, OK: e.lastOK, Sessions: e.last})
	if err != nil {
		return
	}
	_ = writeFileAtomic(e.sharedPath(), data)
}

// writeFileAtomic replaces path with data in one step, so a reader never sees half a file.
func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func (e *External) cached(now time.Time) []model.Session {
	if now.Sub(e.lastOK) > e.Keep {
		e.last = nil
	}
	return e.last
}

func (e *External) run(ctx context.Context) ([]model.Session, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, e.Path)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// A child the source leaves behind can hold stdout open after the source is killed; stop waiting
	// for it rather than for ever.
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if msg := firstLine(stderr.String()); msg != "" {
			return nil, errors.New(msg)
		}
		return nil, err
	}
	var got []model.Session
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		return nil, fmt.Errorf("bad output: %w", err)
	}
	name := e.Name()
	for i := range got {
		s := &got[i]
		if s.Agent == "" {
			s.Agent = name
		}
		if s.ID == "" {
			s.ID = fmt.Sprintf("%s:%d", name, i)
		} else if !strings.HasPrefix(s.ID, name+":") {
			s.ID = name + ":" + s.ID
		}
		if s.State == "" {
			s.State = model.Inbox
		}
	}
	return got, nil
}

// FindExternal returns one External per cockpit-source-* executable on PATH. When two directories hold
// the same name, the first one on PATH wins, as it would in a shell.
func FindExternal(path string) []*External {
	seen := map[string]bool{}
	var out []*External
	for _, dir := range filepath.SplitList(path) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			name := ent.Name()
			if !strings.HasPrefix(name, ExternalPrefix) || seen[name] {
				continue
			}
			full := filepath.Join(dir, name)
			if fi, err := os.Stat(full); err != nil || fi.IsDir() || !runnable(fi) {
				continue
			}
			seen[name] = true
			out = append(out, &External{Path: full, Every: 15 * time.Second, Keep: 10 * time.Minute})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// Act asks the program to do something to one of its items: it runs `<program> <args...>`, as in
// `done --check KEY` or `done KEY`. Success is exit 0, and the first line of standard output says what
// happened, or for --check what to confirm; a failure is the first line of standard error.
func (e *External) Act(ctx context.Context, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, e.Path, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if msg := firstLine(stderr.String()); msg != "" {
			return "", errors.New(msg)
		}
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s did not answer in time", e.Name())
		}
		return "", err
	}
	return firstLine(stdout.String()), nil
}

// Expire makes the next Collect run the program, in this process and in the others sharing Cache,
// so a change an action made shows at once instead of after Every.
func (e *External) Expire() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nextRun = time.Time{}
	e.share()
}

// ItemID is the identifier the program gave an item, without the "<name>:" prefix cockpit adds.
func (e *External) ItemID(sessionID string) string {
	return strings.TrimPrefix(sessionID, e.Name()+":")
}
