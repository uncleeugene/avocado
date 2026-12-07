package files

import (
	"crypto/rand"
	"encoding/hex"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
)

// OfferTime is how long a download link works: long enough for a slow
// download to be resumed, short enough that a link passed on soon stops.
const OfferTime = time.Hour

// Offers are the download links given to browser callers: a random token
// names a file of an area, for OfferTime.
type Offers struct {
	mu  sync.Mutex
	m   map[string]offer
	now func() time.Time
}

type offer struct {
	dir, name string
	until     time.Time
}

// NewOffers makes an empty set of links.
func NewOffers() *Offers { return &Offers{m: map[string]offer{}, now: time.Now} }

// Offer makes a link to the file name of the folder dir: the path to
// serve it at, relative to the browser terminal's page (dl/TOKEN/NAME).
func (o *Offers) Offer(dir, name string) string {
	b := make([]byte, 16)
	rand.Read(b)
	token := hex.EncodeToString(b)
	now := o.now()
	o.mu.Lock()
	for t, of := range o.m {
		if now.After(of.until) {
			delete(o.m, t)
		}
	}
	o.m[token] = offer{dir: dir, name: name, until: now.Add(OfferTime)}
	o.mu.Unlock()
	return "dl/" + token + "/" + escape(name)
}

// escape makes a file name a URL path segment.
func escape(name string) string {
	var b strings.Builder
	for _, c := range []byte(name) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteString("%" + strings.ToUpper(hex.EncodeToString([]byte{c})))
		}
	}
	return b.String()
}

// ServeHTTP serves /dl/TOKEN/NAME (the name is only for the browser; the
// token says which file). Ranges are served, so downloads can resume.
func (o *Offers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/dl/")
	token, _, _ := strings.Cut(rest, "/")
	o.mu.Lock()
	of, ok := o.m[token]
	o.mu.Unlock()
	if !ok || o.now().After(of.until) {
		http.Error(w, "This download link has expired. Choose the file again on the BBS.", http.StatusNotFound)
		return
	}
	f, fi, err := Open(of.dir, of.name)
	if err != nil {
		http.Error(w, "The file is no longer there.", http.StatusNotFound)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": of.name}))
	h.Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, of.name, fi.ModTime(), f)
}
