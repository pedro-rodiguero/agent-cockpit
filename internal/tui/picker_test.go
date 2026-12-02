package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/pedro-rodiguero/agent-cockpit/internal/model"
)

// fileApp is a list with one session working in a folder holding a few files.
func fileApp(t *testing.T) (*App, string) {
	dir := t.TempDir()
	files := map[string]string{
		"README.md":             "# Hello\n\nSome *text*.\n\n```go\nfunc main() {}\n```\n",
		"internal/tui/app.go":   "package tui\n\n// App is it.\nfunc New() string {\n\treturn \"x\"\n}\n",
		"internal/tui/view.go":  "package tui\n",
		"node_modules/x/a.js":   "skipped",
		"logo.bin":              "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR",
		"notes/deep/plan-b.txt": "plain words",
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-time.Hour)
	for name := range files {
		_ = os.Chtimes(filepath.Join(dir, name), old, old)
	}
	_ = os.Chtimes(filepath.Join(dir, "internal/tui/view.go"), time.Now(), time.Now())

	a := newTestApp(listView, 120, 30)
	a.snap.Sessions = []model.Session{{ID: "s1", Agent: "claude", Name: "api", State: model.Idle, Cwd: dir}}
	a.rebuild()
	a.sel = "s1"
	return a, dir
}

func TestPickerListsTheSessionFolderNewestFirst(t *testing.T) {
	a, _ := fileApp(t)
	press(a, "f")
	if a.picker == nil {
		t.Fatalf("f did not open the file list: %q", a.flash.text)
	}
	p := a.picker
	if len(p.files) != 5 {
		t.Fatalf("listed %d files, want 5 (node_modules skipped): %+v", len(p.files), p.files)
	}
	if got := p.files[p.matches[0].i].rel; got != "internal/tui/view.go" {
		t.Fatalf("first file %q, want the one changed last", got)
	}
	if s := screenText(a); !strings.Contains(s, "OPEN FILE") || !strings.Contains(s, "internal/tui/view.go") {
		t.Fatalf("screen:\n%s", s)
	}
}

func TestPickerSearchesAndOpens(t *testing.T) {
	a, dir := fileApp(t)
	press(a, "f", "tuiapp")
	p := a.picker
	if len(p.matches) == 0 || p.files[p.matches[0].i].rel != "internal/tui/app.go" {
		t.Fatalf("matches for tuiapp: %+v", p.matches)
	}
	press(a, "\r")
	if a.doc == nil || a.doc.path != filepath.Join(dir, "internal/tui/app.go") {
		t.Fatalf("enter did not open the file: %+v", a.doc)
	}
	s := screenText(a)
	if !strings.Contains(s, "APP.GO") || !strings.Contains(s, "Go") || !strings.Contains(s, "1 │ package tui") ||
		!strings.Contains(s, "5 │     return \"x\"") {
		t.Fatalf("code view:\n%s", s)
	}
	// esc goes back to the list with the search kept, and esc again closes it.
	a.onKeys([]key{{code: keyEsc}})
	if a.doc != nil || a.picker == nil || string(a.picker.query) != "tuiapp" {
		t.Fatalf("esc from the file: doc %v picker %+v", a.doc, a.picker)
	}
	a.onKeys([]key{{code: keyEsc}})
	if a.picker != nil {
		t.Fatal("esc did not close the file list")
	}
}

func TestPickerKeysDoNotActOnCards(t *testing.T) {
	a, _ := fileApp(t)
	press(a, "f", "qx")
	if a.quit || a.picker == nil || string(a.picker.query) != "qx" {
		t.Fatalf("letters must go to the search: quit %v picker %+v", a.quit, a.picker)
	}
	press(a, "\x7f\x7f")
	if len(a.picker.query) != 0 {
		t.Fatalf("backspace left %q", string(a.picker.query))
	}
}

func TestPickerTypedPath(t *testing.T) {
	a, dir := fileApp(t)
	press(a, "f", "./notes")
	press(a, "\r")
	if a.picker == nil || a.picker.root != filepath.Join(dir, "notes") || len(a.picker.files) != 1 {
		t.Fatalf("a typed folder should be listed: %+v", a.picker)
	}
	press(a, filepath.Join(dir, "README.md"), "\r")
	if a.doc == nil || a.doc.kind != docMarkdown {
		t.Fatalf("a typed file should open: %+v", a.doc)
	}
	if s := screenText(a); !strings.Contains(s, "Hello") || strings.Contains(s, "# Hello") {
		t.Fatalf("Markdown should be rendered:\n%s", s)
	}
	press(a, "s")
	if s := screenText(a); !strings.Contains(s, "# Hello") {
		t.Fatalf("s should show the source:\n%s", s)
	}
}

func TestViewerShowsBinaryAsHex(t *testing.T) {
	a, dir := fileApp(t)
	a.doc = &docView{path: filepath.Join(dir, "logo.bin"), title: "logo.bin"}
	s := screenText(a)
	if !strings.Contains(s, "00000000  89 50 4e 47") || !strings.Contains(s, "│.PNG") || !strings.Contains(s, "binary") {
		t.Fatalf("hex view:\n%s", s)
	}
}

func TestViewerHasNoFeedbackOutsidePlans(t *testing.T) {
	a, dir := fileApp(t)
	a.doc = &docView{path: filepath.Join(dir, "notes/deep/plan-b.txt"), title: "plan-b.txt"}
	_ = screenText(a)
	press(a, "r")
	if a.prompt != nil {
		t.Fatal("r opened a feedback prompt for a file that is not a plan")
	}
	if s := screenText(a); !strings.Contains(s, "plain words") || strings.Contains(s, "feedback") {
		t.Fatalf("text view:\n%s", s)
	}
}

func TestHighlightColorsLikeAnEditor(t *testing.T) {
	useTheme(appearance{})
	lines := highlight("package main\n\nfunc main() {\n\tif x { return \"s\" } // done\n}\n", lexerFor("a.go", ""))
	color := func(line int, text string) rgb {
		for _, t := range lines[line] {
			if strings.TrimSpace(t.text) == text {
				return t.c
			}
		}
		t.Fatalf("no %q on line %d: %+v", text, line, lines[line])
		return rgb{}
	}
	for _, c := range []struct {
		line int
		text string
		want rgb
	}{
		{0, "package", darkPlus.control},
		{2, "func", darkPlus.keyword},
		{2, "main", darkPlus.function},
		{3, "if", darkPlus.control},
		{3, `"s"`, darkPlus.str},
		{3, "// done", darkPlus.comment},
	} {
		if got := color(c.line, c.text); got != c.want {
			t.Errorf("%q on line %d: %v, want %v", c.text, c.line, got, c.want)
		}
	}
	if !strings.HasPrefix(lines[3][0].text, "    ") {
		t.Errorf("the tab should be four spaces: %q", lines[3][0].text)
	}
}

func TestCodeViewStripsControlCharacters(t *testing.T) {
	src := "x := 1 \x1b]0;pwned\x07\x1b[2J\x9b31m\n"
	for _, l := range codeLayout(highlight(cleanCode(src), lexerFor("a.go", "")), 60, true, cBg) {
		for _, seq := range []string{"\x1b]", "\x07", "\x9b", "\x1b[2J"} {
			if strings.Contains(l, seq) {
				t.Fatalf("%q reached the output: %q", seq, l)
			}
		}
		if ansi.Strip(l) != strings.TrimRight(ansi.Strip(l), "\x1b") {
			t.Fatalf("stray escape: %q", l)
		}
	}
}

func TestCodeViewWrapsLongLines(t *testing.T) {
	lines := codeLayout(highlight(strings.Repeat("a", 50), nil), 30, true, cBg)
	if len(lines) != 2 {
		t.Fatalf("%d rows, want 2: %q", len(lines), mdPlain(lines))
	}
	if got := mdPlain(lines); !strings.HasPrefix(got[0], "1 │ a") || !strings.HasPrefix(got[1], "  │ a") {
		t.Fatalf("rows: %q", got)
	}
}

func TestFuzzyMatchPrefersTheFileName(t *testing.T) {
	_, _, ok := fuzzyMatch("internal/tui/app.go", "xyz")
	if ok {
		t.Fatal("xyz matched")
	}
	name, _, _ := fuzzyMatch("internal/tui/doc.go", "doc")
	folder, _, _ := fuzzyMatch("docs/architecture.md", "doc")
	if name <= folder {
		t.Fatalf("doc.go scored %d, docs/architecture.md %d", name, folder)
	}
}
