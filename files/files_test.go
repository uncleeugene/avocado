package files

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path string, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// An area lists its files by name with their files.bbs descriptions
// (continuation lines too), and leaves out folders, dot files and
// files.bbs itself.
func TestList(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "NODEDIFF.A42"), "diff")
	write(t, filepath.Join(dir, "avocado.zip"), "zip!")
	write(t, filepath.Join(dir, "plain.txt"), "")
	write(t, filepath.Join(dir, ".hidden"), "")
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	// files.bbs in CP866: "Описание" is 8E A F8 A8 E1 A0 AD A8 A5.
	write(t, filepath.Join(dir, "files.bbs"), "nodediff.a42 Nodelist difference\r\n"+
		"             for day 42\r\n+ and more\r\n"+
		"AVOCADO.ZIP \x8e\xaf\xa8\xe1\xa0\xad\xa8\xa5\r\n")
	got, err := List(dir, "CP866")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range got {
		names = append(names, f.Name)
	}
	if !reflect.DeepEqual(names, []string{"avocado.zip", "NODEDIFF.A42", "plain.txt"}) {
		t.Fatalf("names %v", names)
	}
	if !reflect.DeepEqual(got[0].Desc, []string{"Описание"}) || got[0].Size != 4 {
		t.Errorf("avocado.zip: %+v", got[0])
	}
	if !reflect.DeepEqual(got[1].Desc, []string{"Nodelist difference", "for day 42", "and more"}) {
		t.Errorf("NODEDIFF.A42: %q", got[1].Desc)
	}
	if got[2].Desc != nil {
		t.Errorf("plain.txt: %q", got[2].Desc)
	}
	if time.Since(got[0].Added) > time.Minute {
		t.Errorf("added %v", got[0].Added)
	}
	// UTF-8 descriptions stay UTF-8.
	write(t, filepath.Join(dir, "files.bbs"), "plain.txt Простой текст\n")
	if d := Descriptions(dir, "CP866")["plain.txt"]; !reflect.DeepEqual(d, []string{"Простой текст"}) {
		t.Errorf("UTF-8: %q", d)
	}
}

// Open takes plain names of regular files inside the folder only.
func TestOpen(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "area")
	os.Mkdir(dir, 0o755)
	write(t, filepath.Join(dir, "ok.txt"), "ok")
	write(t, filepath.Join(root, "secret.txt"), "secret")
	os.Symlink(filepath.Join(root, "secret.txt"), filepath.Join(dir, "out.txt"))
	if f, _, err := Open(dir, "ok.txt"); err != nil {
		t.Errorf("ok.txt: %v", err)
	} else {
		f.Close()
	}
	for _, name := range []string{"../secret.txt", "out.txt", "files.bbs", "", ".", ".."} {
		if f, _, err := Open(dir, name); err == nil {
			f.Close()
			t.Errorf("%q opened", name)
		}
	}
}

// A link serves its file (ranges too, to resume), as an attachment with
// its name, until it expires; other tokens are not found.
func TestOffers(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Новый файл.txt"), "0123456789")
	o := NewOffers()
	now := time.Now()
	o.now = func() time.Time { return now }
	path := o.Offer(dir, "Новый файл.txt")
	if !strings.HasPrefix(path, "dl/") || !strings.HasSuffix(path, "/%D0%9D%D0%BE%D0%B2%D1%8B%D0%B9%20%D1%84%D0%B0%D0%B9%D0%BB.txt") {
		t.Fatalf("path %q", path)
	}
	srv := httptest.NewServer(o)
	defer srv.Close()
	get := func(p, rng string) (*http.Response, string) {
		req, _ := http.NewRequest("GET", srv.URL+"/"+p, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	res, body := get(path, "")
	if res.StatusCode != 200 || body != "0123456789" {
		t.Fatalf("%d %q", res.StatusCode, body)
	}
	if cd := res.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") || !strings.Contains(strings.ToUpper(cd), "UTF-8''") {
		t.Errorf("Content-Disposition %q", cd)
	}
	if res, body := get(path, "bytes=4-"); res.StatusCode != 206 || body != "456789" {
		t.Errorf("range: %d %q", res.StatusCode, body)
	}
	if res, _ := get("dl/0000/x.txt", ""); res.StatusCode != 404 {
		t.Errorf("unknown token: %d", res.StatusCode)
	}
	now = now.Add(OfferTime + time.Second)
	if res, _ := get(path, ""); res.StatusCode != 404 {
		t.Errorf("expired: %d", res.StatusCode)
	}
}
