package test

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/core/memoexport"
	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/chunk"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

// enableMemory opens the memory subsystem for a test service and gives it a
// fresh database.
func enableMemory(t *testing.T, ts *TestService) *memory.Database {
	t.Helper()
	db, err := memory.Open(filepath.Join(t.TempDir(), "memory.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.EnsureDefaultSpace(context.Background())
	require.NoError(t, err)
	require.NoError(t, db.EnsureProviderDefaults(context.Background()))
	ts.Service.Memory = db
	return db
}

func projectArchiveSource(t *testing.T, db *memory.Database, uid string, creatorID int32, text string) {
	t.Helper()
	_, err := db.Project(context.Background(), memory.Projection{
		Kind:             memory.SourceKindMemo,
		SourceUID:        uid,
		SpaceUID:         memory.DefaultSpaceUID,
		CreatorID:        creatorID,
		ObservedVersion:  "100",
		OriginalHash:     "original-" + uid,
		SanitizedHash:    "sanitized-" + uid,
		SanitizerVersion: 1,
		Chunks:           chunk.Split(text, chunk.Options{}),
	})
	require.NoError(t, err)
}

func archiveWithMemory(t *testing.T, ts *TestService, db *memory.Database, owner *store.User, includeVectors bool) *memoexport.File {
	t.Helper()
	projectArchiveSource(t, db, "memo-archive-memory", owner.ID, "The office is in Berlin.")
	_, err := db.CreateMemory(context.Background(), memory.CreateMemoryInput{
		SpaceUID:  memory.DefaultSpaceUID,
		CreatorID: owner.ID,
		Kind:      memory.MemoryKindFact,
		Title:     "Office",
		Content:   "The office is in Berlin.",
		Origin:    memory.MemoryOriginManual,
		Actor:     memory.AuditEntry{ActorKind: memory.ActorUser, ActorID: "1", Interface: memory.InterfaceAPI},
		Evidence: []memory.EvidenceRef{{
			SourceKind: memory.SourceKindMemo,
			SourceUID:  "memo-archive-memory",
		}},
	})
	require.NoError(t, err)

	var buffer bytes.Buffer
	require.NoError(t, ts.Service.WriteMemoExport(context.Background(), owner, &buffer, time.Now(), memoexport.ExportOptions{
		IncludeMemoryVectors: includeVectors,
	}))
	return readArchive(t, buffer.Bytes())
}

func TestMemoArchiveCarriesMemoryAndRestoresIt(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	db := enableMemory(t, ts)
	ctx := context.Background()

	owner, err := ts.CreateRegularUser(ctx, "memory-exporter")
	require.NoError(t, err)
	ownerCtx := ts.CreateUserContext(ctx, owner.ID)
	_, err = ts.Service.CreateMemo(ownerCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: "The office is in Berlin.", Visibility: apipb.Visibility_PUBLIC}})
	require.NoError(t, err)

	archive := archiveWithMemory(t, ts, db, owner, false)
	require.NotNil(t, archive.Memory)
	require.True(t, archive.Manifest.Sections.Canonical)
	require.True(t, archive.Manifest.Sections.DerivedImportant)
	require.False(t, archive.Manifest.Sections.DerivedRebuildable)
	require.Len(t, archive.Memory.Memories, 1)
	require.NotEmpty(t, archive.Memory.Provenance)

	// The plan reports the memory the archive carries.
	importer, err := ts.CreateRegularUser(ctx, "memory-importer")
	require.NoError(t, err)
	importerCtx := ts.CreateUserContext(ctx, importer.ID)
	plan, err := ts.Service.PlanMemoImport(importerCtx, importer, archive)
	require.NoError(t, err)
	require.True(t, plan.HasMemory)
	require.Equal(t, int32(1), plan.Memory.Memories)

	report, err := ts.Service.ImportMemoExport(importerCtx, importer, archive, apipb.ImportMemosRequest_SKIP, apipb.MemoryRestoreMode_MEMORY_RESTORE_MODE_IMPORTANT)
	require.NoError(t, err)
	require.NotNil(t, report.MemoryReport)
	require.Equal(t, int32(1), report.MemoryReport.Memories)

	list, err := ts.Service.ListMemories(importerCtx, &apipb.ListMemoriesRequest{})
	require.NoError(t, err)
	require.Len(t, list.Memories, 1)
	require.Equal(t, "The office is in Berlin.", list.Memories[0].Content)
}

func TestMemoArchiveRestoreCanSkipMemory(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	db := enableMemory(t, ts)
	ctx := context.Background()

	owner, err := ts.CreateRegularUser(ctx, "memory-exporter")
	require.NoError(t, err)
	ownerCtx := ts.CreateUserContext(ctx, owner.ID)
	_, err = ts.Service.CreateMemo(ownerCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: "A canonical memo.", Visibility: apipb.Visibility_PUBLIC}})
	require.NoError(t, err)
	archive := archiveWithMemory(t, ts, db, owner, false)

	importer, err := ts.CreateRegularUser(ctx, "memory-importer")
	require.NoError(t, err)
	importerCtx := ts.CreateUserContext(ctx, importer.ID)
	report, err := ts.Service.ImportMemoExport(importerCtx, importer, archive, apipb.ImportMemosRequest_SKIP, apipb.MemoryRestoreMode_MEMORY_RESTORE_MODE_NONE)
	require.NoError(t, err)
	require.Nil(t, report.MemoryReport)
	require.Equal(t, int32(1), report.Created)

	list, err := ts.Service.ListMemories(importerCtx, &apipb.ListMemoriesRequest{})
	require.NoError(t, err)
	require.Empty(t, list.Memories)
}

func TestMemoArchiveVectorsAreOptIn(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	db := enableMemory(t, ts)
	ctx := context.Background()

	owner, err := ts.CreateRegularUser(ctx, "memory-exporter")
	require.NoError(t, err)
	ownerCtx := ts.CreateUserContext(ctx, owner.ID)
	_, err = ts.Service.CreateMemo(ownerCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: "A memo with chunks.", Visibility: apipb.Visibility_PUBLIC}})
	require.NoError(t, err)

	archive := archiveWithMemory(t, ts, db, owner, true)
	require.NotNil(t, archive.Memory)
	require.True(t, archive.Manifest.Sections.DerivedRebuildable)
	require.NotEmpty(t, archive.Memory.Chunks)
}
