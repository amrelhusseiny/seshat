// Package engine implements the built-in memory engine on top of memory.db.
//
// It is deliberately small: retention is a normal memory creation, recall is the
// hybrid searcher, and reflection is a queued dream. Keeping those paths here
// means an optional external engine can replace them without changing the API.
package engine

import (
	"context"
	"log/slog"
	"strings"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/retrieval"
)

// Core is the built-in engine.
type Core struct {
	db *memory.Database
}

// New builds the built-in engine. A nil database is refused: an engine without
// storage cannot honour provenance.
func New(db *memory.Database) (*Core, error) {
	if db == nil {
		return nil, errors.New("memory database is required")
	}
	return &Core{db: db}, nil
}

// Name identifies the engine in logs and audit.
func (e *Core) Name() string { return "core" }

// Retain records one derived memory through the normal creation path, so its
// version, provenance and audit entry are written exactly as a manual memory.
func (e *Core) Retain(ctx context.Context, request memory.RetainRequest) (memory.RetainResult, error) {
	if strings.TrimSpace(request.Title) == "" || strings.TrimSpace(request.Content) == "" {
		return memory.RetainResult{}, errors.New("title and content are required")
	}
	detail, err := e.db.CreateMemory(ctx, memory.CreateMemoryInput{
		SpaceUID:   request.SpaceUID,
		CreatorID:  request.CreatorID,
		Kind:       request.Kind,
		Title:      request.Title,
		Content:    request.Content,
		Confidence: request.Confidence,
		Origin:     request.Origin,
		Model:      request.Model,
		Evidence:   request.Evidence,
		Actor:      request.Actor,
	})
	if err != nil {
		return memory.RetainResult{}, err
	}
	return memory.RetainResult{UID: detail.Memory.UID, Version: detail.Memory.Version}, nil
}

// Recall answers from memory.db's hybrid search. A missing or broken embedding
// provider removes only the vector signal; the query still answers.
func (e *Core) Recall(ctx context.Context, request memory.RecallRequest) (memory.RecallResult, error) {
	if strings.TrimSpace(request.Query) == "" {
		return memory.RecallResult{}, errors.New("query is required")
	}
	gateway, err := e.db.BuildGateway(ctx, memory.ProviderKindEmbedding)
	if err != nil {
		slog.Warn("memory recall could not build the embedding gateway", slog.String("error", err.Error()))
		gateway = nil
	}
	result, err := retrieval.New(e.db, gateway).Search(ctx, retrieval.Request{
		Query:     request.Query,
		Kinds:     request.Kinds,
		SpaceUID:  request.SpaceUID,
		CreatorID: request.CreatorID,
		Limit:     request.Limit,
		Offset:    request.Offset,
	})
	if err != nil {
		return memory.RecallResult{}, err
	}
	hits := make([]memory.RecallHit, 0, len(result.Hits))
	for _, hit := range result.Hits {
		hits = append(hits, memory.RecallHit{
			SourceKind: hit.SourceKind,
			SourceUID:  hit.SourceUID,
			SpaceUID:   hit.SpaceUID,
			CreatorID:  hit.CreatorID,
			Snippet:    hit.Snippet,
			Score:      hit.Score,
			MatchedBy:  hit.MatchedBy,
			UpdatedTs:  hit.UpdatedTs,
		})
	}
	return memory.RecallResult{
		Hits:               hits,
		Total:              result.Total,
		EmbeddingUsed:      result.EmbeddingUsed,
		EmbeddingErrorCode: result.EmbeddingErrorCode,
	}, nil
}

// Reflect queues a dream. The worker does the provider work; this call only
// records the durable request and its audit entry.
func (e *Core) Reflect(ctx context.Context, request memory.ReflectRequest) (memory.ReflectResult, error) {
	initiated := request.InitiatedBy
	if initiated == "" {
		initiated = memory.DreamInitiatedManually
	}
	if len(request.MemoryUIDs) > 0 && initiated == memory.DreamInitiatedManually {
		initiated = memory.DreamInitiatedScoped
	}
	dream, err := e.db.CreateDream(ctx, memory.RunDreamInput{
		SpaceUID:    request.SpaceUID,
		CreatorID:   request.CreatorID,
		MemoryUIDs:  request.MemoryUIDs,
		InitiatedBy: initiated,
		Actor:       request.Actor,
	})
	if err != nil {
		return memory.ReflectResult{}, err
	}
	return memory.ReflectResult{DreamUID: dream.UID}, nil
}
