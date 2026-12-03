package memory

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/usememos/memos/core/memory/bundle"
)

func TestExportBundleRoundTripsDerivedMemory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	source := newTestDatabase(t)
	if _, err := source.Project(ctx, testProjection("memo-round-trip", "The office is in Berlin. I prefer tea.")); err != nil {
		t.Fatalf("project: %v", err)
	}
	chunks, err := source.ListSourceChunks(ctx, mustSourceID(t, ctx, source, "memo-round-trip"))
	if err != nil || len(chunks) == 0 {
		t.Fatalf("chunks = %+v, err = %v", chunks, err)
	}
	created, err := source.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID:   DefaultSpaceUID,
		CreatorID:  1,
		Kind:       MemoryKindPreference,
		Title:      "Morning drink",
		Content:    "Prefers tea in the morning.",
		Confidence: 0.9,
		Origin:     MemoryOriginManual,
		Actor:      AuditEntry{ActorKind: ActorUser, ActorID: "users/1", Interface: InterfaceAPI},
		Evidence: []EvidenceRef{{
			SourceKind: SourceKindMemo,
			SourceUID:  "memo-round-trip",
			ChunkID:    &chunks[0].ID,
		}},
	})
	if err != nil {
		t.Fatalf("create memory: %v", err)
	}

	exported, err := source.ExportBundle(ctx, ExportBundleOptions{
		CreatorID:        1,
		CreatorUsername:  "demo",
		GeneratorName:    "memos",
		GeneratorVersion: "test",
	})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if len(exported.Memories) != 1 || exported.Memories[0].UID != created.Memory.UID {
		t.Fatalf("exported memories = %+v", exported.Memories)
	}
	if len(exported.MemoryVersions) != 1 || len(exported.Provenance) != 1 {
		t.Fatalf("versions = %+v, provenance = %+v", exported.MemoryVersions, exported.Provenance)
	}
	if len(exported.Chunks) != 0 || len(exported.Embeddings) != 0 {
		t.Fatalf("a derived-important bundle carried rebuildable data")
	}
	if !exported.Manifest.Sections.DerivedImportant || exported.Manifest.Sections.DerivedRebuildable {
		t.Fatalf("sections = %+v", exported.Manifest.Sections)
	}

	destination := newTestDatabase(t)
	report, err := destination.ImportBundle(ctx, exported, ImportBundleOptions{
		CreatorID: 9,
		Actor:     AuditEntry{ActorKind: ActorImport, ActorID: "users/9", Interface: InterfaceImport},
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if report.Memories != 1 || report.Provenance != 1 || report.MemoryVersions != 1 {
		t.Fatalf("report = %+v", report)
	}
	detail, err := destination.GetMemory(ctx, exported.Memories[0].UID)
	if err != nil {
		t.Fatalf("read imported memory: %v", err)
	}
	if detail.Memory.Content != created.Memory.Content {
		t.Fatalf("content = %q", detail.Memory.Content)
	}
	if detail.Memory.CreatorID != 9 {
		t.Fatalf("creator = %d, want the importer", detail.Memory.CreatorID)
	}
	if len(detail.Evidence) != 1 || detail.Evidence[0].SourceUID != "memo-round-trip" {
		t.Fatalf("evidence = %+v", detail.Evidence)
	}
	if !detail.Evidence[0].Usable {
		t.Fatalf("imported evidence is not usable: %+v", detail.Evidence[0])
	}

	// Restoring the same bundle again must not duplicate anything.
	again, err := destination.ImportBundle(ctx, exported, ImportBundleOptions{CreatorID: 9})
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	memories, err := destination.ListMemories(ctx, FindMemories{CreatorID: ptrInt32(9)})
	if err != nil {
		t.Fatalf("list memories: %v", err)
	}
	if len(memories) != 1 {
		t.Fatalf("memories after second import = %d, want 1 (report %+v)", len(memories), again)
	}
}

func TestExportBundleCarriesVectorsOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	if _, err := db.Project(ctx, testProjection("memo-vectors", "A short note for chunking.")); err != nil {
		t.Fatalf("project: %v", err)
	}
	exported, err := db.ExportBundle(ctx, ExportBundleOptions{CreatorID: 1, IncludeVectors: true})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if len(exported.Chunks) == 0 {
		t.Fatalf("a rebuildable bundle carried no chunks")
	}
	if !exported.Manifest.Sections.DerivedRebuildable {
		t.Fatalf("sections = %+v", exported.Manifest.Sections)
	}
	for _, chunk := range exported.Chunks {
		if strings.Contains(chunk.Text, "4111") {
			t.Fatalf("a chunk carried unsanitized sensitive text")
		}
	}
}

func TestExportBundleNeverCarriesProviderCredentials(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	if err := db.EnsureProviderDefaults(ctx); err != nil {
		t.Fatalf("ensure provider defaults: %v", err)
	}
	exported, err := db.ExportBundle(ctx, ExportBundleOptions{CreatorID: 1, IncludeSettings: true})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	encoded, err := json.Marshal(exported)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, forbidden := range []string{"credential", "apiKey", "api_key", "sk-"} {
		if strings.Contains(strings.ToLower(string(encoded)), strings.ToLower(forbidden)) {
			t.Fatalf("bundle contains %q", forbidden)
		}
	}
	if len(exported.Providers) == 0 {
		t.Fatalf("settings were requested but no provider config was exported")
	}
}

func TestImportBundleRejectsForeignFormat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	broken := &bundle.Bundle{Manifest: bundle.Manifest{Format: "something-else", FormatVersion: "1.0"}}
	if _, err := db.ImportBundle(ctx, broken, ImportBundleOptions{CreatorID: 1}); err == nil {
		t.Fatalf("expected a format error")
	}
}

func TestTimelineMergesLayersNewestFirst(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	if _, err := db.Project(ctx, testProjection("memo-timeline", "Timeline text.")); err != nil {
		t.Fatalf("project: %v", err)
	}
	if _, err := db.CreateMemory(ctx, CreateMemoryInput{
		SpaceUID:  DefaultSpaceUID,
		CreatorID: 1,
		Kind:      MemoryKindFact,
		Title:     "A fact",
		Content:   "Something true.",
		Origin:    MemoryOriginManual,
		Actor:     auditForTest(),
	}); err != nil {
		t.Fatalf("create memory: %v", err)
	}
	entries, err := db.ListTimeline(ctx, FindTimeline{CreatorID: ptrInt32(1), Limit: 20})
	if err != nil {
		t.Fatalf("timeline: %v", err)
	}
	kinds := map[string]bool{}
	for _, entry := range entries {
		kinds[entry.Kind] = true
	}
	if !kinds["memory"] || !kinds["source"] {
		t.Fatalf("timeline kinds = %+v", kinds)
	}
	for i := 1; i < len(entries); i++ {
		if entries[i-1].TS < entries[i].TS {
			t.Fatalf("timeline is not newest first at %d: %+v", i, entries)
		}
	}
}

func TestImportAttributesRestoredAuditToTheImporter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDatabase(t)
	forged := &bundle.Bundle{
		Manifest: bundle.NewManifest("test", "test", bundle.Scope{User: "users/1"},
			bundle.Sections{DerivedImportant: true}, bundle.Counts{AuditEvents: 1}, time.Unix(1_700_000_000, 0)),
		AuditEvents: []bundle.AuditEvent{{
			TS:         1_700_000_000,
			ActorKind:  ActorUser,
			ActorID:    "users/1",
			Interface:  InterfaceAPI,
			Action:     "provider.credential_updated",
			TargetKind: "provider",
			TargetID:   "embedding",
		}},
	}
	if _, err := db.ImportBundle(ctx, forged, ImportBundleOptions{
		CreatorID: 7,
		Actor:     AuditEntry{ActorKind: ActorImport, ActorID: "users/7", Interface: InterfaceImport},
	}); err != nil {
		t.Fatalf("import: %v", err)
	}
	events, err := db.ListAudit(ctx, FindAudit{})
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	found := false
	for _, event := range events {
		if event.Action != "provider.credential_updated" {
			continue
		}
		found = true
		if event.ActorKind != ActorImport || event.ActorID != "7" {
			t.Fatalf("restored audit claims actor %q/%q, want import/7", event.ActorKind, event.ActorID)
		}
		if event.Interface != InterfaceImport {
			t.Fatalf("restored audit interface = %q, want import", event.Interface)
		}
	}
	if !found {
		t.Fatal("the restored audit event was not imported")
	}
}

func mustSourceID(t *testing.T, ctx context.Context, db *Database, uid string) int64 {
	t.Helper()
	source, err := db.GetSource(ctx, SourceKindMemo, uid)
	if err != nil || source == nil {
		t.Fatalf("source %s = %+v, err = %v", uid, source, err)
	}
	return source.ID
}

func ptrInt32(value int32) *int32 {
	return &value
}
