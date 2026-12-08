package msgs

import (
	"strings"
	"testing"

	"github.com/uncleeugene/ftnkit/compose"
	"github.com/uncleeugene/motoss/ftn"
	"github.com/uncleeugene/motoss/msgbase"

	"github.com/uncleeugene/avocado/internal/testbase"
)

func TestAreasAndReading(t *testing.T) {
	b, err := Open(testbase.Scratch(t), "CP866")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	areas, err := b.Areas("Ann Example")
	if err != nil || len(areas) != 3 {
		t.Fatalf("%v %+v", err, areas)
	}
	echo := areas[2]
	if echo.Tag != "TEST.ECHO" || echo.Count != 3 || echo.New != 3 || echo.Description != "A test echo" {
		t.Fatalf("echo: %+v", echo)
	}
	ids, _ := b.IDs(echo.ID)
	m, _ := b.Get(ids[1])
	if err := b.Read("Ann Example", m); err != nil {
		t.Fatal(err)
	}
	areas, _ = b.Areas("Ann Example")
	if areas[2].New != 1 || areas[2].HighID != ids[1] {
		t.Errorf("after reading the second: %+v", areas[2])
	}
	if f, _ := b.Flags("Ann Example", ids[1]); f&msgbase.FlagRead == 0 {
		t.Error("no read flag")
	}
	// Someone else's positions are their own.
	if other, _ := b.Areas("Bob"); other[2].New != 3 {
		t.Errorf("Bob: %+v", other[2])
	}
	// A new caller starts at the newest message everywhere.
	if err := b.CatchUp("Carl"); err != nil {
		t.Fatal(err)
	}
	for _, a := range must(b.Areas("Carl")) {
		if a.New != 0 {
			t.Errorf("Carl after catching up: %+v", a)
		}
	}

	// The CP866 message, decoded.
	m, _ = b.Get(ids[2])
	h, lines := b.Decode(m, "")
	if h.From != "Иван" || h.Subject != "Привет" || lines[0].Text != "Привет!" {
		t.Errorf("cp866: %+v %+v", h, lines)
	}
	// Kludges, tear line and origin; quotes; escapes taken out.
	m, _ = b.Get(ids[0])
	_, lines = b.Decode(m, "")
	kinds := []Kind{Plain, Kludge, Tear, Origin}
	for i, k := range kinds {
		if lines[i].Kind != k {
			t.Errorf("line %d %q: kind %d, want %d", i, lines[i].Text, lines[i].Kind, k)
		}
	}
	if lines[1].Text != "@MSGID: 2:9999/2 1" {
		t.Errorf("kludge: %q", lines[1].Text)
	}
	m, _ = b.Get(ids[1])
	_, lines = b.Decode(m, "")
	if lines[0].Kind != Quote || lines[1].Text != "Hi Ann!" {
		t.Errorf("reply: %+v", lines)
	}
	if r, _ := b.Replies(ids[0]); len(r) != 1 || r[0] != ids[1] {
		t.Errorf("replies: %v", r)
	}
	if m.ReplyToID != ids[0] {
		t.Errorf("reply to: %d", m.ReplyToID)
	}
}

func TestNetmail(t *testing.T) {
	b, err := Open(testbase.Scratch(t), "CP866")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	box, err := b.Netmail("Ann Example", "ann example", []string{"2:9999/1", "2:9999/1.1"}, false)
	if err != nil {
		t.Fatal(err)
	}
	var subjects []string
	for _, l := range box {
		subjects = append(subjects, l.Subject)
	}
	if strings.Join(subjects, ",") != "To Ann,From Ann" || !box[0].ToMe || box[1].ToMe || box[0].Read {
		t.Errorf("mailbox: %+v", box)
	}
	// The sysop reads all of it.
	all, _ := b.Netmail("Sysop", "Sysop", []string{"2:9999/1"}, true)
	if len(all) != 4 {
		t.Errorf("sysop: %d letters", len(all))
	}
	// Netmail is not the mailbox, which without a private area is empty.
	if box, _ := b.Mailbox("Ann Example", "Ann Example", true); len(box) != 0 {
		t.Errorf("mailbox: %+v", box)
	}
}

// Private messages written into netmail before there was a private area
// move there once, with their readers' flags and their thread; netmail
// stays. The area is hidden in the sense that only mailboxes show it:
// each caller sees their own letters, the sysop with all everyone's.
func TestPrivateArea(t *testing.T) {
	b, err := Open(testbase.Scratch(t), "CP866")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if _, err := b.PostPrivate(compose.Outgoing{From: "Ann", To: "Bob", Body: "x"}, "Ann"); err == nil {
		t.Error("posted without a private area")
	}
	areas, _ := b.Areas("")
	var netmail int64
	for _, a := range areas {
		if a.Kind == msgbase.Netmail {
			netmail = a.ID
		}
	}
	main, _ := ftn.ParseAddr("2:9999/1")
	old := func(from, to, subj string, orig *msgbase.Message) *msgbase.Message {
		o := compose.Outgoing{AreaID: netmail, Netmail: true, Attr: compose.AttrPrivate, From: from, To: to,
			Subject: subj, FromAddr: main, ToAddr: main, Body: subj + "\n", Charset: "UTF-8"}
		if orig != nil {
			o.Reply, o.ReplyToID = orig.MsgID, orig.ID
		}
		m, err := b.post(o, from, msgbase.Received)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	hi := old("Ann Example", "Bob", "Hi Bob", nil)
	old("Bob", "Ann Example", "Re: Hi Bob", hi)
	old("Ann Example", "Stranger", "Not a caller", nil) // stays: Stranger is not a user
	if err := b.SetFlags("Bob", hi.ID, msgbase.FlagRead|msgbase.FlagMarked, 0); err != nil {
		t.Fatal(err)
	}
	before, _ := b.IDs(netmail)
	users := map[string]bool{"Ann Example": true, "Bob": true, "Sysop": true}
	isUser := func(n string) bool { return users[n] }
	moved, err := b.SetPrivate("BBS.PRIVATE", []string{"2:9999/1"}, isUser)
	if err != nil || moved != 2 {
		t.Fatalf("moved %d: %v", moved, err)
	}
	priv, ok := b.Private()
	if !ok || priv.Kind != msgbase.Local || priv.Tag != "BBS.PRIVATE" {
		t.Fatalf("private area %+v", priv)
	}
	after, _ := b.IDs(netmail)
	if len(after) != len(before)-2 {
		t.Errorf("netmail %d -> %d", len(before), len(after))
	}
	ids, _ := b.IDs(priv.ID)
	if len(ids) != 2 {
		t.Fatalf("private area: %v", ids)
	}
	first, _ := b.Get(ids[0])
	reply, _ := b.Get(ids[1])
	if string(first.Subject) != "Hi Bob" || reply.ReplyToID != first.ID || first.State != msgbase.Received {
		t.Errorf("moved: %+v / %+v", first, reply)
	}
	if f, _ := b.Flags("Bob", first.ID); f != msgbase.FlagRead|msgbase.FlagMarked {
		t.Errorf("Bob's flags: %x", f)
	}
	if f, _ := b.Flags("Ann Example", first.ID); f != msgbase.FlagRead {
		t.Errorf("Ann's flags: %x", f)
	}
	// Again: nothing more to move, the same area.
	if moved, err := b.SetPrivate("bbs.private", []string{"2:9999/1"}, isUser); err != nil || moved != 0 {
		t.Errorf("again: %d %v", moved, err)
	}
	if p2, _ := b.Private(); p2.ID != priv.ID {
		t.Errorf("another area: %+v", p2)
	}
	// New ones go there too.
	m, err := b.PostPrivate(compose.Outgoing{From: "Sysop", To: "Bob", Subject: "Welcome", FromAddr: main, ToAddr: main, Body: "hi\n"}, "Sysop")
	if err != nil || m.AreaID != priv.ID {
		t.Fatalf("posted %+v %v", m, err)
	}

	subjects := func(box []Letter) string {
		var out []string
		for _, l := range box {
			out = append(out, l.Subject)
		}
		return strings.Join(out, ",")
	}
	addrs := []string{"2:9999/1"}
	bob, _ := b.Mailbox("Bob", "Bob", false)
	if got := subjects(bob); got != "Hi Bob,Re: Hi Bob,Welcome" {
		t.Errorf("Bob: %s", got)
	}
	// Ann's mailbox has her private messages only; her netmail (and the
	// letter that stayed there) is apart.
	ann, _ := b.Mailbox("Ann Example", "Ann Example", false)
	if got := subjects(ann); got != "Hi Bob,Re: Hi Bob" {
		t.Errorf("Ann: %s", got)
	}
	ann, _ = b.Netmail("Ann Example", "Ann Example", addrs, false)
	if got := subjects(ann); got != "To Ann,From Ann,Not a caller" {
		t.Errorf("Ann's netmail: %s", got)
	}
	sysop, _ := b.Mailbox("Sysop", "Sysop", false)
	if got := subjects(sysop); got != "Welcome" {
		t.Errorf("sysop, own: %s", got)
	}
	sysop, _ = b.Mailbox("Sysop", "Sysop", true)
	if got := subjects(sysop); got != "Hi Bob,Re: Hi Bob,Welcome" {
		t.Errorf("sysop, everyone's: %s", got)
	}

	// An area of that tag that could send mail out is refused.
	b2, _ := Open(testbase.Scratch(t), "CP866")
	defer b2.Close()
	if _, err := b2.SetPrivate("TEST.ECHO", addrs, isUser); err == nil {
		t.Error("an echo taken as the private area")
	}
	if _, ok := b2.Private(); ok {
		t.Error("private area set after the refusal")
	}
}

func TestWrap(t *testing.T) {
	got := Wrap(Line{Plain, "one two three four five six seven"}, 14)
	want := []string{"one two three", "four five six", "seven"}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i].Text != want[i] {
			t.Errorf("%d: %q", i, got[i].Text)
		}
	}
	q := Wrap(Line{Quote, " AE> one two three four five six"}, 16)
	if len(q) < 2 || !strings.HasPrefix(q[1].Text, " AE> ") {
		t.Errorf("quote: %+v", q)
	}
	if l := Wrap(Line{Plain, strings.Repeat("x", 30)}, 12); len(l) != 3 || l[0].Text != strings.Repeat("x", 12) {
		t.Errorf("long word: %+v", l)
	}
	if got := clean("a\tb\x07c"); got != "a       bc" {
		t.Errorf("clean: %q", got)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// A posted message is local mail with a fresh MSGID, read by its writer,
// who stays caught up only if they were.
func TestPost(t *testing.T) {
	b, err := Open(testbase.Scratch(t), "CP866")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	areas, _ := b.Areas("Ann Example")
	local, echo := areas[0], areas[2]
	from, _ := ftn.ParseAddr("2:9999/1")
	b.CatchUp("Ann Example")
	post := func(a Area, body string, writer ...string) *msgbase.Message {
		t.Helper()
		w := "Ann Example"
		if len(writer) > 0 {
			w = writer[0]
		}
		m, err := b.Post(compose.Outgoing{AreaID: a.ID, From: w, To: "All", Subject: "Hi",
			FromAddr: from, Body: body, Origin: "Test BBS", Charset: "CP866", Tearline: "avocado test"}, w)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := post(local, "Привет\n")
	got, _ := b.Get(m.ID)
	if got.State != msgbase.LocalNew || !strings.HasPrefix(got.MsgID, "2:9999/1 ") || got.Charset != "CP866" {
		t.Errorf("posted: %+v", got)
	}
	_, lines := b.Decode(got, "")
	if text := strings.Join(Body(lines), "|"); text != "Привет" {
		t.Errorf("body %q", text)
	}
	if f, _ := b.Flags("Ann Example", m.ID); f&msgbase.FlagRead == 0 {
		t.Error("not read by its writer")
	}
	if m2 := post(local, "again"); m2.MsgID == m.MsgID {
		t.Error("the same MSGID twice")
	}
	areas, _ = b.Areas("Ann Example")
	if areas[0].New != 0 {
		t.Errorf("own messages new: %+v", areas[0])
	}
	// Bob has not read the echo: his post does not skip it.
	post(echo, "x", "Bob")
	if a, _ := b.Areas("Bob"); a[2].HighID != 0 {
		t.Errorf("Bob's echo: %+v", a[2])
	}
}
