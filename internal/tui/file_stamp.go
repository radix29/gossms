package tui

import (
	"fmt"
	"io/fs"
	"os"
	"time"
)

// fileStamp is a file's size and modification time as a query panel last read or
// wrote it, so Save can tell that another program has changed the file since. The
// zero value is a file never stat'ed.
type fileStamp struct {
	size  int64
	mtime time.Time
}

// stampFile returns path's stamp now, zero when it cannot be read.
func stampFile(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{size: info.Size(), mtime: info.ModTime()}
}

// readFileStamped reads path with its stamp. The stamp is taken first: a write
// landing between the two then costs a needless question at Save, where the other
// order would hide it.
//
// A device, a named pipe or a socket is refused: the read is on the UI
// goroutine, and one of those can block for good or never end.
func readFileStamped(path string) ([]byte, fileStamp, error) {
	if info, err := os.Stat(path); err == nil && info.Mode()&(fs.ModeDevice|fs.ModeNamedPipe|fs.ModeSocket) != 0 {
		return nil, fileStamp{}, fmt.Errorf("%s is a device, pipe or socket, not a file", path)
	}
	stamp := stampFile(path)
	data, err := os.ReadFile(path)
	return data, stamp, err
}

// changedOnDisk reports whether path no longer matches s. A missing or unreadable
// file has nothing to lose to a save, and a zero s nothing to compare with.
func (s fileStamp) changedOnDisk(path string) bool {
	now := stampFile(path)
	if s == (fileStamp{}) || now == (fileStamp{}) {
		return false
	}
	return now.size != s.size || !now.mtime.Equal(s.mtime)
}
