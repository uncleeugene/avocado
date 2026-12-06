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
