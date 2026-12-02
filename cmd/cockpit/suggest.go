package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pedro-rodiguero/agent-cockpit/internal/suggest"
	"github.com/pedro-rodiguero/agent-cockpit/internal/term"
)

// runSuggest opens a suggestion as a prefilled GitHub issue. The text comes from the arguments or,
// without any, is read from the terminal until an empty line (or from a pipe until its end).
func runSuggest(args []string) error {
	text := strings.Join(args, " ")
	if strings.TrimSpace(text) == "" {
		var err error
		if text, err = readSuggestion(os.Stdin, os.Stdout); err != nil {
			return err
		}
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("nothing to suggest")
	}
	link := suggest.URL(text, version)
	if err := term.Open(link); err != nil {
		fmt.Println("Open this link to send the suggestion:")
		fmt.Println(link)
		return nil
	}
	fmt.Println("The suggestion is open in your browser: send it from there. Thanks!")
	return nil
}

func readSuggestion(in io.Reader, out io.Writer) (string, error) {
	fmt.Fprintln(out, "Your suggestion for cockpit (an empty line ends it):")
	var lines []string
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		if sc.Text() == "" && len(lines) > 0 {
			break
		}
		lines = append(lines, sc.Text())
	}
	return strings.Join(lines, "\n"), sc.Err()
}
