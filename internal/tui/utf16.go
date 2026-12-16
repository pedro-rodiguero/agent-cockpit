package tui

import (
	"unicode/utf16"
	"unicode/utf8"
)

// appendUTF16 appends units, UTF-16 as a Windows console reads it, to dst as UTF-8, every code unit kept
// (ctrl-z, 0x1A, among them). A high surrogate at the end waits in pending for the read that brings its
// low half; a lone half becomes U+FFFD.
func appendUTF16(dst []byte, pending *uint16, units []uint16) []byte {
	for _, u := range units {
		r := rune(u)
		if *pending != 0 {
			hi := rune(*pending)
			*pending = 0
			if utf16.IsSurrogate(r) && r >= 0xDC00 {
				dst = utf8.AppendRune(dst, utf16.DecodeRune(hi, r))
				continue
			}
			dst = utf8.AppendRune(dst, utf8.RuneError)
		}
		switch {
		case r >= 0xD800 && r < 0xDC00:
			*pending = u
		case utf16.IsSurrogate(r):
			dst = utf8.AppendRune(dst, utf8.RuneError)
		default:
			dst = utf8.AppendRune(dst, r)
		}
	}
	return dst
}
