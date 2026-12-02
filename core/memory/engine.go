package memory

import "context"

// Engine is the boundary between the application and whatever computes memory.
//
// The built-in engine reads and writes memory.db directly. An optional external
// engine can implement the same three operations behind the same interface, so
// choosing one never changes the API, the audit trail or the canonical sources.
// The names follow the retain/recall/reflect vocabulary of memory engines:
//
//   - Retain records something worth remembering.
//   - Recall answers a query from the sources and memories of a space.
//   - Reflect looks for patterns and proposes consolidation.
//
// Every implementation must honour the same rules as the built-in one: it never
// touches a memo, it only sees sanitized text, and it records its work through
// the memory database so provenance and audit stay complete.
type Engine interface {
	// Name identifies the engine in logs and audit. It is stable.
	Name() string

	// Retain creates one derived memory and returns its uid and version.
	Retain(ctx context.Context, request RetainRequest) (RetainResult, error)

	// Recall returns one page of fused hits. It must still answer from exact
	// and full-text matches when no vector provider is available.
	Recall(ctx context.Context, request RecallRequest) (RecallResult, error)

	// Reflect queues one consolidation run and returns its uid.
	Reflect(ctx context.Context, request ReflectRequest) (ReflectResult, error)
}

// RetainRequest is one memory to record. Provenance is mandatory: an engine
// that cannot cite evidence must refuse the request rather than invent it.
type RetainRequest struct {
	SpaceUID   string
	CreatorID  int32
	Kind       MemoryKind
	Title      string
	Content    string
	Confidence float64
	Origin     MemoryOrigin
	Model      string
	Evidence   []EvidenceRef
	Actor      AuditEntry
}

// RetainResult names the record the engine wrote.
type RetainResult struct {
	UID     string
	Version int64
}

// RecallRequest selects one page of memory.
type RecallRequest struct {
	Query     string
	SpaceUID  string
	Kinds     []SourceKind
	CreatorID *int32
	Limit     int
	Offset    int
}

// RecallHit is one source chunk that matched, with the signals that found it.
type RecallHit struct {
	SourceKind SourceKind
	SourceUID  string
	SpaceUID   string
	CreatorID  int32
	Snippet    string
	Score      float64
	MatchedBy  []string
	UpdatedTs  int64
}

// RecallResult is one page of hits plus how it was answered.
type RecallResult struct {
	Hits               []RecallHit
	Total              int
	EmbeddingUsed      bool
	EmbeddingErrorCode string
}

// ReflectRequest queues a consolidation run. Empty MemoryUIDs means the whole
// space; naming them scopes the run.
type ReflectRequest struct {
	SpaceUID    string
	CreatorID   int32
	MemoryUIDs  []string
	InitiatedBy DreamInitiation
	Actor       AuditEntry
}

// ReflectResult names the queued run.
type ReflectResult struct {
	DreamUID string
}
