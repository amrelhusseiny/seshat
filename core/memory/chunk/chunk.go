// Package chunk splits sanitized text into deterministic pieces for embedding
// and extraction.
//
// Determinism matters for cost: chunks are content-addressed by their hash, so
// the embedding cache can reuse a vector for a paragraph that did not change.
// Splitting on blank lines first keeps an edit to one paragraph from
// renumbering and re-embedding every other paragraph in a long memo.
package chunk

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode/utf8"
)

// DefaultMaxRunes is the target chunk size. It is comfortably inside the
// context of common embedding models and large enough that a memo is usually
// one or two chunks.
const DefaultMaxRunes = 1200

// DefaultOverlapRunes is the overlap used only when a single paragraph is
// longer than MaxRunes. Blank-line-separated paragraphs never overlap.
const DefaultOverlapRunes = 120

// Chunk is one piece of text with its position in the input.
type Chunk struct {
	Text  string
	Hash  string
	Start int
	End   int
}

// Options controls splitting. Zero values select the defaults.
type Options struct {
	MaxRunes     int
	OverlapRunes int
}

// Split returns the chunks of text in order. An empty or whitespace-only input
// returns no chunks.
func Split(text string, options Options) []Chunk {
	maxRunes := options.MaxRunes
	if maxRunes <= 0 {
		maxRunes = DefaultMaxRunes
	}
	overlap := options.OverlapRunes
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= maxRunes {
		overlap = maxRunes / 4
	}

	chunks := make([]Chunk, 0, 4)
	var pendingStart, pendingEnd int
	pendingRunes := 0
	hasPending := false

	flush := func() {
		if !hasPending {
			return
		}
		if c, ok := makeChunk(text, pendingStart, pendingEnd); ok {
			chunks = append(chunks, c)
		}
		hasPending = false
		pendingRunes = 0
	}

	for _, region := range splitRegions(text) {
		start, end, ok := trimBounds(text, region.start, region.end)
		if !ok {
			continue
		}
		length := utf8.RuneCountInString(text[start:end])
		if length > maxRunes {
			flush()
			chunks = append(chunks, splitLong(text, start, end, maxRunes, overlap)...)
			continue
		}
		// One separator between packed paragraphs; it is part of the input
		// span, so the chunk text stays a verbatim substring.
		if hasPending && pendingRunes+1+length > maxRunes {
			flush()
		}
		if !hasPending {
			pendingStart = start
			hasPending = true
			pendingRunes = length
		} else {
			pendingRunes += length
		}
		pendingEnd = end
	}
	flush()
	return chunks
}

type region struct {
	start int
	end   int
}

var separatorPattern = regexp.MustCompile(`\n[ \t\r]*\n`)

// splitRegions cuts text at blank lines. Regions are contiguous: the blank
// line stays at the start of the following region, so concatenating a span of
// regions reproduces the input exactly.
func splitRegions(text string) []region {
	separators := separatorPattern.FindAllStringIndex(text, -1)
	regions := make([]region, 0, len(separators)+1)
	start := 0
	for _, separator := range separators {
		regions = append(regions, region{start: start, end: separator[1]})
		start = separator[1]
	}
	regions = append(regions, region{start: start, end: len(text)})
	return regions
}

func splitLong(text string, start, end, maxRunes, overlap int) []Chunk {
	chunks := make([]Chunk, 0, 2)
	cursor := start
	for cursor < end {
		next := advanceRunes(text, cursor, end, maxRunes)
		if c, ok := makeChunk(text, cursor, next); ok {
			chunks = append(chunks, c)
		}
		if next >= end {
			break
		}
		back := advanceRunesBack(text, next, cursor, overlap)
		if back <= cursor {
			back = next
		}
		cursor = back
	}
	return chunks
}

// advanceRunes returns the byte offset reached after n runes, clamped to end.
func advanceRunes(text string, start, end, n int) int {
	cursor := start
	for count := 0; count < n && cursor < end; count++ {
		_, size := utf8.DecodeRuneInString(text[cursor:end])
		cursor += size
	}
	return cursor
}

// advanceRunesBack returns the byte offset reached after stepping back n
// runes from start, but never before floor.
func advanceRunesBack(text string, start, floor, n int) int {
	cursor := start
	for count := 0; count < n && cursor > floor; count++ {
		_, size := utf8.DecodeLastRuneInString(text[floor:cursor])
		cursor -= size
	}
	return cursor
}

func makeChunk(text string, start, end int) (Chunk, bool) {
	start, end, ok := trimBounds(text, start, end)
	if !ok {
		return Chunk{}, false
	}
	body := text[start:end]
	if strings.TrimSpace(body) == "" {
		return Chunk{}, false
	}
	return Chunk{Text: body, Hash: Hash(body), Start: start, End: end}, true
}

// trimBounds narrows a span to its first and last non-space rune.
func trimBounds(text string, start, end int) (int, int, bool) {
	start = clamp(start, 0, len(text))
	end = clamp(end, start, len(text))
	for start < end {
		r, size := utf8.DecodeRuneInString(text[start:end])
		if !isSpace(r) {
			break
		}
		start += size
	}
	for end > start {
		r, size := utf8.DecodeLastRuneInString(text[start:end])
		if !isSpace(r) {
			break
		}
		end -= size
	}
	return start, end, start < end
}

func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f' || r == '\u00a0'
}

func clamp(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

// Hash is the content address of one chunk.
func Hash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
