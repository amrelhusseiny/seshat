// Package contentcodec stores large text fields in a compressed envelope and
// returns them as plain text on read.
//
// The envelope is self-describing: a stored value either starts with Magic and
// holds a zstd frame, or it is the original text unchanged. That makes the
// format backwards compatible in both directions. Rows written before
// compression existed keep working, and a value that does not compress well
// (short memos, already-random text) is stored verbatim rather than growing.
//
// The envelope is meant for storage, not for interchange. Callers decode a
// value before putting it on the wire, in an export, or in a search index, so
// no client ever sees the envelope.
package contentcodec

import (
	"bytes"
	"sync"

	"github.com/klauspost/compress/zstd"
	"github.com/pkg/errors"
)

// Magic prefixes every compressed value. A NUL byte can never start a Markdown
// memo, so a plain-text value is never mistaken for an envelope.
var Magic = []byte{0x00, 'S', 'E', 'S', 'H', 'A', 'T', 0x1a, 'Z', '1', 0x00}

const (
	// MinSize is the smallest value the codec tries to compress. Below it the
	// frame overhead is larger than the saving.
	MinSize = 256
	// MinSaving is the number of bytes a compressed value must save to be
	// stored. Values that barely compress stay as plain text so a read never
	// pays decompression for no reason.
	MinSaving = 16
	// MaxDecodedSize bounds one decoded value. It protects a process from a
	// corrupted or hostile database value that declares an enormous frame.
	MaxDecodedSize = 64 << 20
)

var (
	encoderOnce sync.Once
	encoder     *zstd.Encoder
	encoderErr  error

	decoderOnce sync.Once
	decoder     *zstd.Decoder
	decoderErr  error
)

func getEncoder() (*zstd.Encoder, error) {
	encoderOnce.Do(func() {
		// Concurrency 1 keeps EncodeAll output deterministic for identical
		// input, which compare-and-swap updates rely on.
		encoder, encoderErr = zstd.NewWriter(nil,
			zstd.WithEncoderLevel(zstd.SpeedDefault),
			zstd.WithEncoderConcurrency(1),
			zstd.WithWindowSize(1<<20),
		)
	})
	return encoder, encoderErr
}

func getDecoder() (*zstd.Decoder, error) {
	decoderOnce.Do(func() {
		decoder, decoderErr = zstd.NewReader(nil,
			zstd.WithDecoderConcurrency(1),
			zstd.WithDecoderMaxMemory(MaxDecodedSize),
			zstd.WithDecoderMaxWindow(32<<20),
		)
	})
	return decoder, decoderErr
}

// IsCompressed reports whether stored holds a codec envelope.
func IsCompressed(stored []byte) bool {
	return bytes.HasPrefix(stored, Magic)
}

// Encode returns the value to store. It compresses raw only when doing so
// saves at least MinSaving bytes; otherwise it returns raw unchanged. The
// returned slice is always safe to hand to a database driver.
func Encode(raw []byte) []byte {
	if len(raw) < MinSize || IsCompressed(raw) {
		return raw
	}
	enc, err := getEncoder()
	if err != nil {
		return raw
	}
	compressed := enc.EncodeAll(raw, make([]byte, 0, len(Magic)+len(raw)/2))
	if len(compressed)+len(Magic)+MinSaving >= len(raw) {
		return raw
	}
	stored := make([]byte, 0, len(Magic)+len(compressed))
	stored = append(stored, Magic...)
	stored = append(stored, compressed...)
	return stored
}

// EncodeString is Encode for a string field.
func EncodeString(raw string) string {
	return string(Encode([]byte(raw)))
}

// Decode returns the plain value of stored. A value without the envelope is
// returned unchanged, so legacy rows and values the writer chose not to
// compress pass through.
func Decode(stored []byte) ([]byte, error) {
	if !IsCompressed(stored) {
		return stored, nil
	}
	dec, err := getDecoder()
	if err != nil {
		return nil, err
	}
	raw, err := dec.DecodeAll(stored[len(Magic):], nil)
	if err != nil {
		return nil, errors.Wrap(err, "decode compressed content")
	}
	if len(raw) > MaxDecodedSize {
		return nil, errors.Errorf("decoded content exceeds %d bytes", MaxDecodedSize)
	}
	return raw, nil
}

// DecodeString is Decode for a string field.
func DecodeString(stored string) (string, error) {
	raw, err := Decode([]byte(stored))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
