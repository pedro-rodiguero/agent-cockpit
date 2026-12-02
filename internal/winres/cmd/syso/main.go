// Command syso writes cmd/cockpit's Windows resources, one .syso per architecture. Run by go generate
// in cmd/cockpit whenever packaging/windows/cockpit.ico changes; a test fails while they disagree.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/pedro-rodiguero/agent-cockpit/internal/winres"
)

func main() {
	ico := flag.String("ico", "", "the .ico file")
	flag.Parse()
	data, err := os.ReadFile(*ico)
	if err != nil {
		fail(err)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		obj, err := winres.Object(data, arch)
		if err != nil {
			fail(err)
		}
		if err := os.WriteFile(winres.SysoName(arch), obj, 0o644); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "syso:", err)
	os.Exit(1)
}
