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

func TestMailbox(t *testing.T) {
	b, err := Open(testbase.Scratch(t), "CP866")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	box, err := b.Mailbox("Ann Example", "ann example", []string{"2:9999/1", "2:9999/1.1"}, false)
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
	all, _ := b.Mailbox("Sysop", "Sysop", []string{"2:9999/1"}, true)
	if len(all) != 4 {
		t.Errorf("sysop: %d letters", len(all))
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
