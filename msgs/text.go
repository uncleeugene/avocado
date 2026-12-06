package msgs

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/uncleeugene/ftnkit/compose"
)

// Kind is what a line of a message is.
type Kind int

const (
	Plain Kind = iota
	Quote
	// Kludge lines (^A lines, SEEN-BY) are shown only on request.
	Kludge
	Tear
	Origin
)

// Line is a line of a message's text.
type Line struct {
	Kind Kind
	Text string
}

// Lines splits a message's text (UTF-8) into lines: CR ends a line, a LF
// after it is dropped; control characters and escape sequences are taken
// out, so a message cannot move the caller's cursor or change colours.
func Lines(text string) []Line {
	text = strings.ReplaceAll(text, "\r\n", "\r")
	text = strings.ReplaceAll(text, "\n", "\r")
	raw := strings.Split(strings.TrimRight(text, "\r"), "\r")
	out := make([]Line, 0, len(raw))
	for _, l := range raw {
		kludge := strings.HasPrefix(l, "\x01")
		if kludge {
			l = "@" + l[1:]
		}
		l = clean(l)
		switch {
		case kludge || strings.HasPrefix(l, "SEEN-BY:"):
			out = append(out, Line{Kludge, l})
		case l == "---" || strings.HasPrefix(l, "--- "):
			out = append(out, Line{Tear, l})
		case strings.HasPrefix(l, " * Origin:"):
			out = append(out, Line{Origin, l})
		case compose.QuoteLevel(l) > 0:
			out = append(out, Line{Quote, l})
		default:
			out = append(out, Line{Plain, l})
		}
	}
	return out
}

// clean takes escape sequences and control characters out of a line and
// turns tabs into spaces.
func clean(l string) string {
	if !strings.ContainsFunc(l, func(r rune) bool { return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) }) {
		return l
	}
	var b strings.Builder
	col := 0
	for i := 0; i < len(l); {
		r, n := utf8.DecodeRuneInString(l[i:])
		i += n
		switch {
		case r == '\x1b':
			// ESC [ ... final byte, or ESC and one character.
			if i < len(l) && l[i] == '[' {
				i++
				for i < len(l) && (l[i] < 0x40 || l[i] > 0x7e) {
					i++
				}
			}
			if i < len(l) {
				i++
			}
		case r == '\t':
			for ; col%8 != 7; col++ {
				b.WriteByte(' ')
			}
			b.WriteByte(' ')
			col++
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
		default:
			b.WriteRune(r)
			col++
		}
	}
	return b.String()
}

// Wrap breaks a line to a width at spaces (or anywhere in a word longer
// than the width). Quoted lines keep their quote mark on the lines after
// the first.
func Wrap(l Line, width int) []Line {
	if width < 10 || utf8.RuneCountInString(l.Text) <= width {
		return []Line{l}
	}
	prefix := ""
	if l.Kind == Quote {
		if i := strings.Index(l.Text, ">"); i >= 0 {
			end := i
			for end < len(l.Text) && l.Text[end] == '>' {
				end++
			}
			prefix = l.Text[:end] + " "
			if utf8.RuneCountInString(prefix) > width/2 {
				prefix = ""
			}
		}
	}
	var out []Line
	rest := []rune(l.Text)
	first := true
	for len(rest) > 0 {
		w := width
		if !first {
			w -= utf8.RuneCountInString(prefix)
		}
		if len(rest) <= w {
			out = append(out, Line{l.Kind, cont(prefix, first) + string(rest)})
			break
		}
		cut := w
		for i := w; i > w/3; i-- {
			if unicode.IsSpace(rest[i]) {
				cut = i
				break
			}
		}
		out = append(out, Line{l.Kind, cont(prefix, first) + strings.TrimRight(string(rest[:cut]), " ")})
		rest = []rune(strings.TrimLeft(string(rest[cut:]), " "))
		first = false
	}
	return out
}

func cont(prefix string, first bool) string {
	if first {
		return ""
	}
	return prefix
}
