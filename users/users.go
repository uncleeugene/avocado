// Package users is avocado's own database: the callers' accounts and the
// log of calls (users.sqlite in the data folder; not the message base).
package users

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/glebarez/go-sqlite" // the "sqlite" driver
	"golang.org/x/crypto/bcrypt"
)

// SysopLevel is the sysop's level.
const SysopLevel = 255

var (
	ErrNotFound = errors.New("no such user")
	ErrExists   = errors.New("the name is taken")
)

// User is one account.
type User struct {
	ID       int64
	Name     string
	Level    int
	Flags    string // letters A-Z the sysop gave
	Location string
	Email    string
	Charset  string // "" until chosen
	Language string
	Rows     int  // the screen height; 0: what the terminal says
	Hotkeys  bool // one key runs a menu item
	Pager    bool // "More?" on long screens
	// LineEditor: the line editor even on an ANSI terminal, not the
	// full-screen one.
	LineEditor  bool
	Created     time.Time
	LastCall    time.Time // the call before this one, once logged in
	Calls       int
	MinutesDay  string // the day MinutesUsed counts (YYYY-MM-DD)
	MinutesUsed int
	Messages    int
	LockedUntil time.Time
	Failed      int // failed logins in a row
}

// DB is the user database.
type DB struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS users (
    id            INTEGER PRIMARY KEY,
    name          TEXT    NOT NULL,
    name_key      TEXT    NOT NULL UNIQUE,
    password      TEXT    NOT NULL,
    level         INTEGER NOT NULL,
    flags         TEXT    NOT NULL DEFAULT '',
    location      TEXT    NOT NULL DEFAULT '',
    email         TEXT    NOT NULL DEFAULT '',
    charset       TEXT    NOT NULL DEFAULT '',
    language      TEXT    NOT NULL DEFAULT '',
    rows          INTEGER NOT NULL DEFAULT 0,
    hotkeys       INTEGER NOT NULL DEFAULT 1,
    pager         INTEGER NOT NULL DEFAULT 1,
    created_at    INTEGER NOT NULL,
    last_call_at  INTEGER NOT NULL DEFAULT 0,
    calls         INTEGER NOT NULL DEFAULT 0,
    minutes_day   TEXT    NOT NULL DEFAULT '',
    minutes_used  INTEGER NOT NULL DEFAULT 0,
    messages      INTEGER NOT NULL DEFAULT 0,
    locked_until  INTEGER NOT NULL DEFAULT 0,
    failed        INTEGER NOT NULL DEFAULT 0,
    line_editor   INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS calls (
    id         INTEGER PRIMARY KEY,
    user_id    INTEGER NOT NULL,
    name       TEXT    NOT NULL,
    location   TEXT    NOT NULL DEFAULT '',
    node       INTEGER NOT NULL,
    via        TEXT    NOT NULL,
    remote     TEXT    NOT NULL,
    new_user   INTEGER NOT NULL DEFAULT 0,
    started_at INTEGER NOT NULL,
    ended_at   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS calls_started ON calls(started_at);
CREATE TABLE IF NOT EXISTS downloads (
    id      INTEGER PRIMARY KEY,
    user_id INTEGER NOT NULL,
    area    TEXT    NOT NULL,
    name    TEXT    NOT NULL,
    size    INTEGER NOT NULL,
    at      INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS downloads_user ON downloads(user_id, at);
`

// Open opens (or creates) the database.
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := addColumns(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &DB{db: db}, nil
}

// added are the columns later versions added to users, for databases
// made before them.
var added = []struct{ name, def string }{
	{"line_editor", "INTEGER NOT NULL DEFAULT 0"},
}

func addColumns(db *sql.DB) error {
	have := map[string]bool{}
	rows, err := db.Query(`SELECT name FROM pragma_table_info('users')`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		have[n] = true
	}
	rows.Close()
	for _, c := range added {
		if !have[c.name] {
			if _, err := db.Exec(`ALTER TABLE users ADD COLUMN ` + c.name + ` ` + c.def); err != nil {
				return err
			}
		}
	}
	return nil
}

// Close closes the database.
func (d *DB) Close() error { return d.db.Close() }

// Key is how names are compared: case and runs of spaces do not count.
func Key(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

const cols = `id, name, level, flags, location, email, charset, language, rows, hotkeys, pager,
created_at, last_call_at, calls, minutes_day, minutes_used, messages, locked_until, failed, line_editor`

func scan(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	var created, last, locked int64
	err := row.Scan(&u.ID, &u.Name, &u.Level, &u.Flags, &u.Location, &u.Email, &u.Charset, &u.Language,
		&u.Rows, &u.Hotkeys, &u.Pager, &created, &last, &u.Calls, &u.MinutesDay, &u.MinutesUsed,
		&u.Messages, &locked, &u.Failed, &u.LineEditor)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Created = time.Unix(created, 0)
	if last > 0 {
		u.LastCall = time.Unix(last, 0)
	}
	if locked > 0 {
		u.LockedUntil = time.Unix(locked, 0)
	}
	return &u, nil
}

// ByName finds a user by name.
func (d *DB) ByName(name string) (*User, error) {
	return scan(d.db.QueryRow(`SELECT `+cols+` FROM users WHERE name_key = ?`, Key(name)))
}

// ByID finds a user by id.
func (d *DB) ByID(id int64) (*User, error) {
	return scan(d.db.QueryRow(`SELECT `+cols+` FROM users WHERE id = ?`, id))
}

// Create adds a user with a password. u.ID is set.
func (d *DB) Create(u *User, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if u.Created.IsZero() {
		u.Created = time.Now()
	}
	res, err := d.db.Exec(`INSERT INTO users (name, name_key, password, level, flags, location, email, charset,
language, rows, hotkeys, pager, created_at, line_editor) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(name_key) DO NOTHING`,
		strings.Join(strings.Fields(u.Name), " "), Key(u.Name), string(hash), u.Level, u.Flags, u.Location, u.Email,
		u.Charset, u.Language, u.Rows, u.Hotkeys, u.Pager, u.Created.Unix(), u.LineEditor)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrExists
	}
	u.ID, err = res.LastInsertId()
	return err
}

// CheckPassword reports whether password is the user's.
func (d *DB) CheckPassword(id int64, password string) (bool, error) {
	var hash string
	if err := d.db.QueryRow(`SELECT password FROM users WHERE id = ?`, id).Scan(&hash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil, nil
}

// SetPassword changes a user's password.
func (d *DB) SetPassword(id int64, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = d.db.Exec(`UPDATE users SET password = ? WHERE id = ?`, string(hash), id)
	return err
}

// SaveSettings stores what a user can change about themselves.
func (d *DB) SaveSettings(u *User) error {
	_, err := d.db.Exec(`UPDATE users SET location = ?, email = ?, charset = ?, language = ?, rows = ?,
hotkeys = ?, pager = ?, line_editor = ? WHERE id = ?`, u.Location, u.Email, u.Charset, u.Language, u.Rows, u.Hotkeys,
		u.Pager, u.LineEditor, u.ID)
	return err
}

// SetLevel changes a user's level and flags (the sysop does).
func (d *DB) SetLevel(id int64, level int, flags string) error {
	_, err := d.db.Exec(`UPDATE users SET level = ?, flags = ? WHERE id = ?`, level, flags, id)
	return err
}

// Unlock lifts a lock after wrong passwords.
func (d *DB) Unlock(id int64) error {
	_, err := d.db.Exec(`UPDATE users SET locked_until = 0, failed = 0 WHERE id = ?`, id)
	return err
}

// Delete removes an account. Its calls stay in the log of calls.
func (d *DB) Delete(id int64) error {
	res, err := d.db.Exec(`DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// LoginFailed counts a wrong password; after max in a row the account is
// locked for lock.
func (d *DB) LoginFailed(id int64, max int, lock time.Duration) error {
	_, err := d.db.Exec(`UPDATE users SET locked_until = CASE WHEN failed + 1 >= ? THEN ? ELSE locked_until END,
failed = CASE WHEN failed + 1 >= ? THEN 0 ELSE failed + 1 END WHERE id = ?`,
		max, time.Now().Add(lock).Unix(), max, id)
	return err
}

// LoggedIn records a call: one more call, the time, a new day's minutes.
// u is updated; u.LastCall stays the previous call.
func (d *DB) LoggedIn(u *User, now time.Time) error {
	day := now.Format("2006-01-02")
	if u.MinutesDay != day {
		u.MinutesDay, u.MinutesUsed = day, 0
	}
	u.Calls++
	u.Failed = 0
	_, err := d.db.Exec(`UPDATE users SET calls = ?, last_call_at = ?, minutes_day = ?, minutes_used = ?,
failed = 0 WHERE id = ?`, u.Calls, now.Unix(), u.MinutesDay, u.MinutesUsed, u.ID)
	return err
}

// UsedMinutes stores the minutes a user has used today.
func (d *DB) UsedMinutes(id int64, day string, minutes int) error {
	_, err := d.db.Exec(`UPDATE users SET minutes_day = ?, minutes_used = ? WHERE id = ?`, day, minutes, id)
	return err
}

// Count is how many users there are.
func (d *DB) Count() (int, error) {
	var n int
	err := d.db.QueryRow(`SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

// HasSysop reports whether there is an account of the sysop's level.
func (d *DB) HasSysop() (bool, error) {
	var n int
	err := d.db.QueryRow(`SELECT count(*) FROM users WHERE level >= ?`, SysopLevel).Scan(&n)
	return n > 0, err
}

// List returns users by name, from offset.
func (d *DB) List(offset, limit int) ([]*User, error) {
	rows, err := d.db.Query(`SELECT `+cols+` FROM users ORDER BY name_key LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// Call is one call, for the list of last callers.
type Call struct {
	ID       int64
	UserID   int64
	Name     string
	Location string
	Node     int
	Via      string
	Remote   string
	NewUser  bool
	Started  time.Time
	Ended    time.Time
}

// StartCall records a caller who logged in.
func (d *DB) StartCall(c *Call) error {
	res, err := d.db.Exec(`INSERT INTO calls (user_id, name, location, node, via, remote, new_user, started_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, c.UserID, c.Name, c.Location, c.Node, c.Via, c.Remote, c.NewUser, c.Started.Unix())
	if err != nil {
		return err
	}
	c.ID, err = res.LastInsertId()
	return err
}

// EndCall records when a call ended.
func (d *DB) EndCall(id int64, at time.Time) error {
	_, err := d.db.Exec(`UPDATE calls SET ended_at = ? WHERE id = ?`, at.Unix(), id)
	return err
}

// LastCalls returns the last n calls, newest first.
func (d *DB) LastCalls(n int) ([]Call, error) {
	rows, err := d.db.Query(`SELECT id, user_id, name, location, node, via, remote, new_user, started_at, ended_at
FROM calls ORDER BY started_at DESC, id DESC LIMIT ?`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Call
	for rows.Next() {
		var c Call
		var s, e int64
		if err := rows.Scan(&c.ID, &c.UserID, &c.Name, &c.Location, &c.Node, &c.Via, &c.Remote, &c.NewUser, &s, &e); err != nil {
			return nil, err
		}
		c.Started = time.Unix(s, 0)
		if e > 0 {
			c.Ended = time.Unix(e, 0)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Downloaded records a download, for the day's limits.
func (d *DB) Downloaded(id int64, area, name string, size int64, at time.Time) error {
	_, err := d.db.Exec(`INSERT INTO downloads (user_id, area, name, size, at) VALUES (?, ?, ?, ?, ?)`,
		id, area, name, size, at.Unix())
	return err
}

// DownloadsSince is how many files and bytes a user has downloaded since
// a time.
func (d *DB) DownloadsSince(id int64, since time.Time) (files int, bytes int64, err error) {
	err = d.db.QueryRow(`SELECT count(*), coalesce(sum(size), 0) FROM downloads WHERE user_id = ? AND at >= ?`,
		id, since.Unix()).Scan(&files, &bytes)
	return files, bytes, err
}
