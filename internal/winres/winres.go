// Package winres writes the Windows resources of cockpit.exe, its icon, as a COFF object (.syso) that
// the Go linker takes from the package directory: Explorer, the taskbar and the window then show the
// icon. It covers what cockpit needs and no more, so building for Windows needs no extra tool.
package winres

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
)

// Resource types and the language every resource is filed under (English, United States).
const (
	typeIcon      = 3
	typeGroupIcon = 14
	language      = 0x0409
)

// IconID is the ID of the icon group: the first group in the file is the program's icon, and the
// window code loads it by this ID.
const IconID = 1

// machines are the COFF machine types and the relocation that makes a data entry's offset an address
// relative to the image (ADDR32NB), for each GOARCH.
var machines = map[string]struct{ machine, reloc uint16 }{
	"386":   {0x14c, 7},
	"amd64": {0x8664, 3},
	"arm64": {0xaa64, 2},
}

// Object returns the .syso for goarch holding the icons of the .ico file ico as icon group IconID.
func Object(ico []byte, goarch string) ([]byte, error) {
	m, ok := machines[goarch]
	if !ok {
		return nil, fmt.Errorf("winres: no COFF machine for %s", goarch)
	}
	images, group, err := splitIcon(ico)
	if err != nil {
		return nil, err
	}
	res := map[uint32]map[uint32][]byte{typeIcon: {}, typeGroupIcon: {IconID: group}}
	for i, img := range images {
		res[typeIcon][uint32(i+1)] = img
	}
	return coff(m.machine, m.reloc, res), nil
}

// splitIcon reads an .ico file into its images and the group directory that lists them, which is the
// file's own directory with each image's file offset replaced by its resource ID.
func splitIcon(ico []byte) (images [][]byte, group []byte, err error) {
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		return nil, nil, errors.New("winres: not an .ico file")
	}
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	if n == 0 || len(ico) < 6+16*n {
		return nil, nil, errors.New("winres: .ico directory cut short")
	}
	var g bytes.Buffer
	g.Write(ico[:6])
	for i := range n {
		e := ico[6+16*i : 6+16*(i+1)]
		size, off := binary.LittleEndian.Uint32(e[8:]), binary.LittleEndian.Uint32(e[12:])
		if uint64(off)+uint64(size) > uint64(len(ico)) {
			return nil, nil, fmt.Errorf("winres: .ico image %d runs past the file", i)
		}
		images = append(images, ico[off:off+size])
		g.Write(e[:12])
		_ = binary.Write(&g, binary.LittleEndian, uint16(i+1))
	}
	return images, g.Bytes(), nil
}

// coff lays out the resource tree (type, then ID, then language) in a .rsrc section, with one
// relocation per data entry, as the linker expects of a resource object.
func coff(machine, reloc uint16, res map[uint32]map[uint32][]byte) []byte {
	types := sortedKeys(res)

	// Offsets within the section, in the order written: the directories, the data entries, the data.
	dirSize := func(n int) int { return 16 + 8*n }
	off := dirSize(len(types))
	typeDir := map[uint32]int{}
	for _, t := range types {
		typeDir[t] = off
		off += dirSize(len(res[t]))
	}
	langDir := map[[2]uint32]int{}
	for _, t := range types {
		for _, id := range sortedKeys(res[t]) {
			langDir[[2]uint32{t, id}] = off
			off += dirSize(1)
		}
	}
	entry := map[[2]uint32]int{}
	for _, t := range types {
		for _, id := range sortedKeys(res[t]) {
			entry[[2]uint32{t, id}] = off
			off += 16
		}
	}
	data := map[[2]uint32]int{}
	for _, t := range types {
		for _, id := range sortedKeys(res[t]) {
			off = align(off, 8)
			data[[2]uint32{t, id}] = off
			off += len(res[t][id])
		}
	}
	sectionSize := align(off, 8)

	sec := make([]byte, sectionSize)
	putDir := func(at, n int) {
		binary.LittleEndian.PutUint16(sec[at+14:], uint16(n)) // every entry is named by ID
	}
	putEntry := func(dir, i int, id uint32, target int, subdir bool) {
		at := dir + 16 + 8*i
		binary.LittleEndian.PutUint32(sec[at:], id)
		v := uint32(target)
		if subdir {
			v |= 0x80000000
		}
		binary.LittleEndian.PutUint32(sec[at+4:], v)
	}
	putDir(0, len(types))
	var relocs []uint32
	for i, t := range types {
		putEntry(0, i, t, typeDir[t], true)
		putDir(typeDir[t], len(res[t]))
		for j, id := range sortedKeys(res[t]) {
			k := [2]uint32{t, id}
			putEntry(typeDir[t], j, id, langDir[k], true)
			putDir(langDir[k], 1)
			putEntry(langDir[k], 0, language, entry[k], false)
			binary.LittleEndian.PutUint32(sec[entry[k]:], uint32(data[k])) // made an RVA by the relocation
			binary.LittleEndian.PutUint32(sec[entry[k]+4:], uint32(len(res[t][id])))
			relocs = append(relocs, uint32(entry[k]))
			copy(sec[data[k]:], res[t][id])
		}
	}

	const fileHeader, sectionHeader, relocSize, symbolSize = 20, 40, 10, 18
	rawAt := fileHeader + sectionHeader
	relocAt := rawAt + sectionSize
	symAt := relocAt + relocSize*len(relocs)

	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	w(machine)
	w(uint16(1))     // sections
	w(uint32(0))     // timestamp: none, so a build is reproducible
	w(uint32(symAt)) // symbol table
	w(uint32(1))     // symbols
	w(uint16(0))     // optional header
	w(uint16(0))     // characteristics
	b.WriteString(".rsrc\x00\x00\x00")
	w(uint32(0)) // virtual size
	w(uint32(0)) // virtual address
	w(uint32(sectionSize))
	w(uint32(rawAt))
	w(uint32(relocAt))
	w(uint32(0))           // line numbers
	w(uint16(len(relocs))) // relocations
	w(uint16(0))           // line numbers
	w(uint32(0x40000040))  // initialized data, readable
	b.Write(sec)
	for _, r := range relocs {
		w(r)
		w(uint32(0)) // the section's symbol
		w(reloc)
	}
	b.WriteString(".rsrc\x00\x00\x00")
	w(uint32(0)) // value
	w(int16(1))  // section
	w(uint16(0)) // type
	w(uint8(3))  // static
	w(uint8(0))  // auxiliary symbols
	w(uint32(4)) // string table: its own size only
	return b.Bytes()
}

func sortedKeys[V any](m map[uint32]V) []uint32 {
	keys := make([]uint32, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func align(n, to int) int { return (n + to - 1) / to * to }

// SysoName is the file the linker takes for goarch only: the suffix keeps it out of other builds.
func SysoName(goarch string) string { return "rsrc_windows_" + goarch + ".syso" }
