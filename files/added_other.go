//go:build !linux && !darwin && !freebsd && !netbsd

package files

import (
	"io/fs"
	"time"
)

// added is the file's modification time, where the change time is not to
// be had.
func added(fi fs.FileInfo) time.Time { return fi.ModTime() }
