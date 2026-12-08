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
	// DownloadsPerDay is how many files they may download a day;
	// DownloadMBPerDay how many megabytes. 0: no limit.
	DownloadsPerDay  int `yaml:"downloads_per_day"`
	DownloadMBPerDay int `yaml:"download_mb_per_day"`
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

// FileArea is a folder callers may list and download from.
type FileArea struct {
	// Tag names the area, as a file echo's tag does.
	Tag string `yaml:"tag"`
	// Description is shown in the area list.
	Description string `yaml:"description"`
	// Path is the folder (relative: to the configuration file's).
	Path string `yaml:"path"`
}

// FileGroup is a group of file areas and who may use them.
type FileGroup struct {
	// Name is the group's title in the area list. Default: "File areas"
	// in the caller's language.
	Name string `yaml:"name"`
	// Areas are tags, with * and ? wildcards, any case. An area belongs
	// to the first group that lists it.
	Areas []string `yaml:"areas"`
	// Read is the level needed to see the group and list its files;
	// Download the level needed to download them.
	Read     int `yaml:"read"`
	Download int `yaml:"download"`
	// Flags are letters a caller needs, besides the level, to see the
	// group at all; DownloadFlags are needed besides them to download.
	Flags         string `yaml:"flags"`
	DownloadFlags string `yaml:"download_flags"`
}

// Readable reports whether a caller of a level with flags may see the
// group and list its files.
func (g FileGroup) Readable(level int, flags string) bool {
	return level >= SysopLevel || (level >= g.Read && HasFlags(flags, g.Flags))
}

// Downloadable reports whether a caller may download from the group.
func (g FileGroup) Downloadable(level int, flags string) bool {
	return level >= SysopLevel || (g.Readable(level, flags) && level >= g.Download && HasFlags(flags, g.DownloadFlags))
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
	// NetmailLevel is the level needed to read FidoNet netmail on the BBS
	// (Netmail in the main menu): netmail to and from the caller's name
	// at the node's addresses; the sysop reads all of it. The mailbox has
	// only private messages between callers. Default: the sysop only.
	NetmailLevel int `yaml:"netmail_level"`
	// PrivateArea is the local area private messages between callers are
	// kept in; avocado creates it when the base does not have it. It is
	// never listed with the other areas. Default: BBS.PRIVATE.
	PrivateArea string `yaml:"private_area"`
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

	// FileAreas are the folders callers may list and download from. From
	// node.yaml: motoss's file echoes (not passthrough ones) come first,
	// and these are added to them (the same tag replaces an echo's).
	FileAreas []FileArea `yaml:"file_areas"`
	// FileGroups are the file area groups callers see, as Areas are for
	// message areas. Default: one group with every file area, listed at
	// new_user_level, downloaded at validated_level.
	FileGroups []FileGroup `yaml:"file_groups"`
	// FilesCharset is the charset of files.bbs descriptions that are not
	// UTF-8. Default: message_charset.
	FilesCharset string `yaml:"files_charset"`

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
	// WebURL is the browser terminal's address as callers reach it, e.g.
	// https://bbs.example.org/: telnet callers may get download links
	// that start with it. Default: none (telnet callers get ZModem only).
	WebURL string `yaml:"web_url"`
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
	if c.WebURL != "" {
		if !strings.HasPrefix(c.WebURL, "http://") && !strings.HasPrefix(c.WebURL, "https://") {
			return fmt.Errorf("web_url: %q does not start with http:// or https://", c.WebURL)
		}
		if !strings.HasSuffix(c.WebURL, "/") {
			c.WebURL += "/"
		}
	}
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
	if c.NetmailLevel == 0 {
		c.NetmailLevel = SysopLevel
	}
	if c.NetmailLevel < 1 || c.NetmailLevel > SysopLevel {
		return fmt.Errorf("netmail_level: levels go from 1 to 255: %d", c.NetmailLevel)
	}
	if c.PrivateArea == "" {
		c.PrivateArea = "BBS.PRIVATE"
	}
	if strings.ContainsAny(c.PrivateArea, " \t") {
		return fmt.Errorf("private_area: an area tag has no spaces: %q", c.PrivateArea)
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
	if err := c.fillFiles(dir); err != nil {
		return err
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

// fillFiles checks the file areas and groups.
func (c *Config) fillFiles(dir string) error {
	if c.FilesCharset == "" {
		c.FilesCharset = c.MessageCharset
	}
	if !charset.Known(c.FilesCharset) {
		return fmt.Errorf("files_charset: %q is not a charset avocado knows", c.FilesCharset)
	}
	tags := map[string]bool{}
	for i, a := range c.FileAreas {
		what := fmt.Sprintf("file_areas: area %d (%s)", i+1, a.Tag)
		switch {
		case a.Tag == "":
			return fmt.Errorf("%s: no tag", what)
		case strings.ContainsAny(a.Tag, `/\ `):
			return fmt.Errorf("%s: a tag has no spaces, / or \\", what)
		case tags[strings.ToUpper(a.Tag)]:
			return fmt.Errorf("%s: the tag is used twice", what)
		case a.Path == "":
			return fmt.Errorf("%s: no path", what)
		}
		tags[strings.ToUpper(a.Tag)] = true
		if !filepath.IsAbs(a.Path) {
			c.FileAreas[i].Path = filepath.Join(dir, a.Path)
		}
	}
	if c.FileGroups == nil {
		c.FileGroups = []FileGroup{{Areas: []string{"*"}, Read: c.NewUserLevel, Download: c.ValidatedLevel}}
	}
	for i, g := range c.FileGroups {
		what := fmt.Sprintf("file_groups: group %d (%s)", i+1, g.Name)
		if len(g.Areas) == 0 {
			return fmt.Errorf("%s lists no areas", what)
		}
		for _, p := range g.Areas {
			if _, err := filepath.Match(p, ""); err != nil {
				return fmt.Errorf("%s: %q is not a pattern", what, p)
			}
		}
		if g.Read < 0 || g.Read > 255 || g.Download < 0 || g.Download > 255 {
			return fmt.Errorf("%s: levels go from 0 to 255", what)
		}
		for _, f := range []*string{&c.FileGroups[i].Flags, &c.FileGroups[i].DownloadFlags} {
			*f = strings.ToUpper(*f)
			for _, r := range *f {
				if r < 'A' || r > 'Z' {
					return fmt.Errorf("%s: flags are letters A-Z: %q", what, *f)
				}
			}
		}
	}
	for l, lv := range c.Levels {
		if lv.DownloadsPerDay < 0 || lv.DownloadMBPerDay < 0 {
			return fmt.Errorf("levels: %d: download limits cannot be negative", l)
		}
	}
	return nil
}

// FileGroupOf is the index of the group a file area belongs to, or -1.
func (c *Config) FileGroupOf(tag string) int {
	tag = strings.ToUpper(tag)
	for i, g := range c.FileGroups {
		for _, p := range g.Areas {
			if ok, _ := filepath.Match(strings.ToUpper(p), tag); ok {
				return i
			}
		}
	}
	return -1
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
