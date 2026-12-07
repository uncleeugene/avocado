package session

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/uncleeugene/avocado/config"
	"github.com/uncleeugene/avocado/files"
	"github.com/uncleeugene/avocado/term"
	"github.com/uncleeugene/avocado/zmodem"
)

// newFilesDays is how far back "new files" looks on a caller's first call.
const newFilesDays = 14

// shownFileArea is a file area the caller may see, with its group.
type shownFileArea struct {
	config.FileArea
	group int
}

// fileEntry is a file in a list, with its area.
type fileEntry struct {
	area shownFileArea
	files.File
}

// visibleFileAreas are the file areas the caller may see, by group, in
// the order of the configuration.
func (s *Session) visibleFileAreas() []shownFileArea {
	cfg := s.sys.Cfg
	var out []shownFileArea
	for g := range cfg.FileGroups {
		if !cfg.FileGroups[g].Readable(s.user.Level, s.user.Flags) {
			continue
		}
		for _, a := range cfg.FileAreas {
			if cfg.FileGroupOf(a.Tag) == g {
				out = append(out, shownFileArea{a, g})
			}
		}
	}
	return out
}

func (s *Session) fileGroupName(g int) string {
	if name := s.sys.Cfg.FileGroups[g].Name; name != "" {
		return name
	}
	return s.tr("files.all")
}

// listArea reads an area's files; an area that cannot be read is logged
// for the sysop and shown as empty.
func (s *Session) listArea(a shownFileArea) ([]fileEntry, bool) {
	list, err := files.List(a.Path, s.sys.Cfg.FilesCharset)
	if err != nil {
		s.sys.Log.Printf("file area %s: %v", a.Tag, err)
		return nil, false
	}
	out := make([]fileEntry, len(list))
	for i, f := range list {
		out[i] = fileEntry{a, f}
	}
	return out, true
}

// newSince is when files count as new for the caller: since their last
// call (the first time, the last two weeks).
func (s *Session) newSince() time.Time {
	if s.user.LastCall.IsZero() {
		return time.Now().AddDate(0, 0, -newFilesDays)
	}
	return s.user.LastCall
}

// fileAreas lists the file areas, by group, with their files and the new
// ones, and lists the files of the one chosen.
func (s *Session) fileAreas() error {
	for {
		s.node.set(func(n *NodeInfo) { n.Doing = "File areas" })
		areas := s.visibleFileAreas()
		s.heading("files.title")
		if len(areas) == 0 {
			s.line("files.none")
			return s.pause()
		}
		since := s.newSince()
		cols, _ := s.t.Size()
		descW := max(cols-1-5-23-7-7, 8)
		var b strings.Builder
		b.WriteString(col(3) + pad("", 5) + pad(s.tr("files.area"), 23) + pad(s.tr("files.description"), descW) +
			pad(s.tr("files.count"), -6) + " " + pad(s.tr("files.new"), -6) + col(7) + "\n")
		group := -1
		for i, a := range areas {
			if a.group != group {
				group = a.group
				b.WriteString("\n" + col(10) + " " + s.fileGroupName(group) + col(7) + "\n")
			}
			list, _ := s.listArea(a)
			fresh := 0
			for _, f := range list {
				if f.Added.After(since) {
					fresh++
				}
			}
			newText := ""
			if fresh > 0 {
				newText = strconv.Itoa(fresh)
			}
			b.WriteString(col(11) + pad(strconv.Itoa(i+1), -4) + " " + col(15) + pad(a.Tag, 22) + " " +
				col(7) + pad(a.Description, descW) + col(3) + pad(strconv.Itoa(len(list)), -6) + " " +
				col(14) + pad(newText, -6) + col(7) + "\n")
		}
		if _, err := s.page(b.String()); err != nil {
			return err
		}
		choice, err := s.ask("\r\n"+s.tr("files.choose"), inputOpts{max: 40})
		if err != nil || choice == "" || strings.EqualFold(choice, "q") {
			return err
		}
		var picked *shownFileArea
		if n, err := strconv.Atoi(choice); err == nil && n >= 1 && n <= len(areas) {
			picked = &areas[n-1]
		}
		for i := range areas {
			if picked == nil && strings.EqualFold(areas[i].Tag, choice) {
				picked = &areas[i]
			}
		}
		if picked == nil {
			s.line("files.not_found")
			if err := s.pause(); err != nil {
				return err
			}
			continue
		}
		list, ok := s.listArea(*picked)
		if !ok {
			s.line("files.unreadable")
			if err := s.pause(); err != nil {
				return err
			}
			continue
		}
		title := picked.Tag
		if picked.Description != "" {
			title += " · " + picked.Description
		}
		if err := s.fileList(title, list, false); err != nil {
			return err
		}
	}
}

// newFiles lists the files that came since the caller's last call, in
// every area they may see.
func (s *Session) newFiles() error {
	s.node.set(func(n *NodeInfo) { n.Doing = "File areas" })
	since := s.newSince()
	var found []fileEntry
	for _, a := range s.visibleFileAreas() {
		list, _ := s.listArea(a)
		for _, f := range list {
			if f.Added.After(since) {
				found = append(found, f)
			}
		}
	}
	when := since.Format(s.tr("format.date") + " 15:04")
	if len(found) == 0 {
		s.heading("files.title")
		s.line("files.new_none", "since", when)
		return s.pause()
	}
	return s.fileList(s.tf("files.new_title", "since", when), found, true)
}

// searchFiles lists the files whose name or description holds a text, in
// every area the caller may see.
func (s *Session) searchFiles() error {
	s.node.set(func(n *NodeInfo) { n.Doing = "File areas" })
	s.heading("files.title")
	text, err := s.ask(s.tr("files.search"), inputOpts{max: 40})
	if err != nil || strings.TrimSpace(text) == "" {
		return err
	}
	text = strings.TrimSpace(text)
	needle := strings.ToLower(text)
	var found []fileEntry
	for _, a := range s.visibleFileAreas() {
		list, _ := s.listArea(a)
		for _, f := range list {
			if strings.Contains(strings.ToLower(f.Name), needle) ||
				strings.Contains(strings.ToLower(strings.Join(f.Desc, " ")), needle) {
				found = append(found, f)
			}
		}
	}
	if len(found) == 0 {
		s.out("\r\n")
		s.line("files.found_none", "text", text)
		return s.pause()
	}
	return s.fileList(s.tf("files.found", "text", text), found, true)
}

// size is a file size the short way: 823, 12K, 1.5M, 2.0G.
func size(n int64) string {
	switch {
	case n < 1024:
		return strconv.FormatInt(n, 10)
	case n < 1024*1024:
		return strconv.FormatInt((n+512)/1024, 10) + "K"
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1fM", float64(n)/(1024*1024))
	}
	return fmt.Sprintf("%.1fG", float64(n)/(1024*1024*1024))
}

// fileList shows files with their sizes, dates and descriptions (new ones
// marked), then downloads the ones the caller picks by number. byArea:
// the files come from several areas, shown under their tags.
func (s *Session) fileList(title string, list []fileEntry, byArea bool) error {
	since := s.newSince()
	show := func() error {
		s.cls()
		s.say("|10 " + title + "\r\n|02 " + strings.Repeat("─", utf8.RuneCountInString(title)) + "|07\r\n\r\n")
		if len(list) == 0 {
			return s.line("files.empty")
		}
		cols, _ := s.t.Size()
		nameW := 12
		for _, f := range list {
			nameW = max(nameW, min(utf8.RuneCountInString(f.Name), 24))
		}
		dateFmt := s.tr("format.date")
		dateW := utf8.RuneCountInString(time.Now().Format(dateFmt)) + 1
		lead := 5 + nameW + 1 + 6 + 1 + dateW + 1 // where descriptions start
		descW := max(cols-1-lead, 10)
		var b strings.Builder
		area := ""
		for i, f := range list {
			if byArea && f.area.Tag != area {
				area = f.area.Tag
				b.WriteString(col(10) + " " + area + col(7) + "\n")
			}
			mark := " "
			if f.Added.After(since) {
				mark = col(14) + "*"
			}
			desc := ""
			if len(f.Desc) > 0 {
				desc = f.Desc[0]
			}
			b.WriteString(col(11) + pad(strconv.Itoa(i+1), -3) + mark + " " + col(15) + pad(f.Name, nameW) + " " +
				col(3) + pad(size(f.Size), -6) + " " + col(8) + pad(f.Added.Format(dateFmt), dateW) + " " +
				col(7) + pad(desc, descW) + "\n")
			if utf8.RuneCountInString(f.Name) > nameW { // the whole name, under it
				b.WriteString(strings.Repeat(" ", 5) + col(15) + pad(f.Name, cols-6) + col(7) + "\n")
			}
			for _, d := range f.Desc[min(1, len(f.Desc)):] {
				b.WriteString(strings.Repeat(" ", lead) + pad(d, descW) + "\n")
			}
		}
		_, err := s.page(strings.TrimRight(b.String(), " "))
		return err
	}
	if err := show(); err != nil {
		return err
	}
	if len(list) == 0 {
		return s.pause()
	}
	for {
		choice, err := s.ask("\r\n"+s.tr("files.pick"), inputOpts{max: 10})
		if err != nil || choice == "" || strings.EqualFold(choice, "q") {
			return err
		}
		if strings.EqualFold(choice, "l") {
			if err := show(); err != nil {
				return err
			}
			continue
		}
		n, err := strconv.Atoi(choice)
		if err != nil || n < 1 || n > len(list) {
			s.line("files.no_such")
			continue
		}
		if err := s.download(list[n-1]); err != nil {
			return err
		}
	}
}

// download gives the caller a file: in the browser terminal, the page
// downloads it through a short-lived link; on telnet, by ZModem or a link.
// The group's download level and the caller's daily limits are checked
// first.
func (s *Session) download(e fileEntry) error {
	s.out("\r\n")
	cfg := s.sys.Cfg
	f, fi, err := files.Open(e.area.Path, e.Name)
	if err != nil {
		return s.line("files.gone")
	}
	f.Close()
	s.say(fmt.Sprintf("|15%s |03%s |08%s|07\r\n", e.Name, size(fi.Size()), e.Added.Format(s.tr("format.date"))))
	for _, d := range e.Desc {
		s.out(col(7) + "  " + d + "\r\n")
	}
	if !cfg.FileGroups[e.area.group].Downloadable(s.user.Level, s.user.Flags) {
		return s.line("files.no_download")
	}
	if lv := cfg.LevelOf(s.user.Level); lv.DownloadsPerDay > 0 || lv.DownloadMBPerDay > 0 {
		now := time.Now()
		day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		n, bytes, err := s.sys.Users.DownloadsSince(s.user.ID, day)
		if err != nil {
			return err
		}
		if lv.DownloadsPerDay > 0 && n >= lv.DownloadsPerDay {
			return s.line("files.limit_count", "n", n)
		}
		if lv.DownloadMBPerDay > 0 && bytes+fi.Size() > int64(lv.DownloadMBPerDay)<<20 {
			return s.line("files.limit_mb", "mb", lv.DownloadMBPerDay)
		}
	}
	if s.t.Via != "web" {
		return s.telnetDownload(e, fi.Size())
	}
	if s.sys.Files == nil {
		return s.line("files.unavailable")
	}
	ok, err := s.yesNo(s.tf("files.confirm", "name", e.Name), true)
	if err != nil || !ok {
		return err
	}
	link := s.sys.Files.Offer(e.area.Path, e.Name)
	if sent, err := s.t.Control(map[string]string{"download": link, "name": e.Name}); err != nil {
		return err
	} else if !sent {
		return s.line("files.unavailable")
	}
	if err := s.sys.Users.Downloaded(s.user.ID, e.area.Tag, e.Name, fi.Size(), time.Now()); err != nil {
		return err
	}
	s.sys.Log.Printf("node %d: %s downloads %s/%s (%d bytes)", s.node.Num, s.user.Name, e.area.Tag, e.Name, fi.Size())
	return s.line("files.started", "name", e.Name)
}

// zport is the line during a ZModem transfer.
type zport struct{ r *term.Raw }

func (z zport) Read(p []byte, timeout time.Duration) (int, error) {
	n, err := z.r.Read(p, timeout)
	if errors.Is(err, term.ErrTimeout) {
		return n, zmodem.ErrTimeout
	}
	return n, err
}

func (z zport) Write(p []byte) error { return z.r.Write(p) }

// telnetDownload gives a telnet caller a file: by ZModem, or (with
// web_url set) a link to open in a browser, as the caller chooses.
func (s *Session) telnetDownload(e fileEntry, size int64) error {
	cfg := s.sys.Cfg
	way := "z"
	if cfg.WebURL != "" && s.sys.Files != nil {
		choice, err := s.ask(s.tf("files.how", "name", e.Name), inputOpts{max: 1})
		if err != nil {
			return err
		}
		way = strings.ToLower(choice)
		if way != "z" && way != "l" {
			return nil
		}
	} else {
		ok, err := s.yesNo(s.tf("files.confirm_zmodem", "name", e.Name), true)
		if err != nil || !ok {
			return err
		}
	}
	if way == "l" {
		return s.giveLink(e, size)
	}
	s.line("files.zmodem_start")
	start := time.Now()
	var got int64
	err := s.t.Transfer(func(r *term.Raw) error {
		f, fi, err := files.Open(e.area.Path, e.Name)
		if err != nil {
			return err
		}
		defer f.Close()
		n, err := zmodem.Send(zport{r}, []zmodem.File{{Name: e.Name, Size: fi.Size(), ModTime: fi.ModTime(), Data: f}})
		got = n[0]
		return err
	})
	s.out("\x1b[0m\r\n")
	secs := time.Since(start).Seconds()
	switch {
	case err == nil:
		if err := s.sys.Users.Downloaded(s.user.ID, e.area.Tag, e.Name, got, time.Now()); err != nil {
			return err
		}
		cps := int64(float64(got) / max(secs, 0.001))
		s.sys.Log.Printf("node %d: %s downloads %s/%s by ZModem (%d bytes, %d cps)", s.node.Num, s.user.Name, e.area.Tag, e.Name, got, cps)
		return s.line("files.zmodem_done", "name", e.Name, "size", size2(got), "cps", cps)
	case errors.Is(err, zmodem.ErrSkipped):
		return s.line("files.zmodem_skipped", "name", e.Name)
	case errors.Is(err, zmodem.ErrCancelled):
		s.sys.Log.Printf("node %d: %s cancelled the ZModem download of %s/%s at %d bytes", s.node.Num, s.user.Name, e.area.Tag, e.Name, got)
		return s.line("files.zmodem_cancelled")
	case errors.Is(err, zmodem.ErrNoReceiver):
		s.line("files.zmodem_none")
		if cfg.WebURL != "" && s.sys.Files != nil {
			ok, err := s.yesNo(s.tr("files.link_instead"), true)
			if err != nil || !ok {
				return err
			}
			return s.giveLink(e, size)
		}
		return nil
	case errors.Is(err, io.EOF):
		return err
	}
	s.sys.Log.Printf("node %d: %s: ZModem download of %s/%s: %v", s.node.Num, s.user.Name, e.area.Tag, e.Name, err)
	return s.line("files.zmodem_failed")
}

// giveLink shows a telnet caller a link to download a file in a browser.
func (s *Session) giveLink(e fileEntry, size int64) error {
	url := s.sys.Cfg.WebURL + s.sys.Files.Offer(e.area.Path, e.Name)
	if err := s.sys.Users.Downloaded(s.user.ID, e.area.Tag, e.Name, size, time.Now()); err != nil {
		return err
	}
	s.sys.Log.Printf("node %d: %s gets a link to %s/%s (%d bytes)", s.node.Num, s.user.Name, e.area.Tag, e.Name, size)
	s.line("files.link")
	return s.out("  " + col(15) + url + col(7) + "\r\n")
}

// size2 is a size for a sentence: bytes up to 10K, else as size does.
func size2(n int64) string {
	if n < 10*1024 {
		return strconv.FormatInt(n, 10) + " B"
	}
	return size(n)
}
