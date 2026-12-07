// Package mux is cockpit's terminal multiplexer. `cockpit serve` owns one PTY plus a VT emulator per
// pane, so agents keep running when the dashboard closes; dashboards talk to it over a Unix socket with
// newline-delimited JSON. docs/protocol.md describes the wire format.
package mux

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ProtocolVersion is the version of the messages below, raised too when the server changes in a way a
// running one should be replaced for. The server announces it on attach, so a dashboard can tell a
// server older than itself, which ignores requests it does not know. Servers from before version 1
// announce nothing. Version 2: titles no longer leak onto the screen (see oscFilter). Version 3: history. Version 4: wheel.
// Version 5: a pane's foreground command and last activity. Version 6: ssh panes, and the arguments a pane was started with.
// Version 7: view.
const ProtocolVersion = 7

// Operations. Dashboards send attach, spawn, input, paste, resize, close and shutdown; the server sends
// hello, panes, screen, spawned and error. Anyone may send select or view, which the server passes on to
// every dashboard.
const (
	OpAttach = "attach" // subscribe to updates; the server answers with panes and every screen
	OpSpawn  = "spawn"  // start Agent in Cwd with Args and extra Env, sized Cols×Rows
	OpInput  = "input"  // write Data to pane ID's terminal
	OpPaste  = "paste"  // paste Data into pane ID, bracketed if the program enabled bracketed paste
	OpResize = "resize" // resize pane ID to Cols×Rows
	OpClose  = "close"  // stop pane ID's program and drop the pane
	OpSelect = "select" // show session ID: passed on to every attached dashboard
	// OpView asks every attached dashboard to show the files in Args, absolute paths, in its file viewer.
	// The server answers the sender with viewed, or with an error when no dashboard is attached.
	OpView = "view"
	// OpHistory asks for pane ID's screen as it was Rows lines further up, out of its scrollback; the
	// server answers with a history message holding that Screen.
	OpHistory = "history"
	// OpWheel turns the wheel one notch (Up or down) at X, Y of pane ID's screen, counted from 0. The
	// program gets a mouse report if it asked for them, else cursor keys if it is full-screen.
	OpWheel = "wheel"
	// OpShutdown asks the server to exit, so a newer one can take its place. It refuses, with an error,
	// while a pane's program is running.
	OpShutdown = "shutdown"

	OpHello = "hello" // first reply to attach: the server's Version

	OpPanes   = "panes"   // the full pane list, sent whenever it changes
	OpScreen  = "screen"  // one pane's visible screen, sent whenever it changes
	OpSpawned = "spawned" // reply to spawn: the new pane's ID
	OpError   = "error"   // reply to a request that failed
	OpViewed  = "viewed"  // reply to view: at least one dashboard was told
)

// PaneInfo describes one pane.
type PaneInfo struct {
	ID       string    `json:"id"`
	Agent    string    `json:"agent"`
	Args     []string  `json:"args,omitempty"` // what the agent was started with
	Cwd      string    `json:"cwd"`
	PID      int       `json:"pid"`
	Title    string    `json:"title,omitempty"` // last title the program set (OSC 0/2)
	Cols     int       `json:"cols"`
	Rows     int       `json:"rows"`
	Started  time.Time `json:"started"`
	Exited   bool      `json:"exited,omitempty"`
	ExitCode int       `json:"exitCode,omitempty"`
	Bell     time.Time `json:"bell,omitempty"` // last BEL
	// Foreground is the command line of the job in front in a shell pane, when it is not the shell itself
	// ("ssh -N -L 5432:db:5432 bastion"); empty otherwise.
	Foreground string `json:"fg,omitempty"`
	// LastIO is when the pane last took input or printed something, kept to within ioGranularity so a
	// busy pane does not resend the list on every write.
	LastIO time.Time `json:"lastIO,omitempty"`
}

// Screen is a pane's visible screen: one string per row, each exactly Cols cells wide, with SGR escape
// sequences already resolved against cockpit's palette.
type Screen struct {
	ID      string   `json:"id"`
	Lines   []string `json:"lines"`
	CX      int      `json:"cx"`
	CY      int      `json:"cy"`
	Cursor  bool     `json:"cursor"` // the program wants the cursor visible
	AltMode bool     `json:"alt,omitempty"`
	// In a history reply: how many lines above the live screen the first row is, clamped to what the
	// scrollback holds, and how many lines it holds.
	Back    int `json:"back,omitempty"`
	MaxBack int `json:"maxBack,omitempty"`
}

// Msg is every frame on the wire, in both directions. Op says which fields are set.
type Msg struct {
	Op      string     `json:"op"`
	ID      string     `json:"id,omitempty"`
	Agent   string     `json:"agent,omitempty"`
	Cwd     string     `json:"cwd,omitempty"`
	Args    []string   `json:"args,omitempty"` // what to start the agent with; in a view, the files to show
	Env     []string   `json:"env,omitempty"`  // KEY=value pairs added to the agent's environment
	Cols    int        `json:"cols,omitempty"`
	Rows    int        `json:"rows,omitempty"`
	Data    []byte     `json:"data,omitempty"`
	Panes   []PaneInfo `json:"panes,omitempty"`
	Screen  *Screen    `json:"screen,omitempty"`
	Err     string     `json:"err,omitempty"`
	Version int        `json:"version,omitempty"`
	X       int        `json:"x,omitempty"`
	Y       int        `json:"y,omitempty"`
	Up      bool       `json:"up,omitempty"`
}

// Dir is where the server keeps its socket and log. COCKPIT_CACHE_DIR puts them elsewhere, which gives a
// dashboard a pane server of its own: one a test can drive without reaching the person's panes.
func Dir() string {
	if d := os.Getenv("COCKPIT_CACHE_DIR"); d != "" {
		return d
	}
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "agent-cockpit")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("agent-cockpit-%d", os.Getuid()))
}

// maxSocketPath is the longest socket path every Unix allows: sun_path holds 104 bytes on macOS and 108
// on Linux, the last one a NUL.
const maxSocketPath = 103

// SocketPath is the server's Unix socket: in Dir, or, when that path is too long for a socket (a long
// home directory), in a folder of the user's own under the temporary directory. A folder named by
// COCKPIT_CACHE_DIR is always used, too long or not: the shared fallback would lead to the person's own
// server.
func SocketPath() string {
	p := filepath.Join(Dir(), "mux.sock")
	if len(p) > maxSocketPath && os.Getenv("COCKPIT_CACHE_DIR") == "" {
		p = filepath.Join(os.TempDir(), fmt.Sprintf("agent-cockpit-%d", os.Getuid()), "mux.sock")
	}
	return p
}

// Agents maps the agent names a spawn accepts to the command each one runs. "shell" is the user's
// login shell, or Args when given; "ssh" connects to the host its Args name.
var Agents = map[string][]string{
	"claude": {"claude"},
	"codex":  {"codex"},
	"agy":    {"agy"},
	"shell":  {},
	"ssh":    {"ssh"},
}
