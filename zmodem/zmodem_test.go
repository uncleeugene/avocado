package zmodem

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/uncleeugene/avocado/internal/zmtest"
)

// port is the sender's end of a test line.
type port struct{ *zmtest.Pipe }

func (p port) Read(b []byte, timeout time.Duration) (int, error) {
	n, err := p.Pipe.Read(b, timeout)
	if errors.Is(err, zmtest.ErrTimeout) {
		return n, ErrTimeout
	}
	return n, err
}

type receiver = zmtest.Receiver

var content = zmtest.Content

func send(t *testing.T, r *receiver, data []byte) ([]int64, error) {
	t.Helper()
	sp, rp := zmtest.Pipes()
	r.T, r.P = t, rp
	done := make(chan struct{})
	go func() { r.Run(); close(done) }()
	n, err := Send(port{sp}, []File{{Name: "LAGOON10.ZIP", Size: int64(len(data)), ModTime: time.Unix(1700000000, 0), Data: bytes.NewReader(data)}})
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the receiver did not finish")
	}
	return n, err
}

// A file arrives whole, every byte value through the escapes, streaming
// with 32-bit CRCs and in acknowledged frames with 16-bit ones.
func TestSend(t *testing.T) {
	data := content(5000)
	for _, r := range []*receiver{{FC32: true, Stream: true}, {FC32: false, Stream: false}, {FC32: true, Stream: false}} {
		n, err := send(t, r, data)
		if err != nil || n[0] != int64(len(data)) {
			t.Fatalf("%+v: %v %v", r, n, err)
		}
		if !bytes.Equal(r.Data, data) {
			t.Errorf("fc32 %v stream %v: the data differs", r.FC32, r.Stream)
		}
		if !strings.HasPrefix(r.Info, "LAGOON10.ZIP\x005000 ") || !r.SawOO {
			t.Errorf("info %q, OO %v", r.Info, r.SawOO)
		}
	}
	// An empty file.
	r := &receiver{FC32: true, Stream: true}
	if n, err := send(t, r, nil); err != nil || n[0] != 0 || len(r.Data) != 0 {
		t.Errorf("empty: %v %v", n, err)
	}
}

// The receiver resumes a file it has part of, asks for data again after
// an error, skips a file it has, or cancels.
func TestResumeRewindSkipCancel(t *testing.T) {
	data := content(20000)
	r := &receiver{FC32: true, Stream: true, ResumeAt: 7000}
	r.Data = append([]byte(nil), data[:7000]...)
	if n, err := send(t, r, data); err != nil || n[0] != 20000 || !bytes.Equal(r.Data, data) {
		t.Errorf("resume: %v %v", n, err)
	}
	r = &receiver{FC32: true, Stream: true, RewindAt: 9000, RewindTo: 4096}
	if n, err := send(t, r, data); err != nil || n[0] != 20000 || !bytes.Equal(r.Data, data) || !r.Rewound {
		t.Errorf("rewind: %v %v", n, err)
	}
	r = &receiver{FC32: false, Stream: false, RewindAt: 3000, RewindTo: 2048}
	if n, err := send(t, r, data); err != nil || !bytes.Equal(r.Data, data) {
		t.Errorf("rewind, acknowledged: %v %v", n, err)
	}
	if _, err := send(t, &receiver{FC32: true, Stream: true, Skip: true}, data); !errors.Is(err, ErrSkipped) {
		t.Errorf("Skip: %v", err)
	}
	if _, err := send(t, &receiver{FC32: true, Stream: true, CancelAt: 5000}, data); !errors.Is(err, ErrCancelled) {
		t.Errorf("cancel: %v", err)
	}
}

// A terminal without ZModem never answers: the sender gives up, and
// cancels in case a receiver started late.
func TestNoReceiver(t *testing.T) {
	old := startWait
	startWait = 300 * time.Millisecond
	defer func() { startWait = old }()
	sp, rp := zmtest.Pipes()
	_, err := Send(port{sp}, []File{{Name: "x", Size: 1, Data: bytes.NewReader([]byte("x"))}})
	if !errors.Is(err, ErrNoReceiver) {
		t.Fatalf("%v", err)
	}
	var got []byte
	for {
		buf := make([]byte, 1024)
		n, err := rp.Read(buf, 0)
		if err != nil {
			break
		}
		got = append(got, buf[:n]...)
	}
	if !bytes.HasPrefix(got, []byte("rz\r**\x18B00")) || !bytes.Contains(got, bytes.Repeat([]byte{0x18}, 8)) {
		t.Errorf("sent %q", got)
	}
}
