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
	if c.TelnetListen != ":2323" || c.WebListen != "" || c.MaxNodes != 8 || c.Validate != "sysop" || !strings.HasSuffix(c.DataDir, "data") {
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
		"validate: maybe\n":   "validate",
		"charset: KOI8\n":     "charset",
		"new_user_level: 300": "levels",
		"bogus: 1\n":          "bogus",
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
links:
  - address: 2:9999/2
    password: x
    tosser: {}
tosser: {}
reader: {listen: ":1"}
bbs:
  name: Test BBS
  data_dir: bbs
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
