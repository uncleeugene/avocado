// Package session is one caller's visit: the charset and language, logging
// in or signing up, then menus until they leave. It knows the caller only
// as a term.Term, so telnet and the browser get the same session.
package session

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/uncleeugene/ftnkit/compose"
	"github.com/uncleeugene/ftnkit/mailer"

	"github.com/uncleeugene/avocado/config"
	"github.com/uncleeugene/avocado/files"
	"github.com/uncleeugene/avocado/msgs"
	"github.com/uncleeugene/avocado/term"
	"github.com/uncleeugene/avocado/theme"
	"github.com/uncleeugene/avocado/users"
)

// Version is avocado's version, set by main.
var Version = "0.1.0-dev"

// System is what all sessions share.
type System struct {
	Cfg   *config.Config
	Users *users.DB
	Log   *log.Logger
	// Msgs is motoss's message base; nil when there is none.
	Msgs *msgs.Base
	// Template is the template of new messages and replies.
	Template compose.Template
	// Toss asks for a toss after callers post.
	Toss *tosser
	// Files are the download links of browser callers; nil: no
	// downloads in the browser.
	Files *files.Offers

	theme   atomic.Pointer[theme.Theme]
	nodes   nodeTable
	fails   addressFails
	started time.Time

	setupMu   sync.Mutex
	setupCode string // while there is no sysop account
}

// NewSystem prepares the shared state. When there is no sysop account
// yet, it makes a setup code and logs it.
func NewSystem(cfg *config.Config, db *users.DB, th *theme.Theme, lg *log.Logger) (*System, error) {
	if err := CheckMenus(th); err != nil {
		return nil, err
	}
	tmpl, err := compose.LoadTemplate(cfg.Template)
	if err != nil {
		return nil, fmt.Errorf("template: %w", err)
	}
	sys := &System{Cfg: cfg, Users: db, Log: lg, started: time.Now(), Template: tmpl,
		Toss: &tosser{delay: tossDelay, poke: cfg.Poke, logf: lg.Printf}, Files: files.NewOffers()}
	if cfg.Mailer.URL != "" {
		sys.Toss.mailer = mailer.New(cfg.Mailer.URL, cfg.Mailer.Token)
	}
	sys.theme.Store(th)
	sys.nodes.max = cfg.MaxNodes
	has, err := db.HasSysop()
	if err != nil {
		return nil, err
	}
	if !has {
		sys.setupCode = newSetupCode()
		lg.Printf("No sysop account yet. Call the BBS, log in as %q and give the setup code %s", cfg.Sysop, sys.setupCode)
	}
	return sys, nil
}

func newSetupCode() string {
	const letters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 8)
	rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b[:4]) + "-" + string(b[4:])
}

// Theme is the theme in use.
func (sys *System) Theme() *theme.Theme { return sys.theme.Load() }

// SetTheme replaces the theme (the sysop reloaded it); sessions pick it up
// at their next screen.
func (sys *System) SetTheme(th *theme.Theme) error {
	if err := CheckMenus(th); err != nil {
		return err
	}
	sys.theme.Store(th)
	return nil
}

// Nodes are the sessions now, by node number.
func (sys *System) Nodes() []NodeInfo { return sys.nodes.list() }

// Handle runs one caller's session, until they leave.
func (sys *System) Handle(t *term.Term) {
	if sys.Cfg.AddressBanned(t.Remote) {
		sys.Log.Printf("%s %s: refused, the address is banned", t.Via, t.Remote)
		t.Print("\r\nSorry, no calls from your address.\r\n")
		return
	}
	n, err := sys.nodes.take(t.Remote, t.Via, sys.Cfg.PerAddress)
	if err != nil {
		sys.Log.Printf("%s %s: refused: %v", t.Via, t.Remote, err)
		if errors.Is(err, errBusy) {
			t.Print("\r\nAll lines are busy. Please call again later.\r\n")
		} else {
			t.Print("\r\nToo many calls from your address.\r\n")
		}
		return
	}
	n.hangUp = func() { t.Close() }
	defer sys.nodes.release(n)
	sys.Log.Printf("node %d: %s call from %s", n.Num, t.Via, t.Remote)
	s := &Session{sys: sys, t: t, node: n, lang: sys.Cfg.Language}
	err = s.run()
	who := "a caller"
	if s.user != nil {
		who = s.user.Name
	}
	switch {
	case err == nil || errors.Is(err, errLogoff):
		sys.Log.Printf("node %d: %s logged off", n.Num, who)
	case errors.Is(err, io.EOF):
		sys.Log.Printf("node %d: %s hung up", n.Num, who)
	default:
		sys.Log.Printf("node %d: %s: %v", n.Num, who, err)
		s.trouble()
	}
}

// trouble tells a caller who is still there that the call ends for the
// system's sake (a database that cannot be written, a full disk), not
// theirs: the reason itself is for the sysop, in the log.
func (s *Session) trouble() {
	select {
	case <-s.t.Gone():
		return
	default:
	}
	if s.say("\r\n"+s.tr("trouble")+"\x1b[0m\r\n") == nil {
		time.Sleep(200 * time.Millisecond) // let it reach the caller
	}
}

// NodeInfo is one node, for "who is online".
type NodeInfo struct {
	Num      int
	Via      string
	Remote   string
	User     string
	Location string
	Doing    string
	Since    time.Time
}

type node struct {
	NodeInfo
	mu sync.Mutex
	// hangUp ends the node's call (the sysop's disconnect).
	hangUp func()
	// privateFrom are the writers of private messages that came while
	// the caller was online, to tell them at the menu.
	privateFrom []string
}

// takeNotes returns the writers of private messages not told yet.
func (n *node) takeNotes() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := n.privateFrom
	n.privateFrom = nil
	return out
}

// notify tells a caller who is online (on every node they are on) that
// from wrote them a private message.
func (sys *System) notify(name, from string) {
	sys.nodes.mu.Lock()
	defer sys.nodes.mu.Unlock()
	for _, n := range sys.nodes.nodes {
		n.mu.Lock()
		if strings.EqualFold(n.User, name) {
			n.privateFrom = append(n.privateFrom, from)
		}
		n.mu.Unlock()
	}
}

func (n *node) set(f func(*NodeInfo)) {
	n.mu.Lock()
	f(&n.NodeInfo)
	n.mu.Unlock()
}

var (
	errBusy    = errors.New("all nodes are busy")
	errPerAddr = errors.New("too many sessions from the address")
)

type nodeTable struct {
	mu    sync.Mutex
	max   int
	nodes map[int]*node
}

func (nt *nodeTable) take(remote, via string, perAddr int) (*node, error) {
	nt.mu.Lock()
	defer nt.mu.Unlock()
	if nt.nodes == nil {
		nt.nodes = map[int]*node{}
	}
	same := 0
	for _, n := range nt.nodes {
		if n.Remote == remote {
			same++
		}
	}
	if perAddr > 0 && same >= perAddr {
		return nil, errPerAddr
	}
	for i := 1; i <= nt.max; i++ {
		if _, used := nt.nodes[i]; !used {
			n := &node{NodeInfo: NodeInfo{Num: i, Via: via, Remote: remote, Since: time.Now()}}
			nt.nodes[i] = n
			return n, nil
		}
	}
	return nil, errBusy
}

func (nt *nodeTable) release(n *node) {
	nt.mu.Lock()
	delete(nt.nodes, n.Num)
	nt.mu.Unlock()
}

func (nt *nodeTable) list() []NodeInfo {
	nt.mu.Lock()
	var out []NodeInfo
	for _, n := range nt.nodes {
		n.mu.Lock()
		out = append(out, n.NodeInfo)
		n.mu.Unlock()
	}
	nt.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Num < out[j].Num })
	return out
}

// hangUp ends a node's call; false when the node is not in use.
func (nt *nodeTable) hangUp(num int) bool {
	nt.mu.Lock()
	n := nt.nodes[num]
	nt.mu.Unlock()
	if n == nil || n.hangUp == nil {
		return false
	}
	n.hangUp()
	return true
}

// online finds the node a user is on, other than this one.
func (nt *nodeTable) online(name string, except int) int {
	for _, n := range nt.list() {
		if n.Num != except && strings.EqualFold(n.User, name) {
			return n.Num
		}
	}
	return 0
}

// addressFails counts failed logins per address: after failMax in
// failWindow, the address may not log in for a while.
type addressFails struct {
	mu sync.Mutex
	m  map[string][]time.Time
}

const (
	failMax    = 10
	failWindow = 15 * time.Minute
)

func (a *addressFails) add(addr string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.m == nil {
		a.m = map[string][]time.Time{}
	}
	a.m[addr] = append(a.recent(addr), time.Now())
}

func (a *addressFails) locked(addr string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.recent(addr)) >= failMax
}

// recent drops failures older than the window. Called with mu held.
func (a *addressFails) recent(addr string) []time.Time {
	var keep []time.Time
	for _, t := range a.m[addr] {
		if time.Since(t) < failWindow {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(a.m, addr)
	} else {
		a.m[addr] = keep
	}
	return keep
}

// checkSetup takes the setup code once: true when it is right.
func (sys *System) checkSetup(code string) bool {
	sys.setupMu.Lock()
	defer sys.setupMu.Unlock()
	want := sys.setupCode
	if want == "" {
		return false
	}
	norm := func(s string) string { return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), "-", "")) }
	return subtleEq(norm(code), norm(want))
}

func (sys *System) setupDone() {
	sys.setupMu.Lock()
	sys.setupCode = ""
	sys.setupMu.Unlock()
}

func (sys *System) needsSetup() bool {
	sys.setupMu.Lock()
	defer sys.setupMu.Unlock()
	return sys.setupCode != ""
}

func subtleEq(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := 0; i < len(a); i++ {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

// uptime is how long avocado has run, for the system info.
func (sys *System) uptime() string {
	d := time.Since(sys.started).Round(time.Minute)
	days := int(d.Hours()) / 24
	if days > 0 {
		return fmt.Sprintf("%dd %dh", days, int(d.Hours())%24)
	}
	return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
}
