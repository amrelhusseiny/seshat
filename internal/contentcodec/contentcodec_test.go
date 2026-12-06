package contentcodec

import (
	"crypto/rand"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRoundTrip(t *testing.T) {
	long := strings.Repeat("A memo with a repeated sentence. ", 200)
	stored := EncodeString(long)
	require.True(t, IsCompressed([]byte(stored)), "repetitive text should compress")
	require.Less(t, len(stored), len(long))

	decoded, err := DecodeString(stored)
	require.NoError(t, err)
	require.Equal(t, long, decoded)
}

func TestShortValueStaysPlain(t *testing.T) {
	short := "hello"
	stored := Encode([]byte(short))
	require.False(t, IsCompressed(stored))
	require.Equal(t, []byte(short), stored)
}

func TestIncompressibleValueStaysPlain(t *testing.T) {
	random := make([]byte, 4096)
	_, err := rand.Read(random)
	require.NoError(t, err)
	stored := Encode(random)
	require.False(t, IsCompressed(stored), "random bytes must not grow on disk")
	require.Equal(t, random, stored)
}

func TestPlainValuePassesThrough(t *testing.T) {
	raw := strings.Repeat("legacy ", 100)
	decoded, err := DecodeString(raw)
	require.NoError(t, err)
	require.Equal(t, raw, decoded)
}

func TestEncodeIsDeterministic(t *testing.T) {
	raw := []byte(strings.Repeat("deterministic ", 100))
	first := Encode(raw)
	second := Encode(raw)
	require.Equal(t, first, second, "compare-and-swap compares stored bytes, so encoding must not vary")
}

func TestCorruptEnvelopeFails(t *testing.T) {
	stored := slices.Concat(Magic, []byte("not a zstd frame"))
	_, err := Decode(stored)
	require.Error(t, err)
}

func TestDoubleEncodeIsIdempotent(t *testing.T) {
	raw := []byte(strings.Repeat("double encode ", 100))
	once := Encode(raw)
	twice := Encode(once)
	require.Equal(t, once, twice, "an envelope must never be wrapped twice")
}
