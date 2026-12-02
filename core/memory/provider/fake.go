package provider

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strings"
)

// fakeTransport is deterministic and in-process. It exists so tests and the
// demo can exercise the whole pipeline without a network or a credential.
type fakeTransport struct {
	model      string
	dimensions int
}

func newFakeTransport(settings Settings) *fakeTransport {
	dimensions := settings.Dimensions
	if dimensions <= 0 {
		dimensions = 32
	}
	return &fakeTransport{model: settings.Model, dimensions: dimensions}
}

func (t *fakeTransport) embed(_ context.Context, texts []string) ([][]float32, int, error) {
	vectors := make([][]float32, len(texts))
	units := 0
	for index, text := range texts {
		vectors[index] = t.vector(text)
		units += len(text) / 4
	}
	return vectors, units, nil
}

// vector derives a stable unit-length vector from the text. Identical text gets
// an identical vector, so cache tests are meaningful, and different text gets a
// different direction, so similarity is not degenerate.
func (t *fakeTransport) vector(text string) []float32 {
	vector := make([]float32, t.dimensions)
	seed := sha256.Sum256([]byte(text))
	counter := 0
	for offset := 0; offset < len(vector); offset += 8 {
		block := sha256.Sum256(append(seed[:], byte(counter)))
		counter++
		for index := 0; index < 8 && offset+index < len(vector); index++ {
			value := binary.LittleEndian.Uint32(block[index*4 : index*4+4])
			vector[offset+index] = float32(int32(value)) / float32(1<<31)
		}
	}
	var norm float32
	for _, value := range vector {
		norm += value * value
	}
	if norm > 0 {
		scale := 1 / sqrt32(norm)
		for index := range vector {
			vector[index] *= scale
		}
	}
	return vector
}

func (t *fakeTransport) call(_ context.Context, operation string, _, _ any) error {
	return newError(CodeInvalidRequest, "the fake provider does not implement "+operation+" calls", nil)
}

func (t *fakeTransport) complete(_ context.Context, request CompletionRequest) (CompletionResult, error) {
	// The fake answer is a JSON object naming the model and the prompt's
	// content hash, which is enough for tests to assert plumbing without
	// pretending to understand the prompt.
	sum := sha256.Sum256([]byte(request.Prompt))
	return CompletionResult{
		Text:        `{"model":"` + t.model + `","prompt_hash":"` + hex.EncodeToString(sum[:8]) + `"}`,
		InputUnits:  len(request.Prompt) / 4,
		OutputUnits: 16,
	}, nil
}

func sqrt32(value float32) float32 {
	if value <= 0 {
		return 1
	}
	x := value
	for range 12 {
		x = (x + value/x) / 2
	}
	return x
}

// HashText is the content address used for embedding cache keys. It is public
// so callers can build the same key without reaching into the provider.
func HashText(text string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(text)))
	return hex.EncodeToString(sum[:])
}
