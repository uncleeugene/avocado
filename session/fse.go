package session

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/uncleeugene/ftnkit/compose"

	"github.com/uncleeugene/avocado/term"
)

// text is the full-screen editor's text: lines, and which of them wrap
// into the next (soft), so that a paragraph re-wraps as it is edited.
// Lines that wrapped keep the space they wrapped at.
type text struct {
	lines    [][]rune
	soft     []bool
	row, col int
	width    int
	ins      bool
}

func newText(lines []string, cursor, width int) *text {
	t := &text{width: width, ins: true}
	for _, l := range lines {
		t.lines = append(t.lines, []rune(l))
		t.soft = append(t.soft, false)
	}
	if len(t.lines) == 0 {
		t.lines, t.soft = [][]rune{{}}, []bool{false}
	}
	t.row = min(max(cursor, 0), len(t.lines)-1)
	if cursor < 0 || cursor >= len(t.lines) {
		t.row = len(t.lines) - 1
		t.col = len(t.lines[t.row])
	}
	return t
}

// strings is the text, its lines without trailing spaces.
func (t *text) strings() []string {
	out := make([]string, len(t.lines))
	for i, l := range t.lines {
		out[i] = strings.TrimRight(string(l), " ")
	}
	return out
}

func (t *text) full() bool { return len(t.lines) >= maxLines }

// wrapRunes cuts a paragraph into lines of at most width characters, after
// the last space that fits; a space just past the width stays on the line.
func wrapRunes(r []rune, width int) [][]rune {
	var out [][]rune
	for len(r) > width {
		cut := width
		if r[width] == ' ' {
			cut = width + 1
		} else {
			for i := width - 1; i > 0; i-- {
				if r[i] == ' ' {
					cut = i + 1
					break
				}
			}
		}
		out = append(out, append([]rune(nil), r[:cut]...))
		r = r[cut:]
	}
	return append(out, append([]rune(nil), r...))
}

// relayout re-wraps the paragraph with the cursor; the cursor stays at its
// place in the text.
func (t *text) relayout() {
	p, q := t.row, t.row
	for p > 0 && t.soft[p-1] {
		p--
	}
	for q < len(t.lines)-1 && t.soft[q] {
		q++
	}
	var all []rune
	off := 0
	for i := p; i <= q; i++ {
		if i == t.row {
			off = len(all) + t.col
		}
		all = append(all, t.lines[i]...)
	}
	wrapped := wrapRunes(all, t.width)
	soft := make([]bool, len(wrapped))
	for i := range soft {
		soft[i] = i < len(soft)-1
	}
	t.lines = append(t.lines[:p], append(wrapped, t.lines[q+1:]...)...)
	t.soft = append(t.soft[:p], append(soft, t.soft[q+1:]...)...)
	pos := 0
	for k, l := range wrapped {
		// The end of a line that is not full is on that line; of a full
		// one, the start of the next.
		if off < pos+len(l) || k == len(wrapped)-1 || (off == pos+len(l) && len(l) < t.width) {
			t.row, t.col = p+k, off-pos
			return
		}
		pos += len(l)
	}
}

func (t *text) insertLine(at int, l []rune, soft bool) {
	t.lines = append(t.lines, nil)
	copy(t.lines[at+1:], t.lines[at:])
	t.lines[at] = l
	t.soft = append(t.soft, false)
	copy(t.soft[at+1:], t.soft[at:])
	t.soft[at] = soft
}

func (t *text) removeLine(at int) {
	t.lines = append(t.lines[:at], t.lines[at+1:]...)
	t.soft = append(t.soft[:at], t.soft[at+1:]...)
	if len(t.lines) == 0 {
		t.lines, t.soft = [][]rune{{}}, []bool{false}
	}
}

// typeRune puts a character at the cursor: inserted, or over the one
// there in overtype.
func (t *text) typeRune(r rune) bool {
	if t.full() && len(t.lines[t.row]) >= t.width {
		return false
	}
	l := t.lines[t.row]
	if !t.ins && t.col < len(l) {
		l[t.col] = r
	} else {
		l = append(l[:t.col], append([]rune{r}, l[t.col:]...)...)
	}
	t.lines[t.row] = l
	t.col++
	t.relayout()
	return true
}

// enter breaks the line at the cursor.
func (t *text) enter() bool {
	if t.full() {
		return false
	}
	l := t.lines[t.row]
	rest := append([]rune(nil), l[t.col:]...)
	t.lines[t.row] = l[:t.col]
	t.insertLine(t.row+1, rest, t.soft[t.row])
	t.soft[t.row] = false
	t.row, t.col = t.row+1, 0
	t.relayout()
	return true
}

// backspace takes out the character before the cursor; at the start of a
// line it joins the line to the one before.
func (t *text) backspace() {
	switch {
	case t.col > 0:
		l := t.lines[t.row]
		t.lines[t.row] = append(l[:t.col-1], l[t.col:]...)
		t.col--
	case t.row == 0:
		return
	case t.soft[t.row-1]:
		t.row--
		t.col = len(t.lines[t.row])
		t.backspace()
		return
	default:
		t.row--
		t.col = len(t.lines[t.row])
		t.lines[t.row] = append(t.lines[t.row], t.lines[t.row+1]...)
		t.soft[t.row] = t.soft[t.row+1]
		t.removeLine(t.row + 1)
	}
	t.relayout()
}

// del takes out the character at the cursor; at the end of a line it
// joins the next line to it.
func (t *text) del() {
	l := t.lines[t.row]
	switch {
	case t.col < len(l):
		t.lines[t.row] = append(l[:t.col], l[t.col+1:]...)
	case t.row == len(t.lines)-1:
		return
	default:
		wasSoft := t.soft[t.row]
		t.lines[t.row] = append(l, t.lines[t.row+1]...)
		t.soft[t.row] = t.soft[t.row+1]
		t.removeLine(t.row + 1)
		if wasSoft && t.col < len(t.lines[t.row]) {
			l = t.lines[t.row]
			t.lines[t.row] = append(l[:t.col], l[t.col+1:]...)
		}
	}
	t.relayout()
}

// deleteLine takes out the cursor's line.
func (t *text) deleteLine() {
	soft := t.soft[t.row]
	t.removeLine(t.row)
	if t.row > 0 && t.soft[t.row-1] {
		t.soft[t.row-1] = soft
	}
	if t.row >= len(t.lines) {
		t.row = len(t.lines) - 1
	}
	t.col = min(t.col, len(t.lines[t.row]))
}

// insertLines puts lines (quotes: they do not wrap into each other) at the
// cursor: before its line, or after it when the cursor is past its start.
func (t *text) insertLines(lines []string) {
	at := t.row
	if t.col > 0 {
		at++
		t.soft[t.row] = false
	}
	for _, l := range lines {
		if t.full() {
			break
		}
		t.insertLine(at, []rune(l), false)
		at++
	}
	t.row, t.col = min(at, len(t.lines)-1), 0
}

func (t *text) move(k term.KeyKind, page int) {
	switch k {
	case term.KeyUp:
		t.row = max(t.row-1, 0)
	case term.KeyDown:
		t.row = min(t.row+1, len(t.lines)-1)
	case term.KeyPgUp:
		t.row = max(t.row-page, 0)
	case term.KeyPgDn:
		t.row = min(t.row+page, len(t.lines)-1)
	case term.KeyLeft:
		if t.col > 0 {
			t.col--
		} else if t.row > 0 {
			t.row--
			t.col = len(t.lines[t.row])
		}
		return
	case term.KeyRight:
		if t.col < len(t.lines[t.row]) {
			t.col++
		} else if t.row < len(t.lines)-1 {
			t.row, t.col = t.row+1, 0
		}
		return
	case term.KeyHome:
		t.col = 0
		return
	case term.KeyEnd:
		t.col = len(t.lines[t.row])
		return
	}
	t.col = min(t.col, len(t.lines[t.row]))
}

// fsEditor is the full-screen editor on the caller's ANSI screen: a
// header, the text, and a status line at the bottom. It redraws only what
// changed, so that it stays usable at modem speeds.
type fsEditor struct {
	s      *Session
	t      *text
	header [2]string // area and addressee; subject
	quote  []string  // the quoted original, for the quote window
	cols   int
	first  int // the screen row of the text's first line (from 1)
	height int // rows of text
	top    int // the line at the top
	shown  []string
	kinds  []int
	valid  bool   // shown is what is on the screen
	status string // what the status line shows
	note   string // a message for the status line, until the next key
}

// fullEditor edits a message on the whole screen. ok is false when the
// caller threw it away.
func (s *Session) fullEditor(lines []string, cursor int, area, to, subject string, quote []string) (out []string, ok bool, err error) {
	cols, _ := s.t.Size()
	rows := s.rows()
	if cols < 40 || rows < 10 {
		return s.lineEditor(belowQuote(lines, cursor))
	}
	lines, cursor = roomAround(lines, cursor)
	e := &fsEditor{s: s, t: newText(lines, cursor, min(cols-2, 78)), quote: quote, cols: cols, first: 4, height: rows - 4}
	e.header[0] = col(3) + " " + s.tr("reader.area") + " " + col(10) + area + "  " + col(3) + s.tr("reader.to") + " " + col(15) + to
	e.header[1] = col(3) + " " + s.tr("reader.subject") + " " + col(14) + subject
	e.redraw()
	defer s.out("\x1b[0m\x1b[2J\x1b[H")
	for {
		k, err := s.key()
		if err != nil {
			return nil, false, err
		}
		e.note = ""
		t := e.t
		switch k.Kind {
		case term.KeyRedraw:
			e.redraw()
			continue
		case term.KeyRune:
			if !unicode.IsPrint(k.Rune) || !t.typeRune(k.Rune) {
				e.bell()
			}
		case term.KeyTab:
			for n := 4 - t.col%4; n > 0; n-- {
				t.typeRune(' ')
			}
		case term.KeyEnter:
			if !t.enter() {
				e.note = s.tf("editor.full", "n", maxLines)
			}
		case term.KeyBackspace:
			t.backspace()
		case term.KeyDelete:
			t.del()
		case term.KeyInsert:
			t.ins = !t.ins
		case term.KeyUp, term.KeyDown, term.KeyLeft, term.KeyRight, term.KeyHome, term.KeyEnd, term.KeyPgUp, term.KeyPgDn:
			t.move(k.Kind, e.height-1)
		case term.KeyCtrl:
			switch k.Rune {
			case 'z':
				if done, err := e.save(); done || err != nil {
					return t.strings(), err == nil, err
				}
			case 'y':
				t.deleteLine()
			case 'q':
				if err := e.quoteWindow(); err != nil {
					return nil, false, err
				}
			case 'v':
				t.ins = !t.ins
			}
		case term.KeyEsc, term.KeyF:
			done, keep, err := e.menu()
			if err != nil {
				return nil, false, err
			}
			if done {
				return t.strings(), keep, nil
			}
		}
		e.draw()
	}
}

// roomAround puts an empty line on either side of the template's cursor
// line, when its neighbours are text, so what the caller types stands
// apart from the greeting and the quote.
func roomAround(lines []string, cursor int) ([]string, int) {
	if cursor < 0 || cursor >= len(lines) {
		return lines, cursor
	}
	out := append([]string(nil), lines[:cursor]...)
	if cursor > 0 && strings.TrimSpace(lines[cursor-1]) != "" {
		out = append(out, "")
	}
	at := len(out)
	out = append(out, lines[cursor])
	if cursor+1 < len(lines) && strings.TrimSpace(lines[cursor+1]) != "" {
		out = append(out, "")
	}
	return append(out, lines[cursor+1:]...), at
}

func (e *fsEditor) bell() { e.s.out("\a") }

// save says whether there is something to save; if not, the status line
// says so.
func (e *fsEditor) save() (bool, error) {
	for _, l := range e.t.lines {
		if strings.TrimSpace(string(l)) != "" {
			return true, nil
		}
	}
	e.note = e.s.tr("fse.empty")
	return false, nil
}

// menu is Esc's menu on the status line: save, abort, quote, help. done
// ends the editor; keep says whether to save.
func (e *fsEditor) menu() (done, keep bool, err error) {
	for {
		e.statusLine(e.s.tr("fse.menu"))
		k, err := e.s.key()
		if err != nil {
			return false, false, err
		}
		if k.Kind == term.KeyRedraw {
			e.redraw()
			continue
		}
		if k.Kind == term.KeyEsc {
			return false, false, nil
		}
		if k.Kind != term.KeyRune {
			continue
		}
		r := unicode.ToUpper(k.Rune)
		if x, ok := russianKeys[unicode.ToLower(k.Rune)]; ok {
			r = x
		}
		switch r {
		case 'S':
			ok, _ := e.save()
			return ok, ok, nil
		case 'A':
			e.statusLine(e.s.tr("fse.abort"))
			k, err := e.s.key()
			if err != nil {
				return false, false, err
			}
			yes := []rune(strings.ToUpper(e.s.tr("key.yes")))[0]
			if k.Kind == term.KeyRune && (unicode.ToUpper(k.Rune) == 'Y' || unicode.ToUpper(k.Rune) == yes) {
				return true, false, nil
			}
			return false, false, nil
		case 'Q':
			return false, false, e.quoteWindow()
		case 'H', '?':
			return false, false, e.help()
		case 'C':
			return false, false, nil
		}
	}
}

// help shows the keys, then the text again.
func (e *fsEditor) help() error {
	e.s.out("\x1b[0m\x1b[2J\x1b[H")
	e.s.say(e.s.tr("fse.help") + "\r\n\r\n")
	err := e.s.pause()
	e.redraw()
	return err
}

// quoteWindow shows the quoted original over the text: the caller marks
// lines with Space and puts them in with Enter (the current line when
// none is marked).
func (e *fsEditor) quoteWindow() error {
	if len(e.quote) == 0 {
		e.note = e.s.tr("fse.no_quote")
		return nil
	}
	marked := make([]bool, len(e.quote))
	cur, top := 0, 0
	e.valid = false
	for {
		if cur < top {
			top = cur
		}
		if cur >= top+e.height {
			top = cur - e.height + 1
		}
		var b strings.Builder
		for r := 0; r < e.height; r++ {
			fmt.Fprintf(&b, "\x1b[%d;1H\x1b[0m", e.first+r)
			if i := top + r; i < len(e.quote) {
				mark := "  "
				if marked[i] {
					mark = col(10) + "+ "
				}
				line := pad(e.quote[i], e.cols-4)
				if i == cur {
					b.WriteString(mark + "\x1b[0;30;46m" + line + "\x1b[0m")
				} else {
					b.WriteString(mark + col(14) + line)
				}
			}
			b.WriteString("\x1b[K")
		}
		e.s.out(b.String())
		e.statusLine(e.s.tr("fse.quote_keys"))
		e.s.out(fmt.Sprintf("\x1b[%d;1H", e.first+cur-top))
		k, err := e.s.key()
		if err != nil {
			return err
		}
		switch k.Kind {
		case term.KeyUp:
			cur = max(cur-1, 0)
		case term.KeyDown:
			cur = min(cur+1, len(e.quote)-1)
		case term.KeyPgUp:
			cur = max(cur-e.height+1, 0)
		case term.KeyPgDn:
			cur = min(cur+e.height-1, len(e.quote)-1)
		case term.KeyHome:
			cur = 0
		case term.KeyEnd:
			cur = len(e.quote) - 1
		case term.KeyRune:
			if k.Rune == ' ' {
				marked[cur] = !marked[cur]
				cur = min(cur+1, len(e.quote)-1)
			} else if unicode.ToUpper(k.Rune) == 'A' || k.Rune == 'ф' || k.Rune == 'Ф' {
				all := true
				for _, m := range marked {
					all = all && m
				}
				for i := range marked {
					marked[i] = !all
				}
			}
		case term.KeyEnter:
			var pick []string
			for i, m := range marked {
				if m {
					pick = append(pick, e.quote[i])
				}
			}
			if len(pick) == 0 {
				pick = []string{e.quote[cur]}
			}
			e.t.insertLines(pick)
			e.status = ""
			return nil
		case term.KeyEsc:
			e.status = ""
			return nil
		case term.KeyRedraw:
			e.redraw()
			e.valid = false
		}
	}
}

// redraw draws the whole screen.
func (e *fsEditor) redraw() {
	var b strings.Builder
	b.WriteString("\x1b[0m\x1b[2J\x1b[H")
	b.WriteString(e.header[0] + "\x1b[K\r\n" + e.header[1] + "\x1b[K\r\n")
	b.WriteString(col(8) + strings.Repeat("─", e.cols-1) + col(7))
	e.s.out(b.String())
	e.valid, e.status = false, ""
	e.draw()
}

// draw brings the screen up to date: the lines that changed (from where
// they changed), the status line, the cursor.
func (e *fsEditor) draw() {
	t := e.t
	if t.row < e.top {
		e.top = t.row
	}
	if t.row >= e.top+e.height {
		e.top = t.row - e.height + 1
	}
	if !e.valid {
		e.shown, e.kinds = make([]string, e.height), make([]int, e.height)
	}
	var b strings.Builder
	for r := 0; r < e.height; r++ {
		line, kind := "", 0
		if i := e.top + r; i < len(t.lines) {
			line = string(t.lines[i])
			if compose.QuoteLevel(line) > 0 {
				kind = 1
			}
		}
		old := e.shown[r]
		if e.valid && old == line && e.kinds[r] == kind {
			continue
		}
		from := 0
		if e.valid && e.kinds[r] == kind {
			from = commonPrefix(old, line)
		}
		c := 7
		if kind == 1 {
			c = 14
		}
		fmt.Fprintf(&b, "\x1b[%d;%dH%s%s", e.first+r, from+1, col(c), string([]rune(line)[from:]))
		if !e.valid || len([]rune(line)) < len([]rune(old)) {
			b.WriteString("\x1b[K")
		}
		e.shown[r], e.kinds[r] = line, kind
	}
	e.valid = true
	e.s.out(b.String())
	if e.note != "" {
		e.statusLine(e.note)
	} else {
		mode := "INS"
		if !t.ins {
			mode = "OVR"
		}
		e.statusLine(e.s.tr("fse.keys") + "\x00" + strconv.Itoa(t.row+1) + ":" + strconv.Itoa(t.col+1) + " " + mode)
	}
	e.s.out(fmt.Sprintf("\x1b[%d;%dH%s", e.first+t.row-e.top, t.col+1, col(15)))
}

// statusLine shows text on the bottom line, in reverse; what follows a
// NUL goes to the right end.
func (e *fsEditor) statusLine(text string) {
	if text == e.status {
		return
	}
	e.status = text
	left, right, _ := strings.Cut(text, "\x00")
	w := e.cols - 1
	line := pad(" "+left, w-len([]rune(right))-1) + right + " "
	e.s.out(fmt.Sprintf("\x1b7\x1b[%d;1H\x1b[0;30;47m%s\x1b[0m\x1b8", e.first+e.height, pad(line, w)))
}

func commonPrefix(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	n := 0
	for n < len(ra) && n < len(rb) && ra[n] == rb[n] {
		n++
	}
	return n
}
