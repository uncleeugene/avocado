package session

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/uncleeugene/ftnkit/mailer"
)

// tossDelay is how long after a post the toss is asked for: posts within
// it fold into one toss.
const tossDelay = 20 * time.Second

// tosser asks for a toss after callers post: through momail's API, else
// (or when it cannot be reached) with the poke flag momail watches.
type tosser struct {
	mu      sync.Mutex
	timer   *time.Timer
	delay   time.Duration
	mailer  *mailer.Client
	poke    string
	logf    func(string, ...any)
	reasons int // posts waiting for the toss
}

// soon asks for a toss after the delay, unless one is already due.
func (t *tosser) soon() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.reasons++
	if t.timer != nil {
		return
	}
	t.timer = time.AfterFunc(t.delay, t.Now)
}

// Now asks for the toss that is due, if one is.
func (t *tosser) Now() {
	t.mu.Lock()
	n := t.reasons
	t.reasons = 0
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	t.mu.Unlock()
	if n == 0 {
		return
	}
	if t.mailer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := t.mailer.Toss(ctx)
		cancel()
		if err == nil {
			t.logf("asked the mailer to toss (%d new messages)", n)
			return
		}
		t.logf("the mailer's toss: %v", err)
	}
	if t.poke == "" {
		if t.mailer == nil {
			t.logf("%d new messages wait for the next toss (no mailer API, no poke flag)", n)
		}
		return
	}
	line := fmt.Sprintf("avocado post %s\n", time.Now().Format(time.RFC3339))
	if err := os.WriteFile(t.poke, []byte(line), 0o644); err != nil {
		t.logf("poke flag: %v", err)
		return
	}
	now := time.Now()
	os.Chtimes(t.poke, now, now)
	t.logf("poked the tosser (%d new messages): %s", n, t.poke)
}
