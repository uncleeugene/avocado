// Package zmodem sends files with ZModem (Chuck Forsberg's protocol, as
// lrzsz, SyncTERM, NetRunner and Tera Term speak it), for telnet callers'
// downloads. Only the sending side: avocado gives files, a caller's
// terminal receives them.
package zmodem

import (
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"time"
)

// Port is the line to the receiver.
type Port interface {
	// Read waits up to timeout for bytes; ErrTimeout when none came.
	Read(p []byte, timeout time.Duration) (int, error)
	// Write sends all of p.
	Write(p []byte) error
}

// ErrTimeout is a Port's error when nothing came in time.
var ErrTimeout = errors.New("timeout")

var (
	// ErrNoReceiver: the caller's terminal never answered (it does not
	// speak ZModem, or did not start receiving).
	ErrNoReceiver = errors.New("the terminal did not start a ZModem receive")
	// ErrCancelled: the receiver (or the caller, with Ctrl-X) stopped
	// the transfer.
	ErrCancelled = errors.New("cancelled by the receiver")
	// ErrSkipped: the receiver did not want the file (it has it).
	ErrSkipped = errors.New("skipped by the receiver")
)

// The protocol's bytes.
const (
	zpad   = '*'
	zdle   = 0x18
	zbin   = 'A'
	zhex   = 'B'
	zbin32 = 'C'
	xon    = 0x11
	can    = 0x18

	// Frame types.
	zrqinit    = 0
	zrinit     = 1
	zsinit     = 2
	zack       = 3
	zfile      = 4
	zskip      = 5
	znak       = 6
	zabort     = 7
	zfin       = 8
	zrpos      = 9
	zdata      = 10
	zeof       = 11
	zferr      = 12
	zcrc       = 13
	zchallenge = 14
	zcan       = 16

	// Ends of data subpackets.
	zcrce = 'h' // end of frame; a header follows
	zcrcg = 'i' // more follows, no answer
	zcrcq = 'j' // more follows, answer ZACK
	zcrcw = 'k' // end of frame, answer ZACK

	// ZRINIT's flags (in ZF0).
	canFDX  = 0x01
	canOVIO = 0x02
	canFC32 = 0x20
	escCtl  = 0x40

	// ZFILE's conversion option (ZF0): binary.
	zcbin = 1
)

// File is a file to send.
type File struct {
	Name    string
	Size    int64
	ModTime time.Time
	Data    io.ReaderAt
}

// Timeouts and retries; variables for tests.
var (
	// startWait is how long the receiver has to answer, in all: the
	// caller may need a moment to start their download.
	startWait = 30 * time.Second
	// answerWait is how long an answer may take during the transfer.
	answerWait = 10 * time.Second
	retries    = 5
)

const blockSize = 1024

// header is a frame header: a type and four bytes (ZP0..ZP3, which are
// ZF3..ZF0 for flags).
type header struct {
	typ byte
	d   [4]byte
}

func posHeader(typ byte, pos int64) header {
	return header{typ, [4]byte{byte(pos), byte(pos >> 8), byte(pos >> 16), byte(pos >> 24)}}
}

func (h header) pos() int64 {
	return int64(h.d[0]) | int64(h.d[1])<<8 | int64(h.d[2])<<16 | int64(h.d[3])<<24
}

// sender is one ZModem session.
type sender struct {
	p Port
	// What the receiver can do.
	crc32     bool
	escCtl    bool
	streaming bool // full duplex and overlapped I/O, no buffer limit
	// Incoming bytes not read yet, and the CANs in a row seen.
	in   []byte
	cans int
	// lastOut is the last byte sent, for the "@" CR rule.
	lastOut byte
	out     []byte
}

// Send sends files over p. It returns how many bytes of each file the
// receiver has (for a file it skipped: 0), and the first error; a file
// the receiver skipped is ErrSkipped, once the session has ended.
func Send(p Port, files []File) ([]int64, error) {
	s := &sender{p: p}
	done := make([]int64, len(files))
	if err := s.start(); err != nil {
		s.cancel()
		return done, err
	}
	var total int64
	for _, f := range files {
		total += f.Size
	}
	var skipped error
	for i, f := range files {
		n, err := s.sendFile(f, len(files)-i, total)
		done[i] = n
		total -= f.Size
		if errors.Is(err, ErrSkipped) {
			skipped = err // the session goes on, and ends as usual
			continue
		}
		if err != nil {
			if !errors.Is(err, ErrCancelled) {
				s.cancel()
			}
			return done, err
		}
	}
	s.finish()
	return done, skipped
}

// start sends ZRQINIT until the receiver answers with ZRINIT.
func (s *sender) start() error {
	// "rz\r" starts the receiver of a terminal that runs one by command.
	if err := s.p.Write([]byte("rz\r")); err != nil {
		return err
	}
	deadline := time.Now().Add(startWait)
	for time.Now().Before(deadline) {
		if err := s.sendHex(header{typ: zrqinit}); err != nil {
			return err
		}
		h, err := s.readHeader(min(5*time.Second, time.Until(deadline)))
		switch {
		case errors.Is(err, ErrTimeout) || errors.Is(err, errBadHeader):
			continue
		case err != nil:
			return err
		}
		switch h.typ {
		case zrinit:
			flags := h.d[3]
			buf := int(h.d[0]) | int(h.d[1])<<8
			s.crc32 = flags&canFC32 != 0
			s.escCtl = flags&escCtl != 0
			s.streaming = flags&canFDX != 0 && flags&canOVIO != 0 && buf == 0
			return nil
		case zchallenge:
			if err := s.sendHex(header{zack, h.d}); err != nil {
				return err
			}
		case zsinit:
			// Its data subpacket (an attention string) is not needed.
			s.skipSubpacket()
			if err := s.sendHex(header{typ: zack}); err != nil {
				return err
			}
		case zabort, zcan, zfin:
			return ErrCancelled
		}
	}
	return ErrNoReceiver
}

// sendFile sends one file: ZFILE, then data from where the receiver asks.
func (s *sender) sendFile(f File, left int, totalLeft int64) (int64, error) {
	info := fmt.Sprintf("%s\x00%d %o %o 0 %d %d\x00", f.Name, f.Size, f.ModTime.Unix(), 0o100644, left, totalLeft)
	var pos int64
	for try := 0; ; try++ {
		if try == retries {
			return 0, errors.New("the receiver does not take the file")
		}
		if err := s.sendBin(header{zfile, [4]byte{0, 0, 0, zcbin}}); err != nil {
			return 0, err
		}
		if err := s.sendData([]byte(info), zcrcw); err != nil {
			return 0, err
		}
		h, err := s.readHeader(answerWait)
		if errors.Is(err, ErrTimeout) || errors.Is(err, errBadHeader) {
			continue
		}
		if err != nil {
			return 0, err
		}
		switch h.typ {
		case zrpos:
			pos = h.pos()
		case zskip:
			return 0, ErrSkipped
		case zcrc:
			crc, err := fileCRC(f)
			if err != nil {
				return 0, err
			}
			if err := s.sendHex(posHeader(zcrc, int64(crc))); err != nil {
				return 0, err
			}
			try = -1 // the ZRPOS comes next
			continue
		case zabort, zferr, zcan, zfin:
			return 0, ErrCancelled
		default: // ZRINIT again, ZNAK: send it again
			continue
		}
		break
	}
	return s.sendFrom(f, pos)
}

// fileCRC is the CRC-32 of a whole file (ZCRC's answer).
func fileCRC(f File) (uint32, error) {
	h := crc32.NewIEEE()
	if _, err := io.Copy(h, io.NewSectionReader(f.Data, 0, f.Size)); err != nil {
		return 0, err
	}
	return h.Sum32(), nil
}

// sendFrom sends the file's data from pos, and ZEOF, until the receiver
// says it has it all (ZRINIT); it goes back where a ZRPOS says. A frame
// is a ZDATA header and subpackets: streaming, they go on without an
// answer (ZCRCG) to the last (ZCRCE); to a receiver that cannot take
// that, each ends the frame and waits for its ZACK (ZCRCW), and the next
// starts a frame of its own.
func (s *sender) sendFrom(f File, pos int64) (int64, error) {
	buf := make([]byte, blockSize)
	eofTries := 0
	for {
		pos = max(0, min(pos, f.Size))
		if pos < f.Size || f.Size == 0 {
			if err := s.sendBin(posHeader(zdata, pos)); err != nil {
				return pos, err
			}
			if f.Size == 0 {
				if err := s.sendData(nil, zcrce); err != nil {
					return pos, err
				}
			}
			newFrame := false
			for pos < f.Size && !newFrame {
				n, err := f.Data.ReadAt(buf, pos)
				if n == 0 && err != nil {
					return pos, err
				}
				end := byte(zcrcg)
				switch {
				case pos+int64(n) >= f.Size:
					end = zcrce
				case !s.streaming:
					end = zcrcw
				}
				if err := s.sendData(buf[:n], end); err != nil {
					return pos, err
				}
				pos += int64(n)
				if end == zcrcw {
					newFrame = true
					h, err := s.readHeader(answerWait)
					switch {
					case errors.Is(err, ErrTimeout) || errors.Is(err, errBadHeader):
						pos -= int64(n) // that block again
					case err != nil:
						return pos, err
					case h.typ == zrpos:
						pos = h.pos()
					case h.typ == zabort || h.typ == zferr || h.typ == zcan:
						return pos, ErrCancelled
					}
					continue
				}
				if end == zcrce {
					break
				}
				// Streaming: listen between subpackets for a ZRPOS (an
				// error on the receiver's side) or a cancel.
				h, err := s.readHeader(0)
				switch {
				case errors.Is(err, ErrTimeout) || errors.Is(err, errBadHeader):
				case err != nil:
					return pos, err
				case h.typ == zrpos:
					// End this frame (an empty ZCRCE, as lrzsz does), and
					// start again from there.
					if err := s.sendData(nil, zcrce); err != nil {
						return pos, err
					}
					pos, newFrame = h.pos(), true
				case h.typ == zabort || h.typ == zferr || h.typ == zcan:
					return pos, ErrCancelled
				}
			}
			if newFrame {
				continue
			}
		}
		// The end: ZEOF, until the receiver says it has the file.
		again := false
		for !again {
			if eofTries == retries {
				return pos, errors.New("the receiver does not confirm the end of the file")
			}
			eofTries++
			if err := s.sendBin(posHeader(zeof, f.Size)); err != nil {
				return pos, err
			}
			h, err := s.readHeader(answerWait)
			switch {
			case errors.Is(err, ErrTimeout) || errors.Is(err, errBadHeader):
			case err != nil:
				return pos, err
			case h.typ == zrinit:
				return f.Size, nil
			case h.typ == zskip:
				return pos, ErrSkipped
			case h.typ == zrpos:
				pos, again = h.pos(), true // some of it again, from there
			case h.typ == zabort || h.typ == zferr || h.typ == zcan || h.typ == zfin:
				return pos, ErrCancelled
			}
		}
	}
}

// finish ends the session: ZFIN both ways, then "OO" (over and out).
func (s *sender) finish() {
	for try := 0; try < 3; try++ {
		if s.sendHex(header{typ: zfin}) != nil {
			return
		}
		h, err := s.readHeader(5 * time.Second)
		if err == nil && h.typ == zfin {
			break
		}
		if err != nil && !errors.Is(err, ErrTimeout) && !errors.Is(err, errBadHeader) {
			return
		}
	}
	s.p.Write([]byte("OO"))
}

// cancel stops the receiver: eight CANs, then backspaces over them for a
// terminal that showed them.
func (s *sender) cancel() {
	b := []byte{can, can, can, can, can, can, can, can, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8}
	s.p.Write(b)
}
