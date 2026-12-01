package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/chunk"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

func TestDreamsRequireAuthentication(t *testing.T) {
	service := newMemoryTestService(t)
	_, err := service.RunDream(context.Background(), &apipb.RunDreamRequest{})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	_, err = service.ListDreams(context.Background(), &apipb.ListDreamsRequest{})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestRunDreamQueuesAndStaysScopedToTheCaller(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	member := createTaskTestUser(ctx, t, service, "dream-member")
	other := createTaskTestUser(ctx, t, service, "dream-other")

	dream, err := service.RunDream(userCtx(ctx, member.ID), &apipb.RunDreamRequest{})
	require.NoError(t, err)
	require.Equal(t, apipb.DreamState_DREAM_STATE_QUEUED, dream.State)
	require.Equal(t, memory.DefaultSpaceUID, dream.Space)
	require.Equal(t, apipb.DreamInitiation_DREAM_INITIATION_MANUAL, dream.InitiatedBy)

	list, err := service.ListDreams(userCtx(ctx, member.ID), &apipb.ListDreamsRequest{})
	require.NoError(t, err)
	require.Len(t, list.Dreams, 1)

	list, err = service.ListDreams(userCtx(ctx, other.ID), &apipb.ListDreamsRequest{})
	require.NoError(t, err)
	require.Empty(t, list.Dreams)

	_, err = service.GetDream(userCtx(ctx, other.ID), &apipb.GetDreamRequest{Uid: dream.Uid})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	detail, err := service.GetDream(userCtx(ctx, member.ID), &apipb.GetDreamRequest{Uid: dream.Uid})
	require.NoError(t, err)
	require.Equal(t, dream.Uid, detail.Dream.Uid)
}

func TestReviewDreamProposalThroughTheAPI(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	member := createTaskTestUser(ctx, t, service, "dream-review-member")

	created, err := service.Memory.CreateMemory(ctx, memory.CreateMemoryInput{
		SpaceUID:  memory.DefaultSpaceUID,
		CreatorID: member.ID,
		Kind:      memory.MemoryKindPreference,
		Title:     "Morning drink",
		Content:   "Prefers tea.",
		Origin:    memory.MemoryOriginManual,
		Actor:     memory.AuditEntry{ActorKind: memory.ActorUser, Interface: memory.InterfaceAPI},
	})
	require.NoError(t, err)
	if _, err := service.Memory.Project(ctx, memory.Projection{
		Kind: memory.SourceKindMemo, SourceUID: "memo-dream", SpaceUID: memory.DefaultSpaceUID,
		CreatorID: member.ID, ObservedVersion: "1", OriginalHash: "original",
		SanitizedHash: "sanitized", SanitizerVersion: 1,
		Chunks: chunk.Split("I prefer tea.", chunk.Options{}),
	}); err != nil {
		t.Fatalf("project: %v", err)
	}
	dream, err := service.Memory.CreateDream(ctx, memory.RunDreamInput{
		SpaceUID: memory.DefaultSpaceUID, CreatorID: member.ID,
		Actor: memory.AuditEntry{ActorKind: memory.ActorUser, Interface: memory.InterfaceAPI},
	})
	require.NoError(t, err)
	proposal, err := service.Memory.CreateDreamProposal(ctx, memory.CreateDreamProposalInput{
		DreamUID: dream.UID, Kind: memory.DreamProposalUpdate,
		TargetMemoryUID: created.Memory.UID,
		Title:           "Morning drink",
		Content:         "Prefers green tea.",
		MemoryKind:      memory.MemoryKindPreference,
		Confidence:      0.8,
		Evidence:        []memory.EvidenceRef{{SourceKind: memory.SourceKindMemo, SourceUID: "memo-dream"}},
	})
	require.NoError(t, err)

	pending, err := service.ListDreamProposals(userCtx(ctx, member.ID), &apipb.ListDreamProposalsRequest{
		State: apipb.DreamProposalState_DREAM_PROPOSAL_STATE_PROPOSED,
	})
	require.NoError(t, err)
	require.Len(t, pending.DreamProposals, 1)
	require.Equal(t, apipb.DreamProposalKind_DREAM_PROPOSAL_KIND_UPDATE, pending.DreamProposals[0].Kind)
	require.Len(t, pending.DreamProposals[0].Evidence, 1)

	approved, err := service.ReviewDreamProposal(userCtx(ctx, member.ID), &apipb.ReviewDreamProposalRequest{
		Uid: proposal.UID, Approve: true, Note: "yes",
	})
	require.NoError(t, err)
	require.Equal(t, apipb.DreamProposalState_DREAM_PROPOSAL_STATE_APPLIED, approved.State)
	require.Equal(t, created.Memory.UID, approved.ResultUid)

	updated, err := service.GetMemory(userCtx(ctx, member.ID), &apipb.GetMemoryRequest{Uid: created.Memory.UID})
	require.NoError(t, err)
	require.Equal(t, int64(2), updated.Memory.Version)

	_, err = service.ReviewDreamProposal(userCtx(ctx, member.ID), &apipb.ReviewDreamProposalRequest{
		Uid: "missing", Approve: true,
	})
	require.Equal(t, codes.NotFound, status.Code(err))
}

func TestDreamConfigIsAdminOnly(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	member := createTaskTestUser(ctx, t, service, "dream-config-member")

	config, err := service.GetDreamConfig(userCtx(ctx, member.ID), &apipb.GetDreamConfigRequest{})
	require.NoError(t, err)
	require.False(t, config.Enabled)

	_, err = service.UpdateDreamConfig(userCtx(ctx, member.ID), &apipb.UpdateDreamConfigRequest{
		DreamConfig: &apipb.DreamConfig{Enabled: true},
		UpdateMask:  "enabled",
	})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	admin := createSpaceTestUser(ctx, t, service, "dream-admin", store.RoleAdmin)
	updated, err := service.UpdateDreamConfig(userCtx(ctx, admin.ID), &apipb.UpdateDreamConfigRequest{
		DreamConfig: &apipb.DreamConfig{Enabled: true, Hour: 3, MaxMemories: 20, MaxBatches: 2, MinIntervalHours: 20},
		UpdateMask:  "enabled,hour,max_memories,max_batches,min_interval_hours",
	})
	require.NoError(t, err)
	require.True(t, updated.Enabled)
	require.Equal(t, int32(3), updated.Hour)
	require.Equal(t, int32(20), updated.MaxMemories)
}

func TestCognitionListsReturnApprovedProposals(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	member := createTaskTestUser(ctx, t, service, "dream-cognition-member")

	if _, err := service.Memory.Project(ctx, memory.Projection{
		Kind: memory.SourceKindMemo, SourceUID: "memo-cognition", SpaceUID: memory.DefaultSpaceUID,
		CreatorID: member.ID, ObservedVersion: "1", OriginalHash: "original",
		SanitizedHash: "sanitized", SanitizerVersion: 1,
		Chunks: chunk.Split("Tea every morning.", chunk.Options{}),
	}); err != nil {
		t.Fatalf("project: %v", err)
	}
	dream, err := service.Memory.CreateDream(ctx, memory.RunDreamInput{
		SpaceUID: memory.DefaultSpaceUID, CreatorID: member.ID,
		Actor: memory.AuditEntry{ActorKind: memory.ActorUser, Interface: memory.InterfaceAPI},
	})
	require.NoError(t, err)
	evidence := []memory.EvidenceRef{{SourceKind: memory.SourceKindMemo, SourceUID: "memo-cognition"}}
	for _, input := range []memory.CreateDreamProposalInput{
		{Kind: memory.DreamProposalObservation, Title: "Routine", Content: "Tea every morning.", Confidence: 0.6},
		{Kind: memory.DreamProposalMentalModel, Title: "Habit", Content: "Tea anchors the morning.", ModelKind: "pattern", Confidence: 0.5},
	} {
		input.DreamUID = dream.UID
		input.Evidence = evidence
		if _, err := service.Memory.CreateDreamProposal(ctx, input); err != nil {
			t.Fatalf("create proposal: %v", err)
		}
	}
	proposals, err := service.ListDreamProposals(userCtx(ctx, member.ID), &apipb.ListDreamProposalsRequest{})
	require.NoError(t, err)
	require.Len(t, proposals.DreamProposals, 2)
	for _, proposal := range proposals.DreamProposals {
		if _, err := service.ReviewDreamProposal(userCtx(ctx, member.ID), &apipb.ReviewDreamProposalRequest{
			Uid: proposal.Uid, Approve: true,
		}); err != nil {
			t.Fatalf("approve: %v", err)
		}
	}

	observations, err := service.ListMemoryObservations(userCtx(ctx, member.ID), &apipb.ListMemoryObservationsRequest{})
	require.NoError(t, err)
	require.Len(t, observations.Observations, 1)
	require.Equal(t, "Routine", observations.Observations[0].Title)
	require.Len(t, observations.Observations[0].Evidence, 1)

	models, err := service.ListMemoryMentalModels(userCtx(ctx, member.ID), &apipb.ListMemoryMentalModelsRequest{})
	require.NoError(t, err)
	require.Len(t, models.MentalModels, 1)
	require.Equal(t, "pattern", models.MentalModels[0].ModelKind)

	conflicts, err := service.ListMemoryConflicts(userCtx(ctx, member.ID), &apipb.ListMemoryConflictsRequest{})
	require.NoError(t, err)
	require.Empty(t, conflicts.MemoryConflicts)
}
