//go:build linux

package files

import (
	"io/fs"
	"syscall"
	"time"
)

// added is the later of a file's change and modification times.
func added(fi fs.FileInfo) time.Time {
	t := fi.ModTime()
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		if c := time.Unix(st.Ctim.Sec, st.Ctim.Nsec); c.After(t) {
			t = c
		}
	}
	return t
}
