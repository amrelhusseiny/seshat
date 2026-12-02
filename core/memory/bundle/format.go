// Package bundle defines the portable memory archive format.
//
// A bundle is a logical snapshot, not a copy of the database file. It names
// things by uid and by source reference, so restoring it into an instance with a
// different schema history or different numeric ids still lands on the same
// objects. The manifest states which sections are present:
//
//   - canonical: the Memos objects the archive also carries. The memory bundle
//     never contains them; the Memos export owns them, and their absence is what
//     "canonical-only restore" means for memory.
//   - derived-important: spaces, provenance, memories and their versions,
//     observations, mental models, dreams, proposals, conflicts and audit. These
//     survive export and import.
//   - derived-rebuildable: chunks, vectors and the embedding cache. They are
//     disposable and can be rebuilt from canonical sources and the provider.
//
// Provider configuration is exported without credentials. A bundle never
// contains a key, and restoring one never enables a provider that was not
// already configured.
package bundle

import (
	"encoding/json"
	"time"

	"github.com/pkg/errors"
)

const (
	// Format is the value of the manifest's format member.
	Format = "memos-memory-bundle"
	// FormatVersion is the newest version this package writes.
	FormatVersion = "1.0"
	// FormatMajor is the major version this package reads.
	FormatMajor = 1
	// EntryName is where a memory bundle lives inside a Memos export archive.
	EntryName = "memory/bundle.json"
)

// Sections says which kinds of data the bundle carries.
type Sections struct {
	Canonical          bool `json:"canonical"`
	DerivedImportant   bool `json:"derivedImportant"`
	DerivedRebuildable bool `json:"derivedRebuildable"`
	// Settings says provider and schedule configuration is present. It is
	// exported only for an instance administrator, because it is
	// instance-wide even though the records are personal.
	Settings bool `json:"settings,omitempty"`
}

// Manifest describes the bundle before any record is read.
type Manifest struct {
	Format        string    `json:"format"`
	FormatVersion string    `json:"formatVersion"`
	Generator     Generator `json:"generator"`
	ExportTime    string    `json:"exportTime"`
	Scope         Scope     `json:"scope"`
	Sections      Sections  `json:"sections"`
	Counts        Counts    `json:"counts"`
}

// Generator names the software that wrote the bundle.
type Generator struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// Scope says whose memory the bundle holds.
type Scope struct {
	Kind     string `json:"kind"`
	User     string `json:"user,omitempty"`
	Username string `json:"username,omitempty"`
}

// Counts lets a reader detect a truncated or filtered bundle.
type Counts struct {
	Spaces            int `json:"spaces"`
	Sources           int `json:"sources"`
	SourceVersions    int `json:"sourceVersions"`
	Memories          int `json:"memories"`
	MemoryVersions    int `json:"memoryVersions"`
	Provenance        int `json:"provenance"`
	Dreams            int `json:"dreams"`
	Proposals         int `json:"proposals"`
	Conflicts         int `json:"conflicts"`
	Observations      int `json:"observations"`
	MentalModels      int `json:"mentalModels"`
	CognitionVersions int `json:"cognitionVersions"`
	AuditEvents       int `json:"auditEvents"`
	Chunks            int `json:"chunks,omitempty"`
	Embeddings        int `json:"embeddings,omitempty"`
}

// Bundle is a complete portable memory archive.
type Bundle struct {
	Manifest          Manifest           `json:"manifest"`
	Spaces            []Space            `json:"spaces"`
	Sources           []Source           `json:"sources"`
	SourceVersions    []SourceVersion    `json:"sourceVersions"`
	Memories          []Memory           `json:"memories"`
	MemoryVersions    []MemoryVersion    `json:"memoryVersions"`
	Provenance        []Evidence         `json:"provenance"`
	Dreams            []Dream            `json:"dreams"`
	Proposals         []Proposal         `json:"proposals"`
	Conflicts         []Conflict         `json:"conflicts"`
	Observations      []Observation      `json:"observations"`
	MentalModels      []MentalModel      `json:"mentalModels"`
	CognitionVersions []CognitionVersion `json:"cognitionVersions"`
	AuditEvents       []AuditEvent       `json:"auditEvents"`
	Providers         []ProviderConfig   `json:"providerConfigs"`
	DreamConfig       *DreamConfig       `json:"dreamConfig,omitempty"`
	// Rebuildable sections. They are empty unless the export asked for them.
	Chunks     []Chunk     `json:"chunks,omitempty"`
	Embeddings []Embedding `json:"embeddings,omitempty"`
}

// Space is one memory space.
type Space struct {
	UID         string `json:"uid"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Archived    bool   `json:"archived,omitempty"`
	CreatedTS   int64  `json:"createdTs"`
	UpdatedTS   int64  `json:"updatedTs"`
}

// SourceRef names a source without its numeric id.
type SourceRef struct {
	Kind      string `json:"kind"`
	SourceUID string `json:"sourceUid"`
}

// Source is one projected authoritative object.
type Source struct {
	SourceRef
	SpaceUID         string          `json:"spaceUid"`
	Creator          string          `json:"creator,omitempty"`
	ObservedVersion  string          `json:"observedVersion"`
	OriginalHash     string          `json:"originalHash"`
	SanitizedHash    string          `json:"sanitizedHash"`
	SanitizerVersion int             `json:"sanitizerVersion"`
	Detections       json.RawMessage `json:"detections,omitempty"`
	IncludeInMemory  bool            `json:"includeInMemory"`
	AllowDreaming    bool            `json:"allowDreaming"`
	Status           string          `json:"status"`
	ExternalExposure string          `json:"externalExposure,omitempty"`
	CreatedTS        int64           `json:"createdTs"`
	UpdatedTS        int64           `json:"updatedTs"`
	LastIndexedTS    int64           `json:"lastIndexedTs,omitempty"`
}

// SourceVersion is one observed version of a source. It holds hashes and
// detection metadata, never the text.
type SourceVersion struct {
	Source           SourceRef       `json:"source"`
	Version          string          `json:"version"`
	OriginalHash     string          `json:"originalHash"`
	SanitizedHash    string          `json:"sanitizedHash"`
	SanitizerVersion int             `json:"sanitizerVersion"`
	Detections       json.RawMessage `json:"detections,omitempty"`
	ProcessingState  string          `json:"processingState"`
	CreatedTS        int64           `json:"createdTs"`
}

// Memory is one derived statement.
type Memory struct {
	UID             string  `json:"uid"`
	SpaceUID        string  `json:"spaceUid"`
	Creator         string  `json:"creator,omitempty"`
	Kind            string  `json:"kind"`
	Title           string  `json:"title"`
	Content         string  `json:"content"`
	Status          string  `json:"status"`
	ReviewState     string  `json:"reviewState"`
	Confidence      float64 `json:"confidence"`
	Origin          string  `json:"origin"`
	EvidenceState   string  `json:"evidenceState"`
	Version         int     `json:"version"`
	CreatedTS       int64   `json:"createdTs"`
	UpdatedTS       int64   `json:"updatedTs"`
	LastConfirmedTS int64   `json:"lastConfirmedTs,omitempty"`
	LastDreamTS     int64   `json:"lastDreamTs,omitempty"`
}

// MemoryVersion is one entry of a memory's history.
type MemoryVersion struct {
	MemoryUID  string  `json:"memoryUid"`
	Version    int     `json:"version"`
	Title      string  `json:"title"`
	Content    string  `json:"content"`
	Status     string  `json:"status"`
	Confidence float64 `json:"confidence"`
	ChangeKind string  `json:"changeKind"`
	ActorKind  string  `json:"actorKind"`
	ActorID    string  `json:"actorId,omitempty"`
	Model      string  `json:"model,omitempty"`
	Note       string  `json:"note,omitempty"`
	CreatedTS  int64   `json:"createdTs"`
}

// Evidence is one citation of a source version. It is used for memory
// provenance and for proposal, observation and mental-model evidence.
type Evidence struct {
	MemoryUID      string    `json:"memoryUid,omitempty"`
	MemoryVersion  int       `json:"memoryVersion,omitempty"`
	ProposalUID    string    `json:"proposalUid,omitempty"`
	ObservationUID string    `json:"observationUid,omitempty"`
	MentalModelUID string    `json:"mentalModelUid,omitempty"`
	Source         SourceRef `json:"source"`
	SourceVersion  string    `json:"sourceVersion"`
	ChunkOrdinal   *int      `json:"chunkOrdinal,omitempty"`
	Relation       string    `json:"relation"`
	CreatedTS      int64     `json:"createdTs,omitempty"`
}

// Dream is one consolidation run.
type Dream struct {
	UID           string          `json:"uid"`
	SpaceUID      string          `json:"spaceUid"`
	Creator       string          `json:"creator,omitempty"`
	InitiatedBy   string          `json:"initiatedBy"`
	State         string          `json:"state"`
	Model         string          `json:"model,omitempty"`
	Scope         json.RawMessage `json:"scope,omitempty"`
	MemoryCount   int             `json:"memoryCount"`
	BatchCount    int             `json:"batchCount"`
	ProposalCount int             `json:"proposalCount"`
	InputUnits    int             `json:"inputUnits"`
	OutputUnits   int             `json:"outputUnits"`
	ErrorCode     string          `json:"errorCode,omitempty"`
	ErrorMessage  string          `json:"errorMessage,omitempty"`
	CreatedTS     int64           `json:"createdTs"`
	StartedTS     int64           `json:"startedTs,omitempty"`
	FinishedTS    int64           `json:"finishedTs,omitempty"`
}

// Proposal is one operation a dream proposed.
type Proposal struct {
	UID                 string          `json:"uid"`
	DreamUID            string          `json:"dreamUid"`
	SpaceUID            string          `json:"spaceUid"`
	Creator             string          `json:"creator,omitempty"`
	Kind                string          `json:"kind"`
	TargetMemoryUID     string          `json:"targetMemoryUid,omitempty"`
	TargetMemoryVersion int             `json:"targetMemoryVersion,omitempty"`
	Title               string          `json:"title,omitempty"`
	Content             string          `json:"content,omitempty"`
	MemoryKind          string          `json:"memoryKind,omitempty"`
	Confidence          float64         `json:"confidence"`
	Rationale           string          `json:"rationale,omitempty"`
	Payload             json.RawMessage `json:"payload,omitempty"`
	State               string          `json:"state"`
	ResultUID           string          `json:"resultUid,omitempty"`
	ReviewActorKind     string          `json:"reviewActorKind,omitempty"`
	ReviewActorID       string          `json:"reviewActorId,omitempty"`
	ReviewNote          string          `json:"reviewNote,omitempty"`
	ReviewedTS          int64           `json:"reviewedTs,omitempty"`
	ErrorCode           string          `json:"errorCode,omitempty"`
	ErrorMessage        string          `json:"errorMessage,omitempty"`
	CreatedTS           int64           `json:"createdTs"`
	UpdatedTS           int64           `json:"updatedTs"`
	// Evidence is the proposal's citations. It travels with the proposal
	// because a proposal without its evidence cannot be reviewed.
	Evidence []Evidence `json:"evidence,omitempty"`
}

// Conflict is a recorded contradiction.
type Conflict struct {
	UID         string `json:"uid"`
	SpaceUID    string `json:"spaceUid"`
	Creator     string `json:"creator,omitempty"`
	MemoryAUID  string `json:"memoryAUid"`
	MemoryBUID  string `json:"memoryBUid"`
	Description string `json:"description,omitempty"`
	State       string `json:"state"`
	Resolution  string `json:"resolution,omitempty"`
	ProposalUID string `json:"proposalUid,omitempty"`
	CreatedTS   int64  `json:"createdTs"`
	UpdatedTS   int64  `json:"updatedTs"`
}

// Observation is a statement about a pattern or a repeated event.
type Observation struct {
	UID             string  `json:"uid"`
	SpaceUID        string  `json:"spaceUid"`
	Creator         string  `json:"creator,omitempty"`
	Title           string  `json:"title"`
	Content         string  `json:"content"`
	Confidence      float64 `json:"confidence"`
	Status          string  `json:"status"`
	ReviewState     string  `json:"reviewState"`
	EvidenceState   string  `json:"evidenceState"`
	Version         int     `json:"version"`
	DreamUID        string  `json:"dreamUid,omitempty"`
	CreatedTS       int64   `json:"createdTs"`
	UpdatedTS       int64   `json:"updatedTs"`
	LastConfirmedTS int64   `json:"lastConfirmedTs,omitempty"`
	// Evidence is the observation's citations.
	Evidence []Evidence `json:"evidence,omitempty"`
}

// MentalModel is a higher-order conclusion.
type MentalModel struct {
	Observation
	ModelKind string `json:"modelKind"`
}

// CognitionVersion is one revision of an observation or a mental model.
type CognitionVersion struct {
	Layer      string `json:"layer"`
	ObjectUID  string `json:"objectUid"`
	Version    int    `json:"version"`
	Title      string `json:"title"`
	Content    string `json:"content"`
	Status     string `json:"status"`
	ChangeKind string `json:"changeKind"`
	ActorKind  string `json:"actorKind"`
	ActorID    string `json:"actorId,omitempty"`
	Model      string `json:"model,omitempty"`
	Note       string `json:"note,omitempty"`
	CreatedTS  int64  `json:"createdTs"`
}

// AuditEvent is an append-only record of a change.
type AuditEvent struct {
	TS            int64           `json:"ts"`
	ActorKind     string          `json:"actorKind"`
	ActorID       string          `json:"actorId,omitempty"`
	Interface     string          `json:"interface"`
	Action        string          `json:"action"`
	TargetKind    string          `json:"targetKind"`
	TargetID      string          `json:"targetId"`
	BeforeHash    string          `json:"beforeHash,omitempty"`
	AfterHash     string          `json:"afterHash,omitempty"`
	Detail        json.RawMessage `json:"detail,omitempty"`
	CorrelationID string          `json:"correlationId,omitempty"`
}

// ProviderConfig is runtime provider configuration without any credential.
type ProviderConfig struct {
	Kind              string `json:"kind"`
	Provider          string `json:"provider"`
	BaseURL           string `json:"baseUrl,omitempty"`
	Model             string `json:"model"`
	Dimensions        int    `json:"dimensions,omitempty"`
	MaxConcurrency    int    `json:"maxConcurrency"`
	RequestsPerMinute int    `json:"requestsPerMinute,omitempty"`
	BatchSize         int    `json:"batchSize"`
	TimeoutSeconds    int    `json:"timeoutSeconds"`
	MaxRetries        int    `json:"maxRetries"`
	WorkerCount       int    `json:"workerCount"`
	Enabled           bool   `json:"enabled"`
}

// DreamConfig is the schedule and budget for nightly consolidation.
type DreamConfig struct {
	Enabled          bool     `json:"enabled"`
	Hour             int      `json:"hour"`
	MaxMemories      int      `json:"maxMemories"`
	MaxBatches       int      `json:"maxBatches"`
	MinIntervalHours int      `json:"minIntervalHours"`
	Spaces           []string `json:"spaces,omitempty"`
	LastRunTS        int64    `json:"lastRunTs,omitempty"`
}

// Chunk is sanitized text. It is rebuildable and never a source of truth.
type Chunk struct {
	Source        SourceRef `json:"source"`
	SourceVersion string    `json:"sourceVersion"`
	Ordinal       int       `json:"ordinal"`
	Text          string    `json:"text"`
	TextHash      string    `json:"textHash"`
	StartOffset   int       `json:"startOffset"`
	EndOffset     int       `json:"endOffset"`
	CreatedTS     int64     `json:"createdTs"`
}

// Embedding is one vector for one chunk. It is rebuildable and carries its
// provider space so an importer can refuse to mix generations.
type Embedding struct {
	Source        SourceRef `json:"source"`
	SourceVersion string    `json:"sourceVersion"`
	ChunkOrdinal  int       `json:"chunkOrdinal"`
	Generation    int       `json:"generation"`
	Provider      string    `json:"provider"`
	Model         string    `json:"model"`
	Dimensions    int       `json:"dimensions"`
	Vector        []byte    `json:"vector"`
	CreatedTS     int64     `json:"createdTs"`
}

// Validate checks the parts every bundle must carry. It intentionally does not
// reject empty record lists: a person with no memories still has a valid bundle.
func Validate(b *Bundle) error {
	if b == nil {
		return errors.New("bundle is required")
	}
	if b.Manifest.Format != Format {
		return errors.Errorf("unexpected bundle format %q", b.Manifest.Format)
	}
	major, err := majorVersion(b.Manifest.FormatVersion)
	if err != nil {
		return err
	}
	if major != FormatMajor {
		return errors.Errorf("unsupported bundle version %q", b.Manifest.FormatVersion)
	}
	if !b.Manifest.Sections.DerivedImportant && (len(b.Memories) > 0 || len(b.Dreams) > 0 || len(b.Spaces) > 0) {
		return errors.New("bundle carries derived data but does not declare the derived-important section")
	}
	return nil
}

// NewManifest fills the format fields and export time.
func NewManifest(name, version string, scope Scope, sections Sections, counts Counts, at time.Time) Manifest {
	return Manifest{
		Format:        Format,
		FormatVersion: FormatVersion,
		Generator:     Generator{Name: name, Version: version},
		ExportTime:    at.UTC().Format(time.RFC3339),
		Scope:         scope,
		Sections:      sections,
		Counts:        counts,
	}
}

func majorVersion(version string) (int, error) {
	if version == "" {
		return 0, errors.New("bundle version is empty")
	}
	major := 0
	for i, r := range version {
		if r == '.' {
			return major, nil
		}
		if r < '0' || r > '9' {
			return 0, errors.Errorf("invalid bundle version %q", version)
		}
		major = major*10 + int(r-'0')
		_ = i
	}
	return major, nil
}
