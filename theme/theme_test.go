package theme

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltinAndOverlay(t *testing.T) {
	th, err := Open("", "en")
	if err != nil {
		t.Fatal(err)
	}
	if got := th.Languages(); len(got) < 2 || got[0] != "en" {
		t.Errorf("languages %v", got)
	}
	if th.T("ru", "yes") != "Да" || th.T("xx", "yes") != "Yes" || th.T("en", "Plain text") != "Plain text" {
		t.Error("texts")
	}
	welcome, ok := th.Screen("WELCOME", "en", true)
	if !ok || !strings.Contains(welcome, "▄▀█") || strings.Contains(welcome, "\x1a") {
		t.Errorf("WELCOME: %q", welcome)
	}

	// The sysop's theme: a CP866 screen with a SAUCE record naming the
	// font, a Russian text, and a new menu.
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "screens"), 0o755)
	os.MkdirAll(filepath.Join(dir, "lang"), 0o755)
	sauce := make([]byte, 128)
	copy(sauce, "SAUCE00")
	copy(sauce[106:], "IBM VGA 866")
	os.WriteFile(filepath.Join(dir, "screens", "HELLO.ANS"), append([]byte("\x8f\xe0\xa8\xa2\xa5\xe2\x1a"), sauce...), 0o644)
	os.WriteFile(filepath.Join(dir, "lang", "ru.yaml"), []byte("yes: Ага\n"), 0o644)
	th, err = Open(dir, "ru")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := th.Screen("HELLO", "ru", true); got != "Привет" {
		t.Errorf("CP866 screen: %q", got)
	}
	if th.T("ru", "yes") != "Ага" || th.Languages()[0] != "ru" {
		t.Error("the sysop's texts")
	}
	if _, ok := th.Screen("GOODBYE", "ru", true); !ok {
		t.Error("built-in screens under the sysop's")
	}
}
