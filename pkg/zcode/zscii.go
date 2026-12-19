package zcode

import (
	"fmt"
	"github.com/davidseegert/if-lang/pkg/ir"
	"strings"
	"unicode/utf8"
)

const (
	zsciiSpace      byte = 32
	zsciiNewline    byte = 13
	zsciiExtraStart byte = 155
	zsciiExtraMax        = 97 // 155..251 inclusive
)

const a2Table = "0123456789.,!?_#'\"/\\-:()"

// Fixed ZSCII positions for common German/punctuation characters so the runtime
// can perform case folding on ZSCII bytes directly (158..160 -> 155..157).
var defaultExtraRunes = []rune{
	'ä', // 155
	'ö', // 156
	'ü', // 157
	'Ä', // 158
	'Ö', // 159
	'Ü', // 160
	'ß', // 161
	'»', // 162
	'«', // 163
}

const (
	zsciiLowerAe byte = 155
	zsciiLowerOe byte = 156
	zsciiLowerUe byte = 157
	zsciiUpperAe byte = 158
	zsciiUpperOe byte = 159
	zsciiUpperUe byte = 160
)

// ZSCIITable holds the per-story Unicode translation table and encodes UTF-8 strings
// into Z-machine ZSCII byte sequences, packed Z-strings, and 6-byte dictionary keys.
type ZSCIITable struct {
	unicodeMap map[rune]byte // rune -> ZSCII 155..251
	ExtraRunes []rune        // ordered list of runes mapped to 155..155+len-1
	Warnings   []string
	warned     map[rune]bool
}

// NewZSCIITable initializes a ZSCII encoder seeded with default Latin/German runes.
func NewZSCIITable() *ZSCIITable {
	t := &ZSCIITable{
		unicodeMap: make(map[rune]byte),
		warned:     make(map[rune]bool),
	}
	for _, r := range defaultExtraRunes {
		t.RegisterRune(r)
	}
	return t
}

// RegisterString scans s and registers any non-ASCII runes in the Unicode table.
func (t *ZSCIITable) RegisterString(s string) {
	s = ir.NormalizeNFC(s)
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if r >= 32 && r <= 126 {
			continue
		}
		t.RegisterRune(r)
	}
}

// RegisterRune registers a single non-ASCII rune if space remains in ZSCII 155..251.
func (t *ZSCIITable) RegisterRune(r rune) (byte, bool) {
	if code, ok := t.unicodeMap[r]; ok {
		return code, true
	}
	if r <= 0 || r > 0xFFFF {
		if !t.warned[r] {
			t.warned[r] = true
			t.Warnings = append(t.Warnings, fmt.Sprintf("rune %q (U+%04X) is outside BMP; substituting '?'", r, r))
		}
		return '?', false
	}
	if len(t.ExtraRunes) >= zsciiExtraMax {
		if !t.warned[r] {
			t.warned[r] = true
			t.Warnings = append(t.Warnings, fmt.Sprintf("Unicode translation table full (97 entries); substituting '?' for %q (U+%04X)", r, r))
		}
		return '?', false
	}
	code := byte(int(zsciiExtraStart) + len(t.ExtraRunes))
	t.ExtraRunes = append(t.ExtraRunes, r)
	t.unicodeMap[r] = code
	return code, true
}

// RuneToZSCII converts a rune to a valid Z-machine output/input ZSCII byte.
func (t *ZSCIITable) RuneToZSCII(r rune) byte {
	switch r {
	case '\n':
		return zsciiNewline
	case '\r':
		return 0 // caller skips \r
	case '\t':
		return zsciiSpace
	}
	if r >= 32 && r <= 126 {
		return byte(r)
	}
	if code, ok := t.unicodeMap[r]; ok {
		return code
	}
	if code, ok := t.RegisterRune(r); ok {
		return code
	}
	return '?'
}

// ToZSCIIBytes converts a UTF-8 string into raw ZSCII bytes.
func (t *ZSCIITable) ToZSCIIBytes(s string) []byte {
	s = ir.NormalizeNFC(s)
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		i += w
		if r == '\r' {
			continue
		}
		out = append(out, t.RuneToZSCII(r))
	}
	return out
}

// zsciiToZChars converts a single ZSCII byte into 1..4 5-bit Z-characters (v5/v8).
func zsciiToZChars(c byte) []byte {
	if c == zsciiSpace {
		return []byte{0}
	}
	if c == zsciiNewline {
		return []byte{5, 7}
	}
	if c >= 'a' && c <= 'z' {
		return []byte{6 + (c - 'a')}
	}
	if c >= 'A' && c <= 'Z' {
		return []byte{4, 6 + (c - 'A')}
	}
	if idx := strings.IndexByte(a2Table, c); idx >= 0 {
		return []byte{5, byte(8 + idx)}
	}
	// 10-bit ZSCII escape: shift A2 (5), escape (6), hi 5 bits, lo 5 bits
	return []byte{5, 6, (c >> 5) & 0x1f, c & 0x1f}
}

// packZChars packs 5-bit Z-characters into 16-bit big-endian words padded with 5.
// If fixedWords > 0, produces exactly fixedWords*2 bytes (truncating Z-chars to fixedWords*3).
func packZChars(zchars []byte, fixedWords int) []byte {
	if fixedWords > 0 {
		maxZ := fixedWords * 3
		if len(zchars) > maxZ {
			zchars = zchars[:maxZ]
		}
		for len(zchars) < maxZ {
			zchars = append(zchars, 5)
		}
	} else {
		if len(zchars) == 0 {
			// Empty Z-string is a single word padded with 5,5,5 and end bit set: 0x94A5.
			zchars = []byte{5, 5, 5}
		} else {
			for len(zchars)%3 != 0 {
				zchars = append(zchars, 5)
			}
		}
	}

	numWords := len(zchars) / 3
	out := make([]byte, numWords*2)
	for w := 0; w < numWords; w++ {
		c0 := uint16(zchars[w*3]) & 0x1f
		c1 := uint16(zchars[w*3+1]) & 0x1f
		c2 := uint16(zchars[w*3+2]) & 0x1f
		word := (c0 << 10) | (c1 << 5) | c2
		if w == numWords-1 {
			word |= 0x8000
		}
		out[w*2] = byte(word >> 8)
		out[w*2+1] = byte(word)
	}
	return out
}

// EncodeZString encodes a UTF-8 string into a Z-machine v5/v8 Z-string byte slice.
func (t *ZSCIITable) EncodeZString(s string) []byte {
	raw := t.ToZSCIIBytes(s)
	zchars := make([]byte, 0, len(raw)*2)
	for _, c := range raw {
		zchars = append(zchars, zsciiToZChars(c)...)
	}
	return packZChars(zchars, 0)
}

// EncodeDictWord encodes a lowercase word into the 6-byte (9 Z-character) v5/v8
// dictionary key format.
func (t *ZSCIITable) EncodeDictWord(word string) [6]byte {
	raw := t.ToZSCIIBytes(strings.ToLower(ir.NormalizeNFC(word)))
	zchars := make([]byte, 0, 12)
	for _, c := range raw {
		zchars = append(zchars, zsciiToZChars(c)...)
		if len(zchars) >= 9 {
			break
		}
	}
	packed := packZChars(zchars, 3)
	var key [6]byte
	copy(key[:], packed)
	return key
}

// BuildUnicodeTableBytes encodes the Unicode Translation Table for Header Extension word 3:
// 1 byte length N, followed by N big-endian 16-bit Unicode code points.
func (t *ZSCIITable) BuildUnicodeTableBytes() []byte {
	out := make([]byte, 1+len(t.ExtraRunes)*2)
	out[0] = byte(len(t.ExtraRunes))
	for i, r := range t.ExtraRunes {
		u := uint16(r)
		out[1+i*2] = byte(u >> 8)
		out[1+i*2+1] = byte(u)
	}
	return out
}
