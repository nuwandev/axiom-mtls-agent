package audit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// Rotation bounds the disk space of the local file. Before a record would take
// it past MaxBytes, the file is renamed to <path>.1, older ones move up to
// <path>.2 and so on, and the oldest beyond MaxFiles is dropped. It happens
// under the write lock, so no record is lost or split, which an external tool
// that copies and truncates the file cannot promise.
//
// The zero value never rotates.
type Rotation struct {
	MaxBytes int64
	MaxFiles int
	// OnError is told when rotation fails. The record is still written, to the
	// current file, because refusing it would stop every action.
	OnError func(error)
}

func (l *Logger) numbered(n int) string { return fmt.Sprintf("%s.%d", l.path, n) }

func (l *Logger) openFile() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return fmt.Errorf("opening audit log %q: %w", l.path, err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return fmt.Errorf("opening audit log %q: %w", l.path, err)
	}
	midLine, err := endsMidLine(l.path, info.Size())
	if err != nil {
		f.Close()
		return fmt.Errorf("opening audit log %q: %w", l.path, err)
	}
	l.file, l.size, l.midLine = f, info.Size(), midLine
	return nil
}

// endsMidLine reports whether the file's last line has no newline, which is
// what a crash or a full disk in the middle of a write leaves behind.
func endsMidLine(path string, size int64) (bool, error) {
	if size == 0 {
		return false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	last := make([]byte, 1)
	if _, err := f.ReadAt(last, size-1); err != nil {
		return false, err
	}
	return last[0] != '\n', nil
}

// rotate makes room for a record of n bytes when the file is full. On return
// l.file is open unless the error says it could not be opened again.
func (l *Logger) rotate(n int64) error {
	if l.rotation.MaxBytes == 0 || l.size == 0 || l.size+n <= l.rotation.MaxBytes {
		return nil
	}
	if err := l.shiftFiles(); err != nil {
		l.rotation.OnError(fmt.Errorf("rotating audit log: %w", err))
	}
	if l.file != nil {
		return nil
	}
	return l.openFile()
}

func (l *Logger) shiftFiles() error {
	free := 1
	for ; free < l.rotation.MaxFiles; free++ {
		if _, err := os.Lstat(l.numbered(free)); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return err
		}
	}
	for n := free; n > 1; n-- {
		if err := os.Rename(l.numbered(n-1), l.numbered(n)); err != nil {
			return err
		}
	}
	// Windows cannot rename a file that is open.
	err := l.file.Close()
	l.file = nil
	if err != nil {
		return err
	}
	return os.Rename(l.path, l.numbered(1))
}
