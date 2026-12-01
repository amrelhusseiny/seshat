package api

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/internal/requestctx"
	"github.com/usememos/memos/server/auth"
)

// memoryInterface names the surface a memory audit event came through. A
// session and the REST API are both "api"; an MCP tool call is "mcp", because
// the audit has to answer which door a change came through.
func (s *APIService) memoryInterface(ctx context.Context) string {
	if requestctx.IsMCP(ctx) {
		return memory.InterfaceMCP
	}
	return memory.InterfaceAPI
}

// requireMemoryScope enforces the capability scopes of a personal access token.
// A signed-in person is not a token and keeps the full access their account
// already has; a token must carry at least one of the named scopes.
func (s *APIService) requireMemoryScope(ctx context.Context, scopes ...string) error {
	tokenScopes, isToken := auth.GetPATScopes(ctx)
	if !isToken {
		return nil
	}
	if auth.AllowsAnyScope(tokenScopes, scopes...) {
		return nil
	}
	return status.Errorf(codes.PermissionDenied,
		"this token does not grant the %s scope", strings.Join(scopes, " or "))
}

// tokenMemorySpaces returns the spaces a personal access token is limited to.
// The second value is false for a session, which is not space-limited by a
// token.
func (s *APIService) tokenMemorySpaces(ctx context.Context) ([]string, bool) {
	return auth.GetPATSpaces(ctx)
}

// resolveTokenSpace narrows a requested space to what the token may touch.
//
// A token limited to one space does not have to name it. A token limited to
// several must name one per request, because silently mixing spaces is exactly
// the scope widening a token must not allow.
func (s *APIService) resolveTokenSpace(ctx context.Context, requested string) (string, error) {
	allowed, isToken := s.tokenMemorySpaces(ctx)
	if !isToken || len(allowed) == 0 {
		return requested, nil
	}
	requested = strings.TrimSpace(requested)
	if requested == "" {
		if len(allowed) == 1 {
			return allowed[0], nil
		}
		return "", status.Errorf(codes.InvalidArgument,
			"this token is limited to %d memory spaces; name one in the request", len(allowed))
	}
	if !slices.Contains(allowed, requested) {
		return "", status.Errorf(codes.PermissionDenied, "this token cannot access memory space %q", requested)
	}
	return requested, nil
}

// requireTokenSpace checks one concrete space, for endpoints that load an
// object by uid rather than taking a space parameter.
func (s *APIService) requireTokenSpace(ctx context.Context, spaceUID string) error {
	allowed, isToken := s.tokenMemorySpaces(ctx)
	if !isToken || len(allowed) == 0 {
		return nil
	}
	if !slices.Contains(allowed, spaceUID) {
		return status.Errorf(codes.PermissionDenied, "this token cannot access memory space %q", spaceUID)
	}
	return nil
}

// requireNoTokenSpaceLimit rejects an operation a space-limited token must not
// perform, such as creating a new space it was never granted.
func (s *APIService) requireNoTokenSpaceLimit(ctx context.Context, action string) error {
	allowed, isToken := s.tokenMemorySpaces(ctx)
	if isToken && len(allowed) > 0 {
		return status.Errorf(codes.PermissionDenied,
			"a space-limited token cannot %s", action)
	}
	return nil
}

// recordTokenAudit appends a token lifecycle event to the memory audit log when
// the subsystem is enabled. It is best effort: managing a token must not fail
// because memory.db is unavailable, but a token that can reach memory must leave
// a trace.
func (s *APIService) recordTokenAudit(ctx context.Context, actorID, action, tokenID string, detail map[string]any) {
	if s.Memory == nil {
		return
	}
	if _, err := s.Memory.AppendAudit(ctx, memory.AuditEntry{
		ActorKind:  memory.ActorUser,
		ActorID:    actorID,
		Interface:  s.memoryInterface(ctx),
		Action:     action,
		TargetKind: "token",
		TargetID:   tokenID,
		Detail:     detail,
	}); err != nil {
		slog.Warn("failed to record token audit event", "error", err, "action", action)
	}
}

// tokenAuditDetail records what a token was granted, never the token itself.
func tokenAuditDetail(scopes, spaces []string, expiresAt *timestamppb.Timestamp) map[string]any {
	detail := map[string]any{"scopes": scopes, "memorySpaces": spaces}
	if expiresAt != nil {
		detail["expiresAt"] = expiresAt.AsTime().UTC().Format(time.RFC3339)
	}
	return detail
}
