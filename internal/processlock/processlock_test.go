//go:build !windows

package processlock

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAcquireIsExclusiveAndReleasedOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".memos.lock")
	first, err := Acquire(path)
	require.NoError(t, err)
	require.NotNil(t, first)

	_, err = Acquire(path)
	require.ErrorIs(t, err, ErrHeld)
	held, err := Held(path)
	require.NoError(t, err)
	require.True(t, held)

	require.NoError(t, first.Close())
	second, err := Acquire(path)
	require.NoError(t, err)
	require.NotNil(t, second)
	require.NoError(t, second.Close())
}
