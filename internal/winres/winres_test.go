package winres

import (
	"encoding/binary"
	"testing"
)

// icoOf builds an .ico file holding images of the given sizes, each image a run of one byte.
func icoOf(sizes ...int) []byte {
	head := []byte{0, 0, 1, 0, byte(len(sizes)), 0}
	off := 6 + 16*len(sizes)
	var dir, body []byte
	for i, n := range sizes {
		e := make([]byte, 16)
		e[0], e[1] = byte(16*(i+1)), byte(16*(i+1))
		binary.LittleEndian.PutUint16(e[4:], 1)
		binary.LittleEndian.PutUint16(e[6:], 32)
		binary.LittleEndian.PutUint32(e[8:], uint32(n))
		binary.LittleEndian.PutUint32(e[12:], uint32(off+len(body)))
		dir = append(dir, e...)
		for range n {
			body = append(body, byte(i+1))
		}
	}
	return append(append(head, dir...), body...)
}

func TestSplitIconNumbersTheImages(t *testing.T) {
	images, group, err := splitIcon(icoOf(5, 3))
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 2 || len(images[0]) != 5 || images[1][0] != 2 {
		t.Fatalf("images %v", images)
	}
	if len(group) != 6+14*2 || binary.LittleEndian.Uint16(group[6+12:]) != 1 || binary.LittleEndian.Uint16(group[6+14+12:]) != 2 {
		t.Fatalf("group % x", group)
	}
	if binary.LittleEndian.Uint32(group[6+8:]) != 5 {
		t.Fatal("the group should keep each image's size")
	}
}

func TestObjectRejects(t *testing.T) {
	if _, err := Object(icoOf(4), "mips"); err == nil {
		t.Fatal("an architecture with no COFF machine")
	}
	if _, err := Object([]byte("PNG"), "amd64"); err == nil {
		t.Fatal("not an .ico")
	}
	bad := icoOf(4)
	binary.LittleEndian.PutUint32(bad[6+8:], 1000)
	if _, err := Object(bad, "amd64"); err == nil {
		t.Fatal("an image past the end of the file")
	}
}

// The object is read back as the linker reads it: the section's raw data, one relocation per data
// entry, each pointing at an entry whose offset holds that resource's bytes.
func TestObjectLayout(t *testing.T) {
	ico := icoOf(7, 9)
	obj, err := Object(ico, "arm64")
	if err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	if le.Uint16(obj) != 0xaa64 || le.Uint16(obj[2:]) != 1 || string(obj[20:25]) != ".rsrc" {
		t.Fatalf("header % x", obj[:28])
	}
	size, raw, relAt, nrel := le.Uint32(obj[36:]), le.Uint32(obj[40:]), le.Uint32(obj[44:]), le.Uint16(obj[52:])
	sec := obj[raw : raw+size]
	if nrel != 3 { // two icons and their group
		t.Fatalf("%d relocations", nrel)
	}
	var sizes []uint32
	for i := range uint32(nrel) {
		r := obj[relAt+10*i:]
		if le.Uint16(r[8:]) != 2 {
			t.Fatalf("relocation type %d", le.Uint16(r[8:]))
		}
		e := sec[le.Uint32(r):]
		at, n := le.Uint32(e), le.Uint32(e[4:])
		if i < 2 && sec[at] != byte(i+1) {
			t.Fatalf("icon %d's data starts with %d", i+1, sec[at])
		}
		sizes = append(sizes, n)
	}
	if sizes[0] != 7 || sizes[1] != 9 || sizes[2] != 6+14*2 {
		t.Fatalf("sizes %v", sizes)
	}
}
