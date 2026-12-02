// Package suggest turns a suggestion typed in cockpit into a GitHub issue, opened prefilled in the
// browser so the person reads it and sends it with their own account.
package suggest

import (
	"net/url"
	"runtime"
	"strings"
)

// NewIssue is where the project's issues are filed.
const NewIssue = "https://github.com/pedro-rodiguero/agent-cockpit/issues/new"

// maxTitle keeps the issue title to a line; the full text always goes in the body.
const maxTitle = 80

// URL is the new-issue page with text as the suggestion and the version and system below. The issue
// template gives it the suggestion label: GitHub ignores a labels parameter from people who cannot triage.
func URL(text, version string) string {
	text = strings.TrimSpace(text)
	title, _, _ := strings.Cut(text, "\n")
	if r := []rune(title); len(r) > maxTitle {
		title = strings.TrimSpace(string(r[:maxTitle-1])) + "…"
	}
	body := text + "\n\n---\ncockpit " + version + " · " + runtime.GOOS + "/" + runtime.GOARCH
	q := url.Values{"template": {"suggestion.md"}, "title": {title}, "body": {body}}
	return NewIssue + "?" + q.Encode()
}
