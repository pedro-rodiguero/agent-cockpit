package source

import (
	"encoding/json"
	"os"
	"time"

	"github.com/pedro-rodiguero/agent-cockpit/internal/model"
)

// SharedFor is how long a snapshot a dashboard left behind stands in for a collection pass of one's own.
// A dashboard collects every two seconds and a pass can wait on a slow source, so anything older means
// the dashboard is gone, stuck, or collecting more rarely than the reader wants.
const SharedFor = 5 * time.Second

// ShareSnapshot writes snap to path for LoadShared to find. The dashboard does it after every pass, so
// the menu bar app's `cockpit json`, run every few seconds, has nothing to collect while a dashboard is
// open: each pass reads the process table and the end of every transcript, and doing that twice over
// kept a tenth of a core busy for as long as the app ran.
func ShareSnapshot(path string, snap model.Snapshot) error {
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// LoadShared returns the snapshot at path when it was taken less than SharedFor before now.
func LoadShared(path string, now time.Time) (model.Snapshot, bool) {
	var snap model.Snapshot
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &snap) != nil {
		return model.Snapshot{}, false
	}
	if age := now.Sub(snap.At); age < 0 || age >= SharedFor {
		return model.Snapshot{}, false
	}
	return snap, true
}
