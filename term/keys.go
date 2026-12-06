package term

import (
	"strconv"
	"unicode/utf8"
)

// KeyKind is what a key is.
type KeyKind int

const (
	KeyRune KeyKind = iota // a character: Rune
	KeyEnter
	KeyBackspace
	KeyDelete
	KeyTab
	KeyEsc
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPgUp
	KeyPgDn
	KeyInsert
	KeyF    // a function key: Num 1-12
	KeyCtrl // Ctrl with a letter: Rune 'a'-'z'
	KeyCPR  // the terminal's answer to ESC[6n: Row, Col
	// KeyDA is the terminal's answer to ESC[c (device attributes). Num is
	// 1 for CTerm, SyncTERM's terminal, which can switch fonts.
	KeyDA
	// KeyRedraw is no key: the session changed the charset, and what is on
	// the screen should be shown again.
	KeyRedraw
)

// Key is one key the caller pressed (or the terminal's answer to a
// question).
type Key struct {
	Kind     KeyKind
	Rune     rune
	Num      int
	Row, Col int
}

// decoder turns the bytes a terminal sends into keys.
type decoder struct {
	buf     []byte // an escape sequence or UTF-8 character in progress
	afterCR bool   // the last byte was CR: a LF or NUL after it is not a key
}

// feed decodes b. It returns the keys complete so far; an Esc that may
// start a sequence stays pending until flush.
func (d *decoder) feed(b []byte, cs Charset) []Key {
	var keys []Key
	for _, c := range b {
		if len(d.buf) > 0 && d.buf[0] == 0x1b {
			d.buf = append(d.buf, c)
			if k, done := escape(d.buf); done {
				if k != nil {
					keys = append(keys, *k)
				}
				d.buf = d.buf[:0]
			}
			continue
		}
		if len(d.buf) > 0 { // a UTF-8 character in progress
			if c&0xC0 != 0x80 {
				d.buf = d.buf[:0] // broken: drop it, take c afresh
			} else {
				d.buf = append(d.buf, c)
				if utf8.FullRune(d.buf) {
					r, _ := utf8.DecodeRune(d.buf)
					d.buf = d.buf[:0]
					if r != utf8.RuneError {
						keys = append(keys, Key{Kind: KeyRune, Rune: r})
					}
				}
				continue
			}
		}
		cr := d.afterCR
		d.afterCR = false
		switch {
		case c == 0x1b:
			d.buf = append(d.buf, c)
		case c == '\r':
			d.afterCR = true
			keys = append(keys, Key{Kind: KeyEnter})
		case c == '\n' || c == 0:
			if !cr && c == '\n' {
				keys = append(keys, Key{Kind: KeyEnter})
			}
		case c == 0x08 || c == 0x7f:
			keys = append(keys, Key{Kind: KeyBackspace})
		case c == '\t':
			keys = append(keys, Key{Kind: KeyTab})
		case c < 0x20:
			keys = append(keys, Key{Kind: KeyCtrl, Rune: rune('a' + c - 1)})
		case c < 0x80:
			keys = append(keys, Key{Kind: KeyRune, Rune: rune(c)})
		case cs == UTF8:
			if c >= 0xC2 && c <= 0xF4 {
				d.buf = append(d.buf, c)
			}
		case cs == CP437 || cs == CP866:
			keys = append(keys, Key{Kind: KeyRune, Rune: cs.DecodeByte(c)})
		}
	}
	return keys
}

// pending reports whether a lone Esc waits for what follows it.
func (d *decoder) pending() bool { return len(d.buf) > 0 && d.buf[0] == 0x1b }

// flush ends what is pending: a lone Esc is the Esc key; an unfinished
// sequence is dropped.
func (d *decoder) flush() []Key {
	if len(d.buf) == 1 && d.buf[0] == 0x1b {
		d.buf = d.buf[:0]
		return []Key{{Kind: KeyEsc}}
	}
	d.buf = d.buf[:0]
	return nil
}

// escape decodes an escape sequence: done is false while more bytes are
// needed; a nil key with done is a sequence that means nothing to us.
func escape(seq []byte) (k *Key, done bool) {
	if len(seq) < 2 {
		return nil, false
	}
	key := func(kind KeyKind) (*Key, bool) { return &Key{Kind: kind}, true }
	switch seq[1] {
	case '[':
	case 'O': // SS3: F1-F4, and arrows in application mode
		if len(seq) < 3 {
			return nil, false
		}
		switch seq[2] {
		case 'P', 'Q', 'R', 'S':
			return &Key{Kind: KeyF, Num: int(seq[2]-'P') + 1}, true
		case 'A':
			return key(KeyUp)
		case 'B':
			return key(KeyDown)
		case 'C':
			return key(KeyRight)
		case 'D':
			return key(KeyLeft)
		case 'H':
			return key(KeyHome)
		case 'F':
			return key(KeyEnd)
		}
		return nil, true
	case 0x1b: // Esc twice: one Esc, and the second starts anew
		return &Key{Kind: KeyEsc}, true
	default: // Alt+key: the key
		r := rune(seq[1])
		if r < 0x20 || r >= 0x7f {
			return nil, true
		}
		return &Key{Kind: KeyRune, Rune: r}, true
	}
	// CSI: parameters, then a final byte 0x40-0x7E.
	if len(seq) < 3 {
		return nil, false
	}
	last := seq[len(seq)-1]
	if last < 0x40 || last > 0x7e || (len(seq) == 3 && last == '[') {
		if len(seq) > 40 {
			return nil, true // nonsense
		}
		return nil, false
	}
	params := string(seq[2 : len(seq)-1])
	switch last {
	case 'A':
		return key(KeyUp)
	case 'B':
		return key(KeyDown)
	case 'C':
		return key(KeyRight)
	case 'D':
		return key(KeyLeft)
	case 'H':
		return key(KeyHome)
	case 'F', 'K':
		return key(KeyEnd)
	case 'c':
		da := &Key{Kind: KeyDA}
		if len(params) > 18 && params[:18] == "=67;84;101;114;109" { // "CTerm"
			da.Num = 1
		}
		return da, true
	case 'R':
		row, col, ok := pair(params)
		if !ok {
			return nil, true
		}
		return &Key{Kind: KeyCPR, Row: row, Col: col}, true
	case '~':
		n, _ := strconv.Atoi(firstParam(params))
		switch n {
		case 1, 7:
			return key(KeyHome)
		case 2:
			return key(KeyInsert)
		case 3:
			return key(KeyDelete)
		case 4, 8:
			return key(KeyEnd)
		case 5:
			return key(KeyPgUp)
		case 6:
			return key(KeyPgDn)
		}
		if f, ok := fkeys[n]; ok {
			return &Key{Kind: KeyF, Num: f}, true
		}
	}
	return nil, true
}

// fkeys are the VT220 numbers of F1-F12.
var fkeys = map[int]int{11: 1, 12: 2, 13: 3, 14: 4, 15: 5, 17: 6, 18: 7, 19: 8, 20: 9, 21: 10, 23: 11, 24: 12}

func firstParam(p string) string {
	for i := 0; i < len(p); i++ {
		if p[i] == ';' {
			return p[:i]
		}
	}
	return p
}

func pair(p string) (int, int, bool) {
	for i := 0; i < len(p); i++ {
		if p[i] == ';' {
			a, err1 := strconv.Atoi(p[:i])
			b, err2 := strconv.Atoi(p[i+1:])
			return a, b, err1 == nil && err2 == nil
		}
	}
	return 0, 0, false
}
