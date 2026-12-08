package session

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/uncleeugene/motoss/msgbase"

	"github.com/uncleeugene/avocado/msgs"
	"github.com/uncleeugene/avocado/term"
	"github.com/uncleeugene/avocado/users"
)

// col is the ANSI colour of a pipe code, for text that must not go
// through expand (message text may hold | and @).
func col(n int) string { return pipes(fmt.Sprintf("|%02d", n)) }

func (s *Session) isSysop() bool { return s.user.Level >= users.SysopLevel }

// shownArea is an area the caller may read, with its group.
type shownArea struct {
	msgs.Area
	group int
}

// visibleAreas are the echo and local areas the caller may read, by
// group, then tag. Netmail, bad and dupe areas are never listed, nor the
// private messages' area (they are read in the mailbox).
func (s *Session) visibleAreas() ([]shownArea, error) {
	all, err := s.sys.Msgs.Areas(s.user.Name)
	if err != nil {
		return nil, err
	}
	cfg := s.sys.Cfg
	var out []shownArea
	for g := range cfg.Areas {
		for _, a := range all {
			if a.Kind != msgbase.Echo && a.Kind != msgbase.Local || strings.EqualFold(a.Tag, cfg.PrivateArea) {
				continue
			}
			if cfg.GroupOf(a.Tag) != g || !cfg.Areas[g].Readable(s.user.Level, s.user.Flags) {
				continue
			}
			out = append(out, shownArea{a, g})
		}
	}
	return out, nil
}

// areaCharsets are the default charsets of every area, by id.
func (s *Session) areaCharsets() map[int64]string {
	out := map[int64]string{}
	all, _ := s.sys.Msgs.Areas(s.user.Name)
	for _, a := range all {
		out[a.ID] = a.DefaultCharset
	}
	return out
}

func (s *Session) noBase() error {
	s.heading("areas.title")
	s.line("areas.no_base")
	return s.pause()
}

func (s *Session) groupName(g int) string {
	name := s.sys.Cfg.Areas[g].Name
	if name == "" {
		return s.tr("areas.all")
	}
	return name
}

// areaList lists the areas the caller may read, by group, with their new
// messages, and reads the one chosen.
func (s *Session) areaList() error {
	if s.sys.Msgs == nil {
		return s.noBase()
	}
	for {
		s.node.set(func(n *NodeInfo) { n.Doing = "Message areas" })
		areas, err := s.visibleAreas()
		if err != nil {
			return err
		}
		s.heading("areas.title")
		if len(areas) == 0 {
			s.line("areas.none")
			return s.pause()
		}
		cols, _ := s.t.Size()
		descW := max(cols-1-5-23-7-7, 8)
		var b strings.Builder
		b.WriteString(col(3) + pad("", 5) + pad(s.tr("areas.area"), 23) + pad(s.tr("areas.description"), descW) +
			pad(s.tr("areas.count"), -6) + " " + pad(s.tr("areas.new"), -6) + col(7) + "\n")
		group := -1
		for i, a := range areas {
			if a.group != group {
				group = a.group
				b.WriteString("\n" + col(10) + " " + s.groupName(group) + col(7) + "\n")
			}
			newText := ""
			if a.New > 0 {
				newText = strconv.Itoa(a.New)
			}
			b.WriteString(col(11) + pad(strconv.Itoa(i+1), -4) + " " + col(15) + pad(a.Tag, 22) + " " +
				col(7) + pad(a.Description, descW) + col(3) + pad(strconv.Itoa(a.Count), -6) + " " +
				col(14) + pad(newText, -6) + col(7) + "\n")
		}
		if _, err := s.page(b.String()); err != nil {
			return err
		}
		choice, err := s.ask("\r\n"+s.tr("areas.choose"), inputOpts{max: 40})
		if err != nil || choice == "" || strings.EqualFold(choice, "q") {
			return err
		}
		var picked *shownArea
		if n, err := strconv.Atoi(choice); err == nil && n >= 1 && n <= len(areas) {
			picked = &areas[n-1]
		}
		for i := range areas {
			if picked == nil && strings.EqualFold(areas[i].Tag, choice) {
				picked = &areas[i]
			}
		}
		if picked == nil {
			s.line("areas.not_found")
			if err := s.pause(); err != nil {
				return err
			}
			continue
		}
		if _, err := s.readArea(picked.Area, false); err != nil {
			return err
		}
	}
}

// readArea reads an area from the first new message (or the last one, if
// none is new). In a scan only the new ones are read; stop says the
// caller ended the scan.
func (s *Session) readArea(a msgs.Area, scan bool) (stop bool, err error) {
	ids, err := s.sys.Msgs.IDs(a.ID)
	if err != nil {
		return false, err
	}
	if len(ids) == 0 {
		s.line("areas.empty")
		if ok, _ := s.canWrite(a); ok && !scan {
			s.out("\r\n")
			yes, err := s.yesNo(s.tr("write.first"), true)
			if err != nil || !yes {
				return false, err
			}
			return false, s.writeMessage(a, nil)
		}
		return false, s.pause()
	}
	pos := len(ids) - 1
	for i, id := range ids {
		if id > a.HighID {
			pos = i
			break
		}
	}
	return s.reader(&reading{title: a.Tag, ids: ids, pos: pos, scan: scan, area: &a})
}

// reading is a list of messages being read.
type reading struct {
	title string // the area's tag, or the mailbox's title
	ids   []int64
	pos   int
	scan  bool // part of the new mail scan: the end goes on to the next area
	// box is the mailbox read (boxPrivate, boxNetmail), whose letters show
	// their addresses; "" for an area.
	box string
	// area is the area read, where replies and new messages go; nil in
	// the mailbox.
	area *msgs.Area
}

// Russian keyboard letters that stand where the reader's keys are, for
// callers who forgot to switch.
var russianKeys = map[rune]rune{'т': 'N', 'з': 'P', 'ф': 'A', 'ь': 'M', 'о': 'J', 'й': 'Q', 'ы': 'S', 'л': 'K', 'х': '[', 'ъ': ']', 'к': 'R', 'у': 'E'}

// reader shows the messages of a list, one at a time, and moves through
// them by the caller's keys. stop says the caller quit (in a scan: the
// whole scan).
func (s *Session) reader(rd *reading) (stop bool, err error) {
	s.node.set(func(n *NodeInfo) { n.Doing = "Reading mail" })
	charsets := s.areaCharsets()
	kludges := false
	show := true
	writable := false
	if rd.area != nil {
		writable, _ = s.canWrite(*rd.area)
	}
	private := rd.box == boxPrivate && s.canPrivate()
	var cur *msgbase.Message
	for {
		if show {
			cur, err = s.sys.Msgs.Get(rd.ids[rd.pos])
			if errors.Is(err, msgbase.ErrNotFound) { // deleted meanwhile
				rd.ids = append(rd.ids[:rd.pos], rd.ids[rd.pos+1:]...)
				if len(rd.ids) == 0 {
					return false, nil
				}
				rd.pos = min(rd.pos, len(rd.ids)-1)
				continue
			}
			if err != nil {
				return false, err
			}
			if err := s.sys.Msgs.Read(s.user.Name, cur); err != nil {
				s.sys.Log.Printf("node %d: read mark: %v", s.node.Num, err)
			}
			if err := s.showMessage(rd, cur, charsets[cur.AreaID], kludges); err != nil {
				return false, err
			}
		}
		show = true
		prompt := s.tr("reader.prompt")
		if writable {
			prompt += s.tr("reader.prompt_write")
		}
		if private {
			prompt += s.tr("reader.prompt_private")
		}
		if rd.scan {
			prompt += s.tr("reader.prompt_scan")
		}
		if s.isSysop() {
			prompt += s.tr("reader.prompt_sysop")
		}
		s.say("\r\n" + prompt + s.tr("reader.prompt_end"))
		k, err := s.key()
		if err != nil {
			return false, err
		}
		var c rune
		switch k.Kind {
		case term.KeyRedraw:
			continue // the message again, in the new charset
		case term.KeyEnter, term.KeyRight, term.KeyPgDn:
			c = 'N'
		case term.KeyLeft, term.KeyPgUp:
			c = 'P'
		case term.KeyEsc:
			c = 'Q'
		case term.KeyRune:
			c = unicode.ToUpper(k.Rune)
			if r, ok := russianKeys[unicode.ToLower(k.Rune)]; ok {
				c = r
			}
		default:
			show = false
			s.out("\r\x1b[K")
			continue
		}
		switch c {
		case 'N', '+', ' ':
			if rd.pos+1 < len(rd.ids) {
				rd.pos++
				continue
			}
			if rd.scan {
				return false, nil
			}
			s.out("\r\n\r\n")
			s.line("reader.end")
			return false, s.pause()
		case 'P', '-':
			if rd.pos > 0 {
				rd.pos--
			}
		case 'A':
		case 'R', 'E':
			if private {
				if c == 'E' {
					err = s.writePrivate(nil)
				} else if s.fromCaller(cur) {
					err = s.writePrivate(cur)
				} else {
					s.out("\r\n")
					s.line("private.netmail_later")
					err = s.pause()
				}
				if err != nil {
					return false, err
				}
				s.node.set(func(n *NodeInfo) { n.Doing = "Reading mail" })
				continue
			}
			if !writable {
				show = false
				s.out("\r\x1b[K")
				continue
			}
			orig := cur
			if c == 'E' {
				orig = nil
			}
			if err := s.writeMessage(*rd.area, orig); err != nil {
				return false, err
			}
			s.node.set(func(n *NodeInfo) { n.Doing = "Reading mail" })
		case 'Q':
			return true, nil
		case 'S':
			if rd.scan {
				return false, nil
			}
			show = false
		case 'M':
			f, _ := s.sys.Msgs.Flags(s.user.Name, cur.ID)
			if f&msgbase.FlagMarked != 0 {
				err = s.sys.Msgs.SetFlags(s.user.Name, cur.ID, 0, msgbase.FlagMarked)
			} else {
				err = s.sys.Msgs.SetFlags(s.user.Name, cur.ID, msgbase.FlagMarked, 0)
			}
			if err != nil {
				return false, err
			}
		case 'K':
			if s.isSysop() {
				kludges = !kludges
			} else {
				show = false
			}
		case 'J':
			s.out("\r\n")
			text, err := s.ask(s.tf("reader.jump", "total", len(rd.ids)), inputOpts{max: 7, digit: true})
			if err != nil {
				return false, err
			}
			if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= len(rd.ids) {
				rd.pos = n - 1
			}
		case '[', ']':
			var target int64
			if c == '[' {
				target = cur.ReplyToID
			} else if replies, _ := s.sys.Msgs.Replies(cur.ID); len(replies) > 0 {
				target = replies[0]
			}
			if i := indexOf(rd.ids, target); target != 0 && i >= 0 {
				rd.pos = i
				continue
			}
			s.out("\r\n")
			if target == 0 {
				s.line("reader.no_thread")
			} else {
				s.line("reader.not_here")
			}
			if err := s.pause(); err != nil {
				return false, err
			}
		default:
			show = false
			s.out("\r\x1b[K")
		}
	}
}

func indexOf(ids []int64, id int64) int {
	for i, x := range ids {
		if x == id {
			return i
		}
	}
	return -1
}

// showMessage writes a message: its header, then its text, a screenful
// at a time.
func (s *Session) showMessage(rd *reading, m *msgbase.Message, areaCharset string, kludges bool) error {
	h, lines := s.sys.Msgs.Decode(m, areaCharset)
	cols, _ := s.t.Size()
	width := max(cols-1, 20)
	labels := []string{s.tr("reader.area"), s.tr("reader.from"), s.tr("reader.to"), s.tr("reader.subject")}
	lw := 0
	for _, l := range labels {
		lw = max(lw, utf8.RuneCountInString(l))
	}
	label := func(i int) string { return col(3) + " " + pad(labels[i], lw) + " " }
	// right puts r (in colour c) at the right end of a line.
	right := func(left string, leftLen int, c int, r string) string {
		gap := width - leftLen - utf8.RuneCountInString(r)
		if gap < 1 || r == "" {
			return left + col(7) + "\n"
		}
		return left + strings.Repeat(" ", gap) + col(c) + r + col(7) + "\n"
	}
	var b strings.Builder
	where := rd.title
	n := s.tf("reader.of", "n", rd.pos+1, "total", len(rd.ids))
	flags, _ := s.sys.Msgs.Flags(s.user.Name, m.ID)
	if flags&msgbase.FlagMarked != 0 {
		n = s.tr("reader.marked") + "  " + n
	}
	b.WriteString(right(label(0)+col(10)+where, lw+2+utf8.RuneCountInString(where), 11, n))
	from := h.From
	if h.OrigAddr != "" {
		from += ", " + h.OrigAddr
	}
	date := ""
	if !h.Written.IsZero() {
		date = h.Written.Format(s.tr("format.date") + " 15:04")
	}
	from = pad(from, max(width-lw-3-utf8.RuneCountInString(date), 10))
	b.WriteString(right(label(1)+col(15)+from, lw+2+utf8.RuneCountInString(from), 7, date))
	to := h.To
	if rd.box != "" || h.DestAddr != "" {
		if h.DestAddr != "" {
			to += ", " + h.DestAddr
		}
	}
	thread := ""
	if i := indexOf(rd.ids, m.ReplyToID); m.ReplyToID != 0 && i >= 0 {
		thread = s.tf("reader.reply_to", "n", i+1)
	}
	to = pad(to, max(width-lw-3-utf8.RuneCountInString(thread), 10))
	b.WriteString(right(label(2)+col(15)+to, lw+2+utf8.RuneCountInString(to), 8, thread))
	b.WriteString(label(3) + col(14) + pad(h.Subject, width-lw-2) + col(7) + "\n")
	b.WriteString(col(8) + strings.Repeat("─", width) + col(7) + "\n")
	for _, l := range lines {
		if l.Kind == msgs.Kludge && !kludges {
			continue
		}
		c := 7
		switch l.Kind {
		case msgs.Quote:
			c = 14
		case msgs.Kludge:
			c = 8
		case msgs.Tear:
			c = 8
		case msgs.Origin:
			c = 3
		}
		for _, w := range msgs.Wrap(l, width) {
			b.WriteString(col(c) + w.Text + "\n")
		}
	}
	b.WriteString(col(7))
	s.cls()
	_, err := s.page(strings.TrimRight(b.String(), "\n"))
	return err
}

// The two mailboxes: private messages between callers, and FidoNet
// netmail.
const (
	boxPrivate = "private"
	boxNetmail = "netmail"
)

// mayNetmail reports whether the caller may read netmail on the BBS.
func (s *Session) mayNetmail() bool {
	return s.isSysop() || s.user.Level >= s.sys.Cfg.NetmailLevel
}

// mailbox lists the caller's private messages and reads the one chosen.
func (s *Session) mailbox() error { return s.letterBox(boxPrivate) }

// netmailBox lists the caller's FidoNet netmail (the sysop's: all of it)
// and reads the one chosen.
func (s *Session) netmailBox() error {
	if !s.mayNetmail() {
		return nil
	}
	return s.letterBox(boxNetmail)
}

// letters are the caller's letters of a box.
func (s *Session) letters(kind string) ([]msgs.Letter, error) {
	if kind == boxNetmail {
		if !s.mayNetmail() {
			return nil, nil
		}
		return s.sys.Msgs.Netmail(s.user.Name, s.user.Name, s.sys.Cfg.Addresses, s.isSysop())
	}
	return s.sys.Msgs.Mailbox(s.user.Name, s.user.Name, s.isSysop() && s.everyone)
}

// letterBox lists the letters of a box and reads the one chosen. In the
// private one the caller may write (W), and the sysop switches between
// their own letters and everyone's (A).
func (s *Session) letterBox(kind string) error {
	if s.sys.Msgs == nil {
		return s.noBase()
	}
	private := kind == boxPrivate
	keys := "mailbox."
	if !private {
		keys = "netmail."
	}
	for {
		s.node.set(func(n *NodeInfo) {
			n.Doing = "Mailbox"
			if !private {
				n.Doing = "Netmail"
			}
		})
		box, err := s.letters(kind)
		if err != nil {
			return err
		}
		s.heading(keys + "title")
		if private && s.isSysop() && s.everyone {
			s.line("mailbox.everyone")
		}
		write := private && s.canPrivate()
		// The sysop's A switches between their own letters and everyone's.
		toggle := ""
		if private && s.isSysop() {
			toggle = s.tr("mailbox.show_mine")
			if !s.everyone {
				toggle = s.tr("mailbox.show_everyone")
			}
		}
		if len(box) == 0 {
			s.line(keys + "empty")
			if !write && toggle == "" {
				return s.pause()
			}
			prompt := s.tr("mailbox.choose_empty")
			if !write {
				prompt = s.tr("mailbox.choose_none")
			}
			choice, err := s.ask("\r\n"+toggle+prompt, inputOpts{max: 6})
			if err == nil && toggle != "" && strings.EqualFold(choice, "a") {
				s.everyone = !s.everyone
				continue
			}
			if err != nil || !write || !strings.EqualFold(choice, "w") {
				return err
			}
			if err := s.writePrivate(nil); err != nil {
				return err
			}
			continue
		}
		cols, _ := s.t.Size()
		subjW := max(cols-1-5-2-24-1-6-1-4, 10)
		var b strings.Builder
		b.WriteString(col(3) + pad("", 7) + pad(s.tr("mailbox.from_to"), 25) + pad(s.tr("mailbox.subject"), subjW+1) +
			s.tr("mailbox.date") + col(7) + "\n")
		firstNew := -1
		for i, l := range box {
			mark, who, c := col(8)+"> ", l.To, 7
			if l.ToMe {
				mark, who, c = col(2)+"< ", l.From, 15
			} else if !strings.EqualFold(strings.TrimSpace(l.From), s.user.Name) {
				// Someone else's letter, in the sysop's view of everyone's.
				mark, who = col(8)+"  ", l.From+" > "+l.To
			}
			newText := ""
			if l.ToMe && !l.Read {
				newText = col(14) + s.tr("mailbox.new")
				if firstNew < 0 {
					firstNew = i
				}
			}
			date := ""
			if !l.Written.IsZero() {
				date = l.Written.Format(s.tr("format.date_short"))
			}
			b.WriteString(col(11) + pad(strconv.Itoa(i+1), -4) + " " + mark + col(c) + pad(who, 24) + " " +
				col(7) + pad(l.Subject, subjW) + " " + col(8) + pad(date, 6) + " " + newText + col(7) + "\n")
		}
		if _, err := s.page(b.String()); err != nil {
			return err
		}
		prompt := s.tr("mailbox.choose_none")
		if firstNew >= 0 {
			prompt = s.tr("mailbox.choose")
		}
		if write {
			prompt = s.tr("mailbox.write") + prompt
		}
		choice, err := s.ask("\r\n"+toggle+prompt, inputOpts{max: 6})
		if err != nil || strings.EqualFold(choice, "q") {
			return err
		}
		if toggle != "" && strings.EqualFold(choice, "a") {
			s.everyone = !s.everyone
			continue
		}
		if write && strings.EqualFold(choice, "w") {
			if err := s.writePrivate(nil); err != nil {
				return err
			}
			continue
		}
		pos := firstNew
		if choice != "" {
			n, err := strconv.Atoi(choice)
			if err != nil || n < 1 || n > len(box) {
				continue
			}
			pos = n - 1
		}
		if pos < 0 {
			return nil
		}
		ids := make([]int64, len(box))
		for i, l := range box {
			ids[i] = l.ID
		}
		if _, err := s.reader(&reading{title: s.tr(keys + "title"), ids: ids, pos: pos, box: kind}); err != nil {
			return err
		}
	}
}

// newMail counts the caller's new mail: private letters, netmail (for
// those who may read it there) and messages in the areas.
func (s *Session) newMail() (letters, netmail []int64, areas []shownArea, count int, err error) {
	unread := func(kind string) ([]int64, error) {
		box, err := s.letters(kind)
		var ids []int64
		for _, l := range box {
			if l.ToMe && !l.Read {
				ids = append(ids, l.ID)
			}
		}
		return ids, err
	}
	// The private box with the caller's own letters only, even for a
	// sysop looking at everyone's.
	everyone := s.everyone
	s.everyone = false
	letters, err = unread(boxPrivate)
	s.everyone = everyone
	if err != nil {
		return
	}
	if netmail, err = unread(boxNetmail); err != nil {
		return
	}
	all, err := s.visibleAreas()
	if err != nil {
		return
	}
	for _, a := range all {
		if a.New > 0 {
			areas = append(areas, a)
			count += a.New
		}
	}
	return
}

// newScan reads the caller's new mail: their letters first, then their
// netmail, then the areas with new messages.
func (s *Session) newScan() error {
	if s.sys.Msgs == nil {
		return s.noBase()
	}
	s.node.set(func(n *NodeInfo) { n.Doing = "New mail scan" })
	letters, netmail, areas, _, err := s.newMail()
	if err != nil {
		return err
	}
	for _, b := range []struct {
		kind string
		ids  []int64
	}{{boxPrivate, letters}, {boxNetmail, netmail}} {
		if len(b.ids) == 0 {
			continue
		}
		title := "mailbox.title"
		if b.kind == boxNetmail {
			title = "netmail.title"
		}
		stop, err := s.reader(&reading{title: s.tr(title), ids: b.ids, scan: true, box: b.kind})
		if err != nil || stop {
			return err
		}
	}
	for _, a := range areas {
		stop, err := s.readArea(a.Area, true)
		if err != nil || stop {
			return err
		}
	}
	s.cls()
	if len(letters) == 0 && len(netmail) == 0 && len(areas) == 0 {
		s.line("scan.none")
	} else {
		s.line("scan.done")
	}
	return s.pause()
}

// mailAtLogin tells the caller about their new mail and offers to read it.
func (s *Session) mailAtLogin() error {
	if s.sys.Msgs == nil {
		return nil
	}
	letters, netmail, areas, count, err := s.newMail()
	if err != nil {
		s.sys.Log.Printf("node %d: new mail: %v", s.node.Num, err)
		return nil
	}
	if len(letters) == 0 && len(netmail) == 0 && count == 0 {
		return nil
	}
	s.cls()
	if len(letters) > 0 {
		s.line("scan.letters", "n", len(letters))
	}
	if len(netmail) > 0 {
		s.line("scan.netmail", "n", len(netmail))
	}
	if count > 0 {
		s.line("scan.messages", "n", count, "areas", len(areas))
	}
	s.out("\r\n")
	ok, err := s.yesNo(s.tr("scan.now"), true)
	if err != nil || !ok {
		return err
	}
	return s.newScan()
}
