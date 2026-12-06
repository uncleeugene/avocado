// Package theme is what callers see: screens, menus and texts. The
// sysop's theme folder lies over the built-in one, so a file missing from
// it comes from the built-in theme.
package theme

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/uncleeugene/avocado/term"
)

//go:embed default
var builtin embed.FS

// Theme is a loaded theme.
type Theme struct {
	layers []fs.FS // the sysop's first, then the built-in one
	langs  map[string]map[string]string
	order  []string // language codes, the default first
	menus  map[string]*Menu
	conf   themeConf
}

// themeConf is theme.yaml.
type themeConf struct {
	// Charset is what screens without a SAUCE record or valid UTF-8 are
	// in. Default: CP437.
	Charset string `yaml:"charset"`
	// Charsets per language folder (screens/ru: CP866, say).
	Charsets map[string]string `yaml:"charsets"`
}

// Menu is a menu file.
type Menu struct {
	Name   string `yaml:"-"`
	Title  string `yaml:"title"`
	Screen string `yaml:"screen"` // shown instead of the generated list
	Header string `yaml:"header"` // shown above the generated list
	Prompt string `yaml:"prompt"`
	Items  []Item `yaml:"items"`
}

// Item is one choice of a menu.
type Item struct {
	Key   string `yaml:"key"`
	Text  string `yaml:"text"`
	Do    string `yaml:"do"`
	Level int    `yaml:"level"`
	Flags string `yaml:"flags"`
}

// Open loads the theme: the sysop's folder (may be "") over the built-in
// one. defaultLang is the language listed first.
func Open(dir, defaultLang string) (*Theme, error) {
	base, _ := fs.Sub(builtin, "default")
	t := &Theme{layers: []fs.FS{base}}
	if dir != "" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return nil, fmt.Errorf("theme: %s is not a folder", dir)
		}
		t.layers = []fs.FS{os.DirFS(dir), base}
	}
	if data, err := t.read("theme.yaml"); err == nil {
		if err := yaml.Unmarshal(data, &t.conf); err != nil {
			return nil, fmt.Errorf("theme.yaml: %w", err)
		}
	}
	if err := t.loadLangs(defaultLang); err != nil {
		return nil, err
	}
	if err := t.loadMenus(); err != nil {
		return nil, err
	}
	return t, nil
}

// read finds a file in the layers.
func (t *Theme) read(name string) ([]byte, error) {
	for _, l := range t.layers {
		if data, err := fs.ReadFile(l, name); err == nil {
			return data, nil
		}
	}
	return nil, fs.ErrNotExist
}

// names lists the files of a folder in all layers.
func (t *Theme) names(dir string) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range t.layers {
		entries, _ := fs.ReadDir(l, dir)
		for _, e := range entries {
			if !e.IsDir() && !seen[e.Name()] {
				seen[e.Name()] = true
				out = append(out, e.Name())
			}
		}
	}
	sort.Strings(out)
	return out
}

func (t *Theme) loadLangs(def string) error {
	t.langs = map[string]map[string]string{}
	for _, n := range t.names("lang") {
		if path.Ext(n) != ".yaml" {
			continue
		}
		code := strings.TrimSuffix(n, ".yaml")
		data, err := t.read("lang/" + n)
		if err != nil {
			return err
		}
		var raw map[string]any
		if err := yaml.Unmarshal(data, &raw); err != nil {
			return fmt.Errorf("lang/%s: %w", n, err)
		}
		m := map[string]string{}
		flatten("", raw, m)
		t.langs[code] = m
	}
	if _, ok := t.langs["en"]; !ok {
		return errors.New("theme: no lang/en.yaml")
	}
	if _, ok := t.langs[def]; !ok {
		return fmt.Errorf("language %q: no lang/%s.yaml in the theme", def, def)
	}
	t.order = []string{def}
	var rest []string
	for code := range t.langs {
		if code != def {
			rest = append(rest, code)
		}
	}
	sort.Strings(rest)
	t.order = append(t.order, rest...)
	return nil
}

func flatten(prefix string, v any, out map[string]string) {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			p := k
			if prefix != "" {
				p = prefix + "." + k
			}
			flatten(p, x, out)
		}
	case string:
		out[prefix] = v
	case nil:
	default:
		out[prefix] = fmt.Sprint(v)
	}
}

func (t *Theme) loadMenus() error {
	t.menus = map[string]*Menu{}
	for _, n := range t.names("menus") {
		if path.Ext(n) != ".yaml" {
			continue
		}
		data, err := t.read("menus/" + n)
		if err != nil {
			return err
		}
		m := &Menu{Name: strings.TrimSuffix(n, ".yaml")}
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(m); err != nil {
			return fmt.Errorf("menus/%s: %w", n, err)
		}
		t.menus[m.Name] = m
	}
	if _, ok := t.menus["main"]; !ok {
		return errors.New("theme: no menus/main.yaml")
	}
	return nil
}

// Languages are the language codes, the default first.
func (t *Theme) Languages() []string { return t.order }

// T is a text in a language: from its file, else from English, else the
// key itself (so a menu may hold plain text instead of a key).
func (t *Theme) T(lang, key string) string {
	if s, ok := t.langs[lang][key]; ok {
		return s
	}
	if s, ok := t.langs["en"][key]; ok {
		return s
	}
	return key
}

// Has reports whether the theme has a text.
func (t *Theme) Has(key string) bool {
	_, ok := t.langs["en"][key]
	return ok
}

// Menu returns a menu by name.
func (t *Theme) Menu(name string) (*Menu, bool) {
	m, ok := t.menus[name]
	return m, ok
}

// Menus returns all menus.
func (t *Theme) Menus() map[string]*Menu { return t.menus }

// HasScreen reports whether a screen exists in any form.
func (t *Theme) HasScreen(name string) bool {
	for _, ext := range []string{".ANS", ".ASC"} {
		if _, err := t.read("screens/" + name + ext); err == nil {
			return true
		}
	}
	return false
}

// Screen returns a screen as UTF-8 text: the language's own version
// first, the .ANS one for ANSI callers and the .ASC one for others (each
// falling back to the other).
func (t *Theme) Screen(name, lang string, ansi bool) (string, bool) {
	exts := []string{".ANS", ".ASC"}
	if !ansi {
		exts = []string{".ASC", ".ANS"}
	}
	for _, dir := range []string{"screens/" + lang + "/", "screens/"} {
		for _, ext := range exts {
			data, err := t.read(dir + name + ext)
			if err != nil {
				continue
			}
			folder := ""
			if dir != "screens/" {
				folder = lang
			}
			return t.decode(data, folder), true
		}
	}
	return "", false
}

// decode turns a screen file into UTF-8: without its SAUCE record and
// the DOS end-of-file mark, in the charset its SAUCE record names, else
// UTF-8 when it is valid UTF-8, else the theme's charset for its folder.
func (t *Theme) decode(data []byte, folder string) string {
	data, font := stripSAUCE(data)
	if i := bytes.IndexByte(data, 0x1a); i >= 0 {
		data = data[:i]
	}
	cs := term.CP437
	switch {
	case strings.Contains(font, "866"):
		cs = term.CP866
	case utf8.Valid(data):
		return string(data)
	default:
		name := t.conf.Charset
		if c, ok := t.conf.Charsets[folder]; ok && folder != "" {
			name = c
		}
		if c, ok := term.ParseCharset(name); ok && c != term.UTF8 && c != term.ASCII {
			cs = c
		}
	}
	var b strings.Builder
	for _, c := range data {
		b.WriteRune(cs.DecodeByte(c))
	}
	return b.String()
}

// stripSAUCE removes a SAUCE record (and its comment block) from the end
// of a file, and returns the font it names (TInfoS).
func stripSAUCE(data []byte) ([]byte, string) {
	if len(data) < 128 || string(data[len(data)-128:len(data)-121]) != "SAUCE00" {
		return data, ""
	}
	rec := data[len(data)-128:]
	font := strings.TrimRight(string(rec[106:128]), "\x00 ")
	end := len(data) - 128
	if n := int(rec[104]); n > 0 {
		c := end - 5 - n*64
		if c >= 0 && string(data[c:c+5]) == "COMNT" {
			end = c
		}
	}
	return data[:end], font
}
