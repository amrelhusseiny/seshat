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
	Errors    []error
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
			}, memo.Content)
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
		}, task.Title+"\n\n"+task.Description)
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
		}, eventText(event))
	}

	for kind, known := range seen {
		sources, err := r.db.ListSources(ctx, memory.FindSources{Kind: &kind})
		if err != nil {
			return result, errors.Wrapf(err, "list %s sources", kind)
		}
		for _, source := range sources {
			if known[source.SourceUID] || source.Status == memory.SourceStatusDeleted {
				continue
			}
			if _, err := r.Remove(ctx, kind, source.SourceUID, "reconcile"); err != nil {
				result.Failed++
				result.Errors = append(result.Errors, err)
				continue
			}
			result.Deleted++
		}
	}
	return result, nil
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
	}, memo.Content)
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
	}, task.Title+"\n\n"+task.Description)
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
	}, eventText(event))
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
func (r *Reconciler) project(ctx context.Context, result *Result, p memory.Projection, text string) {
	outcome, err := r.projectOne(ctx, p, text)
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

// projectOne sanitizes and chunks the text, then persists the projection.
func (r *Reconciler) projectOne(ctx context.Context, p memory.Projection, text string) (*memory.ProjectionResult, error) {
	sanitized := r.sanitizer.Sanitize(text)
	p.OriginalHash = Hash(text)
	p.SanitizedHash = Hash(sanitized.Text)
	p.SanitizerVersion = sanitized.Version
	p.Detections = sanitized.Detections
	p.Chunks = chunk.Split(sanitized.Text, r.chunk)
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
