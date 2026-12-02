package suggest

import (
	"net/url"
	"runtime"
	"strings"
	"testing"
)

func TestURLPrefillsTheIssue(t *testing.T) {
	u, err := url.Parse(URL("  Let me pin a pane\nso it stays on the left  ", "v0.3.0"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if got := q.Get("title"); got != "Let me pin a pane" {
		t.Errorf("title = %q", got)
	}
	body := q.Get("body")
	if !strings.HasPrefix(body, "Let me pin a pane\nso it stays on the left\n") || !strings.Contains(body, "cockpit v0.3.0 · "+runtime.GOOS) {
		t.Errorf("body = %q", body)
	}
	if q.Get("template") != "suggestion.md" || !strings.HasPrefix(u.String(), NewIssue+"?") {
		t.Errorf("url = %s", u)
	}
}

func TestLongTitlesAreCut(t *testing.T) {
	u, _ := url.Parse(URL(strings.Repeat("é", 200), "dev"))
	title := []rune(u.Query().Get("title"))
	if len(title) != maxTitle || title[len(title)-1] != '…' {
		t.Errorf("title has %d runes: %q", len(title), string(title))
	}
}
