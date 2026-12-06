package telnet

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/uncleeugene/avocado/term"
)

func TestNegotiation(t *testing.T) {
	srv, cli := net.Pipe()
	defer cli.Close()
	got := make(chan []byte, 16)
	go func() {
		for {
			b := make([]byte, 256)
			n, err := cli.Read(b)
			if err != nil {
				close(got)
				return
			}
			got <- b[:n]
		}
	}()
	tm := Open(srv)
	defer tm.Close()
	tm.SetCharset(term.CP437) // so the escaped 0xFF is a character
	first := <-got
	for _, opt := range [][]byte{{iac, will, optEcho}, {iac, will, optSGA}, {iac, do, optNAWS}, {iac, do, optTType}} {
		if !bytes.Contains(first, opt) {
			t.Errorf("no %v in %v", opt, first)
		}
	}
	// The client agrees to TTYPE and NAWS, sends its size, types "hi" with
	// an escaped 0xFF in the middle, and asks for something we refuse.
	cli.Write([]byte{iac, will, optTType, iac, will, optNAWS, iac, sb, optNAWS, 0, 132, 0, 43, iac, se,
		'h', iac, iac, 'i', iac, do, 99})
	var sent []byte
	deadline := time.After(2 * time.Second)
	for !bytes.Contains(sent, []byte{iac, wont, 99}) {
		select {
		case b := <-got:
			sent = append(sent, b...)
		case <-deadline:
			t.Fatalf("no answers: %v", sent)
		}
	}
	if !bytes.Contains(sent, []byte{iac, sb, optTType, ttypeSend, iac, se}) {
		t.Errorf("no TTYPE SEND: %v", sent)
	}
	cli.Write([]byte{iac, sb, optTType, ttypeIs, 'x', 't', 'e', 'r', 'm', iac, se})
	var typed []rune
	for len(typed) < 3 {
		k, err := tm.ReadKey(time.Now().Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		typed = append(typed, k.Rune)
	}
	if typed[0] != 'h' || typed[1] != '\u00a0' || typed[2] != 'i' {
		t.Errorf("typed %q", typed)
	}
	if c, r := tm.Size(); c != 132 || r != 43 {
		t.Errorf("size %dx%d", c, r)
	}
	time.Sleep(50 * time.Millisecond)
	if tm.Type() != "XTERM" {
		t.Errorf("type %q", tm.Type())
	}
	// IAC in output is doubled.
	go tm.WriteRaw([]byte{'a', 0xff, 'b'})
	select {
	case b := <-got:
		if !bytes.Equal(b, []byte{'a', iac, iac, 'b'}) {
			t.Errorf("out: %v", b)
		}
	case <-time.After(time.Second):
		t.Fatal("no output")
	}
}
