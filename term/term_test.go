package term

import (
	"io"
	"net"
	"testing"
	"time"
)

func TestDecodeKeys(t *testing.T) {
	var d decoder
	keys := d.feed([]byte("a\r\n\x1b[A\x1b[6~\x1bOP\x08\x7f\x03\x1b[12;40R\xd0\xb6"), UTF8)
	want := []Key{
		{Kind: KeyRune, Rune: 'a'}, {Kind: KeyEnter}, {Kind: KeyUp}, {Kind: KeyPgDn}, {Kind: KeyF, Num: 1},
		{Kind: KeyBackspace}, {Kind: KeyBackspace}, {Kind: KeyCtrl, Rune: 'c'}, {Kind: KeyCPR, Row: 12, Col: 40},
		{Kind: KeyRune, Rune: 'ж'},
	}
	if len(keys) != len(want) {
		t.Fatalf("got %+v", keys)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Errorf("key %d: %+v, want %+v", i, keys[i], want[i])
		}
	}
	// Device attributes: SyncTERM's, and an xterm's.
	if k := d.feed([]byte("\x1b[=67;84;101;114;109;1;324c\x1b[?1;2c"), UTF8); len(k) != 2 || k[0] != (Key{Kind: KeyDA, Num: 1}) || k[1] != (Key{Kind: KeyDA}) {
		t.Fatalf("DA: %+v", k)
	}
	// A lone Esc waits, then is the Esc key.
	if k := d.feed([]byte{0x1b}, UTF8); len(k) != 0 || !d.pending() {
		t.Fatal("Esc not pending")
	}
	if k := d.flush(); len(k) != 1 || k[0].Kind != KeyEsc {
		t.Fatalf("flush: %+v", k)
	}
	// CP866 bytes are Cyrillic; a LF after CR is no second Enter, a lone LF is one.
	if k := d.feed([]byte{0xa6, '\r', '\n', '\n'}, CP866); len(k) != 3 || k[0].Rune != 'ж' || k[2].Kind != KeyEnter {
		t.Fatalf("cp866: %+v", k)
	}
}

func TestEncode(t *testing.T) {
	for _, c := range []struct {
		cs   Charset
		in   string
		want string
	}{
		{UTF8, "ж╬", "ж╬"},
		{CP437, "╬▒é", "\xce\xb1\x82"},
		{CP866, "Жж╬", "\x86\xa6\xce"},
		{CP437, "Привет «мир»", "Privet \xaemir\xaf"},
		{ASCII, "╔═╗ ▒ Щука — «ok»", "+-+ # Shchuka - <<ok>>"},
		{ASCII, "\x1b[1;32mé", "\x1b[1;32me"},
	} {
		if got := string(c.cs.Encode(nil, c.in)); got != c.want {
			t.Errorf("%v %q: %q, want %q", c.cs, c.in, got, c.want)
		}
	}
}

func TestTermReadAndPrint(t *testing.T) {
	a, b := net.Pipe()
	tm := New(a, "test", "192.0.2.1")
	defer tm.Close()
	go b.Write([]byte("x\x1b"))
	k, err := tm.ReadKey(time.Now().Add(time.Second))
	if err != nil || k.Rune != 'x' {
		t.Fatalf("%v %+v", err, k)
	}
	k, err = tm.ReadKey(time.Now().Add(time.Second))
	if err != nil || k.Kind != KeyEsc {
		t.Fatalf("lone Esc: %v %+v", err, k)
	}
	if _, err := tm.ReadKey(time.Now().Add(20 * time.Millisecond)); err != ErrTimeout {
		t.Fatalf("timeout: %v", err)
	}
	tm.SetCharset(CP866)
	tm.SetANSI(false)
	go tm.Print("\x1b[1mЖ")
	buf := make([]byte, 8)
	n, _ := b.Read(buf)
	if string(buf[:n]) != "\x86" {
		t.Fatalf("print: %q", buf[:n])
	}
	b.Close()
	if _, err := tm.ReadKey(time.Now().Add(time.Second)); err != io.EOF {
		t.Fatalf("hang-up: %v", err)
	}
}
