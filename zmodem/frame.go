package zmodem

import (
	"encoding/hex"
	"errors"
	"hash/crc32"
	"time"
)

// errBadHeader is a header that came garbled (a bad CRC, a bad hex digit).
var errBadHeader = errors.New("bad header")

// crc16 is the CRC of ZModem's headers and 16-bit subpackets (CCITT,
// XModem's: polynomial 0x1021, starting at 0).
func crc16(crc uint16, data ...byte) uint16 {
	for _, b := range data {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// esc adds a byte to the output, escaped where it must be: ZDLE itself,
// XON/XOFF and DLE (in both halves), CR always (telnet would make CR NUL
// of it), 0x7F and 0xFF (0xFF is telnet's IAC), and with ESCCTL every
// control character.
func (s *sender) esc(b byte) {
	switch {
	case b == zdle || b == 0x10 || b == 0x90 || b == 0x11 || b == 0x91 || b == 0x13 || b == 0x93 || b == 0x0d || b == 0x8d:
		s.out = append(s.out, zdle, b^0x40)
	case b == 0x7f:
		s.out = append(s.out, zdle, 'l')
	case b == 0xff:
		s.out = append(s.out, zdle, 'm')
	case s.escCtl && b&0x60 == 0:
		s.out = append(s.out, zdle, b^0x40)
	default:
		s.out = append(s.out, b)
	}
	s.lastOut = b
}

func (s *sender) flush() error {
	err := s.p.Write(s.out)
	s.out = s.out[:0]
	return err
}

// sendHex sends a hex header (what the receiver's side sends, and the
// sender's ZRQINIT and ZFIN): "**", ZDLE, "B", the type, data and CRC in
// hex digits, CR LF, and XON (not after ZFIN and ZACK).
func (s *sender) sendHex(h header) error {
	raw := []byte{h.typ, h.d[0], h.d[1], h.d[2], h.d[3]}
	crc := crc16(0, raw...)
	raw = append(raw, byte(crc>>8), byte(crc))
	s.out = append(s.out, zpad, zpad, zdle, zhex)
	s.out = append(s.out, []byte(hex.EncodeToString(raw))...)
	s.out = append(s.out, '\r', 0x8a)
	if h.typ != zfin && h.typ != zack {
		s.out = append(s.out, xon)
	}
	return s.flush()
}

// sendBin sends a binary header, with a 32-bit CRC when the receiver can
// check one.
func (s *sender) sendBin(h header) error {
	raw := []byte{h.typ, h.d[0], h.d[1], h.d[2], h.d[3]}
	if s.crc32 {
		s.out = append(s.out, zpad, zdle, zbin32)
		for _, b := range raw {
			s.esc(b)
		}
		c := crc32.ChecksumIEEE(raw)
		for _, b := range []byte{byte(c), byte(c >> 8), byte(c >> 16), byte(c >> 24)} {
			s.esc(b)
		}
	} else {
		s.out = append(s.out, zpad, zdle, zbin)
		for _, b := range raw {
			s.esc(b)
		}
		c := crc16(0, raw...)
		s.esc(byte(c >> 8))
		s.esc(byte(c))
	}
	return s.flush()
}

// sendData sends a data subpacket: the data, ZDLE and its end, the CRC of
// both (XON after ZCRCW, as lrzsz sends it).
func (s *sender) sendData(data []byte, end byte) error {
	for _, b := range data {
		s.esc(b)
	}
	s.out = append(s.out, zdle, end)
	if s.crc32 {
		c := crc32.Update(crc32.ChecksumIEEE(data), crc32.IEEETable, []byte{end})
		for _, b := range []byte{byte(c), byte(c >> 8), byte(c >> 16), byte(c >> 24)} {
			s.esc(b)
		}
	} else {
		c := crc16(crc16(0, data...), end)
		s.esc(byte(c >> 8))
		s.esc(byte(c))
	}
	if end == zcrcw {
		s.out = append(s.out, xon)
	}
	return s.flush()
}

// next is the next byte from the receiver. Five CANs in a row are a
// cancel.
func (s *sender) next(timeout time.Duration) (byte, error) {
	if len(s.in) == 0 {
		buf := make([]byte, 1024)
		n, err := s.p.Read(buf, timeout)
		if err != nil {
			return 0, err
		}
		s.in = buf[:n]
	}
	b := s.in[0]
	s.in = s.in[1:]
	if b == can {
		s.cans++
		if s.cans >= 5 {
			return 0, ErrCancelled
		}
	} else {
		s.cans = 0
	}
	return b, nil
}

// nextData is the next byte of a binary header or subpacket, ZDLE
// sequences undone; end is set for a subpacket's end (ZCRCE and the rest).
func (s *sender) nextData(timeout time.Duration) (b byte, end bool, err error) {
	for {
		c, err := s.next(timeout)
		if err != nil {
			return 0, false, err
		}
		switch c {
		case xon, xon | 0x80, 0x13, 0x93:
			continue // flow control, not data
		case zdle:
		default:
			return c, false, nil
		}
		c, err = s.next(timeout)
		if err != nil {
			return 0, false, err
		}
		switch {
		case c == zcrce || c == zcrcg || c == zcrcq || c == zcrcw:
			return c, true, nil
		case c == 'l':
			return 0x7f, false, nil
		case c == 'm':
			return 0xff, false, nil
		case c&0x60 == 0x40:
			return c ^ 0x40, false, nil
		}
		return 0, false, errBadHeader
	}
}

// readHeader waits up to timeout for a header from the receiver, skipping
// what comes before it. A timeout of 0 only looks at what has come.
func (s *sender) readHeader(timeout time.Duration) (header, error) {
	deadline := time.Now().Add(timeout)
	left := func() time.Duration {
		if timeout == 0 {
			return 0
		}
		return max(time.Until(deadline), time.Millisecond)
	}
	// After the first byte, the rest of a header comes soon.
	const soon = 2 * time.Second
	for {
		c, err := s.next(left())
		if err != nil {
			return header{}, err
		}
		if c != zpad {
			continue
		}
		for c == zpad {
			if c, err = s.next(soon); err != nil {
				return header{}, err
			}
		}
		if c != zdle {
			continue
		}
		if c, err = s.next(soon); err != nil {
			return header{}, err
		}
		switch c {
		case zhex:
			return s.readHexHeader(soon)
		case zbin, zbin32:
			return s.readBinHeader(c == zbin32, soon)
		}
	}
}

func (s *sender) readHexHeader(timeout time.Duration) (header, error) {
	digits := make([]byte, 14)
	for i := range digits {
		c, err := s.next(timeout)
		if err != nil {
			return header{}, err
		}
		digits[i] = c &^ 0x80
	}
	raw := make([]byte, 7)
	if _, err := hex.Decode(raw, digits); err != nil {
		return header{}, errBadHeader
	}
	if crc16(0, raw[:5]...) != uint16(raw[5])<<8|uint16(raw[6]) {
		return header{}, errBadHeader
	}
	// CR LF (and XON) after it are skipped with what comes before the
	// next header.
	return header{raw[0], [4]byte{raw[1], raw[2], raw[3], raw[4]}}, nil
}

func (s *sender) readBinHeader(is32 bool, timeout time.Duration) (header, error) {
	n := 7
	if is32 {
		n = 9
	}
	raw := make([]byte, n)
	for i := range raw {
		b, end, err := s.nextData(timeout)
		if err != nil {
			return header{}, err
		}
		if end {
			return header{}, errBadHeader
		}
		raw[i] = b
	}
	h := header{raw[0], [4]byte{raw[1], raw[2], raw[3], raw[4]}}
	if is32 {
		c := crc32.ChecksumIEEE(raw[:5])
		if raw[5] != byte(c) || raw[6] != byte(c>>8) || raw[7] != byte(c>>16) || raw[8] != byte(c>>24) {
			return header{}, errBadHeader
		}
	} else if crc16(0, raw[:5]...) != uint16(raw[5])<<8|uint16(raw[6]) {
		return header{}, errBadHeader
	}
	return h, nil
}

// skipSubpacket reads past a data subpacket the sender does not need
// (ZSINIT's).
func (s *sender) skipSubpacket() {
	for {
		_, end, err := s.nextData(answerWait)
		if err != nil {
			return
		}
		if end {
			// The CRC: 2 or 4 bytes; extra ones are skipped with the
			// next header's lead-in.
			for i := 0; i < 4; i++ {
				if _, _, err := s.nextData(time.Second); err != nil {
					return
				}
			}
			return
		}
	}
}
