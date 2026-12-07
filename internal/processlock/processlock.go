// Package processlock prevents two Seshat processes from migrating or
// restoring the same data directory at once.
package processlock

import (
	"errors"
	"os"
)

// ErrHeld means another process holds the data directory lock.
var ErrHeld = errors.New("the data directory is in use by another process")

// Lock is an acquired data directory lock. Close releases it.
type Lock struct {
	file *os.File
}
