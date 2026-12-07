package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestViewPathsAreMadeAbsoluteAndMustExist(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plan.md"), []byte("# Plan\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	here, err := os.Getwd() // the temporary folder as the system names it, links resolved
	if err != nil {
		t.Fatal(err)
	}

	got, err := viewPaths([]string{"plan.md", "."})
	if err != nil || len(got) != 2 || got[0] != filepath.Join(here, "plan.md") || got[1] != here {
		t.Fatalf("got %q %v, want the file and the folder as absolute paths", got, err)
	}
	if _, err := viewPaths([]string{"plan.md", "plam.md"}); err == nil || !strings.Contains(err.Error(), "plam.md") {
		t.Fatalf("a mistyped path was accepted: %v", err)
	}
	if _, err := viewPaths(nil); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("no file given: %v", err)
	}
}
