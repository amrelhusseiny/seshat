package chunk

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSplitIsDeterministic(t *testing.T) {
	t.Parallel()
	text := "# Notes\n\nFirst paragraph about the firewall rule.\n\nSecond paragraph with an IP 10.81.18.5."
	first := Split(text, Options{})
	second := Split(text, Options{})
	if len(first) != len(second) {
		t.Fatalf("chunk count differs: %d then %d", len(first), len(second))
	}
	for index := range first {
		if first[index] != second[index] {
			t.Fatalf("chunk %d differs: %+v then %+v", index, first[index], second[index])
		}
	}
}

func TestSplitKeepsUnchangedParagraphsStable(t *testing.T) {
	t.Parallel()
	base := "Alpha paragraph.\n\nBeta paragraph.\n\nGamma paragraph."
	options := Options{MaxRunes: 25}
	before := Split(base, options)
	after := Split("Alpha paragraph.\n\nBeta paragraph edited.\n\nGamma paragraph.", options)
	if len(before) != 3 || len(after) != 3 {
		t.Fatalf("expected three chunks each, got %d and %d", len(before), len(after))
	}
	if before[0].Text != after[0].Text || before[0].Hash != after[0].Hash {
		t.Fatalf("first chunk changed: %+v vs %+v", before[0], after[0])
	}
	if before[1].Hash == after[1].Hash {
		t.Fatal("edited chunk kept its hash")
	}
	if before[2].Text != after[2].Text || before[2].Hash != after[2].Hash {
		t.Fatalf("last chunk changed: %+v vs %+v", before[2], after[2])
	}
}

func TestSplitLongParagraphRespectsLimit(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("word ", 400)
	chunks := Split(text, Options{MaxRunes: 120, OverlapRunes: 20})
	if len(chunks) < 2 {
		t.Fatalf("long paragraph produced %d chunks", len(chunks))
	}
	var joined strings.Builder
	for _, piece := range chunks {
		if count := utf8.RuneCountInString(piece.Text); count > 120 {
			t.Fatalf("chunk has %d runes, over the limit: %q", count, piece.Text)
		}
		joined.WriteString(piece.Text)
		joined.WriteString(" ")
	}
	if !strings.Contains(strings.Join(strings.Fields(joined.String()), " "), "word word word") {
		t.Fatal("long paragraph text was not preserved")
	}
}

func TestSplitOffsetsPointAtTheChunk(t *testing.T) {
	t.Parallel()
	text := "one\n\ntwo\n\nthree"
	for _, piece := range Split(text, Options{}) {
		if text[piece.Start:piece.End] != piece.Text {
			t.Fatalf("offsets %d:%d do not select %q (got %q)", piece.Start, piece.End, piece.Text, text[piece.Start:piece.End])
		}
		if piece.Hash != Hash(piece.Text) {
			t.Fatalf("hash of %q is wrong", piece.Text)
		}
	}
}

func TestSplitEmptyInput(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"", "   ", "\n\n\t"} {
		if chunks := Split(input, Options{}); len(chunks) != 0 {
			t.Fatalf("Split(%q) = %+v, want none", input, chunks)
		}
	}
}

func TestSplitPacksSmallParagraphs(t *testing.T) {
	t.Parallel()
	text := "a\n\nb\n\nc"
	chunks := Split(text, Options{MaxRunes: 5})
	if len(chunks) != 1 {
		t.Fatalf("expected one packed chunk, got %+v", chunks)
	}
}
