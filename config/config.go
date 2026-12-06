// Package config reads avocado.yaml, or the bbs section of the suite's
// node.yaml with what it takes from the shared sections.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/uncleeugene/ftnkit/charset"

	"github.com/uncleeugene/avocado/term"
)

// Level is what callers of one level may do.
type Level struct {
	// MinutesPerDay is their time per day; 0: no limit.
	MinutesPerDay int `yaml:"minutes_per_day"`
	// MinutesPerCall is their time per call; 0: no limit but the day's.
	MinutesPerCall int `yaml:"minutes_per_call"`
}

// AreaGroup is a group of message areas and who may use them.
type AreaGroup struct {
	// Name is the group's title in the area list. Default: "Message
	// areas" in the caller's language.
	Name string `yaml:"name"`
	// Areas are tags, with * and ? wildcards, any case. An area belongs
	// to the first group that lists it.
	Areas []string `yaml:"areas"`
	// Read and Write are the levels needed to read and to write.
	Read  int `yaml:"read"`
	Write int `yaml:"write"`
	// Flags are letters a caller needs, besides the level, to see the
	// group at all; WriteFlags are needed besides them to write.
	Flags      string `yaml:"flags"`
	WriteFlags string `yaml:"write_flags"`
}

// SysopLevel is the sysop's level: every group is open to it.
const SysopLevel = 255

// HasFlags reports whether have holds every letter of need (any case).
func HasFlags(have, need string) bool {
	for _, f := range strings.ToUpper(need) {
		if !strings.ContainsRune(strings.ToUpper(have), f) {
			return false
		}
	}
	return true
}

// Readable reports whether a caller of a level with flags may see and
// read the group.
func (g AreaGroup) Readable(level int, flags string) bool {
	return level >= SysopLevel || (level >= g.Read && HasFlags(flags, g.Flags))
}

// Writable reports whether a caller may write in the group.
func (g AreaGroup) Writable(level int, flags string) bool {
	return level >= SysopLevel || (g.Readable(level, flags) && level >= g.Write && HasFlags(flags, g.WriteFlags))
}

// Mailer is momail's API.
type Mailer struct {
	// URL is where it is, e.g. http://momail:8080 in Docker.
	URL string `yaml:"url"`
	// Token is momail's api_token.
	Token string `yaml:"token"`
}

// Config is avocado's configuration.
type Config struct {
	// Name is the BBS's name. Default: "avocado BBS".
	Name string `yaml:"name"`
	// Sysop is the sysop's name: the account made with the setup code.
	Sysop string `yaml:"sysop"`
	// Location is where the BBS is, for screens.
	Location string `yaml:"location"`
	// Address is the node's FidoNet address, for screens.
	Address string `yaml:"address"`
	// Addresses are all the node's addresses, main first: netmail to any
	// of them is the callers' mail. Default: address.
	Addresses []string `yaml:"addresses"`

	// MessageBase is motoss's message base. Default: none (no message
	// areas).
	MessageBase string `yaml:"message_base"`
	// MessageCharset is the charset of messages and areas that do not
	// say theirs. Default: CP866.
	MessageCharset string `yaml:"message_charset"`
	// Areas are the area groups callers see. Default: one group with
	// every area, read at new_user_level, written at validated_level.
	Areas []AreaGroup `yaml:"areas"`
	// PrivateLevel is the level needed to write private messages to
	// other callers. Default: validated_level.
	PrivateLevel int `yaml:"private_level"`
	// Origin is the origin line's text in echomail; the address is
	// added after it. Default: the BBS's name.
	Origin string `yaml:"origin"`
	// Tearline is the text after "--- ". Default: "avocado <version>".
	Tearline string `yaml:"tearline"`
	// Template is a GoldED-style template file for new messages and
	// replies. Default: the built-in one.
	Template string `yaml:"template"`
	// QuoteMargin wraps quoted lines to this width; 0 does not wrap.
	// Default: 72.
	QuoteMargin *int `yaml:"quote_margin"`

	// Mailer is momail's API, asked for a toss after callers post.
	Mailer Mailer `yaml:"mailer"`
	// Poke is the flag file made to ask for a toss when there is no
	// mailer API or it cannot be reached. From node.yaml:
	// <paths.flags>/moread.poke, which momail watches.
	Poke string `yaml:"poke"`

	// TelnetListen is the telnet address; "off" turns telnet off.
	// Default: :2323.
	TelnetListen string `yaml:"telnet_listen"`
	// TelnetProxyProtocol takes the caller's address from the PROXY
	// header (v1 or v2) that a trusted proxy (TrustedProxies) sends, as
	// nginx's stream module does with proxy_protocol on. Default: false.
	TelnetProxyProtocol bool `yaml:"telnet_proxy_protocol"`
	// WebListen is the browser terminal's address; "off" turns it off.
	// Default: :8070.
	WebListen string `yaml:"web_listen"`
	// WebOrigins are other origins (scheme://host[:port]) the browser
	// terminal may be opened from, behind a reverse proxy with another
	// name. The page's own origin is always allowed.
	WebOrigins []string `yaml:"web_origins"`
	// TrustedProxies are the reverse proxies (addresses or ranges) whose
	// X-Forwarded-For (and, with TelnetProxyProtocol, PROXY header) gives
	// the caller's address. Default: this machine.
	TrustedProxies []string `yaml:"trusted_proxies"`

	// DataDir holds users.sqlite. Default: ./data.
	DataDir string `yaml:"data_dir"`
	// Theme is the sysop's theme folder: screens, menus and texts there
	// win over the built-in ones. Default: the built-in theme only.
	Theme string `yaml:"theme"`
	// Language is the default language. Default: en.
	Language string `yaml:"language"`
	// Charset is the default charset offered to telnet callers when the
	// terminal does not say. Default: CP437.
	Charset string `yaml:"charset"`

	// MaxNodes is how many callers at once. Default: 8.
	MaxNodes int `yaml:"max_nodes"`
	// PerAddress is how many sessions from one address at once. Default: 2.
	PerAddress int `yaml:"per_address"`
	// IdleMinutes logs off a caller who pressed nothing that long.
	// Default: 5.
	IdleMinutes int `yaml:"idle_minutes"`

	// RealNames asks new callers for a first and last name instead of a
	// handle. Default: false.
	RealNames bool `yaml:"real_names"`
	// Validate is "sysop" (new callers wait at new_user_level until the
	// sysop raises them) or "none" (they get validated_level at once).
	// Default: sysop.
	Validate       string `yaml:"validate"`
	NewUserLevel   int    `yaml:"new_user_level"`
	ValidatedLevel int    `yaml:"validated_level"`
	// Levels are the time limits per level; a level not listed has those
	// of the next lower one listed.
	Levels map[int]Level `yaml:"levels"`

	// BannedNames may not sign up or log in (* and ? wildcards, any case).
	BannedNames []string `yaml:"banned_names"`
	// BannedAddresses may not connect: addresses or CIDR ranges.
	BannedAddresses []string `yaml:"banned_addresses"`

	bannedNets []*net.IPNet
	proxyNets  []*net.IPNet
	path       string
}

// Load reads the file and fills in the defaults.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if IsNode(data) {
		if data, err = FromNode(data, path); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	c := &Config{}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(c); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.path = path
	if err := c.fill(filepath.Dir(path)); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Default is the configuration with nothing set, for tests.
func Default() *Config {
	c := &Config{}
	if err := c.fill("."); err != nil {
		panic(err)
	}
	return c
}

func (c *Config) fill(dir string) error {
	if c.Name == "" {
		c.Name = "avocado BBS"
	}
	if c.Sysop == "" {
		c.Sysop = "Sysop"
	}
	switch c.TelnetListen {
	case "":
		c.TelnetListen = ":2323"
	case "off":
		c.TelnetListen = ""
	}
	switch c.WebListen {
	case "":
		c.WebListen = ":8070"
	case "off":
		c.WebListen = ""
	}
	if c.DataDir == "" {
		c.DataDir = "data"
	}
	if !filepath.IsAbs(c.DataDir) {
		c.DataDir = filepath.Join(dir, c.DataDir)
	}
	if c.Theme != "" && !filepath.IsAbs(c.Theme) {
		c.Theme = filepath.Join(dir, c.Theme)
	}
	if c.MessageBase != "" && !filepath.IsAbs(c.MessageBase) {
		c.MessageBase = filepath.Join(dir, c.MessageBase)
	}
	for _, p := range []*string{&c.Template, &c.Poke} {
		if *p != "" && !filepath.IsAbs(*p) {
			*p = filepath.Join(dir, *p)
		}
	}
	if c.QuoteMargin == nil {
		m := 72
		c.QuoteMargin = &m
	}
	if *c.QuoteMargin < 0 {
		return fmt.Errorf("quote_margin: %d is less than 0", *c.QuoteMargin)
	}
	c.Mailer.URL = strings.TrimRight(c.Mailer.URL, "/")
	if c.MessageCharset == "" {
		c.MessageCharset = "CP866"
	}
	if !charset.Known(c.MessageCharset) {
		return fmt.Errorf("message_charset: %q is not a charset avocado knows", c.MessageCharset)
	}
	if len(c.Addresses) == 0 && c.Address != "" {
		c.Addresses = []string{c.Address}
	}
	if c.Address == "" && len(c.Addresses) > 0 {
		c.Address = c.Addresses[0]
	}
	if c.Language == "" {
		c.Language = "en"
	}
	if c.Charset == "" {
		c.Charset = "CP437"
	}
	if _, ok := term.ParseCharset(c.Charset); !ok {
		return fmt.Errorf("charset: %q is not UTF-8, CP437, CP866 or ASCII", c.Charset)
	}
	if c.MaxNodes == 0 {
		c.MaxNodes = 8
	}
	if c.PerAddress == 0 {
		c.PerAddress = 2
	}
	if c.IdleMinutes == 0 {
		c.IdleMinutes = 5
	}
	switch c.Validate {
	case "":
		c.Validate = "sysop"
	case "sysop", "none":
	default:
		return fmt.Errorf("validate: %q is not sysop or none", c.Validate)
	}
	if c.NewUserLevel == 0 {
		c.NewUserLevel = 10
	}
	if c.ValidatedLevel == 0 {
		c.ValidatedLevel = 20
	}
	for _, l := range []int{c.NewUserLevel, c.ValidatedLevel} {
		if l < 1 || l > 254 {
			return fmt.Errorf("levels go from 1 to 254 (255 is the sysop's): %d", l)
		}
	}
	if c.PrivateLevel == 0 {
		c.PrivateLevel = c.ValidatedLevel
	}
	if c.PrivateLevel < 0 || c.PrivateLevel > 255 {
		return fmt.Errorf("private_level: levels go from 0 to 255: %d", c.PrivateLevel)
	}
	if c.Areas == nil {
		c.Areas = []AreaGroup{{Areas: []string{"*"}, Read: c.NewUserLevel, Write: c.ValidatedLevel}}
	}
	for i, g := range c.Areas {
		if len(g.Areas) == 0 {
			return fmt.Errorf("areas: group %d (%s) lists no areas", i+1, g.Name)
		}
		for _, p := range g.Areas {
			if _, err := filepath.Match(p, ""); err != nil {
				return fmt.Errorf("areas: group %d (%s): %q is not a pattern", i+1, g.Name, p)
			}
		}
		if g.Read < 0 || g.Read > 255 || g.Write < 0 || g.Write > 255 {
			return fmt.Errorf("areas: group %d (%s): levels go from 0 to 255", i+1, g.Name)
		}
		for _, f := range []*string{&c.Areas[i].Flags, &c.Areas[i].WriteFlags} {
			*f = strings.ToUpper(*f)
			for _, r := range *f {
				if r < 'A' || r > 'Z' {
					return fmt.Errorf("areas: group %d (%s): flags are letters A-Z: %q", i+1, g.Name, *f)
				}
			}
		}
	}
	if c.Levels == nil {
		c.Levels = map[int]Level{
			10:  {MinutesPerDay: 60},
			20:  {MinutesPerDay: 120},
			100: {},
		}
	}
	var err error
	if c.bannedNets, err = nets("banned_addresses", c.BannedAddresses); err != nil {
		return err
	}
	if c.TrustedProxies == nil {
		c.TrustedProxies = []string{"127.0.0.0/8", "::1"}
	}
	if c.proxyNets, err = nets("trusted_proxies", c.TrustedProxies); err != nil {
		return err
	}
	return nil
}

// nets reads addresses and CIDR ranges.
func nets(key string, list []string) ([]*net.IPNet, error) {
	var out []*net.IPNet
	for _, a := range list {
		s := a
		if !strings.Contains(s, "/") {
			if ip := net.ParseIP(s); ip != nil && ip.To4() != nil {
				s += "/32"
			} else {
				s += "/128"
			}
		}
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			return nil, fmt.Errorf("%s: %q is not an address or range", key, a)
		}
		out = append(out, n)
	}
	return out, nil
}

// ProxyNets are the trusted proxies' networks.
func (c *Config) ProxyNets() []*net.IPNet { return c.proxyNets }

// LevelOf is the limits of a level: those listed for it, else of the next
// lower level listed. The sysop (255) has no limits.
func (c *Config) LevelOf(level int) Level {
	if level >= 255 {
		return Level{}
	}
	keys := make([]int, 0, len(c.Levels))
	for k := range c.Levels {
		keys = append(keys, k)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(keys)))
	for _, k := range keys {
		if k <= level {
			return c.Levels[k]
		}
	}
	return Level{}
}

// AddressBanned reports whether an address may not connect.
func (c *Config) AddressBanned(addr string) bool {
	ip := net.ParseIP(addr)
	if ip == nil {
		return false
	}
	for _, n := range c.bannedNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// NameBanned reports whether a name may not be used.
func (c *Config) NameBanned(name string) bool {
	for _, p := range c.BannedNames {
		if ok, _ := filepath.Match(strings.ToLower(p), strings.ToLower(name)); ok {
			return true
		}
	}
	return false
}

// DefaultCharset is the charset offered first to telnet callers.
func (c *Config) DefaultCharset() term.Charset {
	cs, _ := term.ParseCharset(c.Charset)
	return cs
}

// GroupOf is the index of the group an area tag belongs to, or -1.
func (c *Config) GroupOf(tag string) int {
	tag = strings.ToUpper(tag)
	for i, g := range c.Areas {
		for _, p := range g.Areas {
			if ok, _ := filepath.Match(strings.ToUpper(p), tag); ok {
				return i
			}
		}
	}
	return -1
}

// Path is the file the configuration came from.
func (c *Config) Path() string { return c.path }
