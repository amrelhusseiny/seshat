package auth

import (
	"slices"
	"strings"

	"github.com/pkg/errors"
)

// Memory capability scopes. A personal access token grants memory access only
// through these; no scope means no memory access. The names are stable because
// they are stored on the token and shown to the person who creates it.
const (
	// MemoryScopeRead reads sources, memories, observations, conflicts and the
	// timeline.
	MemoryScopeRead = "memory:read"
	// MemoryScopeWrite creates, edits, reviews and removes memories, and changes
	// source controls.
	MemoryScopeWrite = "memory:write"
	// MemoryScopeReflect reads and writes the cognition layer: observations,
	// mental models and conflicts.
	MemoryScopeReflect = "memory:reflect"
	// DreamScopeRead reads consolidation runs and their proposals.
	DreamScopeRead = "dream:read"
	// DreamScopeExecute queues a consolidation run.
	DreamScopeExecute = "dream:execute"
	// DreamScopeApprove applies or rejects a proposal, and resolves a conflict.
	DreamScopeApprove = "dream:approve"
)

// MemoryScopes lists every scope a token may carry, in the order the UI shows
// them.
var MemoryScopes = []string{
	MemoryScopeRead,
	MemoryScopeWrite,
	MemoryScopeReflect,
	DreamScopeRead,
	DreamScopeExecute,
	DreamScopeApprove,
}

// ValidateMemoryScopes rejects an unknown scope and duplicates. A typo must fail
// loudly instead of producing a token that silently cannot do what was asked.
func ValidateMemoryScopes(scopes []string) ([]string, error) {
	validated := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		scope = strings.TrimSpace(scope)
		if scope == "" {
			continue
		}
		if !slices.Contains(MemoryScopes, scope) {
			return nil, errors.Errorf("unknown memory scope %q", scope)
		}
		if slices.Contains(validated, scope) {
			continue
		}
		validated = append(validated, scope)
	}
	return validated, nil
}

// HasScope reports whether a token carries a scope. A session is not a token
// and never calls this: callers ask for the token's scopes explicitly.
func HasScope(scopes []string, scope string) bool {
	return slices.Contains(scopes, scope)
}

// AllowsAnyScope reports whether the token carries at least one of the scopes.
// It lets an endpoint accept two capabilities, such as reading the cognition
// layer with either memory:read or memory:reflect.
func AllowsAnyScope(scopes []string, wanted ...string) bool {
	for _, scope := range wanted {
		if slices.Contains(scopes, scope) {
			return true
		}
	}
	return false
}
