// Package msgs is avocado's access to motoss's message base: the areas
// with each caller's new messages, reading and last-read positions, and
// the callers' mailboxes (their private messages, in a local area of
// their own) and their FidoNet netmail, which is apart.
//
// As moread does, it reads with plain SQL from the message base spec on a
// read-only connection, and writes (read marks, last-read) through
// motoss's sqlitebase. The reader is the caller's name (the spec's
// per-reader tables), so the sysop shares positions with moread when the
// names are the same.
package msgs

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	_ "github.com/glebarez/go-sqlite" // the "sqlite" driver

	"github.com/uncleeugene/ftnkit/charset"
	"github.com/uncleeugene/ftnkit/compose"
	"github.com/uncleeugene/motoss/ftn"
	"github.com/uncleeugene/motoss/msgbase"
	"github.com/uncleeugene/motoss/msgbase/sqlitebase"
)

// Base is an open message base, shared by every session.
type Base struct {
	base *sqlitebase.Base
	db   *sql.DB
	// Fallback is the charset of messages and areas that do not say
	// theirs.
	Fallback string

	mu         sync.Mutex
	lastSerial uint32

	// private is the area of private messages between callers; 0 when
	// there is none (SetPrivate was not called, or failed).
	private Area
}

// Open opens the message base at path, which motoss must have created.
func Open(path, fallback string) (*Base, error) {
	base, err := sqlitebase.Open(path, sqlitebase.Options{})
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "query_only(1)")
	u := url.URL{Scheme: "file", Opaque: (&url.URL{Path: path}).EscapedPath(), RawQuery: q.Encode()}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		base.Close()
		return nil, err
	}
	return &Base{base: base, db: db, Fallback: fallback}, nil
}

// Close closes the base.
func (b *Base) Close() error {
	b.db.Close()
	return b.base.Close()
}

// Area is an area with its counts for one reader.
type Area struct {
	msgbase.Area
	Count int
	// New is the messages after the reader's highest read one.
	New    int
	HighID int64
}

// Areas returns every area with its counts for the reader, by tag.
func (b *Base) Areas(reader string) ([]Area, error) {
	rows, err := b.db.Query(`
		SELECT a.id, a.tag, a.kind, coalesce(a.description, ''), coalesce(a.default_charset, ''),
		       coalesce(a.grp, ''), a.read_only,
		       coalesce(l.high_id, 0),
		       (SELECT count(*) FROM messages m WHERE m.area_id = a.id),
		       (SELECT count(*) FROM messages m WHERE m.area_id = a.id AND m.id > coalesce(l.high_id, 0))
		FROM areas a LEFT JOIN lastread l ON l.area_id = a.id AND l.reader = ?
		ORDER BY a.tag COLLATE NOCASE`, reader)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Area
	for rows.Next() {
		var a Area
		var kind string
		var ro int
		if err := rows.Scan(&a.ID, &a.Tag, &kind, &a.Description, &a.DefaultCharset, &a.Group, &ro,
			&a.HighID, &a.Count, &a.New); err != nil {
			return nil, err
		}
		a.Kind, a.ReadOnly = msgbase.AreaKind(kind), ro != 0
		out = append(out, a)
	}
	return out, rows.Err()
}

// IDs are an area's messages, oldest first.
func (b *Base) IDs(areaID int64) ([]int64, error) { return b.base.IDs(areaID) }

// Get returns a message.
func (b *Base) Get(id int64) (*msgbase.Message, error) { return b.base.Get(id) }

// Replies are the messages that reply to id.
func (b *Base) Replies(id int64) ([]int64, error) { return b.base.Replies(id) }

// Flags are the reader's flags of a message.
func (b *Base) Flags(reader string, id int64) (uint32, error) { return b.base.Flags(reader, id) }

// SetFlags sets and clears the reader's flags of a message.
func (b *Base) SetFlags(reader string, id int64, set, clear uint32) error {
	return b.base.SetFlags(reader, id, set, clear)
}

// Read records that the reader has read a message: its read flag, and
// the area's last-read position.
func (b *Base) Read(reader string, m *msgbase.Message) error {
	if err := b.base.SetFlags(reader, m.ID, msgbase.FlagRead, 0); err != nil {
		return err
	}
	return b.base.SetLastRead(reader, m.AreaID, m.ID)
}

// CatchUp moves the reader's positions in every area to the newest
// message, so that a new caller does not start with years of mail.
func (b *Base) CatchUp(reader string) error {
	rows, err := b.db.Query(`SELECT area_id, max(id) FROM messages GROUP BY area_id`)
	if err != nil {
		return err
	}
	type pos struct{ area, id int64 }
	var all []pos
	for rows.Next() {
		var p pos
		if err := rows.Scan(&p.area, &p.id); err != nil {
			rows.Close()
			return err
		}
		all = append(all, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range all {
		if err := b.base.SetLastRead(reader, p.area, p.id); err != nil {
			return err
		}
	}
	return nil
}

// Letter is a message in a caller's mailbox.
type Letter struct {
	ID, AreaID        int64
	From, To, Subject string
	OrigAddr          string
	Written           time.Time
	// ToMe is mail to the caller; otherwise they wrote it (or, for the
	// sysop, it is anyone's).
	ToMe bool
	Read bool
}

// Mailbox is the caller's private messages, oldest first: those to and
// from their name in the private area. With all (the sysop) it is every
// caller's.
func (b *Base) Mailbox(reader, name string, all bool) ([]Letter, error) {
	if b.private.ID == 0 {
		return nil, nil
	}
	return b.letters(`a.id = ?`, []any{b.private.ID}, reader, name, nil, all)
}

// Netmail is the caller's FidoNet netmail, oldest first: what was written
// to their name at one of the node's addresses, and what they wrote from
// one. With all (the sysop) it is every message of the netmail areas.
func (b *Base) Netmail(reader, name string, addrs []string, all bool) ([]Letter, error) {
	var mine []ftn.Addr
	for _, a := range addrs {
		if fa, err := ftn.ParseAddr(a); err == nil {
			mine = append(mine, fa)
		}
	}
	ours := func(a string) bool {
		if len(mine) == 0 {
			return true
		}
		fa, err := ftn.ParseAddr(a)
		if err != nil {
			return false
		}
		for _, m := range mine {
			if m == fa {
				return true
			}
		}
		return false
	}
	return b.letters(`a.kind = 'netmail'`, nil, reader, name, ours, all)
}

// letters lists the messages of the areas where says, for a reader: to
// or from name (at one of the node's addresses, when ours is given), or
// with all every one.
func (b *Base) letters(where string, args []any, reader, name string, ours func(string) bool, all bool) ([]Letter, error) {
	rows, err := b.db.Query(`
		SELECT m.id, m.area_id, m.from_name, m.to_name, m.subject, coalesce(m.orig_addr, ''),
		       coalesce(m.dest_addr, ''), coalesce(m.written_at, 0), coalesce(m.charset, ''),
		       coalesce(a.default_charset, ''), coalesce(f.flags, 0)
		FROM messages m JOIN areas a ON a.id = m.area_id
		LEFT JOIN message_flags f ON f.message_id = m.id AND f.reader = ?
		WHERE `+where+` ORDER BY m.id`, append([]any{reader}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if ours == nil {
		ours = func(string) bool { return true }
	}
	var out []Letter
	for rows.Next() {
		var l Letter
		var from, to, subj []byte
		var dest, cs, areaCS string
		var written int64
		var flags uint32
		if err := rows.Scan(&l.ID, &l.AreaID, &from, &to, &subj, &l.OrigAddr, &dest, &written, &cs, &areaCS, &flags); err != nil {
			return nil, err
		}
		dec := b.decoder(cs, areaCS)
		l.From, l.To, l.Subject = dec(from), dec(to), dec(subj)
		if written != 0 {
			l.Written = time.Unix(written, 0).UTC()
		}
		l.Read = flags&msgbase.FlagRead != 0
		l.ToMe = strings.EqualFold(strings.TrimSpace(l.To), name) && ours(dest)
		wrote := strings.EqualFold(strings.TrimSpace(l.From), name) && ours(l.OrigAddr)
		if l.ToMe || wrote || all {
			out = append(out, l)
		}
	}
	return out, rows.Err()
}

// decoder decodes bytes in a message's charset, else the area's, else
// the fallback.
func (b *Base) decoder(msgCS, areaCS string) func([]byte) string {
	name := msgCS
	if name == "" {
		name = areaCS
	}
	return func(p []byte) string { return charset.Decode(p, name, b.Fallback) }
}

// Header is a message's header in UTF-8.
type Header struct {
	From, To, Subject  string
	OrigAddr, DestAddr string
	// Written is when it was written, in the writer's time zone when the
	// message says it.
	Written time.Time
}

// Decode turns a message into its header and lines, in UTF-8, for an
// area with the given default charset.
func (b *Base) Decode(m *msgbase.Message, areaCharset string) (Header, []Line) {
	dec := b.decoder(m.Charset, areaCharset)
	h := Header{From: dec(m.From), To: dec(m.To), Subject: dec(m.Subject), OrigAddr: m.OrigAddr, DestAddr: m.DestAddr}
	if !m.WrittenAt.IsZero() {
		h.Written = m.WrittenAt
		if m.TZOffset != nil {
			h.Written = m.WrittenAt.In(time.FixedZone("", *m.TZOffset*60))
		}
	}
	return h, Lines(dec(m.Text))
}

// Sorted returns ids in order, without repeats.
func Sorted(ids []int64) []int64 {
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := ids[:0]
	for i, id := range ids {
		if i == 0 || id != ids[i-1] {
			out = append(out, id)
		}
	}
	return out
}

// NewMsgID returns a MSGID for a message from addr that no message in the
// base has. The serial number follows the clock but never repeats one
// handed out before, and skips any that motoss or another editor used.
func (b *Base) NewMsgID(addr string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := uint32(time.Now().Unix())
	if n <= b.lastSerial {
		n = b.lastSerial + 1
	}
	for range 1000 {
		id := fmt.Sprintf("%s %08x", addr, n)
		var exists int
		if err := b.db.QueryRow(`SELECT count(*) FROM messages WHERE msgid = ?`, id).Scan(&exists); err != nil {
			return "", err
		}
		if exists == 0 {
			b.lastSerial = n
			return id, nil
		}
		n++
	}
	return "", errors.New("msgs: no free MSGID")
}

// Post builds a message and adds it to the base as local mail, for the
// next toss to send. It counts as read for the writer, and moves their
// last-read position past it when nothing before it is new to them.
func (b *Base) Post(o compose.Outgoing, writer string) (*msgbase.Message, error) {
	return b.post(o, writer, msgbase.LocalNew)
}

// PostPrivate stores a private message between callers in the private
// area: netmail from and to the node's own address, kept as received
// mail. The area is local, and motoss never sends anything from it.
func (b *Base) PostPrivate(o compose.Outgoing, writer string) (*msgbase.Message, error) {
	if b.private.ID == 0 {
		return nil, errors.New("msgs: no private area")
	}
	o.Netmail = true
	o.Attr |= compose.AttrPrivate
	o.AreaID = b.private.ID
	return b.post(o, writer, msgbase.Received)
}

// Private is the area private messages go in, if there is one.
func (b *Base) Private() (Area, bool) { return b.private, b.private.ID != 0 }

// SetPrivate makes the area tagged tag (created as a local area when the
// base does not have it) the area of private messages. An area of that
// tag that is not local is refused: its mail could be sent out.
//
// Private messages written before there was such an area are moved into
// it from the netmail areas: received netmail private between two names
// isUser knows, from and to one of the node's addresses. It returns how
// many it moved.
func (b *Base) SetPrivate(tag string, addrs []string, isUser func(string) bool) (int, error) {
	a, err := b.base.Area(tag)
	switch {
	case errors.Is(err, msgbase.ErrNotFound):
		a = msgbase.Area{Tag: tag, Kind: msgbase.Local, Description: "Private messages between callers"}
		if err := b.base.CreateArea(&a); err != nil {
			return 0, err
		}
	case err != nil:
		return 0, err
	case a.Kind != msgbase.Local:
		return 0, fmt.Errorf("msgs: area %s is %s, not local: private messages must not leave the node", tag, a.Kind)
	}
	b.private = Area{Area: a}
	return b.movePrivate(addrs, isUser)
}

// movePrivate moves the old private messages to the private area (see
// SetPrivate), with every reader's flags, oldest first so that the
// replies find what they reply to there.
func (b *Base) movePrivate(addrs []string, isUser func(string) bool) (int, error) {
	if len(addrs) == 0 {
		return 0, nil
	}
	ours := map[string]bool{}
	for _, a := range addrs {
		if fa, err := ftn.ParseAddr(a); err == nil {
			ours[fa.String()] = true
		}
	}
	rows, err := b.db.Query(`
		SELECT m.id, m.from_name, m.to_name, coalesce(m.orig_addr, ''), coalesce(m.dest_addr, ''),
		       coalesce(m.charset, ''), coalesce(a.default_charset, '')
		FROM messages m JOIN areas a ON a.id = m.area_id
		WHERE a.kind = 'netmail' AND m.state = 'received' AND m.orig_addr = m.dest_addr
		  AND m.attr & ? <> 0 ORDER BY m.id`, compose.AttrPrivate)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		var from, to []byte
		var orig, dest, cs, areaCS string
		if err := rows.Scan(&id, &from, &to, &orig, &dest, &cs, &areaCS); err != nil {
			rows.Close()
			return 0, err
		}
		fa, err := ftn.ParseAddr(orig)
		if err != nil || !ours[fa.String()] {
			continue
		}
		dec := b.decoder(cs, areaCS)
		if isUser(strings.TrimSpace(dec(from))) && isUser(strings.TrimSpace(dec(to))) {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return 0, err
	}
	type flag struct {
		reader string
		flags  uint32
	}
	flags := map[int64][]flag{}
	for _, id := range ids {
		fr, err := b.db.Query(`SELECT reader, flags FROM message_flags WHERE message_id = ?`, id)
		if err != nil {
			return 0, err
		}
		for fr.Next() {
			var f flag
			if err := fr.Scan(&f.reader, &f.flags); err != nil {
				fr.Close()
				return 0, err
			}
			flags[id] = append(flags[id], f)
		}
		fr.Close()
	}
	err = b.base.Update(func(tx msgbase.Base) error {
		for _, id := range ids {
			m, err := tx.Get(id)
			if err != nil {
				return err
			}
			m.ID, m.AreaID, m.ReplyToID = 0, b.private.ID, 0
			if err := tx.Add(m); err != nil {
				return err
			}
			for _, f := range flags[id] {
				if err := tx.SetFlags(f.reader, m.ID, f.flags, 0); err != nil {
					return err
				}
			}
			if err := tx.Delete(id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(ids), nil
}

func (b *Base) post(o compose.Outgoing, writer string, state msgbase.State) (*msgbase.Message, error) {
	if o.MsgID == "" {
		id, err := b.NewMsgID(o.FromAddr.String())
		if err != nil {
			return nil, err
		}
		o.MsgID = id
	}
	m, err := compose.Build(o)
	if err != nil {
		return nil, err
	}
	m.State = state
	if err := b.base.Add(m); err != nil {
		return nil, err
	}
	if err := b.base.SetFlags(writer, m.ID, msgbase.FlagRead, 0); err != nil {
		return m, err
	}
	var unread int
	err = b.db.QueryRow(`
		SELECT count(*) FROM messages WHERE area_id = ? AND id <> ?
		AND id > coalesce((SELECT high_id FROM lastread WHERE area_id = ? AND reader = ?), 0)`,
		m.AreaID, m.ID, m.AreaID, writer).Scan(&unread)
	if err == nil && unread == 0 {
		err = b.base.SetLastRead(writer, m.AreaID, m.ID)
	}
	return m, err
}

// Body is what a reply quotes of a message: its text without kludges,
// tearline and origin.
func Body(lines []Line) []string {
	var out []string
	for _, l := range lines {
		if l.Kind == Plain || l.Kind == Quote {
			out = append(out, l.Text)
		}
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return out
}
