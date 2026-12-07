// Package files lists the files of a file area (a folder, with the
// descriptions of its files.bbs) and serves them to the browser terminal
// through short-lived links.
package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/uncleeugene/ftnkit/charset"
)

// File is a file of an area.
type File struct {
	Name string
	Size int64
	// Added is when the file came into the folder, as well as the
	// system can tell: the later of its change and modification times
	// (a file from a link keeps the sender's modification time, but its
	// change time is when it arrived).
	Added time.Time
	// Desc is the description from files.bbs, a line per element; nil
	// when there is none.
	Desc []string
}

// hidden are files that are the area's own, not for callers.
func hidden(name string) bool {
	l := strings.ToLower(name)
	return strings.HasPrefix(name, ".") || l == "files.bbs" || l == "files.bbs.tmp" || l == "descript.ion"
}

// List reads the files of a folder, by name, with their descriptions
// (files.bbs in cs when it is not UTF-8). Folders, links that lead
// nowhere and the area's own files are left out.
func List(dir, cs string) ([]File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	descs := Descriptions(dir, cs)
	var out []File
	for _, e := range entries {
		if hidden(e.Name()) {
			continue
		}
		fi, err := os.Stat(filepath.Join(dir, e.Name()))
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		out = append(out, File{Name: e.Name(), Size: fi.Size(), Added: added(fi), Desc: descs[strings.ToLower(e.Name())]})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// Descriptions reads files.bbs: by file name in lower case, the lines of
// each description. An entry is a line that starts with the file name;
// the lines after it that start with a space, a tab, "+" or "|" go on
// with its description (as motoss writes them). A file that is valid
// UTF-8 is read as UTF-8, else in cs.
func Descriptions(dir, cs string) map[string][]string {
	out := map[string][]string{}
	data, err := os.ReadFile(filepath.Join(dir, "files.bbs"))
	if err != nil {
		return out
	}
	name := cs
	if utf8.Valid(data) {
		name = "UTF-8"
	}
	text := charset.Decode(data, name, cs)
	cur := ""
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		l = strings.TrimRight(l, " \t\r\x1a")
		if l == "" {
			cur = ""
			continue
		}
		if strings.ContainsAny(l[:1], " \t+|") {
			if cur != "" {
				out[cur] = append(out[cur], strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "+|")))
			}
			continue
		}
		name, rest, _ := strings.Cut(l, " ")
		cur = strings.ToLower(name)
		if d := strings.TrimSpace(rest); d != "" {
			out[cur] = append(out[cur], d)
		} else if _, ok := out[cur]; !ok {
			out[cur] = []string{}
		}
	}
	return out
}

// Open opens a file of an area by its name: a plain name, inside the
// folder (a link out of it is refused), and a regular file.
func Open(dir, name string) (*os.File, fs.FileInfo, error) {
	if name == "" || hidden(name) || strings.ContainsAny(name, `/\`) {
		return nil, nil, fs.ErrNotExist
	}
	f, err := os.OpenInRoot(dir, name)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, nil, errors.New("not a file")
	}
	return f, fi, nil
}
