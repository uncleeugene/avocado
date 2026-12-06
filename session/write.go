package session

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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
	cfg := s.sys.Cfg
	fromText := a.AKA
	if fromText == "" {
		fromText = cfg.Address
	}
	from, err := ftn.ParseAddr(fromText)
	if err != nil {
		s.sys.Log.Printf("node %d: no address to post in %s from (address: %q)", s.node.Num, a.Tag, fromText)
		s.out("\r\n")
		s.line("write.no_address")
		return s.pause()
	}

	to, subject := "All", ""
	var oh msgs.Header
	var olines []msgs.Line
	if orig != nil {
		oh, olines = s.sys.Msgs.Decode(orig, a.DefaultCharset)
		to, subject = strings.TrimSpace(oh.From), compose.ReSubject(oh.Subject)
	}
	s.heading("write.title")
	s.line("write.area", "area", a.Tag)
	s.out("\r\n")
	if to, err = s.ask(s.tr("write.to"), inputOpts{max: 35, def: to}); err != nil {
		return err
	}
	if to == "" {
		to = "All"
	}
	if subject, err = s.ask(s.tr("write.subject"), inputOpts{max: 71, def: subject}); err != nil {
		return err
	}
	if subject == "" {
		s.line("write.cancelled")
		return s.pause()
	}

	mode := compose.New
	v := compose.Vars{CName: s.user.Name, CAddr: from.String(), Pseudo: to, DName: to, OEcho: a.Tag,
		Subject: subject, Now: time.Now()}
	if orig != nil {
		mode = compose.Reply
		v.DName, v.OName, v.OAddr, v.ODate = oh.To, oh.From, oh.OrigAddr, oh.Written
		v.Quote = compose.Quote(msgs.Body(olines), oh.From, *cfg.QuoteMargin)
	}
	draft, cursor := s.sys.Template.Render(mode, v)
	var body []string
	var ok bool
	if s.t.ANSI() && !s.user.LineEditor {
		body, ok, err = s.fullEditor(draft, cursor, a.Tag, to, subject, v.Quote)
	} else {
		if orig != nil {
			draft, cursor = belowQuote(draft, cursor)
		}
		body, ok, err = s.lineEditor(draft, cursor)
	}
	if err != nil {
		return err
	}
	if !ok {
		s.line("write.cancelled")
		return s.pause()
	}

	cs := a.DefaultCharset
	if cs == "" {
		cs = cfg.MessageCharset
	}
	origin := cfg.Origin
	if origin == "" {
		origin = cfg.Name
	}
	tear := cfg.Tearline
	if tear == "" {
		tear = "avocado " + Version
	}
	o := compose.Outgoing{AreaID: a.ID, From: s.user.Name, To: to, Subject: subject, FromAddr: from,
		Body: strings.Join(body, "\n") + "\n", Origin: origin, Charset: cs,
		PID: "avocado " + Version, Tearline: tear}
	if orig != nil {
		o.Reply, o.ReplyToID = orig.MsgID, orig.ID
	}
	m, err := s.sys.Msgs.Post(o, s.user.Name)
	if m == nil {
		s.sys.Log.Printf("node %d: %s could not post in %s: %v", s.node.Num, s.user.Name, a.Tag, err)
		s.line("write.failed")
		return s.pause()
	}
	if err != nil {
		s.sys.Log.Printf("node %d: posted, but: %v", s.node.Num, err)
	}
	s.sys.Log.Printf("node %d: %s posted message %d in %s to %s", s.node.Num, s.user.Name, m.ID, a.Tag, to)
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
