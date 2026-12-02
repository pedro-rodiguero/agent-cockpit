package source

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/pedro-rodiguero/agent-cockpit/internal/model"
)

func TestLoadSharedTakesOnlyAFreshSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache", "snapshot.json")
	at := time.Now()
	if _, ok := LoadShared(path, at); ok {
		t.Fatal("a snapshot was read where none was written")
	}
	snap := model.Snapshot{At: at, Sessions: []model.Session{{ID: "claude:1", State: model.Busy}}, Errors: map[string]string{"reviews": "offline"}}
	if err := ShareSnapshot(path, snap); err != nil {
		t.Fatal(err)
	}
	got, ok := LoadShared(path, at.Add(SharedFor-time.Second))
	if !ok || len(got.Sessions) != 1 || got.Sessions[0].ID != "claude:1" || got.Errors["reviews"] != "offline" || !got.At.Equal(at) {
		t.Fatalf("fresh snapshot: %+v, %v", got, ok)
	}
	if _, ok := LoadShared(path, at.Add(SharedFor)); ok {
		t.Error("a snapshot as old as SharedFor was taken: its dashboard may be gone")
	}
	if _, ok := LoadShared(path, at.Add(-time.Second)); ok {
		t.Error("a snapshot from the future was taken")
	}
}
