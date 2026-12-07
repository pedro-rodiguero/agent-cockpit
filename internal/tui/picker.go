package tui

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// picker finds a file to read, as an editor's quick open does: the files under a folder, the ones
// changed last first, narrowed by what the person types. A typed path ("/", "~/", "./") opens that
// file, or lists that folder.
type picker struct {
	root      string
	files     []pickFile
	truncated bool // the folder has more files than were listed
	given     bool // the files were handed over (cockpit view): they keep their order until searched
	query     []rune
	matches   []pickMatch
	sel       int
	top       int // first match shown
	rows      int // rows the last frame had for matches, for paging
}

type pickFile struct {
	rel   string // slash-separated, relative to root
	mtime time.Time
}

type pickMatch struct {
	i     int   // index into files
	score int   //
	hits  []int // byte offsets of the matched characters in rel
}

// Listing a folder stops at pickMaxFiles files or after pickBudget, whichever comes first.
const (
	pickMaxFiles = 50000
	pickBudget   = 400 * time.Millisecond
)

// pickSkip are folders nobody opens a file in: version control, dependencies and caches.
var pickSkip = map[string]bool{
	".git": true, ".hg": true, ".svn": true, "node_modules": true, "__pycache__": true, ".venv": true,
	"venv": true, ".next": true, ".nuxt": true, ".cache": true, ".terraform": true, ".idea": true,
	".gradle": true, ".pytest_cache": true, ".mypy_cache": true, ".turbo": true,
}

// openPicker lists the files of the selected session's folder, or of the folder cockpit runs in. Files
// that cockpit view offered while the person was typing come first: f opens those instead.
func (a *App) openPicker() {
	if a.takeOffer() {
		return
	}
	root := ""
	if t, ok := a.selected(); ok {
		switch {
		case t.sess != nil && t.sess.Cwd != "":
			root = t.sess.Cwd
		case t.pane != nil:
			root = t.pane.Cwd
		}
	}
	if root == "" || !isDir(root) {
		root, _ = os.Getwd()
	}
	a.picker = newPicker(root)
}

func newPicker(root string) *picker {
	p := &picker{root: root}
	p.scan()
	p.filter()
	return p
}

// scan lists the regular files under root.
func (p *picker) scan() {
	p.files, p.truncated = nil, false
	deadline := time.Now().Add(pickBudget)
	_ = filepath.WalkDir(p.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // an unreadable folder is left out, not the end of the list
		}
		if d.IsDir() {
			if path != p.root && pickSkip[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if len(p.files) >= pickMaxFiles || time.Now().After(deadline) {
			p.truncated = true
			return filepath.SkipAll
		}
		if !d.Type().IsRegular() && d.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(p.root, path)
		if err != nil {
			return nil
		}
		p.files = append(p.files, pickFile{rel: filepath.ToSlash(rel), mtime: info.ModTime()})
		return nil
	})
}

// typedPath reports whether the query is a path rather than words to search for.
func typedPath(q string) bool {
	return strings.HasPrefix(q, "/") || strings.HasPrefix(q, "~") || strings.HasPrefix(q, "./") ||
		strings.HasPrefix(q, "../") || filepath.IsAbs(q)
}

// filter matches the files against the query: with none, the files changed last come first.
func (p *picker) filter() {
	q := strings.ToLower(string(p.query))
	p.matches = p.matches[:0]
	switch {
	case typedPath(q):
	case q == "":
		for i := range p.files {
			p.matches = append(p.matches, pickMatch{i: i})
		}
		if p.given {
			break
		}
		sort.SliceStable(p.matches, func(x, y int) bool {
			fx, fy := p.files[p.matches[x].i], p.files[p.matches[y].i]
			if !fx.mtime.Equal(fy.mtime) {
				return fx.mtime.After(fy.mtime)
			}
			return fx.rel < fy.rel
		})
	default:
		for i, f := range p.files {
			if score, hits, ok := fuzzyMatch(f.rel, q); ok {
				p.matches = append(p.matches, pickMatch{i, score, hits})
			}
		}
		sort.SliceStable(p.matches, func(x, y int) bool {
			mx, my := p.matches[x], p.matches[y]
			if mx.score != my.score {
				return mx.score > my.score
			}
			rx, ry := p.files[mx.i].rel, p.files[my.i].rel
			if len(rx) != len(ry) {
				return len(rx) < len(ry)
			}
			return rx < ry
		})
	}
	p.sel, p.top = 0, 0
}

// fuzzyMatch reports whether the characters of q appear in path in order, case ignored, and how good
// a match it is: the file's name over its folders, characters in a row, and the start of a word count
// most. q must be lower case.
func fuzzyMatch(path, q string) (score int, hits []int, ok bool) {
	lower := strings.ToLower(path)
	base := strings.LastIndexByte(lower, '/') + 1
	// The name itself containing what was typed beats everything else.
	if at := strings.Index(lower[base:], q); at >= 0 {
		for i := range q {
			hits = append(hits, base+at+i)
		}
		score = 1000 - len(lower[base:]) + 10*len(q)
		if at == 0 {
			score += 200
		}
		return score, hits, true
	}
	qi, prev := 0, -2
	for i := 0; i < len(lower) && qi < len(q); i++ {
		if lower[i] != q[qi] {
			continue
		}
		s := 1
		if i == prev+1 {
			s += 5
		}
		if i == 0 || strings.IndexByte("/._- ", lower[i-1]) >= 0 {
			s += 8
		}
		if i >= base {
			s += 2
		}
		score += s
		hits = append(hits, i)
		prev = i
		qi++
	}
	if qi < len(q) {
		return 0, nil, false
	}
	return score - len(lower)/8, hits, true
}

// pickerKey handles a key while the file list is open.
func (a *App) pickerKey(k key) {
	p := a.picker
	page := max(1, p.rows-1)
	switch {
	case k.code == keyEsc:
		a.picker = nil
	case k.isCtrl("c"):
		a.quit = true
	case k.code == keyEnter:
		a.pickerOpen()
	case k.code == keyDown, k.isCtrl("n"), k.code == keyTab:
		p.sel++
	case k.code == keyUp, k.isCtrl("p"), k.code == keyShiftTab:
		p.sel--
	case k.code == keyPgDown:
		p.sel += page
	case k.code == keyPgUp:
		p.sel -= page
	case k.code == keyBackspace:
		if n := len(p.query); n > 0 {
			p.query = p.query[:n-1]
			p.filter()
		}
	case k.isCtrl("u"):
		p.query = nil
		p.filter()
	case k.code == keyRune && !k.alt, k.code == keyPaste:
		text := strings.Map(func(c rune) rune {
			if c < 0x20 || c == 0x7f || (c >= 0x80 && c <= 0x9f) {
				return -1
			}
			return c
		}, k.text)
		if text != "" && utf8.ValidString(text) {
			p.query = append(p.query, []rune(text)...)
			p.filter()
		}
	}
	p.sel = max(0, min(p.sel, len(p.matches)-1))
}

// pickerOpen opens the chosen file, or the typed path: a file is shown, a folder is listed instead.
func (a *App) pickerOpen() {
	p := a.picker
	q := strings.TrimSpace(string(p.query))
	var path string
	switch {
	case typedPath(q):
		path = untilde(q)
		if !filepath.IsAbs(path) {
			path = filepath.Join(p.root, path)
		}
		path = filepath.Clean(path)
		if isDir(path) {
			a.picker = newPicker(path)
			return
		}
	case len(p.matches) > 0:
		path = filepath.Join(p.root, filepath.FromSlash(p.files[p.matches[p.sel].i].rel))
		if isDir(path) { // a folder among the files handed over
			a.picker = newPicker(path)
			return
		}
	default:
		a.say("no file matches " + q)
		return
	}
	a.doc = &docView{path: path, title: filepath.Base(path)}
}

// pickerBody draws the file list in a w×h body: the folder, the query, then the matches.
func (a *App) pickerBody(w, h int) []string {
	p := a.picker
	info := tilde(p.root)
	n := len(p.files)
	count := itoa(n) + " files"
	if p.truncated {
		count = "first " + count
	}
	title := paint(cInk, cBg, " ") + paintBold(cGoldHi, cBg, "OPEN FILE") + paint(cFaint, cBg, "  "+count+"  ·  "+info)
	q := string(p.query)
	field := paint(cGold, cBg, " › ") + paint(cInk, cBg, q) + paint(cGoldHi, cBg, "▏")
	if q == "" {
		field += paint(cFaint, cBg, "type to search, or a path: / ~/ ./")
	}
	out := []string{pad(title, w, cBg), pad(field, w, cBg), pad(paint(cLine, cBg, " "+strings.Repeat("─", max(0, w-2))), w, cBg)}

	rows := max(1, h-len(out))
	p.rows = rows
	margin := paint(cInk, cBg, "  ")
	if typedPath(q) {
		path := untilde(q)
		if !filepath.IsAbs(path) {
			path = filepath.Join(p.root, path)
		}
		what := "⏎ opens " + tilde(filepath.Clean(path))
		if isDir(path) {
			what = "⏎ lists the files in " + tilde(filepath.Clean(path))
		}
		return append(out, pad(margin+paint(cMuted, cBg, what), w, cBg))
	}
	if len(p.matches) == 0 {
		msg := "no file matches"
		if n == 0 {
			msg = "no files here · type a path to look elsewhere"
		}
		return append(out, pad(margin+paint(cMuted, cBg, msg), w, cBg))
	}
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+rows {
		p.top = p.sel - rows + 1
	}
	now := time.Now()
	for i := p.top; i < len(p.matches) && len(out) < h; i++ {
		m := p.matches[i]
		f := p.files[m.i]
		bg := cBg
		if i == p.sel {
			bg = cPanelHi
		}
		age := ""
		if q == "" {
			age = " " + ago(f.mtime, now) + " "
		}
		name := pickLine(f.rel, m.hits, w-4-width(age), bg)
		mark := paint(cInk, bg, "  ")
		if i == p.sel {
			mark = paint(cGold, bg, "› ")
		}
		line := pad(paint(cInk, cBg, " ")+mark+name, w-width(age), bg) + paint(cFaint, bg, age)
		out = append(out, line)
	}
	return out
}

// pickLine paints a relative path in w cells: its folder faint and its name bright, with the matched
// characters picked out. A path too long for w loses its beginning.
func pickLine(rel string, hits []int, w int, bg rgb) string {
	if w <= 0 {
		return ""
	}
	start := 0
	if width(rel) > w {
		for start < len(rel) && width(rel[start:]) > w-1 {
			_, n := utf8.DecodeRuneInString(rel[start:])
			start += n
		}
	}
	base := strings.LastIndexByte(rel, '/') + 1
	hit := make(map[int]bool, len(hits))
	for _, h := range hits {
		hit[h] = true
	}
	var b strings.Builder
	if start > 0 {
		b.WriteString(paint(cFaint, bg, "…"))
	}
	for i, c := range rel[start:] {
		at := start + i
		color := cMuted
		if at >= base {
			color = cInk
		}
		if hit[at] {
			b.WriteString(paintBold(cGoldHi, bg, string(c)))
			continue
		}
		b.WriteString(paint(color, bg, string(c)))
	}
	return b.String()
}

func pickerFooterKeys(key func(k, d string) string) string {
	return key("type", "search") + key("↑↓", "choose") + key("⏎", "open") + key("ctrl-u", "clear") + key("esc", "close")
}
