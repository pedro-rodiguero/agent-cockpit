package main

import (
	"bytes"
	"os"
	"testing"

	"github.com/pedro-rodiguero/agent-cockpit/internal/winres"
)

// The .syso files are generated from the icon and kept in the repository; this fails while they
// disagree, until go generate runs again.
func TestWindowsResourcesMatchTheIcon(t *testing.T) {
	ico, err := os.ReadFile("../../packaging/windows/cockpit.ico")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		want, err := winres.Object(ico, arch)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(winres.SysoName(arch))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s is out of date: run go generate in cmd/cockpit", winres.SysoName(arch))
		}
	}
}
