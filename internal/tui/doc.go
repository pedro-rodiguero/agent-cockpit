package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/pedro-rodiguero/agent-cockpit/internal/mux"
)

// docView shows a file over the body, read again whenever it changes on disk: a session's plan is
// rewritten while the agent works on it, and so is any file an agent edits. Markdown is rendered, code
// is colored as an editor colors it, and a binary file shows as a hex dump. Feedback typed in the
// viewer of a plan goes to its session.
type docView struct {
	path   string
	title  string
	target tile // the session a plan belongs to, and feedback goes to; none for other files

	scroll int  // first line shown
	raw    bool // a Markdown file shown as its source

	// The file as last read: its kind, its text colored by line, and the size and time it had.
	kind      docKind
	lang      string // the language a code file was colored as
	src       string
	code      [][]tok
	bin       []byte
	truncated bool // only the first docReadMax bytes were read
	size      int64
	mtime     time.Time

	// The layout of the file for width w.
	lines    []string
	heads    []int
	w        int
	laidRaw  bool
	updated  time.Time // when the file last changed while open
	missing  bool
	notFile  bool // the path is a directory or a device, not a file
	seen     bool // the file existed at some point while open
	bodyRows int  // rows the last frame had for the document, for paging
}

type docKind int

const (
	docMarkdown docKind = iota
	docCode
	docBinary
)

// docReadMax is how much of a file the viewer reads; a larger one shows its beginning.
const docReadMax = 4 << 20

// hexMax is how much of a binary file the hex dump shows.
const hexMax = 64 << 10

// isMarkdown reports whether a file is Markdown by its name.
func isMarkdown(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdx", ".mdown", ".mkd":
		return true
	}
	return false
}

// planPaths are where a Claude Code session's plan may be, most likely first: in the plansDirectory its
// settings name (the project's local settings, the project's, then the profile's), and in the profile's
// plans folder, the default. Like Claude Code, a plansDirectory outside the project is not followed.
func planPaths(sessionsDir, cwd, slug string) []string {
	cfg := filepath.Dir(sessionsDir)
	if sessionsDir == "" {
		home, _ := os.UserHomeDir()
		cfg = filepath.Join(home, ".claude")
	}
	name := slug + ".md"
	var out []string
	if cwd != "" {
		for _, settings := range []string{
			filepath.Join(cwd, ".claude", "settings.local.json"),
			filepath.Join(cwd, ".claude", "settings.json"),
			filepath.Join(cfg, "settings.json"),
		} {
			if dir := plansDirectory(settings); dir != "" {
				if p := filepath.Join(cwd, dir); insideDir(cwd, p) {
					out = append(out, filepath.Join(p, name))
				}
			}
		}
	}
	return append(out, filepath.Join(cfg, "plans", name))
}

// plansDirectory is the plansDirectory a settings file sets, or "".
func plansDirectory(settings string) string {
	b, err := os.ReadFile(settings)
	if err != nil {
		return ""
	}
	var v struct {
		PlansDirectory string `json:"plansDirectory"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	return v.PlansDirectory
}

// insideDir reports whether p is dir or below it, once both are cleaned; an absolute or "../" setting
// that leads out of the project is not.
func insideDir(dir, p string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(p))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// validSlug reports whether a plan name read from a transcript is one Claude Code would write: letters,
// digits and dashes, so it cannot lead out of the plans folder.
func validSlug(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// planFile is where the session's plan is, or will be once Claude Code writes it, and whether it is
// there now. Claude Code names every session, plan or not, so a name alone does not mean a plan.
func (a *App) planFile(t tile) (path string, exists bool) {
	if t.sess == nil || t.sess.Agent != "claude" {
		return "", false
	}
	slug := a.convs[t.sess.ID].Info.Plan
	if !validSlug(slug) {
		return "", false
	}
	paths := planPaths(t.sess.SessionsDir, t.sess.Cwd, slug)
	for _, p := range paths {
		if isFile(p) {
			return p, true
		}
	}
	return paths[0], false // the first place Claude Code would write it
}

// hasPlan reports whether m has something to show for the tile: a plan, or a session in plan mode
// whose plan is still to be written.
func (a *App) hasPlan(t tile) bool {
	path, exists := a.planFile(t)
	return exists || (path != "" && a.convs[t.sess.ID].Info.Mode == "plan")
}

// openPlan shows the selected session's plan. A session in plan mode that has not written it yet gets
// the viewer anyway, waiting: the plan shows up in it as Claude writes it.
func (a *App) openPlan() {
	t, ok := a.selected()
	if !ok || t.sess == nil || t.sess.Agent != "claude" {
		a.say("m shows the plan of a Claude Code session")
		return
	}
	if slug := a.convs[t.sess.ID].Info.Plan; slug != "" && !validSlug(slug) {
		a.say("not opening the plan: its name in the transcript is not a plan name")
		return
	}
	path, exists := a.planFile(t)
	if path == "" || (!exists && !a.hasPlan(t)) {
		a.say("no plan yet: " + t.name() + " has not written one · m opens it once plan mode starts")
		return
	}
	a.picker = nil
	a.doc = &docView{path: path, title: "plan · " + t.name(), target: t}
}

// planFresh is how recent a plan seen for the first time must be to count as just written.
const planFresh = 10 * time.Second

// notePlan tells the person typing into a pane that its agent wrote or changed its plan: m, the key that
// shows it, goes to the agent while they type.
func (a *App) notePlan(now time.Time) {
	t, ok := a.selected()
	if !ok || a.mode != insertMode || t.pane == nil {
		return
	}
	path, exists := a.planFile(t)
	if !exists {
		return
	}
	fi, err := os.Stat(path)
	if err != nil {
		return
	}
	if a.planSeen == nil {
		a.planSeen = map[string]time.Time{}
	}
	last, known := a.planSeen[path]
	a.planSeen[path] = fi.ModTime()
	if (known && fi.ModTime().After(last)) || (!known && now.Sub(fi.ModTime()) < planFresh) {
		a.say("the plan changed · ctrl-q then m reads it, live, and r sends feedback")
	}
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// load reads the file again when it changed since the last frame, and lays it out again when it did,
// the width did, or the person switched a Markdown file between rendered and source.
func (d *docView) load(w int) {
	fi, err := os.Stat(d.path)
	if err != nil {
		d.missing = true
		return
	}
	d.missing, d.notFile = false, !fi.Mode().IsRegular()
	if d.notFile {
		return
	}
	changed := d.lines == nil || fi.Size() != d.size || !fi.ModTime().Equal(d.mtime)
	if changed {
		b, err := readHead(d.path, docReadMax)
		if err != nil {
			d.missing = true
			return
		}
		if d.lines != nil {
			d.updated = time.Now()
		}
		d.seen = true
		d.read(b, fi.Size() > int64(len(b)))
		d.size, d.mtime = fi.Size(), fi.ModTime()
	}
	if changed || w != d.w || d.raw != d.laidRaw {
		d.layout(w)
	}
}

// readHead reads at most n bytes of a file.
func readHead(path string, n int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, n))
}

// read takes in the file's bytes. The text comes from wherever the file came from, an agent or the
// internet, so every control character, escape sequences included, is taken out before it is shown.
func (d *docView) read(b []byte, truncated bool) {
	d.truncated = truncated
	d.code, d.bin, d.src, d.lang = nil, nil, "", ""
	switch {
	case isBinary(b):
		d.kind, d.bin = docBinary, b[:min(len(b), hexMax)]
	case isMarkdown(d.path):
		d.kind, d.src = docMarkdown, string(b)
		d.code = highlight(cleanCode(d.src), lexerNamed("markdown"))
	default:
		d.kind, d.src = docCode, cleanCode(string(b))
		l := lexerFor(d.path, d.src)
		if l != nil {
			d.lang = l.Config().Name
		}
		d.code = highlight(d.src, l)
	}
}

func (d *docView) layout(w int) {
	d.w, d.laidRaw, d.heads = w, d.raw, nil
	switch {
	case d.kind == docMarkdown && !d.raw:
		d.lines, d.heads = renderMarkdown(d.src, docTextWidth(w))
	case d.kind == docBinary:
		d.lines = hexDump(d.bin, w)
	default:
		d.lines = codeLayout(d.code, w, true, cBg)
	}
	if d.lines == nil {
		d.lines = []string{} // laid out, and empty
	}
}

// isBinary reports whether b looks like something other than text: a NUL byte, or text that is not
// UTF-8, near its start.
func isBinary(b []byte) bool {
	head := b[:min(len(b), 8000)]
	if bytes.IndexByte(head, 0) >= 0 {
		return true
	}
	for len(head) > 0 {
		r, n := utf8.DecodeRune(head)
		if r == utf8.RuneError && n == 1 && len(head) >= utf8.UTFMax {
			return true // a cut at the end of head may split a character; that is not an error
		}
		head = head[n:]
	}
	return false
}

// cleanCode is cleanText for source code: tabs stay, to be expanded to the next tab stop.
func cleanCode(s string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case c == '\n', c == '\t':
			return c
		case c < 0x20, c == 0x7f, c >= 0x80 && c <= 0x9f:
			return -1
		}
		return c
	}, strings.ReplaceAll(s, "\r\n", "\n"))
}

// hexDump lays out bytes as a hex editor does: offset, sixteen bytes in hex, and the printable ones.
func hexDump(b []byte, w int) []string {
	const hexdigits = "0123456789abcdef"
	out := make([]string, 0, len(b)/16+1)
	for off := 0; off < len(b); off += 16 {
		row := b[off:min(len(b), off+16)]
		var hx, txt strings.Builder
		for i := 0; i < 16; i++ {
			if i == 8 {
				hx.WriteByte(' ')
			}
			if i < len(row) {
				hx.WriteByte(hexdigits[row[i]>>4])
				hx.WriteByte(hexdigits[row[i]&15])
				hx.WriteByte(' ')
				if row[i] >= 0x20 && row[i] < 0x7f {
					txt.WriteByte(row[i])
				} else {
					txt.WriteByte('.')
				}
			} else {
				hx.WriteString("   ")
			}
		}
		line := paint(cFaint, cBg, fmt.Sprintf("%08x  ", off)) + paint(cInk, cBg, hx.String()) +
			paint(cLine, cBg, "│") + paint(cSoft, cBg, txt.String()) + paint(cLine, cBg, "│")
		out = append(out, pad(line, w, cBg))
	}
	return out
}

// docTextWidth is the width of rendered Markdown in w cells: no wider than reads well.
const docMaxText = 100

func docTextWidth(w int) int { return max(8, min(docMaxText, w)) }

// docBody draws the viewer in a w×h body: a title row, then the document.
func (a *App) docBody(w, h int) []string {
	d := a.doc
	d.load(w - 4)
	rows := max(1, h-2)
	d.bodyRows = rows
	d.scroll = max(0, min(d.scroll, len(d.lines)-rows))

	// The path goes last: it is the long part, and the one a narrow window can lose.
	var info string
	if !d.updated.IsZero() {
		info += "updated " + d.updated.Format("15:04:05") + "  ·  "
	}
	if n := len(d.lines); n > rows {
		info += itoa(100*min(n, d.scroll+rows)/n) + "%  ·  "
	}
	if kind := d.kindLabel(); kind != "" {
		info += kind + "  ·  "
	}
	info += tilde(d.path)
	title := paint(cInk, cBg, " ") + paintBold(cGoldHi, cBg, strings.ToUpper(d.title)) + paint(cFaint, cBg, "  "+info)
	out := []string{pad(title, w, cBg), pad(paint(cLine, cBg, " "+strings.Repeat("─", max(0, w-2))), w, cBg)}

	margin := paint(cInk, cBg, "  ")
	what := "the file"
	if d.target.key != "" {
		what = "the plan"
	}
	switch {
	case d.missing && !d.seen && d.target.key != "":
		out = append(out, pad(margin+paint(cMuted, cBg, "waiting for the plan · it shows up here as Claude writes it"), w, cBg))
	case d.missing && !d.seen:
		out = append(out, pad(margin+paint(cStuck, cBg, "no such file: "+tilde(d.path)), w, cBg))
	case d.missing:
		out = append(out, pad(margin+paint(cStuck, cBg, "the file is gone: "+tilde(d.path)), w, cBg))
	case d.notFile:
		out = append(out, pad(margin+paint(cStuck, cBg, "not a file: "+tilde(d.path)), w, cBg))
	case len(d.lines) == 0:
		out = append(out, pad(margin+paint(cMuted, cBg, what+" is empty"), w, cBg))
	}
	for i := d.scroll; i < len(d.lines) && len(out) < h; i++ {
		out = append(out, pad(margin+d.lines[i], w, cBg))
	}
	return out
}

// kindLabel says what the viewer shows the file as, and whether only its beginning is shown.
func (d *docView) kindLabel() string {
	var s string
	switch {
	case d.missing || d.notFile || d.lines == nil:
		return ""
	case d.kind == docBinary:
		s = "binary · " + byteSize(d.size)
		if d.size > int64(len(d.bin)) {
			s += " · first " + byteSize(int64(len(d.bin)))
		}
		return s
	case d.kind == docMarkdown && d.raw:
		s = "Markdown source"
	case d.kind == docMarkdown:
		s = ""
	case d.lang != "":
		s = d.lang
	default:
		s = "text"
	}
	if d.truncated {
		if s != "" {
			s += " · "
		}
		s += "first " + byteSize(docReadMax) + " of " + byteSize(d.size)
	}
	return s
}

// byteSize writes n bytes the short way: 812 B, 4.2 KB, 12 MB.
func byteSize(n int64) string {
	switch {
	case n < 1<<10:
		return itoa(int(n)) + " B"
	case n < 10<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	case n < 1<<20:
		return itoa(int(n>>10)) + " KB"
	case n < 10<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return itoa(int(n>>20)) + " MB"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// docKey handles a key while the viewer is open.
func (a *App) docKey(k key) {
	d := a.doc
	page := max(1, d.bodyRows-2)
	switch {
	case k.code == keyEsc, k.isRune("q"), k.isRune("m") && d.target.key != "":
		a.doc = nil // back to the file list, when the file came from it
	case k.isCtrl("c"):
		a.quit = true
	case k.code == keyDown, k.isRune("j"), k.code == keyEnter:
		d.scroll++
	case k.code == keyUp, k.isRune("k"):
		d.scroll--
	case k.code == keyPgDown, k.isRune(" "), k.isCtrl("d"), k.isRune("f"):
		d.scroll += page
	case k.code == keyPgUp, k.isRune("b"), k.isCtrl("u"):
		d.scroll -= page
	case k.code == keyHome, k.isRune("g"):
		d.scroll = 0
	case k.code == keyEnd, k.isRune("G"):
		d.scroll = len(d.lines)
	case k.isRune("]"):
		for _, h := range d.heads {
			if h > d.scroll {
				d.scroll = h
				break
			}
		}
	case k.isRune("["):
		prev := 0
		for _, h := range d.heads {
			if h >= d.scroll {
				break
			}
			prev = h
		}
		d.scroll = prev
	case k.isRune("r") && d.target.key != "":
		a.promptFeedback()
	case k.isRune("s") && d.kind == docMarkdown:
		d.raw = !d.raw
		d.scroll = 0
	case k.isRune("f"):
		a.doc = nil
		if a.picker == nil {
			a.openPicker()
		}
	case k.isRune("?"):
		a.help = true
	}
	d.scroll = max(0, min(d.scroll, len(d.lines)-1))
}

// promptFeedback asks for feedback on the open document, for its session.
func (a *App) promptFeedback() {
	t := a.doc.target
	if i := a.index(t.key); i >= 0 {
		t = a.tiles[i] // the session as it is now: its pane or socket may have changed
	}
	if !(t.livePane() && a.mc != nil) && !t.canReply() {
		a.say("feedback needs a Claude Code session in a pane or with a messaging socket; " + t.name() + " has neither")
		return
	}
	a.openPrompt(&prompt{kind: promptFeedback, target: t, label: "feedback on the plan"})
}

// feedbackGap is the pause between the keystrokes that answer the approval menu: Claude Code has to
// draw the feedback field before text typed into it lands there.
var feedbackGap = 300 * time.Millisecond

// menuChoice matches the approval menu's option for feedback, "❯ 3. Tell Claude what to change".
var menuChoice = regexp.MustCompile(`(\d+)\.\s+Tell Claude what to change`)

// sendFeedback delivers feedback on the open plan to its session. Claude Code holds a message from
// another session whose permission mode differs from its own, so in a pane the feedback is typed,
// as the person would: on the plan's approval menu, into its "Tell Claude what to change" field, and
// otherwise as the next message. A session in a terminal tab gets it through its messaging socket.
func (a *App) sendFeedback(t tile, path, text string) {
	if !t.livePane() || a.mc == nil {
		a.sendReply(t, feedbackMessage(path, text))
		return
	}
	var steps []mux.Msg
	id := t.pane.ID
	if choice := approvalChoice(a.mc.Screen(id)); choice != "" {
		steps = append(steps, mux.Msg{Op: mux.OpInput, ID: id, Data: []byte(choice)},
			mux.Msg{Op: mux.OpPaste, ID: id, Data: []byte(text)})
	} else {
		steps = append(steps, mux.Msg{Op: mux.OpPaste, ID: id, Data: []byte(feedbackMessage(path, text))})
	}
	steps = append(steps, mux.Msg{Op: mux.OpInput, ID: id, Data: []byte("\r")})
	delete(a.scrollBack, id)
	mc, name, gap := a.mc, t.name(), feedbackGap
	a.goSafe(func() {
		for i, m := range steps {
			if i > 0 {
				time.Sleep(gap)
			}
			if err := mc.Send(m); err != nil {
				a.post(event{kind: evFlash, msg: "feedback failed: " + err.Error()})
				return
			}
		}
		a.post(event{kind: evFlash, msg: "feedback typed into " + name})
	})
}

// approvalChoice is the number to press for "Tell Claude what to change" when the plan's approval menu
// is on the pane's screen, or "".
func approvalChoice(scr *mux.Screen) string {
	if scr == nil {
		return ""
	}
	for _, l := range scr.Lines {
		if m := menuChoice.FindStringSubmatch(ansi.Strip(l)); m != nil {
			return m[1]
		}
	}
	return ""
}

// feedbackMessage is what the session receives: the feedback, saying which document it is about.
func feedbackMessage(path, text string) string {
	return "Feedback on your plan (" + tilde(path) + "):\n\n" + text
}

func (a *App) docFooterKeys(key func(k, d string) string) string {
	d := a.doc
	out := key("j k", "scroll") + key("space b", "page")
	if len(d.heads) > 0 {
		out += key("[ ]", "section")
	}
	out += key("g G", "top/end")
	if d.kind == docMarkdown {
		if d.raw {
			out += key("s", "rendered")
		} else {
			out += key("s", "source")
		}
	}
	if d.target.key != "" {
		out += key("r", "feedback")
	}
	if a.picker != nil {
		return out + key("esc", "back to files")
	}
	return out + key("f", "files") + key("esc", "close")
}
