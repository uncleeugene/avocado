// Package testbase makes scratch message bases for tests.
package testbase

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/uncleeugene/motoss/msgbase"
	"github.com/uncleeugene/motoss/msgbase/sqlitebase"
)

// Scratch makes a message base with an echo area of three messages (one
// in CP866), a local area and a netmail area, and returns its path.
func Scratch(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "msgbase.sqlite")
	b, err := sqlitebase.Open(path, sqlitebase.Options{Create: true, SystemAddress: "2:9999/1", CreatedBy: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	echo := &msgbase.Area{Tag: "TEST.ECHO", Kind: msgbase.Echo, Description: "A test echo"}
	local := &msgbase.Area{Tag: "LOCAL.CHAT", Kind: msgbase.Local}
	net := &msgbase.Area{Tag: "NETMAIL", Kind: msgbase.Netmail}
	for _, a := range []*msgbase.Area{echo, local, net} {
		if err := b.CreateArea(a); err != nil {
			t.Fatal(err)
		}
	}
	when := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	n := 0
	add := func(area int64, from, to, subj, text, cs, orig, dest string) {
		t.Helper()
		n++
		m := &msgbase.Message{AreaID: area, From: []byte(from), To: []byte(to), Subject: []byte(subj),
			Text: []byte(text), Charset: cs, OrigAddr: orig, DestAddr: dest, WrittenAt: when, ArrivedAt: when,
			State: msgbase.Received, MsgID: orig + " " + strconv.Itoa(n)}
		if strings.HasPrefix(subj, "Re: ") {
			m.Reply = "2:9999/2 1"
		}
		if err := b.Add(m); err != nil {
			t.Fatal(err)
		}
		when = when.Add(time.Hour)
	}
	add(echo.ID, "Ann Example", "All", "Hello", "Hello All!\r\x01MSGID: 2:9999/2 1\r--- x\r * Origin: Somewhere (2:9999/2)\r", "", "2:9999/2", "")
	add(echo.ID, "Bob", "Ann Example", "Re: Hello", " AE> Hello All!\rHi \x1b[31mAnn\x1b[0m!\r", "", "2:9999/3", "")
	add(echo.ID, "\x88\xa2\xa0\xad", "All", "\x8f\xe0\xa8\xa2\xa5\xe2", "\x8f\xe0\xa8\xa2\xa5\xe2!\r", "CP866", "2:9999/4", "")
	add(local.ID, "Ann Example", "All", "Local", "Local text\r", "", "", "")
	add(net.ID, "Bob", "Ann Example", "To Ann", "Netmail to Ann\r", "", "2:9999/3", "2:9999/1")
	add(net.ID, "Bob", "Ann Example", "Elsewhere", "To another Ann\r", "", "2:9999/3", "2:9999/77")
	add(net.ID, "Ann Example", "Bob", "From Ann", "Netmail from Ann\r", "", "2:9999/1", "2:9999/3")
	add(net.ID, "Bob", "Carl", "To Carl", "Not Ann's\r", "", "2:9999/3", "2:9999/1")
	return path
}
