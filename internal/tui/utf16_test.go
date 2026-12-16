package tui

import "testing"

func TestAppendUTF16KeepsCtrlZ(t *testing.T) {
	var pending uint16
	got := string(appendUTF16(nil, &pending, []uint16{'a', 0x1A, 'b'}))
	if got != "a\x1ab" {
		t.Fatalf("got %q", got)
	}
}

func TestAppendUTF16JoinsSurrogatesAcrossReads(t *testing.T) {
	var pending uint16
	var out []byte
	out = appendUTF16(out, &pending, []uint16{'x', 0xD83D}) // 😀 is D83D DE00
	if string(out) != "x" || pending == 0 {
		t.Fatalf("first read %q pending %x", out, pending)
	}
	out = appendUTF16(out, &pending, []uint16{0xDE00, 'é'})
	if string(out) != "x😀é" || pending != 0 {
		t.Fatalf("got %q pending %x", out, pending)
	}
}

func TestAppendUTF16LoneHalves(t *testing.T) {
	var pending uint16
	got := string(appendUTF16(nil, &pending, []uint16{0xDE00, 0xD83D, 'a'}))
	if got != "��a" || pending != 0 {
		t.Fatalf("got %q pending %x", got, pending)
	}
}
