package main

import (
	"testing"

	"github.com/pedro-rodiguero/agent-cockpit/internal/winres"
)

// The test binary links the package's .syso like cockpit.exe does, so the icon must load from it.
func TestTheExecutableCarriesItsIcon(t *testing.T) {
	icon, err := loadAppIcon(48)
	if err != nil || icon == 0 {
		t.Fatalf("icon %d from resource %d: %v", icon, winres.IconID, err)
	}
}
