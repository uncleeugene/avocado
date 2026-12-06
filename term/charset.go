package term

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Charset is what the caller's terminal shows bytes as.
type Charset int

const (
	UTF8 Charset = iota
	CP437
	CP866
	ASCII
)

var charsetNames = []string{"UTF-8", "CP437", "CP866", "ASCII"}

func (c Charset) String() string {
	if int(c) < len(charsetNames) {
		return charsetNames[c]
	}
	return "?"
}

// ParseCharset reads a charset's name, as in the settings.
func ParseCharset(s string) (Charset, bool) {
	switch strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), "_", "-")) {
	case "UTF-8", "UTF8":
		return UTF8, true
	case "CP437", "IBM437", "IBMPC":
		return CP437, true
	case "CP866", "IBM866", "+7-FIDO", "RUSSIAN":
		return CP866, true
	case "ASCII", "US-ASCII":
		return ASCII, true
	}
	return UTF8, false
}

// A codepage maps runes to bytes and back.
type codepage struct {
	enc map[rune]byte
	dec [256]rune
}

func makeCodepage(cm *charmap.Charmap) *codepage {
	cp := &codepage{enc: map[rune]byte{}}
	for b := 0; b < 256; b++ {
		r := cm.DecodeByte(byte(b))
		cp.dec[b] = r
		if b >= 0x80 {
			cp.enc[r] = byte(b)
		}
	}
	return cp
}

var (
	cp437 = makeCodepage(charmap.CodePage437)
	cp866 = makeCodepage(charmap.CodePage866)
)

func (c Charset) codepage() *codepage {
	switch c {
	case CP437:
		return cp437
	case CP866:
		return cp866
	}
	return nil
}

// DecodeByte is the rune a byte of the charset stands for (bytes over
// 0x7F; plain ASCII is itself). For UTF-8 it is only right for ASCII.
func (c Charset) DecodeByte(b byte) rune {
	if b < 0x80 {
		return rune(b)
	}
	if cp := c.codepage(); cp != nil {
		return cp.dec[b]
	}
	return utf8.RuneError
}

// Encode appends s in the charset. Escape sequences are ASCII and pass
// unchanged. What the charset lacks is replaced: Cyrillic by Latin
// letters, typographic marks by ASCII ones, box drawing by +-| in ASCII,
// anything else by '?'.
func (c Charset) Encode(dst []byte, s string) []byte {
	if c == UTF8 {
		return append(dst, s...)
	}
	cp := c.codepage()
	for _, r := range s {
		if r < 0x80 {
			dst = append(dst, byte(r))
			continue
		}
		if cp != nil {
			if b, ok := cp.enc[r]; ok {
				dst = append(dst, b)
				continue
			}
		}
		dst = append(dst, fallback(r, cp)...)
	}
	return dst
}

// fallback is r in ASCII (or, for a code page, in what it has).
func fallback(r rune, cp *codepage) string {
	if s, ok := typographic[r]; ok {
		return s
	}
	if s, ok := translit[r]; ok {
		return s
	}
	if cp == nil {
		switch {
		case r >= 0x2500 && r <= 0x257F: // box drawing
			return boxASCII(r)
		case r >= 0x2580 && r <= 0x259F: // blocks and shades
			if r == 0x2591 {
				return "."
			}
			return "#"
		case r >= 0xC0 && r <= 0x17F: // accented Latin
			if s, ok := latinBase[r]; ok {
				return s
			}
		}
	}
	return "?"
}

func boxASCII(r rune) string {
	switch r {
	case '─', '━', '═', '┄', '┅', '┈', '┉', '╌', '╍':
		return "-"
	case '│', '┃', '║', '┆', '┇', '┊', '┋', '╎', '╏':
		return "|"
	}
	return "+"
}

var typographic = map[rune]string{
	'«': "<<", '»': ">>", '“': "\"", '”': "\"", '„': "\"", '‘': "'", '’': "'",
	'—': "-", '–': "-", '…': "...", '•': "*", '№': "N", '©': "(c)", '®': "(R)",
	'™': "(tm)", '∞': "oo", '€': "EUR", ' ': " ", '·': ".",
}

var translit = func() map[rune]string {
	m := map[rune]string{}
	lower := "абвгдеёжзийклмнопрстуфхцчшщъыьэюяіїєґў"
	latin := []string{"a", "b", "v", "g", "d", "e", "yo", "zh", "z", "i", "y", "k", "l", "m", "n", "o", "p",
		"r", "s", "t", "u", "f", "kh", "ts", "ch", "sh", "shch", "'", "y", "'", "e", "yu", "ya", "i", "yi", "ye", "g", "w"}
	i := 0
	for _, r := range lower {
		m[r] = latin[i]
		up := []rune(strings.ToUpper(string(r)))[0]
		l := latin[i]
		if l != "'" {
			l = strings.ToUpper(l[:1]) + l[1:]
		}
		m[up] = l
		i++
	}
	return m
}()

var latinBase = func() map[rune]string {
	m := map[rune]string{}
	groups := map[string]string{
		"A": "ÀÁÂÃÄÅĀĂĄ", "a": "àáâãäåāăą", "C": "ÇĆĈĊČ", "c": "çćĉċč", "E": "ÈÉÊËĒĔĖĘĚ",
		"e": "èéêëēĕėęě", "I": "ÌÍÎÏĨĪĬĮİ", "i": "ìíîïĩīĭįı", "N": "ÑŃŅŇ", "n": "ñńņň",
		"O": "ÒÓÔÕÖØŌŎŐ", "o": "òóôõöøōŏő", "U": "ÙÚÛÜŨŪŬŮŰŲ", "u": "ùúûüũūŭůűų",
		"Y": "ÝŸ", "y": "ýÿ", "S": "ŚŜŞŠ", "s": "śŝşš", "Z": "ŹŻŽ", "z": "źżž",
		"L": "ĹĻĽĿŁ", "l": "ĺļľŀł", "R": "ŔŖŘ", "r": "ŕŗř", "D": "ĎĐ", "d": "ďđ",
		"G": "ĜĞĠĢ", "g": "ĝğġģ", "T": "ŢŤŦ", "t": "ţťŧ", "ss": "ß", "AE": "Æ", "ae": "æ",
	}
	for base, rs := range groups {
		for _, r := range rs {
			m[r] = base
		}
	}
	return m
}()
