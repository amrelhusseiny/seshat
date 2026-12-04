package sqlite

import (
	"github.com/usememos/memos/internal/contentcodec"
)

// encodeMemoContent prepares a memo's Markdown for storage. Compression is a
// write-time choice: a value is either stored in a contentcodec envelope as a
// BLOB (invalid UTF-8 and NUL bytes are not meaningful to SQLite text
// functions) or, when it would not save space, as plain TEXT.
//
// The returned dynamic type is part of the value: compare-and-swap updates bind
// the same encoded form they would write, so a BLOB never has to compare equal
// to a TEXT value holding the same bytes.
func encodeMemoContent(compress bool, content string) any {
	if !compress {
		return content
	}
	if stored := contentcodec.Encode([]byte(content)); contentcodec.IsCompressed(stored) {
		return stored
	}
	return content
}

// decodeMemoContent returns the plain Markdown of a stored memo content value.
// It always decodes, even when writing compression is off, so a database that
// was written with compression enabled stays readable after the setting is
// changed or the data directory moves to an older binary.
func decodeMemoContent(content string) (string, error) {
	return contentcodec.DecodeString(content)
}
