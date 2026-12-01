package memory

import "github.com/usememos/memos/core/memory/sanitize"

// SourceKind names the authoritative object a source projects.
type SourceKind string

const (
	SourceKindMemo     SourceKind = "memo"
	SourceKindTask     SourceKind = "task"
	SourceKindCalendar SourceKind = "calendar"
	SourceKindExternal SourceKind = "external"
)

// Valid reports whether the kind is recognized.
func (k SourceKind) Valid() bool {
	switch k {
	case SourceKindMemo, SourceKindTask, SourceKindCalendar, SourceKindExternal:
		return true
	default:
		return false
	}
}

// SourceStatus is the lifecycle of a projection.
type SourceStatus string

const (
	// SourceStatusActive is a source AI processing may use.
	SourceStatusActive SourceStatus = "active"
	// SourceStatusExcluded is a source the user removed from AI memory. Its
	// chunks are purged; the projection and hashes stay for audit.
	SourceStatusExcluded SourceStatus = "excluded"
	// SourceStatusDeleted marks an authoritative object that no longer
	// exists. The projection stays as a tombstone so provenance can resolve.
	SourceStatusDeleted SourceStatus = "deleted"
)

// Source is one authoritative object projected into the memory system.
type Source struct {
	ID               int64
	Kind             SourceKind
	SourceUID        string
	SpaceUID         string
	CreatorID        int32
	ObservedVersion  string
	OriginalHash     string
	SanitizedHash    string
	SanitizerVer     int
	Detections       []sanitize.Detection
	IncludeInMemory  bool
	AllowDreaming    bool
	Status           SourceStatus
	CreatedTs        int64
	UpdatedTs        int64
	LastIndexedTs    int64
	ExternalExposure string
}

// SourceVersion is one observed version of a source. It carries hashes and
// detection metadata only; the text lives in disposable chunks.
type SourceVersion struct {
	ID              int64
	SourceID        int64
	Version         string
	OriginalHash    string
	SanitizedHash   string
	SanitizerVer    int
	Detections      []sanitize.Detection
	ProcessingState string
	CreatedTs       int64
}

// Chunk is a piece of sanitized text prepared for embedding and extraction.
type Chunk struct {
	ID        int64
	SourceID  int64
	VersionID int64
	Ordinal   int
	Text      string
	Hash      string
	Start     int
	End       int
}

// FindSources selects projections.
type FindSources struct {
	Kind      *SourceKind
	Status    *SourceStatus
	SpaceUID  *string
	CreatorID *int32
	Limit     *int
	Offset    *int
}

// Space is a logical memory namespace.
type Space struct {
	ID          int64
	UID         string
	Name        string
	Description string
	Archived    bool
	CreatedTs   int64
	UpdatedTs   int64
}

// JobKind names a unit of background work.
type JobKind string

const (
	JobKindEmbed   JobKind = "embed"
	JobKindExtract JobKind = "extract"
	JobKindDream   JobKind = "dream"
	JobKindReindex JobKind = "reindex"
)

// JobState is the durable lifecycle of a job.
type JobState string

const (
	JobStateQueued     JobState = "QUEUED"
	JobStateRunning    JobState = "RUNNING"
	JobStateRetryWait  JobState = "RETRY_WAIT"
	JobStateDone       JobState = "DONE"
	JobStateFailed     JobState = "FAILED"
	JobStateSuperseded JobState = "SUPERSEDED"
	JobStateCancelled  JobState = "CANCELLED"
	// JobStateCompletedWithErrors means part of the work committed and part
	// did not. It is never reported as success.
	JobStateCompletedWithErrors JobState = "COMPLETED_WITH_ERRORS"
)

// IsTerminal reports whether a job will not run again without user action.
func (s JobState) IsTerminal() bool {
	switch s {
	case JobStateDone, JobStateFailed, JobStateSuperseded, JobStateCancelled, JobStateCompletedWithErrors:
		return true
	default:
		return false
	}
}

// Job is one durable queue entry.
type Job struct {
	ID            int64
	UID           string
	Kind          JobKind
	SourceID      *int64
	SourceVersion string
	State         JobState
	// Payload carries work-specific identifiers, never text.
	Payload       string
	Attempts      int
	NextRunTs     int64
	ErrorCode     string
	ErrorMessage  string
	CorrelationID string
	CreatedTs     int64
	UpdatedTs     int64
}

// EnqueueJob describes a job to add.
type EnqueueJob struct {
	Kind          JobKind
	SourceID      *int64
	SourceVersion string
	CorrelationID string
	// Payload is a small JSON object naming what the job works on. It never
	// contains source text.
	Payload string
}

// AuditEvent is one append-only record of a memory mutation or decision.
type AuditEvent struct {
	ID            int64
	Ts            int64
	ActorKind     string
	ActorID       string
	Interface     string
	Action        string
	TargetKind    string
	TargetID      string
	BeforeHash    string
	AfterHash     string
	Detail        string
	CorrelationID string
}

// FindAudit selects audit events.
type FindAudit struct {
	TargetKind *string
	TargetID   *string
	Action     *string
	Limit      *int
	Offset     *int
}
