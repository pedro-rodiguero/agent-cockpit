package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedro-rodiguero/agent-cockpit/internal/mux"
)

func TestViewOpensTheFileWhileNavigating(t *testing.T) {
	a, dir := fileApp(t)
	a.help = true
	a.handle(event{kind: evView, paths: []string{filepath.Join(dir, "README.md")}})
	if a.doc == nil || a.doc.path != filepath.Join(dir, "README.md") {
		t.Fatalf("cockpit view did not open the file: doc %+v, footer %q", a.doc, a.flash.text)
	}
	if a.help || a.picker != nil {
		t.Fatalf("the file is covered: help %v, picker %v", a.help, a.picker != nil)
	}
	if s := screenText(a); !strings.Contains(s, "Hello") {
		t.Fatalf("screen:\n%s", s)
	}
	a.onKeys([]key{{code: keyEsc}})
	if a.doc != nil || a.picker != nil {
		t.Fatal("esc on a single file should go back to the sessions")
	}
}

func TestViewWhileTypingWaitsForF(t *testing.T) {
	a, fs := appWithPane()
	_, dir := fileApp(t)
	readme := filepath.Join(dir, "README.md")
	press(a, "\r", "ab")
	a.handle(event{kind: evView, paths: []string{readme}})
	if a.doc != nil || a.mode != insertMode {
		t.Fatalf("the viewer took the keyboard from a pane being typed into: doc %v, mode %v", a.doc != nil, a.mode)
	}
	if !strings.Contains(a.flash.text, "README.md") || !strings.Contains(a.flash.text, "ctrl-q then f") {
		t.Fatalf("footer %q, want the file and how to open it", a.flash.text)
	}
	press(a, "c")
	press(a, "\x11")
	if in := fs.ops(mux.OpInput); len(in) == 0 || string(in[len(in)-1].Data) != "c" {
		t.Fatalf("typing was disturbed: %+v", in)
	}
	press(a, "f")
	if a.doc == nil || a.doc.path != readme || a.picker != nil {
		t.Fatalf("f did not open the offered file: doc %+v, picker %v", a.doc, a.picker != nil)
	}
	a.onKeys([]key{{code: keyEsc}})
	press(a, "f")
	if a.doc != nil || a.picker == nil {
		t.Fatal("an offer is shown once: the next f lists the folder's files")
	}
}

func TestViewOfSeveralFilesListsThemInTheOrderGiven(t *testing.T) {
	a, dir := fileApp(t)
	plan, readme := filepath.Join(dir, "notes", "deep", "plan-b.txt"), filepath.Join(dir, "README.md")
	a.handle(event{kind: evView, paths: []string{plan, readme}})
	p := a.picker
	if a.doc != nil || p == nil || len(p.files) != 2 {
		t.Fatalf("want a list of the two files: doc %v, picker %+v", a.doc != nil, p)
	}
	if p.root != dir || p.files[p.matches[0].i].rel != "notes/deep/plan-b.txt" || p.files[p.matches[1].i].rel != "README.md" {
		t.Fatalf("root %q, files %+v, matches %+v", p.root, p.files, p.matches)
	}
	press(a, "\r")
	if a.doc == nil || a.doc.path != plan {
		t.Fatalf("⏎ opened %+v, want the first file", a.doc)
	}
	a.onKeys([]key{{code: keyEsc}})
	if a.doc != nil || a.picker != p {
		t.Fatal("esc should go back to the list of offered files")
	}
	press(a, "readme", "\r")
	if a.doc == nil || a.doc.path != readme {
		t.Fatalf("searching the list opened %+v", a.doc)
	}
}

func TestViewOfAFolderListsIt(t *testing.T) {
	a, dir := fileApp(t)
	a.handle(event{kind: evView, paths: []string{filepath.Join(dir, "internal")}})
	if a.picker == nil || a.picker.root != filepath.Join(dir, "internal") || len(a.picker.files) != 2 {
		t.Fatalf("picker %+v", a.picker)
	}
}

func TestViewRefusesPathsItCannotTrust(t *testing.T) {
	a, dir := fileApp(t)
	long := "/" + strings.Repeat("a", offerMaxPath)
	a.handle(event{kind: evView, paths: []string{"README.md", "../x", dir + "/a\x1b[31mb.md", dir + "/a\nb.md", long, ""}})
	if a.doc != nil || a.picker != nil || a.offered.paths != nil {
		t.Fatalf("a path that is relative, too long or holds control characters was accepted: %+v %+v", a.doc, a.picker)
	}
	many := make([]string, 0, offerMaxFiles+20)
	for i := 0; i < offerMaxFiles+20; i++ {
		many = append(many, filepath.Join(dir, "f"+itoa(i)+".md"))
	}
	many = append(many, many[0])
	a.handle(event{kind: evView, paths: many})
	if a.picker == nil || len(a.picker.files) != offerMaxFiles {
		t.Fatalf("listed %d files, want the first %d", len(a.picker.files), offerMaxFiles)
	}
}

func TestAnOfferNobodyOpenedExpires(t *testing.T) {
	a, _ := appWithPane()
	_, dir := fileApp(t)
	press(a, "\r")
	a.handle(event{kind: evView, paths: []string{filepath.Join(dir, "README.md")}})
	a.offered.at = time.Now().Add(-offerFresh - time.Second)
	press(a, "\x11", "f")
	if a.doc != nil || a.picker == nil {
		t.Fatal("f opened a file offered long ago instead of the file list")
	}
}
