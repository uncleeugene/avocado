package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	p := filepath.Join(t.TempDir(), "avocado.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefaultsAndLimits(t *testing.T) {
	c, err := Load(write(t, "name: X\nweb_listen: \"off\"\nlevels:\n  10: {minutes_per_day: 30}\n  50: {minutes_per_call: 20}\nbanned_addresses: [192.0.2.0/24, 2001:db8::1]\nbanned_names: [\"*bot*\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.TelnetListen != ":2323" || c.WebListen != "" || c.MaxNodes != 8 || c.Validate != "sysop" || !strings.HasSuffix(c.DataDir, "data") ||
		c.NetmailLevel != SysopLevel || c.PrivateArea != "BBS.PRIVATE" {
		t.Errorf("defaults: %+v", c)
	}
	if c.LevelOf(20).MinutesPerDay != 30 || c.LevelOf(60).MinutesPerCall != 20 || c.LevelOf(5) != (Level{}) || c.LevelOf(255) != (Level{}) {
		t.Error("levels")
	}
	if !c.AddressBanned("192.0.2.77") || !c.AddressBanned("2001:db8::1") || c.AddressBanned("198.51.100.1") {
		t.Error("banned addresses")
	}
	if !c.NameBanned("Spam Bot") || c.NameBanned("Ann") {
		t.Error("banned names")
	}
	for body, want := range map[string]string{
		"validate: maybe\n":    "validate",
		"charset: KOI8\n":      "charset",
		"new_user_level: 300":  "levels",
		"netmail_level: 300\n": "netmail_level",
		"private_area: A B\n":  "private_area",
		"bogus: 1\n":           "bogus",
	} {
		if _, err := Load(write(t, body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", body, err)
		}
	}
	if _, err := Load(write(t, "")); err != nil {
		t.Errorf("an empty file: %v", err)
	}
}

// A node configuration: the shared sections fill in, the bbs section wins.
func TestNode(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "node.yaml")
	os.WriteFile(p, []byte(`node:
  name: Test Station
  sysop: Test Sysop
  location: Bay Side
  addresses: [2:9999/1, 2:9999/1.1]
paths:
  message_base: mail/msgbase.sqlite
  flags: flags
mailer: {api_port: 8081, api_token: tok}
links:
  - address: 2:9999/2
    password: x
    tosser: {}
tosser: {}
reader: {listen: ":1"}
bbs:
  name: Test BBS
  data_dir: bbs
  mailer: {url: "http://momail:8081/"}
  telnet_proxy_protocol: true
  areas:
    - {name: Local, areas: [LOCAL.*], read: 10, write: 10}
    - {name: Echoes, areas: ["*"], read: 20, write: 20}
`), 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Test BBS" || c.Sysop != "Test Sysop" || c.Location != "Bay Side" || c.Address != "2:9999/1" || len(c.Addresses) != 2 {
		t.Errorf("node: %+v", c)
	}
	if c.MessageBase != filepath.Join(dir, "mail", "msgbase.sqlite") || c.DataDir != filepath.Join(dir, "bbs") || c.MessageCharset != "CP866" {
		t.Errorf("paths: %q %q", c.MessageBase, c.DataDir)
	}
	if c.Mailer != (Mailer{URL: "http://momail:8081", Token: "tok"}) || c.Poke != filepath.Join(dir, "flags", "moread.poke") {
		t.Errorf("toss: %+v %q", c.Mailer, c.Poke)
	}
	if !c.TelnetProxyProtocol {
		t.Error("telnet_proxy_protocol")
	}
	if c.Origin != "" || *c.QuoteMargin != 72 {
		t.Errorf("origin %q, margin %d", c.Origin, *c.QuoteMargin)
	}
	if c.GroupOf("local.test") != 0 || c.GroupOf("RU.TEST") != 1 {
		t.Error("groups")
	}
	os.WriteFile(p, []byte("node: {name: x}\nbbs:\n  bogus: 1\n"), 0o600)
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Errorf("bogus: %v", err)
	}
	os.WriteFile(p, []byte("node: {name: x}\nbbss: {}\n"), 0o600)
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), "unknown section") {
		t.Errorf("bbss: %v", err)
	}
}

func TestAreaGroups(t *testing.T) {
	c := Default()
	if len(c.Areas) != 1 || c.GroupOf("ANY.AREA") != 0 || c.Areas[0].Read != c.NewUserLevel {
		t.Errorf("default groups: %+v", c.Areas)
	}
	for body, want := range map[string]string{
		"areas: [{name: X}]\n":                 "lists no areas",
		"areas: [{name: X, areas: [\"[\"]}]\n": "not a pattern",
		"message_charset: EBCDIC\n":            "message_charset",
	} {
		if _, err := Load(write(t, body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", body, err)
		}
	}
}

func TestGroupAccess(t *testing.T) {
	c, err := Load(write(t, `areas:
  - {name: Local, areas: [LOCAL.*], read: 10, write: 10}
  - {name: Private, areas: [PRIV.*], read: 10, write: 10, flags: p}
  - {name: FidoNet, areas: ["*"], read: 20, write: 20, write_flags: F}
`))
	if err != nil {
		t.Fatal(err)
	}
	local, priv, fido := c.Areas[0], c.Areas[1], c.Areas[2]
	if priv.Flags != "P" || fido.WriteFlags != "F" {
		t.Errorf("flags not upper case: %+v", c.Areas)
	}
	for _, x := range []struct {
		g           AreaGroup
		level       int
		flags       string
		read, write bool
	}{
		{local, 10, "", true, true},
		{local, 5, "", false, false},
		{priv, 20, "", false, false},
		{priv, 20, "xp", true, true},
		{fido, 10, "F", false, false},
		{fido, 20, "", true, false},
		{fido, 20, "AF", true, true},
		{priv, 255, "", true, true},
	} {
		if r, w := x.g.Readable(x.level, x.flags), x.g.Writable(x.level, x.flags); r != x.read || w != x.write {
			t.Errorf("%s, level %d %q: read %v write %v", x.g.Name, x.level, x.flags, r, w)
		}
	}
	if _, err := Load(write(t, "areas: [{name: X, areas: [\"*\"], flags: \"1\"}]\n")); err == nil || !strings.Contains(err.Error(), "letters A-Z") {
		t.Errorf("bad flags: %v", err)
	}
}

// File areas from node.yaml: motoss's echoes that keep files (their path,
// or file_base/<tag>), then the bbs section's own, which replace an echo
// of the same tag.
func TestNodeFileAreas(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "node.yaml")
	os.WriteFile(p, []byte(`node:
  name: Test Station
  sysop: Test Sysop
  addresses: [2:9999/1]
tosser:
  paths:
    file_base: files
  file_areas:
    - tag: NODEDIFF
      description: Nodelist differences
    - tag: 9999.FILES
      path: /srv/local
    - tag: FIDO.SOFT
      passthrough: true
    - tag: REPLACED
      description: from motoss
bbs:
  file_areas:
    - tag: replaced
      description: the BBS's own
      path: own/replaced
    - tag: UPLOADS
      path: /srv/uploads
`), 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	want := []FileArea{
		{Tag: "NODEDIFF", Description: "Nodelist differences", Path: filepath.Join(dir, "files", "nodediff")},
		{Tag: "9999.FILES", Path: "/srv/local"},
		{Tag: "replaced", Description: "the BBS's own", Path: filepath.Join(dir, "own", "replaced")},
		{Tag: "UPLOADS", Path: "/srv/uploads"},
	}
	if len(c.FileAreas) != len(want) {
		t.Fatalf("file areas %+v", c.FileAreas)
	}
	for i := range want {
		if c.FileAreas[i] != want[i] {
			t.Errorf("area %d: %+v, want %+v", i, c.FileAreas[i], want[i])
		}
	}
	if c.FilesCharset != "CP866" || len(c.FileGroups) != 1 || c.FileGroups[0].Read != 10 || c.FileGroups[0].Download != 20 {
		t.Errorf("defaults: %q %+v", c.FilesCharset, c.FileGroups)
	}
}

// File groups: the first that lists an area has it; reading and
// downloading need their levels and flags; mistakes are refused.
func TestFileGroups(t *testing.T) {
	c, err := Load(write(t, `file_areas:
  - {tag: NODEDIFF, path: nd}
  - {tag: PRIVATE.WAREZ, path: pw}
file_groups:
  - {name: Friends, areas: ["PRIVATE.*"], read: 20, download: 20, flags: p}
  - {name: Fido, areas: ["*"], read: 10, download: 30, download_flags: d}
levels:
  10: {downloads_per_day: 5, download_mb_per_day: 50}
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.FileGroupOf("private.warez") != 0 || c.FileGroupOf("NODEDIFF") != 1 {
		t.Error("groups of areas")
	}
	friends, fido := c.FileGroups[0], c.FileGroups[1]
	if friends.Flags != "P" || friends.Readable(50, "") || !friends.Readable(20, "p") {
		t.Errorf("friends %+v", friends)
	}
	if !fido.Readable(10, "") || fido.Downloadable(30, "") || !fido.Downloadable(30, "D") || fido.Downloadable(20, "D") || !fido.Downloadable(255, "") {
		t.Error("fido")
	}
	if lv := c.LevelOf(15); lv.DownloadsPerDay != 5 || lv.DownloadMBPerDay != 50 {
		t.Errorf("level %+v", lv)
	}
	for body, want := range map[string]string{
		"file_areas: [{tag: A}]\n":                           "no path",
		"file_areas: [{path: x}]\n":                          "no tag",
		"file_areas: [{tag: A, path: x}, {tag: a, path: y}]": "twice",
		"file_areas: [{tag: a/b, path: x}]\n":                "tag",
		"file_groups: [{name: G}]\n":                         "lists no areas",
		"file_groups: [{areas: [\"*\"], flags: \"1\"}]\n":    "flags",
		"files_charset: KOI9\n":                              "files_charset",
		"levels: {10: {downloads_per_day: -1}}\n":            "negative",
	} {
		if _, err := Load(write(t, body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", body, err)
		}
	}
}
