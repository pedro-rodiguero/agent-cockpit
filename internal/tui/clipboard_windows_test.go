package tui

import "testing"

func TestWindowsClipboardRoundTrip(t *testing.T) {
	want := "cockpit ✓ paste\r\nsecond line"
	if err := nativeClipboard(want); err != nil {
		t.Fatal(err)
	}
	got, err := readClipboard()
	if err != nil || got != want {
		t.Fatalf("read %q, %v", got, err)
	}
}
