package memory

import (
	"context"
	"strings"
	"testing"
)

func auditForTest() AuditEntry {
	return AuditEntry{ActorKind: ActorUser, ActorID: "users/1", Interface: InterfaceAPI}
}

func TestCreateManualMemoryIsActiveAndRecordsProvenance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	result, err := db.Project(ctx, testProjection("memo-1", "I prefer tea in the morning."))
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	chunks, err := db.ListSourceChunks(ctx, result.Source.ID)
	if err != nil || len(chunks) == 0 {
		t.Fatalf("chunks = %+v, err = %v", chunks, err)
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
		Evidence: []EvidenceRef{{
			SourceKind: SourceKindMemo,
			SourceUID:  "memo-1",
			ChunkID:    &chunks[0].ID,
		}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if detail.Memory.Status != MemoryStatusActive || detail.Memory.ReviewState != MemoryReviewApproved {
		t.Fatalf("memory = %+v, want active and approved", detail.Memory)
	}
	if len(detail.Versions) != 1 || detail.Versions[0].ChangeKind != "create" {
		t.Fatalf("versions = %+v", detail.Versions)
	}
	if len(detail.Evidence) != 1 || detail.Evidence[0].SourceUID != "memo-1" || !detail.Evidence[0].Usable {
		t.Fatalf("evidence = %+v", detail.Evidence)
	}
	count, err := db.CountSourceMemories(ctx, result.Source.ID)
	if err != nil || count != 1 {
		t.Fatalf("source memories = %d, err = %v", count, err)
	}
}

func TestExtractedMemoryIsProposedUntilReviewed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	if _, err := db.Project(ctx, testProjection("memo-1", "The office is in Berlin.")); err != nil {
		t.Fatalf("project: %v", err)
	}
	detail, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID:  DefaultSpaceUID,
		CreatorID: 1,
		Kind:      MemoryKindFact,
		Title:     "Office location",
		Content:   "The office is in Berlin.",
		Origin:    MemoryOriginExtraction,
		Actor:     AuditEntry{ActorKind: ActorModel, Interface: InterfaceSystem},
		Model:     "test-model",
		Evidence:  []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-1"}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if detail.Memory.Status != MemoryStatusProposed || detail.Memory.ReviewState != MemoryReviewUnreviewed {
		t.Fatalf("memory = %+v, want proposed", detail.Memory)
	}
	approved, err := db.ReviewMemory(ctx, detail.Memory.UID, true, auditForTest(), "looks right")
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if approved.Memory.Status != MemoryStatusActive || approved.Memory.ReviewState != MemoryReviewApproved {
		t.Fatalf("approved = %+v", approved.Memory)
	}
	if approved.Memory.LastConfirmedTs == 0 {
		t.Fatal("approval did not set the confirmation time")
	}
	events, err := db.ListAudit(ctx, FindAudit{TargetKind: stringPtr("memory")})
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	actions := map[string]bool{}
	for _, event := range events {
		actions[event.Action] = true
	}
	if !actions["memory.created"] || !actions["memory.approved"] {
		t.Fatalf("audit actions = %v", actions)
	}
}

func TestRejectedProposalIsKeptButNotActive(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	if _, err := db.Project(ctx, testProjection("memo-1", "Some claim.")); err != nil {
		t.Fatalf("project: %v", err)
	}
	detail, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Kind: MemoryKindFact,
		Title: "Claim", Content: "A claim.", Origin: MemoryOriginExtraction,
		Actor:    AuditEntry{ActorKind: ActorModel, Interface: InterfaceSystem},
		Evidence: []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-1"}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	rejected, err := db.ReviewMemory(ctx, detail.Memory.UID, false, auditForTest(), "not useful")
	if err != nil {
		t.Fatalf("reject: %v", err)
	}
	if rejected.Memory.Status != MemoryStatusRejected {
		t.Fatalf("status = %s, want rejected", rejected.Memory.Status)
	}
	memories, err := db.ListMemories(ctx, FindMemories{Statuses: []MemoryStatus{MemoryStatusRejected}})
	if err != nil || len(memories) != 1 {
		t.Fatalf("rejected memories = %+v, err = %v", memories, err)
	}
}

func TestUpdateAppendsAVersionAndKeepsHistory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	if _, err := db.Project(ctx, testProjection("memo-1", "First version.")); err != nil {
		t.Fatalf("project: %v", err)
	}
	detail, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Kind: MemoryKindNote,
		Title: "Note", Content: "First version.", Origin: MemoryOriginManual,
		Actor:    auditForTest(),
		Evidence: []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-1"}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	content := "Corrected version."
	updated, err := db.UpdateMemory(ctx, detail.Memory.UID, UpdateMemoryInput{
		Content: &content, ChangeKind: "correct", Note: "typo", Actor: auditForTest(),
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Memory.Version != 2 || updated.Memory.Content != content {
		t.Fatalf("memory = %+v", updated.Memory)
	}
	if len(updated.Versions) != 2 {
		t.Fatalf("versions = %d, want 2", len(updated.Versions))
	}
	if updated.Versions[0].Content != "First version." || updated.Versions[1].ChangeKind != "correct" {
		t.Fatalf("history = %+v", updated.Versions)
	}
	if len(updated.Evidence) != 1 {
		t.Fatalf("evidence was not carried to the new version: %+v", updated.Evidence)
	}
}

func TestEvidenceValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	if _, err := db.Project(ctx, testProjection("memo-1", "Evidence.")); err != nil {
		t.Fatalf("project: %v", err)
	}
	if _, err := db.CreateSpace(ctx, "finance", "Finance", ""); err != nil {
		t.Fatalf("create space: %v", err)
	}
	base := CreateMemoryInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Kind: MemoryKindFact,
		Title: "T", Content: "C", Origin: MemoryOriginManual, Actor: auditForTest(),
	}
	missing := base
	missing.Evidence = []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "nope"}}
	if _, err := db.CreateMemory(ctx, missing); err == nil {
		t.Fatal("evidence naming a missing source was accepted")
	}
	wrongVersion := base
	wrongVersion.Evidence = []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-1", SourceVersion: "does-not-exist"}}
	if _, err := db.CreateMemory(ctx, wrongVersion); err == nil {
		t.Fatal("evidence naming a missing version was accepted")
	}
	wrongSpace := base
	wrongSpace.SpaceUID = "finance"
	wrongSpace.Evidence = []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-1"}}
	if _, err := db.CreateMemory(ctx, wrongSpace); err == nil {
		t.Fatal("a memory in another space cited the evidence, widening its scope")
	}
}

// TestEvidenceDependencyMarksPartialThenStale reproduces the deletion contract:
// losing one of two sources makes the memory partial; losing the last makes it
// stale; returning evidence restores an approved memory.
func TestEvidenceDependencyMarksPartialThenStale(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	first, err := db.Project(ctx, testProjection("memo-1", "Project Aurora uses Postgres."))
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	second, err := db.Project(ctx, testProjection("memo-2", "Aurora runs on Postgres."))
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	detail, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Kind: MemoryKindFact,
		Title: "Aurora database", Content: "Project Aurora uses Postgres.", Origin: MemoryOriginManual,
		Actor: auditForTest(),
		Evidence: []EvidenceRef{
			{SourceKind: SourceKindMemo, SourceUID: "memo-1"},
			{SourceKind: SourceKindMemo, SourceUID: "memo-2"},
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	exclude := func(uid string) {
		t.Helper()
		include := false
		if _, err := db.UpdateSourceControls(ctx, SourceKindMemo, uid,
			SourceControls{IncludeInMemory: &include}, auditForTest()); err != nil {
			t.Fatalf("exclude %s: %v", uid, err)
		}
	}
	exclude("memo-1")
	afterFirst, err := db.GetMemory(ctx, detail.Memory.UID)
	if err != nil || afterFirst.Memory.EvidenceState != MemoryEvidencePartial {
		t.Fatalf("after first exclusion = %+v, err = %v", afterFirst.Memory, err)
	}
	if afterFirst.Memory.Status != MemoryStatusActive {
		t.Fatalf("status = %s, want active with remaining evidence", afterFirst.Memory.Status)
	}
	exclude("memo-2")
	afterSecond, err := db.GetMemory(ctx, detail.Memory.UID)
	if err != nil || afterSecond.Memory.EvidenceState != MemoryEvidenceUnsupported {
		t.Fatalf("after second exclusion = %+v, err = %v", afterSecond.Memory, err)
	}
	if afterSecond.Memory.Status != MemoryStatusStale {
		t.Fatalf("status = %s, want stale", afterSecond.Memory.Status)
	}
	// Returning the first source restores an approved memory.
	include := true
	if _, err := db.UpdateSourceControls(ctx, SourceKindMemo, "memo-1",
		SourceControls{IncludeInMemory: &include}, auditForTest()); err != nil {
		t.Fatalf("re-include: %v", err)
	}
	restored, err := db.GetMemory(ctx, detail.Memory.UID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if restored.Memory.Status != MemoryStatusActive || restored.Memory.EvidenceState != MemoryEvidencePartial {
		t.Fatalf("restored = %+v, want active and partial", restored.Memory)
	}
	_ = first
	_ = second
}

func TestDeletedSourceMakesItsMemoriesStale(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	if _, err := db.Project(ctx, testProjection("memo-1", "Only evidence.")); err != nil {
		t.Fatalf("project: %v", err)
	}
	detail, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Kind: MemoryKindFact,
		Title: "Fact", Content: "Only evidence.", Origin: MemoryOriginManual,
		Actor:    auditForTest(),
		Evidence: []EvidenceRef{{SourceKind: SourceKindMemo, SourceUID: "memo-1"}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	entry := auditForTest()
	if _, err := db.MarkSourceDeleted(ctx, SourceKindMemo, "memo-1", &entry); err != nil {
		t.Fatalf("delete source: %v", err)
	}
	stale, err := db.GetMemory(ctx, detail.Memory.UID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stale.Memory.Status != MemoryStatusStale || stale.Memory.EvidenceState != MemoryEvidenceUnsupported {
		t.Fatalf("memory = %+v, want stale and unsupported", stale.Memory)
	}
	if len(stale.Versions) != 1 {
		t.Fatalf("versions = %d, want the original only", len(stale.Versions))
	}
}

func TestDeletedMemoryIsHiddenButHistoryRemains(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	detail, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Kind: MemoryKindNote,
		Title: "Temp", Content: "Temporary.", Origin: MemoryOriginManual, Actor: auditForTest(),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := db.DeleteMemory(ctx, detail.Memory.UID, auditForTest(), "no longer true"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	removed, err := db.GetMemory(ctx, detail.Memory.UID)
	if err != nil || removed.Memory.Status != MemoryStatusRemoved {
		t.Fatalf("removed = %+v, err = %v", removed.Memory, err)
	}
	if len(removed.Versions) != 1 {
		t.Fatal("history was destroyed by a removal")
	}
	listed, err := db.ListMemories(ctx, FindMemories{Statuses: []MemoryStatus{MemoryStatusActive}})
	if err != nil || len(listed) != 0 {
		t.Fatalf("active memories = %+v, err = %v", listed, err)
	}
}

func TestMemoryContentIsSanitizedAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	detail, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID: DefaultSpaceUID, CreatorID: 1, Kind: MemoryKindNote,
		Title: "Bank details", Content: "My account is DE89370400440532013000.", Origin: MemoryOriginManual,
		Actor: auditForTest(),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if strings.Contains(detail.Memory.Content, "DE89370400440532013000") {
		t.Fatalf("content kept a sensitive value: %q", detail.Memory.Content)
	}
	if !strings.Contains(detail.Memory.Content, "[IBAN]") {
		t.Fatalf("content = %q, want the IBAN placeholder", detail.Memory.Content)
	}
}
