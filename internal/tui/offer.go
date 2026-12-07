package tui

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// offer is what `cockpit view` asked this dashboard to show while the person was typing: the viewer
// would take the keyboard from them, so the footer says a file is waiting and f opens it.
type offer struct {
	paths []string
	at    time.Time
}

const (
	offerMaxFiles = 50
	offerMaxPath  = 4096
	// offerFresh is how long f opens an offer nobody looked at; after that f lists files again, as the
	// footer's line about the offer is long gone.
	offerFresh = 10 * time.Minute
)

// onView shows the files `cockpit view` asked for: at once while the person is moving around the
// dashboard, and on f while they are typing into a pane or a prompt.
func (a *App) onView(paths []string) {
	paths = viewable(paths)
	if len(paths) == 0 {
		return
	}
	if a.mode == navMode && a.prompt == nil {
		a.showFiles(paths)
		return
	}
	a.offered = offer{paths: paths, at: time.Now()}
	what := filepath.Base(paths[0])
	if len(paths) > 1 {
		what = itoa(len(paths)) + " files"
	}
	how := "f opens it after this"
	if a.mode == insertMode {
		how = "ctrl-q then f opens it"
	}
	a.say("to read: " + what + " · " + how)
}

// takeOffer shows the files that waited for f, if any still do.
func (a *App) takeOffer() bool {
	o := a.offered
	a.offered = offer{}
	if len(o.paths) == 0 || time.Since(o.at) > offerFresh {
		return false
	}
	a.showFiles(o.paths)
	return true
}

// showFiles opens the viewer on one file, the file list on one folder, and a list of just these files
// when there are several: esc in the viewer then goes back to that list.
func (a *App) showFiles(paths []string) {
	a.offered = offer{}
	a.help, a.selecting, a.doc, a.picker = false, nil, nil, nil
	switch {
	case len(paths) > 1:
		a.picker = listPicker(paths)
	case isDir(paths[0]):
		a.picker = newPicker(paths[0])
	default:
		a.doc = &docView{path: paths[0], title: filepath.Base(paths[0])}
	}
}

// viewable keeps the paths the viewer accepts from another program: absolute ones, without control
// characters, each once, and no more than offerMaxFiles of them.
func viewable(paths []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range paths {
		if len(out) == offerMaxFiles {
			break
		}
		if p == "" || len(p) > offerMaxPath || !filepath.IsAbs(p) || cleanText(p) != p || strings.ContainsAny(p, "\n\t") {
			continue
		}
		p = filepath.Clean(p)
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// listPicker is a file list holding only paths, in the order given, under the folder they share.
func listPicker(paths []string) *picker {
	p := &picker{root: sharedDir(paths), given: true}
	for _, path := range paths {
		rel := path
		if p.root != "" {
			rel, _ = filepath.Rel(p.root, path)
		}
		f := pickFile{rel: filepath.ToSlash(rel)}
		if fi, err := os.Stat(path); err == nil {
			f.mtime = fi.ModTime()
		}
		p.files = append(p.files, f)
	}
	p.filter()
	return p
}

// sharedDir is the deepest folder holding every path, or "" when they share none (two drives).
func sharedDir(paths []string) string {
	dir := filepath.Dir(paths[0])
	for _, p := range paths[1:] {
		for {
			rel, err := filepath.Rel(dir, p)
			if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				break
			}
			up := filepath.Dir(dir)
			if up == dir {
				return ""
			}
			dir = up
		}
	}
	return dir
}
