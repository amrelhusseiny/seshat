package memory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/usememos/memos/core/memory/chunk"
	"github.com/usememos/memos/core/memory/sanitize"
)

func newTestDatabase(t *testing.T) *Database {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("open memory database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.EnsureDefaultSpace(context.Background()); err != nil {
		t.Fatalf("ensure default space: %v", err)
	}
	return db
}

func testProjection(uid, text string) Projection {
	return Projection{
		Kind:             SourceKindMemo,
		SourceUID:        uid,
		SpaceUID:         DefaultSpaceUID,
		CreatorID:        1,
		ObservedVersion:  "100",
		OriginalHash:     "original-hash",
		SanitizedHash:    "sanitized-hash",
		SanitizerVersion: sanitize.Version,
		Detections:       []sanitize.Detection{{Kind: sanitize.KindIBAN, Count: 1}},
		Chunks:           chunk.Split(text, chunk.Options{}),
	}
}

func TestOpenMigratesAndReopens(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "memory.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	version, err := db.SchemaVersion(context.Background())
	if err != nil {
		t.Fatalf("schema version: %v", err)
	}
	if version != "05" {
		t.Fatalf("schema version = %q, want 05", version)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	version, err = reopened.SchemaVersion(context.Background())
	if err != nil || version != "05" {
		t.Fatalf("reopened schema version = %q, err = %v", version, err)
	}
}

func TestBackupProducesStandaloneDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	if _, err := db.Project(ctx, testProjection("memo-backup", "hello world")); err != nil {
		t.Fatalf("project: %v", err)
	}
	dest := filepath.Join(t.TempDir(), "backup.db")
	if err := db.Backup(ctx, dest); err != nil {
		t.Fatalf("backup: %v", err)
	}
	if info, err := os.Stat(dest); err != nil || info.Size() == 0 {
		t.Fatalf("backup file missing or empty: %v", err)
	}
	copied, err := Open(dest)
	if err != nil {
		t.Fatalf("open backup: %v", err)
	}
	defer copied.Close()
	source, err := copied.GetSource(ctx, SourceKindMemo, "memo-backup")
	if err != nil || source == nil {
		t.Fatalf("source in backup = %+v, err = %v", source, err)
	}
}

func TestProjectCreatesVersionChunksAndAudit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	result, err := db.Project(ctx, testProjection("memo-1", "first\n\nsecond"))
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if !result.Changed || result.Version == nil {
		t.Fatalf("result = %+v, want a new version", result)
	}
	if got := result.Version.SanitizedHash; got != "sanitized-hash" {
		t.Fatalf("version sanitized hash = %q", got)
	}
	chunks, err := db.ListSourceChunks(ctx, result.Source.ID)
	if err != nil {
		t.Fatalf("list chunks: %v", err)
	}
	if len(chunks) != 1 {
		t.Fatalf("chunks = %d, want 1 packed chunk", len(chunks))
	}
	events, err := db.ListAudit(ctx, FindAudit{TargetKind: stringPtr("source")})
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(events) != 1 || events[0].Action != "source.created" {
		t.Fatalf("audit = %+v, want one source.created", events)
	}
	if events[0].Detail == "" || events[0].Detail == "{}" {
		t.Fatalf("audit detail is empty: %q", events[0].Detail)
	}
}

func TestProjectUnchangedDoesNotCreateVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	if _, err := db.Project(ctx, testProjection("memo-1", "same")); err != nil {
		t.Fatalf("first project: %v", err)
	}
	result, err := db.Project(ctx, testProjection("memo-1", "same"))
	if err != nil {
		t.Fatalf("second project: %v", err)
	}
	if result.Changed || result.Version != nil {
		t.Fatalf("unchanged projection reported change: %+v", result)
	}
	var versions int
	if err := db.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM source_version`).Scan(&versions); err != nil {
		t.Fatalf("count versions: %v", err)
	}
	if versions != 1 {
		t.Fatalf("versions = %d, want 1", versions)
	}
}

func TestProjectChangedReplacesChunks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	first, err := db.Project(ctx, testProjection("memo-1", "old text"))
	if err != nil {
		t.Fatalf("first project: %v", err)
	}
	updated := testProjection("memo-1", "much newer text")
	updated.ObservedVersion = "200"
	updated.SanitizedHash = "new-sanitized-hash"
	second, err := db.Project(ctx, updated)
	if err != nil {
		t.Fatalf("second project: %v", err)
	}
	if !second.Changed || second.Version == nil {
		t.Fatalf("update did not report a new version: %+v", second)
	}
	if first.Version.Version == second.Version.Version {
		t.Fatalf("version key did not change: %q", second.Version.Version)
	}
	chunks, err := db.ListSourceChunks(ctx, second.Source.ID)
	if err != nil {
		t.Fatalf("list chunks: %v", err)
	}
	if len(chunks) != 1 || chunks[0].Text != "much newer text" {
		t.Fatalf("chunks = %+v, want the new text only", chunks)
	}
}

func TestExcludePurgesTextAndIncludeRestoresProjection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	result, err := db.Project(ctx, testProjection("memo-1", "private text"))
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	include := false
	excluded, err := db.UpdateSourceControls(ctx, SourceKindMemo, "memo-1", SourceControls{IncludeInMemory: &include}, AuditEntry{
		ActorKind: ActorUser,
		ActorID:   "1",
		Interface: InterfaceGUI,
	})
	if err != nil {
		t.Fatalf("exclude: %v", err)
	}
	if excluded.Status != SourceStatusExcluded || excluded.IncludeInMemory {
		t.Fatalf("excluded source = %+v", excluded)
	}
	chunks, err := db.ListSourceChunks(ctx, result.Source.ID)
	if err != nil {
		t.Fatalf("list chunks: %v", err)
	}
	if len(chunks) != 0 {
		t.Fatalf("excluded source kept %d chunks", len(chunks))
	}
	var versions int
	if err := db.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM source_version WHERE source_id = ?`, result.Source.ID).Scan(&versions); err != nil {
		t.Fatalf("count versions: %v", err)
	}
	if versions != 1 {
		t.Fatalf("provenance version rows = %d, want 1", versions)
	}
	events, err := db.ListAudit(ctx, FindAudit{Action: stringPtr("source.excluded")})
	if err != nil || len(events) != 1 {
		t.Fatalf("exclusion audit = %+v, err = %v", events, err)
	}
	if events[0].ActorKind != ActorUser || events[0].Interface != InterfaceGUI {
		t.Fatalf("audit actor = %+v", events[0])
	}

	restore := true
	if _, err := db.UpdateSourceControls(ctx, SourceKindMemo, "memo-1", SourceControls{IncludeInMemory: &restore}, AuditEntry{
		ActorKind: ActorUser,
		ActorID:   "1",
		Interface: InterfaceGUI,
	}); err != nil {
		t.Fatalf("include: %v", err)
	}
	if _, err := db.Project(ctx, testProjection("memo-1", "private text")); err != nil {
		t.Fatalf("reproject: %v", err)
	}
	chunks, err = db.ListSourceChunks(ctx, result.Source.ID)
	if err != nil || len(chunks) != 1 {
		t.Fatalf("restored chunks = %+v, err = %v", chunks, err)
	}
}

func TestDeleteKeepsTombstoneAndProvenance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	result, err := db.Project(ctx, testProjection("memo-1", "text"))
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	deleted, err := db.MarkSourceDeleted(ctx, SourceKindMemo, "memo-1", nil)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if deleted == nil || deleted.Status != SourceStatusDeleted {
		t.Fatalf("deleted source = %+v", deleted)
	}
	chunks, err := db.ListSourceChunks(ctx, result.Source.ID)
	if err != nil || len(chunks) != 0 {
		t.Fatalf("deleted source kept chunks: %+v, err = %v", chunks, err)
	}
	var versions int
	if err := db.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM source_version WHERE source_id = ?`, result.Source.ID).Scan(&versions); err != nil {
		t.Fatalf("count versions: %v", err)
	}
	if versions != 1 {
		t.Fatalf("provenance version rows = %d, want 1", versions)
	}

	restored, err := db.Project(ctx, testProjection("memo-1", "text"))
	if err != nil {
		t.Fatalf("reproject: %v", err)
	}
	if restored.Source.Status != SourceStatusActive || !restored.Source.IncludeInMemory {
		t.Fatalf("restored source = %+v", restored.Source)
	}
}

func TestJobsSupersedeObsoleteVersions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	source, err := db.Project(ctx, testProjection("memo-1", "v1"))
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	first, err := db.Enqueue(ctx, EnqueueJob{Kind: JobKindEmbed, SourceID: &source.Source.ID, SourceVersion: "v1"})
	if err != nil {
		t.Fatalf("enqueue first: %v", err)
	}
	second, err := db.Enqueue(ctx, EnqueueJob{Kind: JobKindEmbed, SourceID: &source.Source.ID, SourceVersion: "v2"})
	if err != nil {
		t.Fatalf("enqueue second: %v", err)
	}
	stale, err := db.GetJob(ctx, first.ID)
	if err != nil {
		t.Fatalf("get stale job: %v", err)
	}
	if stale.State != JobStateSuperseded {
		t.Fatalf("stale job state = %s, want SUPERSEDED", stale.State)
	}
	claimed, err := db.ClaimNextJob(ctx, []JobKind{JobKindEmbed}, db.now())
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed == nil || claimed.ID != second.ID || claimed.State != JobStateRunning {
		t.Fatalf("claimed = %+v, want the new job running", claimed)
	}
	current, err := db.SourceVersionIsCurrent(ctx, source.Source.ID, "v1")
	if err != nil {
		t.Fatalf("current check: %v", err)
	}
	if current {
		t.Fatal("superseded source version reported current")
	}
	if err := db.CompleteJob(ctx, claimed.ID, JobOutcome{State: JobStateDone}); err != nil {
		t.Fatalf("complete: %v", err)
	}
}

func TestAuditIsAppendOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	event, err := db.AppendAudit(ctx, AuditEntry{
		Action:     "test.event",
		TargetKind: "source",
		TargetID:   "memo/1",
	})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	if _, err := db.DB().ExecContext(ctx, `UPDATE audit_event SET action = 'tampered' WHERE id = ?`, event.ID); err == nil {
		t.Fatal("audit update succeeded; append-only trigger is missing")
	}
	if _, err := db.DB().ExecContext(ctx, `DELETE FROM audit_event WHERE id = ?`, event.ID); err == nil {
		t.Fatal("audit delete succeeded; append-only trigger is missing")
	}
}

func TestOverviewCounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	if _, err := db.Project(ctx, testProjection("memo-1", "one")); err != nil {
		t.Fatalf("project: %v", err)
	}
	overview, err := db.GetOverview(ctx)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if overview.Sources != 1 || overview.Memos != 1 || overview.Chunks != 1 {
		t.Fatalf("overview = %+v", overview)
	}
}

func TestSpacesAreUniqueAndUpdatable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	space, err := db.CreateSpace(ctx, "work", "work", "Work notes")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := db.CreateSpace(ctx, "work", "work again", ""); err == nil {
		t.Fatal("duplicate space uid was accepted")
	}
	space.Description = "Updated"
	if err := db.UpdateSpace(ctx, space); err != nil {
		t.Fatalf("update: %v", err)
	}
	spaces, err := db.ListSpaces(ctx, true)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(spaces) != 2 {
		t.Fatalf("spaces = %d, want personal and work", len(spaces))
	}
}

func stringPtr(value string) *string { return &value }

// TestMigrationsAreOrderedAndUnique guards the append-only rule: versions must
// sort in the order they were written and a version may never be reused.
func TestMigrationsAreOrderedAndUnique(t *testing.T) {
	t.Parallel()
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	seenVersion := map[string]string{}
	previous := ""
	for _, entry := range entries {
		version, name, ok := strings.Cut(strings.TrimSuffix(entry.Name(), ".sql"), "__")
		if !ok {
			t.Fatalf("migration %q does not follow <version>__<name>.sql", entry.Name())
		}
		if previous != "" && version <= previous {
			t.Fatalf("migration %q is not after %q", entry.Name(), previous)
		}
		if other, exists := seenVersion[version]; exists {
			t.Fatalf("version %q is used by %q and %q", version, other, name)
		}
		seenVersion[version] = name
		previous = version
	}
	if len(seenVersion) == 0 {
		t.Fatal("no migrations are embedded")
	}
}
