//go:build linux || darwin

// Package instance prevents two server/maintenance processes from writing the
// same data directory. The OS releases the lock on clean shutdown or a crash.
package instance

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

func Lock(directory string) (func() error, error) {
	if e := os.MkdirAll(directory, 0700); e != nil {
		return nil, e
	}
	file, e := os.OpenFile(filepath.Join(directory, ".server.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		file.Close()
		return nil, errors.New("RICHME data directory is already in use; stop the existing server before offline maintenance")
	}
	return func() error { return file.Close() }, nil
}
