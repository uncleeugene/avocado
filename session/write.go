package session

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/uncleeugene/ftnkit/charset"
	"github.com/uncleeugene/ftnkit/compose"
	"github.com/uncleeugene/motoss/ftn"
	"github.com/uncleeugene/motoss/msgbase"

	"github.com/uncleeugene/avocado/msgs"
	"github.com/uncleeugene/avocado/term"
)

// maxLines is the longest message the editors take.
const maxLines = 1000

// canWrite says whether the caller may post in an area; why is the text
// that says why not. motoss's read-only areas are closed to everyone.
func (s *Session) canWrite(a msgs.Area) (ok bool, why string) {
	if a.ReadOnly {
		return false, "write.read_only"
	}
	cfg := s.sys.Cfg
	g := cfg.GroupOf(a.Tag)
	if g < 0 || !cfg.Areas[g].Writable(s.user.Level, s.user.Flags) {
		return false, "write.not_allowed"
	}
	return true, ""
}

// draft is a message being written: where it goes and to whom.
type draft struct {
	area    msgs.Area // the area; the netmail area for a private message
	private bool      // a private message to a caller of this BBS
	orig    *msgbase.Message
	oh      msgs.Header
	olines  []msgs.Line
	from    ftn.Addr
	to      string
	subject string
}

// writeMessage writes a message in an area: a new one, or a reply to
// orig. It asks for the addressee and the subject, starts the text from
// the template, lets the caller edit it and saves it as local mail for
// the next toss.
func (s *Session) writeMessage(a msgs.Area, orig *msgbase.Message) error {
	s.node.set(func(n *NodeInfo) { n.Doing = "Writing a message" })
	if ok, why := s.canWrite(a); !ok {
		s.out("\r\n")
		s.line(why)
		return s.pause()
	}
	fromText := a.AKA
	if fromText == "" {
		fromText = s.sys.Cfg.Address
	}
	d := &draft{area: a, orig: orig, to: "All"}
	var err error
	if d.from, err = ftn.ParseAddr(fromText); err != nil {
		s.sys.Log.Printf("node %d: no address to post in %s from (address: %q)", s.node.Num, a.Tag, fromText)
		s.out("\r\n")
		s.line("write.no_address")
		return s.pause()
	}
	if orig != nil {
		d.oh, d.olines = s.sys.Msgs.Decode(orig, a.DefaultCharset)
		d.to, d.subject = strings.TrimSpace(d.oh.From), compose.ReSubject(d.oh.Subject)
	}
	s.heading("write.title")
	s.line("write.area", "area", a.Tag)
	s.out("\r\n")
	if d.to, err = s.ask(s.tr("write.to"), inputOpts{max: 35, def: d.to}); err != nil {
		return err
	}
	if d.to == "" {
		d.to = "All"
	}
	return s.finishMessage(d)
}

// canPrivate says whether the caller may write private messages.
func (s *Session) canPrivate() bool {
	return s.isSysop() || s.user.Level >= s.sys.Cfg.PrivateLevel
}

// writePrivate writes a private message to another caller of this BBS: a
// new one, or a reply to orig. It is netmail from and to the node's main
// address, in the private area, a local one: it never leaves the node.
func (s *Session) writePrivate(orig *msgbase.Message) error {
	s.node.set(func(n *NodeInfo) { n.Doing = "Writing a message" })
	if !s.canPrivate() {
		s.out("\r\n")
		s.line("private.not_allowed")
		return s.pause()
	}
	area, ok := s.sys.Msgs.Private()
	main, err := ftn.ParseAddr(s.sys.Cfg.Address)
	if !ok || err != nil {
		s.sys.Log.Printf("node %d: no private messages without the private area (%s) and an address (address: %q)", s.node.Num, s.sys.Cfg.PrivateArea, s.sys.Cfg.Address)
		s.out("\r\n")
		s.line("private.unavailable")
		return s.pause()
	}
	d := &draft{area: area, private: true, orig: orig, from: main}
	if orig != nil {
		d.oh, d.olines = s.sys.Msgs.Decode(orig, area.DefaultCharset)
		d.to, d.subject = strings.TrimSpace(d.oh.From), compose.ReSubject(d.oh.Subject)
	}
	s.heading("private.title")
	for {
		name, err := s.ask(s.tr("private.to"), inputOpts{max: 35, def: d.to})
		if err != nil {
			return err
		}
		if name == "" {
			s.line("write.cancelled")
			return s.pause()
		}
		u, err := s.sys.Users.ByName(name)
		if err == nil {
			d.to = u.Name
			break
		}
		s.line("private.no_user", "name", name)
		d.to = ""
	}
	return s.finishMessage(d)
}

// finishMessage asks for the subject, lets the caller write the text from
// the template, and saves the message.
func (s *Session) finishMessage(d *draft) error {
	cfg := s.sys.Cfg
	var err error
	if d.subject, err = s.ask(s.tr("write.subject"), inputOpts{max: 71, def: d.subject}); err != nil {
		return err
	}
	if d.subject == "" {
		s.line("write.cancelled")
		return s.pause()
	}
	where := d.area.Tag
	if d.private {
		where = s.tr("private.where")
	}
	mode := compose.New
	v := compose.Vars{CName: s.user.Name, CAddr: d.from.String(), Pseudo: d.to, DName: d.to, OEcho: where,
		Subject: d.subject, Now: time.Now()}
	if d.orig != nil {
		mode = compose.Reply
		v.DName, v.OName, v.OAddr, v.ODate = d.oh.To, d.oh.From, d.oh.OrigAddr, d.oh.Written
		v.Quote = compose.Quote(msgs.Body(d.olines), d.oh.From, *cfg.QuoteMargin)
	}
	text, cursor := s.sys.Template.Render(mode, v)
	var body []string
	var ok bool
	if s.t.ANSI() && !s.user.LineEditor {
		body, ok, err = s.fullEditor(text, cursor, where, d.to, d.subject, v.Quote)
	} else {
		if d.orig != nil {
			text, cursor = belowQuote(text, cursor)
		}
		body, ok, err = s.lineEditor(text, cursor)
	}
	if err != nil {
		return err
	}
	if !ok {
		s.line("write.cancelled")
		return s.pause()
	}

	cs := d.area.DefaultCharset
	if cs == "" {
		cs = cfg.MessageCharset
	}
	cs = charset.Resolve(cs, cfg.MessageCharset) // IBMPC: the local DOS codepage
	origin := cfg.Origin
	if origin == "" {
		origin = cfg.Name
	}
	tear := cfg.Tearline
	if tear == "" {
		tear = "avocado " + Version
	}
	o := compose.Outgoing{AreaID: d.area.ID, From: s.user.Name, To: d.to, Subject: d.subject, FromAddr: d.from,
		Body: strings.Join(body, "\n") + "\n", Origin: origin, Charset: cs,
		PID: "avocado " + Version, Tearline: tear}
	if d.orig != nil {
		o.Reply, o.ReplyToID = d.orig.MsgID, d.orig.ID
	}
	var m *msgbase.Message
	if d.private {
		o.ToAddr = d.from
		m, err = s.sys.Msgs.PostPrivate(o, s.user.Name)
	} else {
		m, err = s.sys.Msgs.Post(o, s.user.Name)
	}
	if m == nil {
		s.sys.Log.Printf("node %d: %s could not write in %s: %v", s.node.Num, s.user.Name, d.area.Tag, err)
		s.line("write.failed")
		return s.pause()
	}
	if err != nil {
		s.sys.Log.Printf("node %d: saved, but: %v", s.node.Num, err)
	}
	if d.private {
		s.sys.Log.Printf("node %d: %s wrote private message %d to %s", s.node.Num, s.user.Name, m.ID, d.to)
		s.sys.notify(d.to, s.user.Name)
		s.line("private.saved", "name", d.to)
		return s.pause()
	}
	s.sys.Log.Printf("node %d: %s posted message %d in %s to %s", s.node.Num, s.user.Name, m.ID, d.area.Tag, d.to)
	s.sys.Toss.soon()
	s.line("write.saved")
	return s.pause()
}

// belowQuote moves the insertion point of a reply below the quote, with
// an empty line on either side: the line editor cannot go back up to
// answer between the quoted lines, as the template's cursor would have it.
func belowQuote(lines []string, cursor int) ([]string, int) {
	last := -1
	for i, l := range lines {
		if compose.QuoteLevel(l) > 0 {
			last = i
		}
	}
	if last < 0 || last < cursor {
		return lines, cursor
	}
	at := last + 1
	if at >= len(lines) || lines[at] != "" {
		lines = insertLine(lines, at, "")
	}
	at++
	return insertLine(lines, at, ""), at
}

// editAction is what a line typed in the line editor asks for.
type editAction int

const (
	editLine editAction = iota // a line of text
	editSave                   // Ctrl-Z
)

var (
	editCmdRE   = regexp.MustCompile(`^/([sSaAlLhHcC?])$`)
	editRangeRE = regexp.MustCompile(`^/([dDeEiI])\s*(\d+)(?:\s*-\s*(\d+))?$`)
)

// lineEditor edits a message a line at a time, for any terminal: typed
// lines go in at the insertion point (the template's cursor), wrapping by
// themselves; commands are lines of their own (/S saves, /A aborts, /? the
// rest). ok is false when the caller threw the message away.
func (s *Session) lineEditor(lines []string, at int) (out []string, ok bool, err error) {
	if at < 0 || at > len(lines) {
		at = len(lines)
	}
	cols, _ := s.t.Size()
	width := min(max(cols-7, 20), 75)
	s.out("\r\n")
	s.line("editor.intro")
	if len(lines) > 0 {
		if err := s.listLines(lines, at, 1, len(lines)); err != nil {
			return nil, false, err
		}
	}
	carry := ""
	for {
		if len(lines) >= maxLines {
			carry = ""
		}
		text, next, act, err := s.editLine(at+1, carry, width, len(lines) >= maxLines)
		if err != nil {
			return nil, false, err
		}
		carry = next
		if act == editSave {
			if text != "" {
				lines = insertLine(lines, at, text)
				at++
			}
			if done, err := s.trySave(lines); done || err != nil {
				return lines, true, err
			}
			continue
		}
		cmd := strings.TrimSpace(text)
		if m := editCmdRE.FindStringSubmatch(cmd); m != nil && carry == "" {
			switch unicode.ToUpper(rune(m[1][0])) {
			case 'S':
				if done, err := s.trySave(lines); done || err != nil {
					return lines, true, err
				}
			case 'A':
				yes, err := s.yesNo(s.tr("editor.abort"), false)
				if err != nil || yes {
					return nil, false, err
				}
			case 'L':
				if err := s.listLines(lines, at, 1, len(lines)); err != nil {
					return nil, false, err
				}
			case 'C':
				at = len(lines)
				s.line("editor.at_end")
			default:
				if _, err := s.page(s.expand(s.tr("editor.help")) + "\n"); err != nil {
					return nil, false, err
				}
			}
			continue
		}
		if m := editRangeRE.FindStringSubmatch(cmd); m != nil && carry == "" {
			n, _ := strconv.Atoi(m[2])
			last := n
			if m[3] != "" {
				last, _ = strconv.Atoi(m[3])
			}
			c := unicode.ToUpper(rune(m[1][0]))
			top := len(lines)
			if c == 'I' {
				top++ // before the line after the last: at the end
			}
			if n < 1 || last < n || last > top || (c != 'D' && m[3] != "") {
				s.line("editor.bad_line", "n", len(lines))
				continue
			}
			switch c {
			case 'D':
				lines = append(lines[:n-1], lines[last:]...)
				switch {
				case at >= last:
					at -= last - n + 1
				case at >= n:
					at = n - 1
				}
				s.line("editor.deleted", "n", last-n+1)
			case 'I':
				at = n - 1
				s.line("editor.insert", "n", n)
			case 'E':
				text, next, _, err := s.editLine(n, lines[n-1], width, false)
				if err != nil {
					return nil, false, err
				}
				lines[n-1] = text
				if next != "" && len(lines) < maxLines {
					lines = insertLine(lines, n, next)
					if at >= n {
						at++
					}
				}
			}
			continue
		}
		if len(lines) >= maxLines {
			s.line("editor.full", "n", maxLines)
			continue
		}
		lines = insertLine(lines, at, text)
		at++
	}
}

// trySave says whether there is something to save.
func (s *Session) trySave(lines []string) (bool, error) {
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			return true, nil
		}
	}
	return false, s.line("editor.empty")
}

func insertLine(lines []string, at int, text string) []string {
	lines = append(lines, "")
	copy(lines[at+1:], lines[at:])
	lines[at] = text
	return lines
}

// listLines shows lines from..to (from 1), with where typing goes.
func (s *Session) listLines(lines []string, at, from, to int) error {
	var b strings.Builder
	here := func() {
		b.WriteString(col(8) + "     " + s.tr("editor.here") + col(7) + "\n")
	}
	for i := from - 1; i < to; i++ {
		if i == at {
			here()
		}
		b.WriteString(col(3) + pad(strconv.Itoa(i+1), -3) + ": " + col(7) + lines[i] + "\n")
	}
	if at >= to {
		here()
	}
	_, err := s.page(b.String())
	return err
}

// editLine reads a line of the line editor, numbered n, starting with
// start. When it gets longer than width, the last word goes on to the
// next line: that is next. Ctrl-Z ends it and asks to save.
func (s *Session) editLine(n int, start string, width int, commandsOnly bool) (text, next string, act editAction, err error) {
	prompt := col(3) + pad(strconv.Itoa(n), -3) + ": " + col(15)
	buf := []rune(start)
	s.out(prompt + string(buf))
	for {
		k, err := s.key()
		if err != nil {
			return "", "", editLine, err
		}
		switch k.Kind {
		case term.KeyEnter:
			s.out(col(7) + "\r\n")
			return strings.TrimRight(string(buf), " "), "", editLine, nil
		case term.KeyCtrl:
			switch k.Rune {
			case 'z':
				s.out(col(7) + "\r\n")
				return strings.TrimRight(string(buf), " "), "", editSave, nil
			case 'u', 'x':
				s.out(strings.Repeat("\b \b", len(buf)))
				buf = buf[:0]
			}
		case term.KeyRedraw:
			s.out("\r\n" + prompt + string(buf))
		case term.KeyBackspace, term.KeyLeft, term.KeyDelete:
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]
				s.out("\b \b")
			}
		case term.KeyRune:
			r := k.Rune
			if r == '\t' {
				r = ' '
			}
			if !unicode.IsPrint(r) {
				continue
			}
			if commandsOnly && (len(buf) == 0 && r != '/' || len(buf) >= 10) {
				continue
			}
			if len(buf) < width {
				buf = append(buf, r)
				s.out(string(r))
				continue
			}
			// The line is full: wrap at the last space.
			if r == ' ' {
				s.out(col(7) + "\r\n")
				return strings.TrimRight(string(buf), " "), "", editLine, nil
			}
			cut := -1
			for i := len(buf) - 1; i > 0; i-- {
				if buf[i] == ' ' {
					cut = i
					break
				}
			}
			if cut < 0 {
				s.out(col(7) + "\r\n")
				return string(buf), string(r), editLine, nil
			}
			word := string(buf[cut+1:]) + string(r)
			s.out(strings.Repeat("\b \b", utf8.RuneCountInString(word)-1) + col(7) + "\r\n")
			return strings.TrimRight(string(buf[:cut]), " "), word, editLine, nil
		}
	}
}

// fromCaller says whether a letter was written by a caller of this BBS
// (from one of the node's addresses, by a name that has an account), so
// that a reply can be a private message.
func (s *Session) fromCaller(m *msgbase.Message) bool {
	from, err := ftn.ParseAddr(m.OrigAddr)
	if err != nil {
		return false
	}
	ours := false
	for _, a := range s.sys.Cfg.Addresses {
		if fa, err := ftn.ParseAddr(a); err == nil && fa == from {
			ours = true
		}
	}
	if !ours {
		return false
	}
	h, _ := s.sys.Msgs.Decode(m, "")
	_, err = s.sys.Users.ByName(strings.TrimSpace(h.From))
	return err == nil
}
