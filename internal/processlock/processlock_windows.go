//go:build windows

package processlock

import "os"

// Acquire creates the lock file. Windows has no flock equivalent in the
// standard library; the SQLite lock check and the documented stop-the-server
// step remain the guard on that platform.
func Acquire(path string) (*Lock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	return &Lock{file: file}, nil
}

// Held always reports false on Windows.
func Held(string) (bool, error) {
	return false, nil
}

// Close releases the file handle.
func (l *Lock) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	return l.file.Close()
}
