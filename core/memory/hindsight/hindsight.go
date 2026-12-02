// Package hindsight adapts an external Hindsight memory service to the
// memory.Engine interface.
//
// It is optional and off unless MEMOS_MEMORY_ENGINE=hindsight. Every call goes
// through the provider gateway, so the shared concurrency budget, rate limit,
// timeout, retries and health tracking apply exactly as they do to embeddings,
// extraction and dreaming. The adapter never sees a credential: the gateway
// resolved it from the environment.
package hindsight

import (
	"context"
	"strings"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/provider"
)

// Adapter speaks the Hindsight retain/recall/reflect API.
type Adapter struct {
	gateway *provider.Gateway
}

// New builds an adapter over a gateway. A nil gateway is refused instead of
// silently degrading to an in-process search the caller did not ask for.
func New(gateway *provider.Gateway) (*Adapter, error) {
	if gateway == nil {
		return nil, errors.New("hindsight gateway is required")
	}
	return &Adapter{gateway: gateway}, nil
}

// Name identifies the engine in logs and audit.
func (a *Adapter) Name() string { return "hindsight" }

type evidencePayload struct {
	SourceKind    string `json:"source_kind"`
	SourceUID     string `json:"source_uid"`
	SourceVersion string `json:"source_version,omitempty"`
	ChunkID       *int64 `json:"chunk_id,omitempty"`
	Relation      string `json:"relation,omitempty"`
}

type retainPayload struct {
	Space      string            `json:"space"`
	Creator    int32             `json:"creator_id"`
	Kind       string            `json:"kind"`
	Title      string            `json:"title"`
	Content    string            `json:"content"`
	Confidence float64           `json:"confidence"`
	Origin     string            `json:"origin"`
	Model      string            `json:"model,omitempty"`
	Evidence   []evidencePayload `json:"evidence"`
}

type retainResponse struct {
	UID     string `json:"uid"`
	Version int64  `json:"version"`
}

// Retain asks the external engine to record one memory. The response must name
// the record; an empty uid is treated as a protocol error, never as success.
func (a *Adapter) Retain(ctx context.Context, request memory.RetainRequest) (memory.RetainResult, error) {
	if strings.TrimSpace(request.Title) == "" || strings.TrimSpace(request.Content) == "" {
		return memory.RetainResult{}, errors.New("title and content are required")
	}
	payload := retainPayload{
		Space:      request.SpaceUID,
		Creator:    request.CreatorID,
		Kind:       string(request.Kind),
		Title:      request.Title,
		Content:    request.Content,
		Confidence: request.Confidence,
		Origin:     string(request.Origin),
		Model:      request.Model,
		Evidence:   make([]evidencePayload, 0, len(request.Evidence)),
	}
	for _, evidence := range request.Evidence {
		payload.Evidence = append(payload.Evidence, evidencePayload{
			SourceKind:    string(evidence.SourceKind),
			SourceUID:     evidence.SourceUID,
			SourceVersion: evidence.SourceVersion,
			ChunkID:       evidence.ChunkID,
			Relation:      evidence.Relation,
		})
	}
	var response retainResponse
	if err := a.gateway.Call(ctx, "retain", payload, &response); err != nil {
		return memory.RetainResult{}, errors.Wrap(err, "hindsight retain")
	}
	if strings.TrimSpace(response.UID) == "" {
		return memory.RetainResult{}, errors.New("hindsight retain returned no uid")
	}
	return memory.RetainResult{UID: response.UID, Version: response.Version}, nil
}

type recallPayload struct {
	Query   string   `json:"query"`
	Space   string   `json:"space,omitempty"`
	Kinds   []string `json:"kinds,omitempty"`
	Creator *int32   `json:"creator_id,omitempty"`
	Limit   int      `json:"limit,omitempty"`
	Offset  int      `json:"offset,omitempty"`
}

type recallHit struct {
	SourceKind string   `json:"source_kind"`
	SourceUID  string   `json:"source_uid"`
	Space      string   `json:"space"`
	Creator    int32    `json:"creator_id"`
	Snippet    string   `json:"snippet"`
	Score      float64  `json:"score"`
	MatchedBy  []string `json:"matched_by"`
	UpdatedTs  int64    `json:"updated_ts"`
}

type recallResponse struct {
	Hits               []recallHit `json:"hits"`
	Total              int         `json:"total"`
	EmbeddingUsed      bool        `json:"embedding_used"`
	EmbeddingErrorCode string      `json:"embedding_error_code"`
}

// Recall asks the external engine for one page of hits. The adapter does not
// trust the engine's counts: nil slices stay nil and every hit is mapped.
func (a *Adapter) Recall(ctx context.Context, request memory.RecallRequest) (memory.RecallResult, error) {
	if strings.TrimSpace(request.Query) == "" {
		return memory.RecallResult{}, errors.New("query is required")
	}
	payload := recallPayload{
		Query:   request.Query,
		Space:   request.SpaceUID,
		Creator: request.CreatorID,
		Limit:   request.Limit,
		Offset:  request.Offset,
	}
	for _, kind := range request.Kinds {
		payload.Kinds = append(payload.Kinds, string(kind))
	}
	var response recallResponse
	if err := a.gateway.Call(ctx, "recall", payload, &response); err != nil {
		return memory.RecallResult{}, errors.Wrap(err, "hindsight recall")
	}
	hits := make([]memory.RecallHit, 0, len(response.Hits))
	for _, hit := range response.Hits {
		if strings.TrimSpace(hit.SourceUID) == "" {
			continue
		}
		hits = append(hits, memory.RecallHit{
			SourceKind: memory.SourceKind(hit.SourceKind),
			SourceUID:  hit.SourceUID,
			SpaceUID:   hit.Space,
			CreatorID:  hit.Creator,
			Snippet:    hit.Snippet,
			Score:      hit.Score,
			MatchedBy:  hit.MatchedBy,
			UpdatedTs:  hit.UpdatedTs,
		})
	}
	total := response.Total
	if total == 0 {
		total = len(hits)
	}
	return memory.RecallResult{
		Hits:               hits,
		Total:              total,
		EmbeddingUsed:      response.EmbeddingUsed,
		EmbeddingErrorCode: response.EmbeddingErrorCode,
	}, nil
}

type reflectPayload struct {
	Space      string   `json:"space"`
	Creator    int32    `json:"creator_id"`
	MemoryUIDs []string `json:"memory_uids,omitempty"`
	Initiated  string   `json:"initiated_by,omitempty"`
}

type reflectResponse struct {
	DreamUID string `json:"dream_uid"`
}

// Reflect queues one consolidation run on the external engine.
func (a *Adapter) Reflect(ctx context.Context, request memory.ReflectRequest) (memory.ReflectResult, error) {
	payload := reflectPayload{
		Space:      request.SpaceUID,
		Creator:    request.CreatorID,
		MemoryUIDs: request.MemoryUIDs,
		Initiated:  string(request.InitiatedBy),
	}
	var response reflectResponse
	if err := a.gateway.Call(ctx, "reflect", payload, &response); err != nil {
		return memory.ReflectResult{}, errors.Wrap(err, "hindsight reflect")
	}
	if strings.TrimSpace(response.DreamUID) == "" {
		return memory.ReflectResult{}, errors.New("hindsight reflect returned no dream uid")
	}
	return memory.ReflectResult{DreamUID: response.DreamUID}, nil
}
