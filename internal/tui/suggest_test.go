package tui

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSuggestionOpensAGitHubIssue(t *testing.T) {
	opened := make(chan string, 1)
	openURL = func(u string) error { opened <- u; return nil }
	t.Cleanup(func() { openURL = defaultOpenURL })
	a, _ := appWithPane()
	a.opts.Version = "v9.9.9"
	press(a, "S")
	if a.prompt == nil || a.prompt.kind != promptSuggest {
		t.Fatalf("S did not ask for a suggestion: %+v", a.prompt)
	}
	press(a, "stack panes\x1b\r", "please", "\r")
	select {
	case got := <-opened:
		u, err := url.Parse(got)
		if err != nil {
			t.Fatal(err)
		}
		if q := u.Query(); q.Get("title") != "stack panes" || !strings.HasPrefix(q.Get("body"), "stack panes\nplease") || !strings.Contains(q.Get("body"), "v9.9.9") {
			t.Fatalf("issue %v", q)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nothing opened")
	}
	if a.prompt != nil {
		t.Fatal("the prompt stayed open")
	}
}

func TestSuggestionWithoutABrowserCopiesTheLink(t *testing.T) {
	openURL = func(string) error { return fmt.Errorf("no browser") }
	copied := make(chan string, 1)
	clipboard = func(s string) error { copied <- s; return nil }
	t.Cleanup(func() { openURL, clipboard = defaultOpenURL, copyToClipboard })
	a, _ := appWithPane()
	press(a, "S", "idea", "\r")
	select {
	case got := <-copied:
		if !strings.Contains(got, "github.com") {
			t.Fatalf("copied %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the link was not copied")
	}
}
