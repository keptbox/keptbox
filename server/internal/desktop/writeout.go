package desktop

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"time"
)

// errEmptied is of a file that is only backed up: its good copy is on the server, and nothing is brought from there by itself.
var errEmptied = errors.New("The file here was emptied when the computer stopped. The copy on the server was kept.")

// writeOut has the disk write down a file that was read here, with its name, before the server or the state is told of it (ADR 0134). What a
// program saved lies in the computer's memory for up to half a minute, and it is read from there. Should the power go then, the file is empty
// or gone while the state says that it was sent: that looked like a change made here, and the server's good copy made way for an empty one.
var writeOut = func(f *os.File) error { // tests imagine a disk here
	if runtime.GOOS == "windows" {
		return nil // only who writes into a file may ask for it there; see emptied
	}
	err := f.Sync()
	if errors.Is(err, syscall.EINVAL) || errors.Is(err, errors.ErrUnsupported) || errors.Is(err, syscall.EROFS) || errors.Is(err, syscall.EBADF) {
		return nil // this disk is not asked such things
	}
	return err
}

// replaceWith puts b in the place of the file at path, once the disk has it: a power cut leaves the one before or this one, and never an empty
// one, with which the program would not start.
func replaceWith(path string, b []byte) error {
	tmp := path + ".new"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = toDisk(f)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return replaceFile(tmp, path)
}

var toDisk = (*os.File).Sync // tests imagine a disk here

// emptied says whether a file that was known with something in it has nothing in it now and still the time it had then: no program does that,
// and a computer that stopped before its disk had the bytes does. A person who empties a file gives it a new time; one who puts the old time
// back changes the file later than was noted, and since the computer started. Later alone says nothing: a file that was renamed after it was
// sent, just before the power went, was changed later as well.
func emptied(b Entry, l *local) bool {
	return !b.Dir && !b.Online && !l.dir && l.size == 0 && b.Size > 0 && l.mtime == b.Mtime && !(b.Ctime != 0 && l.ctime > b.Ctime && sinceItStarted(l.ctime))
}

var startedFor = sinceStart // tests imagine a start here

// sinceItStarted says whether at, in nanoseconds, is surely between the start of this computer and now.
func sinceItStarted(at int64) bool {
	now, up := time.Now(), startedFor()
	return up > 0 && at >= now.Add(-up).UnixNano() && at <= now.UnixNano()
}
