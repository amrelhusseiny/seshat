// Package reconcile projects authoritative Memos objects (memos, tasks,
// calendar events) into the memory database.
//
// A projection is cheap and local: read the object, sanitize its text, split it
// into deterministic chunks, store hashes. It never contacts a provider and
// never blocks the user's own write. Hooks call it best-effort after a write;
// a periodic full pass repairs anything a hook missed.
package reconcile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/chunk"
	"github.com/usememos/memos/core/memory/sanitize"
	"github.com/usememos/memos/store"
)

// Options configures a Reconciler.
type Options struct {
	// Sanitizer overrides the default detector set.
	Sanitizer *sanitize.Sanitizer
	// Chunk overrides the default chunk sizes.
	Chunk chunk.Options
	// CreateJobs queues embedding work for new versions. It is off by default
	// until the provider gateway exists, so Phase 1 writes no jobs.
	CreateJobs bool
}

// Reconciler projects Memos objects into memory.db.
type Reconciler struct {
	store     *store.Store
	db        *memory.Database
	sanitizer *sanitize.Sanitizer
	chunk     chunk.Options
	jobs      bool

	mu     sync.Mutex
	spaces map[int32]string

	// afterSnapshot is a test seam. It runs after the source snapshot and
	// before authoritative objects are read, which is the window a concurrent
	// projection can land in.
	afterSnapshot func(context.Context)
}

// New builds a Reconciler.
func New(s *store.Store, db *memory.Database, options Options) *Reconciler {
	sanitizer := options.Sanitizer
	if sanitizer == nil {
		sanitizer = sanitize.New()
	}
	return &Reconciler{
		store:     s,
		db:        db,
		sanitizer: sanitizer,
		chunk:     options.Chunk,
		jobs:      options.CreateJobs,
		spaces:    map[int32]string{},
	}
}

// Result summarises a pass.
type Result struct {
	Projected int
	Changed   int
	Deleted   int
	Failed    int
	// Repaired counts sources whose chunks had no current vector and for which
	// an embedding job was queued.
	Repaired int
	Errors   []error
}

// ReconcileAll projects every memo, task and calendar event the store holds,
// then tombstones projections whose object is gone. A single bad object does
// not stop the pass; its error is collected and the next object is tried.
func (r *Reconciler) ReconcileAll(ctx context.Context) (*Result, error) {
	result := &Result{}
	seen := map[memory.SourceKind]map[string]bool{
		memory.SourceKindMemo:     {},
		memory.SourceKindTask:     {},
		memory.SourceKindCalendar: {},
	}

	// Snapshot the sources before reading the objects they project. A write
	// hook that runs during this pass inserts its source after this snapshot,
	// so it is absent from the candidate set instead of looking like an orphan
	// whose object was deleted. Reading sources first is what makes tombstoning
	// safe under concurrent projection; the next pass still collects a source
	// whose object really disappeared in this window.
	snapshot, err := r.snapshotSources(ctx)
	if err != nil {
		return result, err
	}
	// Sources touched while this pass runs are always projected normally. The
	// snapshot may be stale for them, and a skipped write would hide a hook
	// that failed at the worst moment.
	passStart := time.Now().Unix()
	if r.afterSnapshot != nil {
		r.afterSnapshot(ctx)
	}

	limit := 200
	offset := 0
	status := store.Normal
	for {
		memos, err := r.store.ListMemos(ctx, &store.FindMemo{RowStatus: &status, Limit: &limit, Offset: &offset})
		if err != nil {
			return result, errors.Wrap(err, "list memos for memory reconcile")
		}
		for _, memo := range memos {
			seen[memory.SourceKindMemo][memo.UID] = true
			r.project(ctx, result, memory.Projection{
				Kind:            memory.SourceKindMemo,
				SourceUID:       memo.UID,
				SpaceUID:        r.spaceForMemo(ctx, memo),
				CreatorID:       memo.CreatorID,
				ObservedVersion: strconv.FormatInt(memo.UpdatedTs, 10),
				CreateJobs:      r.jobs,
			}, memo.Content, priorFor(snapshot[memory.SourceKindMemo], memo.UID), passStart)
		}
		if len(memos) < limit {
			break
		}
		offset += limit
	}

	tasks, err := r.store.ListTasks(ctx, &store.FindTask{})
	if err != nil {
		return result, errors.Wrap(err, "list tasks for memory reconcile")
	}
	for _, task := range tasks {
		seen[memory.SourceKindTask][task.UID] = true
		r.project(ctx, result, memory.Projection{
			Kind:            memory.SourceKindTask,
			SourceUID:       task.UID,
			SpaceUID:        memory.DefaultSpaceUID,
			CreatorID:       task.CreatorID,
			ObservedVersion: strconv.FormatInt(task.UpdatedTs, 10),
			CreateJobs:      r.jobs,
		}, task.Title+"\n\n"+task.Description, priorFor(snapshot[memory.SourceKindTask], task.UID), passStart)
	}

	events, err := r.store.ListCalendarEvents(ctx, &store.FindCalendarEvent{})
	if err != nil {
		return result, errors.Wrap(err, "list calendar events for memory reconcile")
	}
	for _, event := range events {
		seen[memory.SourceKindCalendar][event.UID] = true
		r.project(ctx, result, memory.Projection{
			Kind:            memory.SourceKindCalendar,
			SourceUID:       event.UID,
			SpaceUID:        memory.DefaultSpaceUID,
			CreatorID:       event.CreatorID,
			ObservedVersion: strconv.FormatInt(event.UpdatedTs, 10),
			CreateJobs:      r.jobs,
		}, eventText(event), priorFor(snapshot[memory.SourceKindCalendar], event.UID), passStart)
	}

	for kind, known := range seen {
		for _, source := range snapshot[kind] {
			if known[source.uid] {
				continue
			}
			if _, err := r.Remove(ctx, kind, source.uid, "reconcile"); err != nil {
				result.Failed++
				result.Errors = append(result.Errors, err)
				continue
			}
			result.Deleted++
		}
	}
	if r.jobs {
		repaired, err := r.db.EnqueueMissingEmbeddingJobs(ctx)
		if err != nil {
			return result, errors.Wrap(err, "queue missing embedding repair")
		}
		result.Repaired = repaired
	}
	return result, nil
}

// sourceRef is what a pass remembers about an existing projection. Only the
// fields needed to skip an unchanged write and to tombstone an orphan are kept,
// so a large instance does not hold full rows in memory.
type sourceRef struct {
	uid              string
	observedVersion  string
	sanitizedHash    string
	sanitizerVersion int
	includeInMemory  bool
	lastIndexedTs    int64
	updatedTs        int64
}

// upToDate reports whether the snapshot already matches the object. A recent
// write is never skipped: its snapshot entry may predate the change.
func (s sourceRef) upToDate(p memory.Projection, now int64) bool {
	return s.observedVersion == p.ObservedVersion &&
		s.sanitizedHash == p.SanitizedHash &&
		s.sanitizerVersion == p.SanitizerVersion &&
		s.includeInMemory &&
		s.lastIndexedTs > 0 &&
		s.updatedTs < now-uncheckedWriteGraceSeconds
}

// uncheckedWriteGraceSeconds keeps recently touched sources on the write path.
const uncheckedWriteGraceSeconds = 60

func priorFor(sources map[string]sourceRef, uid string) *sourceRef {
	source, ok := sources[uid]
	if !ok {
		return nil
	}
	return &source
}

// snapshotSources records every active projection before authoritative objects
// are read. Deleted sources are skipped: Remove never needs to run twice.
func (r *Reconciler) snapshotSources(ctx context.Context) (map[memory.SourceKind]map[string]sourceRef, error) {
	snapshot := map[memory.SourceKind]map[string]sourceRef{
		memory.SourceKindMemo:     {},
		memory.SourceKindTask:     {},
		memory.SourceKindCalendar: {},
	}
	for kind := range snapshot {
		active := memory.SourceStatusActive
		find := memory.FindSources{Kind: &kind, Status: &active}
		sources, err := r.db.ListSources(ctx, find)
		if err != nil {
			return nil, errors.Wrapf(err, "list %s sources for memory reconcile", kind)
		}
		for _, source := range sources {
			snapshot[kind][source.SourceUID] = sourceRef{
				uid:              source.SourceUID,
				observedVersion:  source.ObservedVersion,
				sanitizedHash:    source.SanitizedHash,
				sanitizerVersion: source.SanitizerVer,
				includeInMemory:  source.IncludeInMemory,
				lastIndexedTs:    source.LastIndexedTs,
				updatedTs:        source.UpdatedTs,
			}
		}
	}
	return snapshot, nil
}

// Memo projects one memo by uid. A missing memo is treated as a deletion, so
// the same call serves create, update and delete hooks.
func (r *Reconciler) Memo(ctx context.Context, uid string) error {
	memo, err := r.store.GetMemo(ctx, &store.FindMemo{UID: &uid})
	if err != nil {
		return errors.Wrapf(err, "get memo %s", uid)
	}
	if memo == nil || memo.RowStatus != store.Normal {
		_, err := r.Remove(ctx, memory.SourceKindMemo, uid, "memo.deleted")
		return err
	}
	_, err = r.projectOne(ctx, memory.Projection{
		Kind:            memory.SourceKindMemo,
		SourceUID:       memo.UID,
		SpaceUID:        r.spaceForMemo(ctx, memo),
		CreatorID:       memo.CreatorID,
		ObservedVersion: strconv.FormatInt(memo.UpdatedTs, 10),
		CreateJobs:      r.jobs,
	}, memo.Content, nil, 0)
	return err
}

// Task projects one task by uid.
func (r *Reconciler) Task(ctx context.Context, uid string) error {
	task, err := r.store.GetTask(ctx, &store.FindTask{UID: &uid})
	if err != nil {
		return errors.Wrapf(err, "get task %s", uid)
	}
	if task == nil {
		_, err := r.Remove(ctx, memory.SourceKindTask, uid, "task.deleted")
		return err
	}
	_, err = r.projectOne(ctx, memory.Projection{
		Kind:            memory.SourceKindTask,
		SourceUID:       task.UID,
		SpaceUID:        memory.DefaultSpaceUID,
		CreatorID:       task.CreatorID,
		ObservedVersion: strconv.FormatInt(task.UpdatedTs, 10),
		CreateJobs:      r.jobs,
	}, task.Title+"\n\n"+task.Description, nil, 0)
	return err
}

// CalendarEvent projects one event by uid.
func (r *Reconciler) CalendarEvent(ctx context.Context, uid string) error {
	event, err := r.store.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &uid})
	if err != nil {
		return errors.Wrapf(err, "get calendar event %s", uid)
	}
	if event == nil {
		_, err := r.Remove(ctx, memory.SourceKindCalendar, uid, "calendar.deleted")
		return err
	}
	_, err = r.projectOne(ctx, memory.Projection{
		Kind:            memory.SourceKindCalendar,
		SourceUID:       event.UID,
		SpaceUID:        memory.DefaultSpaceUID,
		CreatorID:       event.CreatorID,
		ObservedVersion: strconv.FormatInt(event.UpdatedTs, 10),
		CreateJobs:      r.jobs,
	}, eventText(event), nil, 0)
	return err
}

// Remove tombstones the projection of a deleted object. Dependency analysis
// over derived memories arrives with the memory tables; in Phase 1 the
// projection and its provenance anchors are kept and the AI text is purged.
func (r *Reconciler) Remove(ctx context.Context, kind memory.SourceKind, uid, reason string) (*memory.Source, error) {
	return r.db.MarkSourceDeleted(ctx, kind, uid, &memory.AuditEntry{
		ActorKind:  memory.ActorSystem,
		Interface:  memory.InterfaceWorker,
		Action:     "source.deleted",
		TargetKind: "source",
		TargetID:   string(kind) + "/" + uid,
		Detail:     map[string]any{"reason": reason},
	})
}

// project prepares a projection and records the outcome.
func (r *Reconciler) project(ctx context.Context, result *Result, p memory.Projection, text string, prior *sourceRef, now int64) {
	outcome, err := r.projectOne(ctx, p, text, prior, now)
	if err != nil {
		result.Failed++
		if len(result.Errors) < 20 {
			result.Errors = append(result.Errors, err)
		}
		return
	}
	result.Projected++
	if outcome.Changed {
		result.Changed++
	}
}

// projectOne sanitizes and chunks the text, then persists the projection. When
// the snapshot already matches, it returns without opening a write transaction;
// a full pass over an idle instance then costs reads and parsing only.
func (r *Reconciler) projectOne(ctx context.Context, p memory.Projection, text string, prior *sourceRef, now int64) (*memory.ProjectionResult, error) {
	sanitized := r.sanitizer.Sanitize(text)
	p.OriginalHash = Hash(text)
	p.SanitizedHash = Hash(sanitized.Text)
	p.SanitizerVersion = sanitized.Version
	p.Detections = sanitized.Detections
	p.Chunks = chunk.Split(sanitized.Text, r.chunk)
	if prior != nil && prior.upToDate(p, now) {
		return &memory.ProjectionResult{Changed: false}, nil
	}
	return r.db.Project(ctx, p)
}

// spaceForMemo maps a Memos space to a memory space. Memos in no space land in
// the default space; a memos space keeps its own boundary so retrieval cannot
// silently widen.
func (r *Reconciler) spaceForMemo(ctx context.Context, memo *store.Memo) string {
	if memo.SpaceID == nil {
		return memory.DefaultSpaceUID
	}
	r.mu.Lock()
	uid, ok := r.spaces[*memo.SpaceID]
	r.mu.Unlock()
	if ok {
		return uid
	}
	space, err := r.store.GetSpace(ctx, &store.FindSpace{ID: memo.SpaceID})
	if err != nil || space == nil {
		return memory.DefaultSpaceUID
	}
	uid = "space-" + space.UID
	r.mu.Lock()
	r.spaces[*memo.SpaceID] = uid
	r.mu.Unlock()
	if _, err := r.db.EnsureSpace(ctx, uid, space.Title, space.Description); err != nil {
		return memory.DefaultSpaceUID
	}
	return uid
}

func eventText(event *store.CalendarEvent) string {
	parts := make([]string, 0, 3)
	if title := strings.TrimSpace(event.Title); title != "" {
		parts = append(parts, title)
	}
	if location := strings.TrimSpace(event.Location); location != "" {
		parts = append(parts, location)
	}
	if description := strings.TrimSpace(event.Description); description != "" {
		parts = append(parts, description)
	}
	return strings.Join(parts, "\n\n")
}

// Hash is the content address used for original and sanitized text.
func Hash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
