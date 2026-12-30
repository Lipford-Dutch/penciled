// Package datalock keeps two servers off one data folder.
package datalock

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// FileName is the file in the data folder that a running server holds locked.
// The system lets go of it when the process ends, however it ends, so the file
// itself may stay: only a lock on it means that a server runs.
const FileName = "server.lock"

// ErrHeld means that another server has the folder.
var ErrHeld = errors.New("another penciled server is using this data folder")

// Take locks dir for this process until release is called. It waits up to
// wait for a server that is just stopping, and then returns ErrHeld. Any other
// error means that the folder cannot hold a lock, as on some network folders.
func Take(dir string, wait time.Duration) (release func(), err error) {
	path := filepath.Join(dir, FileName)
	deadline := time.Now().Add(wait)
	for {
		f, err := tryLock(path)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, ErrHeld) || !time.Now().Before(deadline) {
			return nil, err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Held reports whether a server has dir now.
func Held(dir string) (bool, error) {
	if _, err := os.Stat(filepath.Join(dir, FileName)); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	release, err := Take(dir, 0)
	if errors.Is(err, ErrHeld) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	release()
	return false, nil
}
