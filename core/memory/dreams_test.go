package memory

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/usememos/memos/core/memory/provider"
)

// dreamFixture projects a memo, writes an approved memory citing it and queues
// a dream in the personal space for creator 1.
func dreamFixture(t *testing.T, db *Database) (*MemoryDetail, *Dream) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Project(ctx, testProjection("memo-1", "I prefer tea in the morning.")); err != nil {
		t.Fatalf("project: %v", err)
	}
	detail, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID:   DefaultSpaceUID,
		CreatorID:  1,
		Kind:       MemoryKindPreference,
		Title:      "Morning drink",
		Content:    "Prefers tea in the morning.",
		Confidence: 1,
		Origin:     MemoryOriginManual,
		Actor:      auditForTest(),
		Evidence:   []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-1"}},
	})
	if err != nil {
		t.Fatalf("create memory: %v", err)
	}
	dream, err := db.CreateDream(ctx, RunDreamInput{
		SpaceUID:    DefaultSpaceUID,
		CreatorID:   1,
		InitiatedBy: DreamInitiatedScoped,
		Actor:       auditForTest(),
	})
	if err != nil {
		t.Fatalf("create dream: %v", err)
	}
	return detail, dream
}

func newDreamProposal(t *testing.T, db *Database, dream *Dream, input CreateDreamProposalInput) *DreamProposal {
	t.Helper()
	input.DreamUID = dream.UID
	if input.Evidence == nil {
		input.Evidence = []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-1"}}
	}
	proposal, err := db.CreateDreamProposal(context.Background(), input)
	if err != nil {
		t.Fatalf("create proposal: %v", err)
	}
	return proposal
}

func TestCreateDreamQueuesADurableJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	dream, err := db.CreateDream(ctx, RunDreamInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, InitiatedBy: DreamInitiatedManually, Actor: auditForTest(),
	})
	if err != nil {
		t.Fatalf("create dream: %v", err)
	}
	if dream.State != DreamStateQueued {
		t.Fatalf("state = %s, want QUEUED", dream.State)
	}
	if dream.JobID == nil {
		t.Fatal("dream has no job")
	}
	job, err := db.GetJob(ctx, *dream.JobID)
	if err != nil || job == nil {
		t.Fatalf("job = %+v, err = %v", job, err)
	}
	if job.Kind != JobKindDream || job.State != JobStateQueued {
		t.Fatalf("job = %+v", job)
	}
	if dreamUIDFromTest(job.Payload) != dream.UID {
		t.Fatalf("payload = %q, want dream %s", job.Payload, dream.UID)
	}
}

func dreamUIDFromTest(payload string) string {
	var decoded struct {
		DreamUID string `json:"dream_uid"`
	}
	if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
		return ""
	}
	return decoded.DreamUID
}

func TestSelectionIsScopedBySpaceAndCreatorAndRotates(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	first, err := db.Project(ctx, testProjection("memo-1", "First note."))
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if _, err := db.Project(ctx, Projection{
		Kind: SourceKindMemo, SourceUID: "memo-2", SpaceUID: DefaultSpaceUID, CreatorID: 2,
		ObservedVersion: "1", OriginalHash: "o2", SanitizedHash: "s2", SanitizerVersion: 1,
		Chunks: testProjection("x", "Someone else's note.").Chunks,
	}); err != nil {
		t.Fatalf("project other: %v", err)
	}
	mine, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Kind: MemoryKindNote,
		Title: "Mine", Content: "First note.", Origin: MemoryOriginManual, Actor: auditForTest(),
		Evidence: []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-1"}},
	})
	if err != nil {
		t.Fatalf("create mine: %v", err)
	}
	if _, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 2, Kind: MemoryKindNote,
		Title: "Theirs", Content: "Someone else's note.", Origin: MemoryOriginManual, Actor: auditForTest(),
		Evidence: []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-2"}},
	}); err != nil {
		t.Fatalf("create theirs: %v", err)
	}
	candidates, err := db.SelectDreamCandidates(ctx, DreamScope{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Limit: 10,
	})
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if len(candidates) != 1 || candidates[0].Memory.UID != mine.Memory.UID {
		t.Fatalf("candidates = %+v, want only my memory", candidates)
	}
	if len(candidates[0].Evidence) != 1 || candidates[0].Evidence[0].SourceUID != "memo-1" {
		t.Fatalf("evidence = %+v", candidates[0].Evidence)
	}
	// Rotation: a dreamed memory moves behind one that was never dreamed.
	second, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Kind: MemoryKindNote,
		Title: "Second", Content: "Second note.", Origin: MemoryOriginManual, Actor: auditForTest(),
	})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	if err := db.MarkMemoriesDreamed(ctx, []int64{mine.Memory.ID}, 1000); err != nil {
		t.Fatalf("mark dreamed: %v", err)
	}
	candidates, err = db.SelectDreamCandidates(ctx, DreamScope{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Limit: 10,
	})
	if err != nil {
		t.Fatalf("select again: %v", err)
	}
	if len(candidates) != 2 || candidates[0].Memory.UID != second.Memory.UID {
		t.Fatalf("selection did not rotate: %+v", candidates)
	}
	_ = first
}

func TestApproveAddProposalCreatesAnActiveDreamMemory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	_, dream := dreamFixture(t, db)
	proposal := newDreamProposal(t, db, dream, CreateDreamProposalInput{
		Kind:       DreamProposalAdd,
		Title:      "Preferred drink",
		Content:    "Drinks tea in the morning.",
		MemoryKind: MemoryKindPreference,
		Confidence: 0.8,
		Rationale:  "Supported by the note.",
	})
	if proposal.State != DreamProposalProposed {
		t.Fatalf("state = %s", proposal.State)
	}
	approved, err := db.ReviewDreamProposal(ctx, proposal.UID, true, auditForTest(), "agreed")
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if approved.State != DreamProposalApplied || approved.ResultUID == "" {
		t.Fatalf("proposal = %+v", approved)
	}
	memory, err := db.GetMemory(ctx, approved.ResultUID)
	if err != nil || memory == nil {
		t.Fatalf("result memory = %+v, err = %v", memory, err)
	}
	if memory.Memory.Status != MemoryStatusActive || memory.Memory.ReviewState != MemoryReviewApproved {
		t.Fatalf("memory = %+v, want active and approved", memory.Memory)
	}
	if memory.Memory.Origin != MemoryOriginDream {
		t.Fatalf("origin = %s", memory.Memory.Origin)
	}
	if len(memory.Evidence) != 1 || memory.Evidence[0].SourceUID != "memo-1" {
		t.Fatalf("evidence = %+v", memory.Evidence)
	}
	// Reviewing again never duplicates the memory.
	again, err := db.ReviewDreamProposal(ctx, proposal.UID, true, auditForTest(), "again")
	if err != nil {
		t.Fatalf("second review: %v", err)
	}
	if again.ResultUID != approved.ResultUID {
		t.Fatalf("second review changed the result: %s -> %s", approved.ResultUID, again.ResultUID)
	}
	memories, err := db.ListMemories(ctx, FindMemories{})
	if err != nil || len(memories) != 2 {
		t.Fatalf("memories = %d, err = %v", len(memories), err)
	}
}

func TestRejectProposalLeavesTheMemoryAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	_, dream := dreamFixture(t, db)
	proposal := newDreamProposal(t, db, dream, CreateDreamProposalInput{
		Kind: DreamProposalAdd, Title: "Bad", Content: "Unsupported.", MemoryKind: MemoryKindFact,
	})
	rejected, err := db.ReviewDreamProposal(ctx, proposal.UID, false, auditForTest(), "no")
	if err != nil {
		t.Fatalf("reject: %v", err)
	}
	if rejected.State != DreamProposalRejected {
		t.Fatalf("state = %s", rejected.State)
	}
	memories, err := db.ListMemories(ctx, FindMemories{})
	if err != nil || len(memories) != 1 {
		t.Fatalf("a rejection changed memories: %+v, err = %v", memories, err)
	}
}

func TestApproveUpdateProposalWritesANewVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	memory, dream := dreamFixture(t, db)
	proposal := newDreamProposal(t, db, dream, CreateDreamProposalInput{
		Kind:            DreamProposalUpdate,
		TargetMemoryUID: memory.Memory.UID,
		Title:           "Morning drink",
		Content:         "Prefers green tea in the morning.",
		MemoryKind:      MemoryKindPreference,
		Confidence:      0.9,
	})
	approved, err := db.ReviewDreamProposal(ctx, proposal.UID, true, auditForTest(), "")
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	updated, err := db.GetMemory(ctx, approved.ResultUID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if updated.Memory.Version != 2 || updated.Memory.Content != "Prefers green tea in the morning." {
		t.Fatalf("memory = %+v", updated.Memory)
	}
	if len(updated.Versions) != 2 || updated.Versions[1].ChangeKind != "update" {
		t.Fatalf("history = %+v", updated.Versions)
	}
	if len(updated.Evidence) != 1 {
		t.Fatalf("evidence was lost: %+v", updated.Evidence)
	}
}

func TestApproveObsoleteProposalKeepsHistory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	memory, dream := dreamFixture(t, db)
	proposal := newDreamProposal(t, db, dream, CreateDreamProposalInput{
		Kind:            DreamProposalObsolete,
		TargetMemoryUID: memory.Memory.UID,
		Rationale:       "The note was retracted.",
	})
	if _, err := db.ReviewDreamProposal(ctx, proposal.UID, true, auditForTest(), ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	obsolete, err := db.GetMemory(ctx, memory.Memory.UID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if obsolete.Memory.Status != MemoryStatusObsolete {
		t.Fatalf("status = %s", obsolete.Memory.Status)
	}
	if len(obsolete.Versions) != 1 {
		t.Fatalf("versions = %d, want the original only", len(obsolete.Versions))
	}
}

func TestApproveMergeProposalAbsorbsTheOtherMemory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	target, dream := dreamFixture(t, db)
	if _, err := db.Project(ctx, testProjection("memo-2", "Tea, always in the morning.")); err != nil {
		t.Fatalf("project: %v", err)
	}
	duplicate, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Kind: MemoryKindPreference,
		Title: "Tea time", Content: "Tea, always in the morning.", Origin: MemoryOriginManual,
		Actor:    auditForTest(),
		Evidence: []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-2"}},
	})
	if err != nil {
		t.Fatalf("create duplicate: %v", err)
	}
	proposal := newDreamProposal(t, db, dream, CreateDreamProposalInput{
		Kind:            DreamProposalMerge,
		TargetMemoryUID: target.Memory.UID,
		MergeUIDs:       []string{duplicate.Memory.UID},
		Title:           "Morning drink",
		Content:         "Prefers tea in the morning.",
		MemoryKind:      MemoryKindPreference,
		Confidence:      0.9,
	})
	if _, err := db.ReviewDreamProposal(ctx, proposal.UID, true, auditForTest(), ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	merged, err := db.GetMemory(ctx, target.Memory.UID)
	if err != nil {
		t.Fatalf("get target: %v", err)
	}
	if merged.Memory.Version != 2 || len(merged.Evidence) != 2 {
		t.Fatalf("merged = %+v evidence = %+v", merged.Memory, merged.Evidence)
	}
	absorbed, err := db.GetMemory(ctx, duplicate.Memory.UID)
	if err != nil {
		t.Fatalf("get absorbed: %v", err)
	}
	if absorbed.Memory.Status != MemoryStatusObsolete {
		t.Fatalf("absorbed status = %s, want obsolete", absorbed.Memory.Status)
	}
}

func TestApproveConflictProposalRecordsTheConflict(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	target, dream := dreamFixture(t, db)
	if _, err := db.Project(ctx, testProjection("memo-2", "I hate tea in the morning.")); err != nil {
		t.Fatalf("project: %v", err)
	}
	opposite, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Kind: MemoryKindPreference,
		Title: "Morning drink", Content: "Hates tea in the morning.", Origin: MemoryOriginManual,
		Actor:    auditForTest(),
		Evidence: []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-2"}},
	})
	if err != nil {
		t.Fatalf("create opposite: %v", err)
	}
	proposal := newDreamProposal(t, db, dream, CreateDreamProposalInput{
		Kind:            DreamProposalConflict,
		TargetMemoryUID: target.Memory.UID,
		ConflictUID:     opposite.Memory.UID,
		Rationale:       "One says tea, the other says no tea.",
		Evidence: []EvidenceRef{
			{SourceKind: SourceKindMemo, SourceUID: "memo-1"},
			{SourceKind: SourceKindMemo, SourceUID: "memo-2"},
		},
	})
	approved, err := db.ReviewDreamProposal(ctx, proposal.UID, true, auditForTest(), "")
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	conflicts, err := db.ListConflicts(ctx, FindConflicts{State: "open"})
	if err != nil || len(conflicts) != 1 {
		t.Fatalf("conflicts = %+v, err = %v", conflicts, err)
	}
	if conflicts[0].UID != approved.ResultUID {
		t.Fatalf("conflict uid = %s, result = %s", conflicts[0].UID, approved.ResultUID)
	}
	// Both memories stay visible: a conflict is recorded, not resolved.
	for _, uid := range []string{target.Memory.UID, opposite.Memory.UID} {
		memory, err := db.GetMemory(ctx, uid)
		if err != nil || memory.Memory.Status != MemoryStatusActive {
			t.Fatalf("memory %s = %+v, err = %v", uid, memory, err)
		}
	}
	resolved, err := db.ResolveConflict(ctx, conflicts[0].UID, "tea wins", false, auditForTest())
	if err != nil || resolved.State != "resolved" {
		t.Fatalf("resolved = %+v, err = %v", resolved, err)
	}
}

func TestApproveCognitionProposals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	_, dream := dreamFixture(t, db)
	observation := newDreamProposal(t, db, dream, CreateDreamProposalInput{
		Kind: DreamProposalObservation, Title: "Morning routine",
		Content: "Usually drinks tea before work.", Confidence: 0.6,
	})
	if _, err := db.ReviewDreamProposal(ctx, observation.UID, true, auditForTest(), ""); err != nil {
		t.Fatalf("approve observation: %v", err)
	}
	model := newDreamProposal(t, db, dream, CreateDreamProposalInput{
		Kind: DreamProposalMentalModel, Title: "Habit", ModelKind: "pattern",
		Content: "Tea is part of the morning routine.", Confidence: 0.5,
	})
	if _, err := db.ReviewDreamProposal(ctx, model.UID, true, auditForTest(), ""); err != nil {
		t.Fatalf("approve model: %v", err)
	}
	observations, err := db.ListObservations(ctx, FindCognition{})
	if err != nil || len(observations) != 1 {
		t.Fatalf("observations = %+v, err = %v", observations, err)
	}
	if observations[0].Status != CognitionActive || len(observations[0].Evidence) != 1 {
		t.Fatalf("observation = %+v", observations[0])
	}
	models, err := db.ListMentalModels(ctx, FindCognition{})
	if err != nil || len(models) != 1 {
		t.Fatalf("models = %+v, err = %v", models, err)
	}
	if models[0].ModelKind != "pattern" || models[0].Status != CognitionActive {
		t.Fatalf("model = %+v", models[0])
	}
}

func TestProposalAgainstAChangedMemoryFailsInsteadOfOverwriting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	memory, dream := dreamFixture(t, db)
	proposal := newDreamProposal(t, db, dream, CreateDreamProposalInput{
		Kind: DreamProposalUpdate, TargetMemoryUID: memory.Memory.UID,
		Title: "Morning drink", Content: "Dreamed change.", MemoryKind: MemoryKindPreference,
	})
	content := "The person changed it themselves."
	if _, err := db.UpdateMemory(ctx, memory.Memory.UID, UpdateMemoryInput{
		Content: &content, Actor: auditForTest(),
	}); err != nil {
		t.Fatalf("manual update: %v", err)
	}
	if _, reviewErr := db.ReviewDreamProposal(ctx, proposal.UID, true, auditForTest(), ""); reviewErr == nil {
		t.Fatal("a proposal written against an old version was applied")
	} else {
		t.Logf("review error: %v", reviewErr)
	}
	failed, err := db.GetDreamProposal(ctx, proposal.UID)
	if err != nil {
		t.Fatalf("get proposal: %v", err)
	}
	if failed.State != DreamProposalFailed || failed.ErrorCode != "TARGET_CHANGED" {
		t.Fatalf("proposal = %+v", failed)
	}
	after, err := db.GetMemory(ctx, memory.Memory.UID)
	if err != nil || after.Memory.Content != content {
		t.Fatalf("memory = %+v, err = %v", after.Memory, err)
	}
}

func TestProposalGoesStaleWhenEvidenceIsRemovedAndReturns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	if _, err := db.Project(ctx, testProjection("memo-1", "Only evidence.")); err != nil {
		t.Fatalf("project: %v", err)
	}
	dream, err := db.CreateDream(ctx, RunDreamInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Actor: auditForTest(),
	})
	if err != nil {
		t.Fatalf("create dream: %v", err)
	}
	proposal := newDreamProposal(t, db, dream, CreateDreamProposalInput{
		Kind: DreamProposalAdd, Title: "Fact", Content: "Only evidence.",
		MemoryKind: MemoryKindFact,
	})
	include := false
	if _, err := db.UpdateSourceControls(ctx, SourceKindMemo, "memo-1",
		SourceControls{IncludeInMemory: &include}, auditForTest()); err != nil {
		t.Fatalf("exclude: %v", err)
	}
	stale, err := db.GetDreamProposal(ctx, proposal.UID)
	if err != nil || stale.State != DreamProposalStale {
		t.Fatalf("proposal = %+v, err = %v", stale, err)
	}
	if _, err := db.ReviewDreamProposal(ctx, proposal.UID, true, auditForTest(), ""); err == nil {
		t.Fatal("a proposal whose evidence was removed was approved")
	}
	include = true
	if _, err := db.UpdateSourceControls(ctx, SourceKindMemo, "memo-1",
		SourceControls{IncludeInMemory: &include}, auditForTest()); err != nil {
		t.Fatalf("re-include: %v", err)
	}
	restored, err := db.GetDreamProposal(ctx, proposal.UID)
	if err != nil || restored.State != DreamProposalProposed {
		t.Fatalf("restored proposal = %+v, err = %v", restored, err)
	}
}

func TestScheduledDreamsRespectConfigAndInterval(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	dreamFixture(t, db)
	config, err := db.GetDreamConfig(ctx)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if config.Enabled {
		t.Fatal("dreaming is enabled by default")
	}
	now := db.now().Unix()
	if queued, err := db.MaybeScheduleDreams(ctx, now); err != nil || queued != 0 {
		t.Fatalf("disabled schedule queued %d dreams, err = %v", queued, err)
	}
	config.Enabled = true
	config.Hour = 0
	config.MaxMemories = 10
	config.MaxBatches = 2
	config.MinIntervalHours = 20
	if _, err := db.UpdateDreamConfig(ctx, *config, auditForTest()); err != nil {
		t.Fatalf("update config: %v", err)
	}
	// Scheduling still needs a provider that can run the job.
	if err := db.EnsureProviderDefaults(ctx); err != nil {
		t.Fatalf("provider defaults: %v", err)
	}
	providerConfig, err := db.GetProviderConfig(ctx, ProviderKindDream)
	if err != nil || providerConfig == nil {
		t.Fatalf("provider config = %+v, err = %v", providerConfig, err)
	}
	providerConfig.Provider = provider.FakeProviderName
	providerConfig.Model = "fake-model"
	providerConfig.Enabled = true
	if _, err := db.UpdateProviderConfig(ctx, *providerConfig, auditForTest()); err != nil {
		t.Fatalf("enable dream provider: %v", err)
	}
	queued, err := db.MaybeScheduleDreams(ctx, now)
	if err != nil || queued != 1 {
		t.Fatalf("queued = %d, err = %v", queued, err)
	}
	again, err := db.MaybeScheduleDreams(ctx, now+3600)
	if err != nil || again != 0 {
		t.Fatalf("second poll queued %d dreams, err = %v", again, err)
	}
	dreams, err := db.ListDreams(ctx, FindDreams{})
	if err != nil || len(dreams) != 2 {
		t.Fatalf("dreams = %+v, err = %v", dreams, err)
	}
	scheduled := 0
	for _, dream := range dreams {
		if dream.InitiatedBy == DreamInitiatedScheduled {
			scheduled++
			if dream.CreatorID != 1 {
				t.Fatalf("scheduled dream = %+v", dream)
			}
		}
	}
	if scheduled != 1 {
		t.Fatalf("scheduled dreams = %d, want 1", scheduled)
	}
}

func TestDreamScopeCannotReachAnotherSpaceOrPerson(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	first, dream := dreamFixture(t, db)
	if _, err := db.CreateSpace(ctx, "finance", "Finance", ""); err != nil {
		t.Fatalf("space: %v", err)
	}
	if _, err := db.Project(ctx, Projection{
		Kind: SourceKindMemo, SourceUID: "memo-finance", SpaceUID: "finance", CreatorID: 1,
		ObservedVersion: "1", OriginalHash: "of", SanitizedHash: "sf", SanitizerVersion: 1,
		Chunks: testProjection("x", "A private finance note.").Chunks,
	}); err != nil {
		t.Fatalf("project finance: %v", err)
	}
	private, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID: "finance", CreatorID: 1, Kind: MemoryKindFact,
		Title: "Salary", Content: "A private finance note.", Origin: MemoryOriginManual,
		Actor:    auditForTest(),
		Evidence: []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-finance"}},
	})
	if err != nil {
		t.Fatalf("private memory: %v", err)
	}
	// A personal dream cannot name a finance memory.
	if _, err := db.CreateDreamProposal(ctx, CreateDreamProposalInput{
		DreamUID: dream.UID, Kind: DreamProposalUpdate,
		TargetMemoryUID: private.Memory.UID, Title: "Leak", Content: "Leak",
		MemoryKind: MemoryKindFact,
		Evidence:   []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-1"}},
	}); err == nil {
		t.Fatal("a dream in one space reached a memory in another")
	}
	// Evidence from another space is rejected too.
	otherDream, err := db.CreateDream(ctx, RunDreamInput{
		SpaceUID: "finance", CreatorID: 1, Actor: auditForTest(),
	})
	if err != nil {
		t.Fatalf("finance dream: %v", err)
	}
	if _, err := db.CreateDreamProposal(ctx, CreateDreamProposalInput{
		DreamUID: otherDream.UID, Kind: DreamProposalAdd,
		Title: "Cross", Content: "Cross",
		MemoryKind: MemoryKindFact,
		Evidence:   []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-1"}},
	}); err == nil {
		t.Fatal("finance dream cited personal evidence")
	}
	_ = first
}
