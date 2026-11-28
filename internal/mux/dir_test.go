package mux

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCacheDirOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COCKPIT_CACHE_DIR", dir)
	if Dir() != dir || SocketPath() != filepath.Join(dir, "mux.sock") {
		t.Fatalf("Dir %q, SocketPath %q", Dir(), SocketPath())
	}
	long := filepath.Join(dir, strings.Repeat("x", 120))
	t.Setenv("COCKPIT_CACHE_DIR", long)
	if SocketPath() != filepath.Join(long, "mux.sock") {
		t.Fatalf("a long override fell back to the shared folder: %q", SocketPath())
	}
}
