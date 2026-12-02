package reconcile

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/provider"
	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/store"
	"github.com/usememos/memos/store/db"
)

func newTestStores(t *testing.T) (*store.Store, *memory.Database) {
	t.Helper()
	dir := t.TempDir()
	memosProfile := &profile.Profile{DSN: filepath.Join(dir, "memos.db"), Driver: "sqlite", Data: dir}
	driver, err := db.NewDBDriver(memosProfile)
	if err != nil {
		t.Fatalf("open memos driver: %v", err)
	}
	memosStore := store.New(driver, memosProfile)
	ctx := context.Background()
	if err := memosStore.Migrate(ctx); err != nil {
		t.Fatalf("migrate memos store: %v", err)
	}
	t.Cleanup(func() { _ = memosStore.Close() })

	memoryDB, err := memory.Open(filepath.Join(dir, "memory.db"))
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	t.Cleanup(func() { _ = memoryDB.Close() })
	if _, err := memoryDB.EnsureDefaultSpace(ctx); err != nil {
		t.Fatalf("ensure space: %v", err)
	}
	return memosStore, memoryDB
}

// ownerAndSpace creates the user and space a memo needs. Memo creation
// requires an active space membership.
func ownerAndSpace(t *testing.T, s *store.Store) (*store.User, *store.Space) {
	t.Helper()
	ctx := context.Background()
	owner, err := s.CreateUser(ctx, &store.User{
		Username:     "owner",
		Role:         store.RoleUser,
		PasswordHash: "hash",
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	space, err := s.CreateSpace(ctx, &store.Space{UID: "notes", Title: "Notes"}, owner.ID)
	if err != nil {
		t.Fatalf("create space: %v", err)
	}
	return owner, space
}

func TestReconcileAllProjectsMemorizedText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	memosStore, memoryDB := newTestStores(t)
	owner, space := ownerAndSpace(t, memosStore)

	memo, err := memosStore.CreateMemo(ctx, &store.Memo{
		UID:        "memo-alpha",
		CreatorID:  owner.ID,
		SpaceID:    &space.ID,
		CreatedTs:  1000,
		UpdatedTs:  1000,
		Content:    "Account DE89 3704 0044 0532 0130 00 is private.",
		Visibility: store.Private,
	})
	if err != nil {
		t.Fatalf("create memo: %v", err)
	}
	if _, err := memosStore.CreateTask(ctx, &store.CreateTask{
		UID:         "task-alpha",
		CreatorID:   owner.ID,
		CreatedTs:   1000,
		UpdatedTs:   1000,
		Title:       "Renew card 4111 1111 1111 1111",
		Description: "before Friday",
		Status:      store.TaskStatusTodo,
		Priority:    store.TaskPriorityNone,
	}); err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, err := memosStore.CreateCalendarEvent(ctx, &store.CreateCalendarEvent{
		UID:         "event-alpha",
		CreatorID:   owner.ID,
		CreatedTs:   1000,
		UpdatedTs:   1000,
		Title:       "Review at ISF-FW1",
		Description: "Bring the runbook",
		StartTs:     2000,
		EndTs:       3000,
	}); err != nil {
		t.Fatalf("create event: %v", err)
	}

	reconciler := New(memosStore, memoryDB, Options{})
	result, err := reconciler.ReconcileAll(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if result.Projected != 3 || result.Changed != 3 || result.Failed != 0 {
		t.Fatalf("result = %+v, want three new projections", result)
	}

	source, err := memoryDB.GetSource(ctx, memory.SourceKindMemo, memo.UID)
	if err != nil || source == nil {
		t.Fatalf("memo source = %+v, err = %v", source, err)
	}
	if source.OriginalHash == source.SanitizedHash {
		t.Fatal("sanitized hash equals original hash; the IBAN should change the text")
	}
	if len(source.Detections) != 1 || source.Detections[0].Kind != "IBAN" {
		t.Fatalf("detections = %+v", source.Detections)
	}
	chunks, err := memoryDB.ListSourceChunks(ctx, source.ID)
	if err != nil || len(chunks) != 1 {
		t.Fatalf("memo chunks = %d, err = %v", len(chunks), err)
	}
	if strings.Contains(chunks[0].Text, "DE89") {
		t.Fatalf("chunk kept the IBAN: %q", chunks[0].Text)
	}
	if !strings.Contains(chunks[0].Text, "[IBAN]") {
		t.Fatalf("chunk is missing the placeholder: %q", chunks[0].Text)
	}

	taskSource, err := memoryDB.GetSource(ctx, memory.SourceKindTask, "task-alpha")
	if err != nil || taskSource == nil {
		t.Fatalf("task source = %+v, err = %v", taskSource, err)
	}
	taskChunks, err := memoryDB.ListSourceChunks(ctx, taskSource.ID)
	if err != nil || len(taskChunks) != 1 {
		t.Fatalf("task chunks = %d, err = %v", len(taskChunks), err)
	}
	if strings.Contains(taskChunks[0].Text, "4111") || !strings.Contains(taskChunks[0].Text, "[CARD]") {
		t.Fatalf("task chunk = %q", taskChunks[0].Text)
	}

	eventSource, err := memoryDB.GetSource(ctx, memory.SourceKindCalendar, "event-alpha")
	if err != nil || eventSource == nil {
		t.Fatalf("event source = %+v, err = %v", eventSource, err)
	}
}

func TestReconcileEditAndDelete(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	memosStore, memoryDB := newTestStores(t)
	owner, space := ownerAndSpace(t, memosStore)

	memo, err := memosStore.CreateMemo(ctx, &store.Memo{
		UID:        "memo-beta",
		CreatorID:  owner.ID,
		SpaceID:    &space.ID,
		CreatedTs:  1000,
		UpdatedTs:  1000,
		Content:    "first version",
		Visibility: store.Private,
	})
	if err != nil {
		t.Fatalf("create memo: %v", err)
	}
	reconciler := New(memosStore, memoryDB, Options{})
	if _, err := reconciler.ReconcileAll(ctx); err != nil {
		t.Fatalf("initial reconcile: %v", err)
	}

	content := "second version\n\nwith a second paragraph"
	updatedTs := int64(2000)
	if err := memosStore.UpdateMemo(ctx, &store.UpdateMemo{
		ID:        memo.ID,
		Content:   &content,
		UpdatedTs: &updatedTs,
	}); err != nil {
		t.Fatalf("update memo: %v", err)
	}
	if err := reconciler.Memo(ctx, memo.UID); err != nil {
		t.Fatalf("reconcile memo: %v", err)
	}
	source, err := memoryDB.GetSource(ctx, memory.SourceKindMemo, memo.UID)
	if err != nil || source == nil {
		t.Fatalf("source = %+v, err = %v", source, err)
	}
	if source.ObservedVersion != "2000" {
		t.Fatalf("observed version = %q", source.ObservedVersion)
	}
	var versions int
	if err := memoryDB.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM source_version WHERE source_id = ?`, source.ID).Scan(&versions); err != nil {
		t.Fatalf("count versions: %v", err)
	}
	if versions != 2 {
		t.Fatalf("versions = %d, want 2", versions)
	}

	if err := memosStore.DeleteMemo(ctx, &store.DeleteMemo{ID: memo.ID}); err != nil {
		t.Fatalf("delete memo: %v", err)
	}
	if err := reconciler.Memo(ctx, memo.UID); err != nil {
		t.Fatalf("reconcile deletion: %v", err)
	}
	source, err = memoryDB.GetSource(ctx, memory.SourceKindMemo, memo.UID)
	if err != nil || source == nil || source.Status != memory.SourceStatusDeleted {
		t.Fatalf("deleted source = %+v, err = %v", source, err)
	}
	if chunks, err := memoryDB.ListSourceChunks(ctx, source.ID); err != nil || len(chunks) != 0 {
		t.Fatalf("deleted source chunks = %+v, err = %v", chunks, err)
	}
	var deletedEvents int
	if err := memoryDB.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM audit_event WHERE action = 'source.deleted' AND target_id = ?`,
		"memo/"+memo.UID).Scan(&deletedEvents); err != nil {
		t.Fatalf("count delete audit: %v", err)
	}
	if deletedEvents != 1 {
		t.Fatalf("delete audit events = %d, want 1", deletedEvents)
	}
}

// TestReconcileKeepsProjectionFromConcurrentWrite reproduces the tombstone race:
// a write hook projects a source after the reconciler snapshots sources but
// before the orphan scan. The memo is not in the object list yet, so listing
// sources last used to delete the fresh projection.
func TestReconcileKeepsProjectionFromConcurrentWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	memosStore, memoryDB := newTestStores(t)

	reconciler := New(memosStore, memoryDB, Options{})
	reconciler.afterSnapshot = func(ctx context.Context) {
		if _, err := memoryDB.Project(ctx, memory.Projection{
			Kind:            memory.SourceKindMemo,
			SourceUID:       "in-flight-memo",
			SpaceUID:        memory.DefaultSpaceUID,
			CreatorID:       1,
			ObservedVersion: "100",
		}); err != nil {
			t.Errorf("project in-flight memo: %v", err)
		}
	}
	result, err := reconciler.ReconcileAll(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if result.Deleted != 0 {
		t.Fatalf("deleted = %d, want 0 while a projection lands in the snapshot window", result.Deleted)
	}
	source, err := memoryDB.GetSource(ctx, memory.SourceKindMemo, "in-flight-memo")
	if err != nil || source == nil || source.Status != memory.SourceStatusActive {
		t.Fatalf("in-flight source = %+v, err = %v; want active", source, err)
	}

	// The object never appears, so the next pass must still collect it.
	result, err = reconciler.ReconcileAll(ctx)
	if err != nil {
		t.Fatalf("second reconcile: %v", err)
	}
	if result.Deleted != 1 {
		t.Fatalf("second deleted = %d, want 1 for a source whose object is really gone", result.Deleted)
	}
}

// TestReconcileRepairsMissingVector heals the damage the old cache-hit path
// left behind: a source has chunks, its embed job is DONE, but no vector row.
func TestReconcileRepairsMissingVector(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	memosStore, memoryDB := newTestStores(t)
	owner, space := ownerAndSpace(t, memosStore)

	config, err := memoryDB.GetProviderConfig(ctx, memory.ProviderKindEmbedding)
	if err != nil || config == nil {
		if err := memoryDB.EnsureProviderDefaults(ctx); err != nil {
			t.Fatalf("ensure provider defaults: %v", err)
		}
		config, err = memoryDB.GetProviderConfig(ctx, memory.ProviderKindEmbedding)
	}
	if err != nil || config == nil {
		t.Fatalf("get provider config = %+v, err = %v", config, err)
	}
	config.Provider = provider.FakeProviderName
	config.Model = "fake-embed"
	config.Dimensions = 8
	config.Enabled = true
	if _, err := memoryDB.UpdateProviderConfig(ctx, *config, memory.AuditEntry{
		ActorKind: memory.ActorUser,
		Interface: memory.InterfaceAPI,
	}); err != nil {
		t.Fatalf("enable embedding: %v", err)
	}

	if _, err := memosStore.CreateMemo(ctx, &store.Memo{
		UID:        "memo-repair",
		CreatorID:  owner.ID,
		SpaceID:    &space.ID,
		CreatedTs:  1000,
		UpdatedTs:  1000,
		Content:    "a source whose vector was never attached",
		Visibility: store.Private,
	}); err != nil {
		t.Fatalf("create memo: %v", err)
	}

	reconciler := New(memosStore, memoryDB, Options{CreateJobs: true})
	if _, err := reconciler.ReconcileAll(ctx); err != nil {
		t.Fatalf("initial reconcile: %v", err)
	}
	// Drain the embed job without writing a vector, reproducing the state the
	// cache-hit bug produced: DONE job, chunks present, embeddings absent.
	for {
		job, err := memoryDB.ClaimNextJob(ctx, []memory.JobKind{memory.JobKindEmbed}, time.Now())
		if err != nil {
			t.Fatalf("claim job: %v", err)
		}
		if job == nil {
			break
		}
		if err := memoryDB.CompleteJob(ctx, job.ID, memory.JobOutcome{State: memory.JobStateDone}); err != nil {
			t.Fatalf("complete job: %v", err)
		}
	}

	result, err := reconciler.ReconcileAll(ctx)
	if err != nil {
		t.Fatalf("repairing reconcile: %v", err)
	}
	if result.Repaired != 1 {
		t.Fatalf("repaired = %d, want 1", result.Repaired)
	}
	job, err := memoryDB.ClaimNextJob(ctx, []memory.JobKind{memory.JobKindEmbed}, time.Now())
	if err != nil || job == nil {
		t.Fatalf("repair job = %+v, err = %v", job, err)
	}

	// A queued repair must not be queued again by the next pass.
	result, err = reconciler.ReconcileAll(ctx)
	if err != nil {
		t.Fatalf("idempotent reconcile: %v", err)
	}
	if result.Repaired != 0 {
		t.Fatalf("repaired = %d while a repair job is already queued, want 0", result.Repaired)
	}
}

// TestReconcileCatchesSameSecondEdit proves the skip fast path compares the
// sanitized hash, not just the second-granularity updated timestamp.
func TestReconcileCatchesSameSecondEdit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	memosStore, memoryDB := newTestStores(t)
	owner, space := ownerAndSpace(t, memosStore)

	updated := int64(1000)
	memo, err := memosStore.CreateMemo(ctx, &store.Memo{
		UID:        "memo-same-second",
		CreatorID:  owner.ID,
		SpaceID:    &space.ID,
		CreatedTs:  updated,
		UpdatedTs:  updated,
		Content:    "first wording",
		Visibility: store.Private,
	})
	if err != nil {
		t.Fatalf("create memo: %v", err)
	}
	reconciler := New(memosStore, memoryDB, Options{})
	if _, err := reconciler.ReconcileAll(ctx); err != nil {
		t.Fatalf("initial reconcile: %v", err)
	}

	content := "second wording, same second"
	if err := memosStore.UpdateMemo(ctx, &store.UpdateMemo{
		ID:        memo.ID,
		Content:   &content,
		UpdatedTs: &updated,
	}); err != nil {
		t.Fatalf("update memo: %v", err)
	}
	result, err := reconciler.ReconcileAll(ctx)
	if err != nil {
		t.Fatalf("second reconcile: %v", err)
	}
	if result.Changed != 1 {
		t.Fatalf("changed = %d, want 1 for a same-second edit", result.Changed)
	}
	source, err := memoryDB.GetSource(ctx, memory.SourceKindMemo, memo.UID)
	if err != nil || source == nil {
		t.Fatalf("source = %+v, err = %v", source, err)
	}
	chunks, err := memoryDB.ListSourceChunks(ctx, source.ID)
	if err != nil || len(chunks) == 0 {
		t.Fatalf("chunks = %d, err = %v", len(chunks), err)
	}
	if !strings.Contains(chunks[0].Text, "second wording") {
		t.Fatalf("chunk text = %q, want the edited wording", chunks[0].Text)
	}
}

func TestReconcilePurgesOrphanedProjections(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	memosStore, memoryDB := newTestStores(t)
	owner, space := ownerAndSpace(t, memosStore)

	memo, err := memosStore.CreateMemo(ctx, &store.Memo{
		UID:        "memo-gamma",
		CreatorID:  owner.ID,
		SpaceID:    &space.ID,
		CreatedTs:  1000,
		UpdatedTs:  1000,
		Content:    "to be removed outside the hook",
		Visibility: store.Private,
	})
	if err != nil {
		t.Fatalf("create memo: %v", err)
	}
	reconciler := New(memosStore, memoryDB, Options{})
	if _, err := reconciler.ReconcileAll(ctx); err != nil {
		t.Fatalf("initial reconcile: %v", err)
	}
	if err := memosStore.DeleteMemo(ctx, &store.DeleteMemo{ID: memo.ID}); err != nil {
		t.Fatalf("delete memo: %v", err)
	}
	result, err := reconciler.ReconcileAll(ctx)
	if err != nil {
		t.Fatalf("second reconcile: %v", err)
	}
	if result.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1", result.Deleted)
	}
	source, err := memoryDB.GetSource(ctx, memory.SourceKindMemo, memo.UID)
	if err != nil || source == nil || source.Status != memory.SourceStatusDeleted {
		t.Fatalf("source = %+v, err = %v", source, err)
	}
}
