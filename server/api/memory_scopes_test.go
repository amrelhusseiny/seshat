package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/internal/requestctx"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

// tokenUserCtx authenticates as a personal access token with explicit
// capabilities, which is what the auth middleware builds.
func tokenUserCtx(ctx context.Context, user *store.User, scopes, spaces []string) context.Context {
	return auth.ApplyToContext(ctx, &auth.AuthResult{
		User:      user,
		IsPAT:     true,
		PATScopes: scopes,
		PATSpaces: spaces,
	})
}

func TestTokenScopesGateMemoryAccess(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	member := createTaskTestUser(ctx, t, service, "scope-member")

	// A token without memory scopes cannot read memory at all, even though the
	// same person can through a session.
	readless := tokenUserCtx(ctx, member, nil, nil)
	_, err := service.ListMemories(readless, &apipb.ListMemoriesRequest{})
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = service.GetMemoryOverview(readless, &apipb.GetMemoryOverviewRequest{})
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = service.RunDream(readless, &apipb.RunDreamRequest{})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	readToken := tokenUserCtx(ctx, member, []string{auth.MemoryScopeRead}, nil)
	_, err = service.ListMemories(readToken, &apipb.ListMemoriesRequest{})
	require.NoError(t, err)
	_, err = service.CreateMemory(readToken, &apipb.CreateMemoryRequest{
		Memory: &apipb.Memory{Title: "x", Content: "y"},
	})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	writeToken := tokenUserCtx(ctx, member, []string{auth.MemoryScopeWrite}, nil)
	created, err := service.CreateMemory(writeToken, &apipb.CreateMemoryRequest{
		Memory: &apipb.Memory{
			Kind:    apipb.MemoryKind_MEMORY_KIND_NOTE,
			Title:   "Wrote it",
			Content: "A token with memory:write can write.",
			Space:   memory.DefaultSpaceUID,
		},
	})
	require.NoError(t, err)
	_, err = service.ListMemories(writeToken, &apipb.ListMemoriesRequest{})
	require.Equal(t, codes.PermissionDenied, status.Code(err), "write does not imply read")

	// Reading dream output is its own scope.
	_, err = service.ListDreams(readToken, &apipb.ListDreamsRequest{})
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = service.ListDreams(tokenUserCtx(ctx, member, []string{auth.DreamScopeRead}, nil), &apipb.ListDreamsRequest{})
	require.NoError(t, err)

	// Approving a dream changes memory; executing a dream does not approve it.
	_, err = service.ReviewDreamProposal(tokenUserCtx(ctx, member, []string{auth.DreamScopeExecute}, nil),
		&apipb.ReviewDreamProposalRequest{Uid: "missing", Approve: true})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	_ = created
}

func TestTokenSpaceRestriction(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	member := createTaskTestUser(ctx, t, service, "space-token-member")
	_, err := service.CreateMemorySpace(userCtx(ctx, member.ID), &apipb.CreateMemorySpaceRequest{
		MemorySpace: &apipb.MemorySpace{Uid: "finance", Title: "Finance"},
	})
	require.NoError(t, err)

	private, err := service.CreateMemory(userCtx(ctx, member.ID), &apipb.CreateMemoryRequest{
		Memory: &apipb.Memory{
			Kind: apipb.MemoryKind_MEMORY_KIND_NOTE, Title: "Personal", Content: "Personal note.",
			Space: memory.DefaultSpaceUID,
		},
	})
	require.NoError(t, err)
	finance, err := service.CreateMemory(userCtx(ctx, member.ID), &apipb.CreateMemoryRequest{
		Memory: &apipb.Memory{
			Kind: apipb.MemoryKind_MEMORY_KIND_NOTE, Title: "Salary", Content: "A finance note.",
			Space: "finance",
		},
	})
	require.NoError(t, err)

	financeToken := tokenUserCtx(ctx, member, []string{auth.MemoryScopeRead, auth.MemoryScopeWrite}, []string{"finance"})

	// A single-space token defaults to its space rather than widening.
	list, err := service.ListMemories(financeToken, &apipb.ListMemoriesRequest{})
	require.NoError(t, err)
	require.Len(t, list.Memories, 1)
	require.Equal(t, "finance", list.Memories[0].Space)
	require.Equal(t, finance.Memory.Uid, list.Memories[0].Uid)

	_, err = service.ListMemories(financeToken, &apipb.ListMemoriesRequest{Space: memory.DefaultSpaceUID})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	_, err = service.GetMemory(financeToken, &apipb.GetMemoryRequest{Uid: private.Memory.Uid})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	_, err = service.CreateMemory(financeToken, &apipb.CreateMemoryRequest{
		Memory: &apipb.Memory{
			Kind: apipb.MemoryKind_MEMORY_KIND_NOTE, Title: "Personal", Content: "Leak.",
			Space: memory.DefaultSpaceUID,
		},
	})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	_, err = service.UpdateMemory(financeToken, &apipb.UpdateMemoryRequest{
		Memory: &apipb.Memory{Uid: private.Memory.Uid, Content: "Changed."}, UpdateMask: "content",
	})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	_, err = service.CreateMemorySpace(financeToken, &apipb.CreateMemorySpaceRequest{
		MemorySpace: &apipb.MemorySpace{Uid: "wider", Title: "Wider"},
	})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	spaces, err := service.ListMemorySpaces(financeToken, &apipb.ListMemorySpacesRequest{})
	require.NoError(t, err)
	require.Len(t, spaces.MemorySpaces, 1)
	require.Equal(t, "finance", spaces.MemorySpaces[0].Uid)

	// A token limited to several spaces must name one per request.
	multiToken := tokenUserCtx(ctx, member, []string{auth.MemoryScopeRead}, []string{"finance", memory.DefaultSpaceUID})
	_, err = service.ListMemories(multiToken, &apipb.ListMemoriesRequest{})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = service.ListMemories(multiToken, &apipb.ListMemoriesRequest{Space: memory.DefaultSpaceUID})
	require.NoError(t, err)
}

func TestMCPCallsAreAuditedAsMCP(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := requestctx.WithMCP(context.Background())
	member := createTaskTestUser(ctx, t, service, "mcp-audit-member")

	created, err := service.CreateMemory(tokenUserCtx(ctx, member, []string{auth.MemoryScopeWrite}, nil),
		&apipb.CreateMemoryRequest{
			Memory: &apipb.Memory{
				Kind: apipb.MemoryKind_MEMORY_KIND_NOTE, Title: "From an agent",
				Content: "Written over MCP.", Space: memory.DefaultSpaceUID,
			},
		})
	require.NoError(t, err)
	require.NotEmpty(t, created.Memory.Uid)

	events, err := service.ListMemoryAuditEvents(userCtx(context.Background(), member.ID),
		&apipb.ListMemoryAuditEventsRequest{})
	require.NoError(t, err)
	found := false
	for _, event := range events.AuditEvents {
		if event.Action == "memory.created" && event.TargetId == created.Memory.Uid {
			found = true
			require.Equal(t, memory.InterfaceMCP, event.Interface)
		}
	}
	require.True(t, found, "the MCP write was not audited")
}

func TestPersonalAccessTokenScopesAreStoredAndValidated(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	member := createTaskTestUser(ctx, t, service, "pat-scope-member")

	created, err := service.CreatePersonalAccessToken(userCtx(ctx, member.ID), &apipb.CreatePersonalAccessTokenRequest{
		Parent:       BuildUserName(member.Username),
		Description:  "scoped agent",
		Scopes:       []string{auth.MemoryScopeRead, auth.DreamScopeRead},
		MemorySpaces: []string{"finance"},
	})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{auth.MemoryScopeRead, auth.DreamScopeRead}, created.PersonalAccessToken.Scopes)
	require.Equal(t, []string{"finance"}, created.PersonalAccessToken.MemorySpaces)

	listed, err := service.ListPersonalAccessTokens(userCtx(ctx, member.ID), &apipb.ListPersonalAccessTokensRequest{
		Parent: BuildUserName(member.Username),
	})
	require.NoError(t, err)
	require.Len(t, listed.PersonalAccessTokens, 1)
	require.ElementsMatch(t, []string{auth.MemoryScopeRead, auth.DreamScopeRead}, listed.PersonalAccessTokens[0].Scopes)

	_, err = service.CreatePersonalAccessToken(userCtx(ctx, member.ID), &apipb.CreatePersonalAccessTokenRequest{
		Parent: BuildUserName(member.Username),
		Scopes: []string{"memory:everything"},
	})
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	// A token must not mint a wider token.
	_, err = service.CreatePersonalAccessToken(
		tokenUserCtx(ctx, member, []string{auth.MemoryScopeRead}, nil),
		&apipb.CreatePersonalAccessTokenRequest{
			Parent: BuildUserName(member.Username),
			Scopes: []string{auth.DreamScopeApprove},
		})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	// Creating and revoking a memory-capable token is audited, without the
	// secret or its hash.
	_, err = service.DeletePersonalAccessToken(userCtx(ctx, member.ID), &apipb.DeletePersonalAccessTokenRequest{
		Name: created.PersonalAccessToken.Name,
	})
	require.NoError(t, err)

	events, err := service.ListMemoryAuditEvents(userCtx(ctx, member.ID), &apipb.ListMemoryAuditEventsRequest{})
	require.NoError(t, err)
	actions := map[string]bool{}
	for _, event := range events.AuditEvents {
		if event.TargetKind == "token" {
			actions[event.Action] = true
			require.NotContains(t, event.Detail, created.Token)
		}
	}
	require.True(t, actions["token.created"], "token creation was not audited")
	require.True(t, actions["token.revoked"], "token revocation was not audited")
}
