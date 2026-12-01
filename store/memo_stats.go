package store

import (
	"encoding/json"
	"sort"
)

// MemoStats is one creator's aggregate over the memos a query selects: the
// timestamps the activity calendar draws, the tag counts of the tag cloud, the
// content-type counts, and the creator's pinned memos.
type MemoStats struct {
	CreatorID int32
	MemoCount int32
	// CreatedTs and UpdatedTs hold the timestamps, in the order the driver
	// returned them.
	CreatedTs  []int64
	UpdatedTs  []int64
	TagCounts  map[string]int32
	LinkCount  int32
	CodeCount  int32
	TodoCount  int32
	UndoCount  int32
	PinnedUIDs []string
}

// memoStatsPayload is the part of a stored memo payload that stats read. Tags
// are a JSON array and the property is protojson, both plain camelCase JSON.
type memoStatsPayload struct {
	Tags     []string `json:"tags"`
	Property *struct {
		HasLink            bool `json:"hasLink"`
		HasCode            bool `json:"hasCode"`
		HasTaskList        bool `json:"hasTaskList"`
		HasIncompleteTasks bool `json:"hasIncompleteTasks"`
	} `json:"property"`
}

// MemoStatsAccumulator groups per-memo rows into per-creator stats.
type MemoStatsAccumulator struct {
	byCreator map[int32]*MemoStats
}

// NewMemoStatsAccumulator returns an empty accumulator.
func NewMemoStatsAccumulator() *MemoStatsAccumulator {
	return &MemoStatsAccumulator{byCreator: make(map[int32]*MemoStats)}
}

// Add folds one memo row into the creator's stats. A payload that is not valid
// JSON is counted as having no tags or type, so one damaged row cannot fail a
// whole dashboard.
func (a *MemoStatsAccumulator) Add(creatorID int32, createdTs, updatedTs int64, pinned bool, uid string, payload []byte) {
	stats, ok := a.byCreator[creatorID]
	if !ok {
		stats = &MemoStats{CreatorID: creatorID, TagCounts: make(map[string]int32)}
		a.byCreator[creatorID] = stats
	}

	stats.MemoCount++
	stats.CreatedTs = append(stats.CreatedTs, createdTs)
	stats.UpdatedTs = append(stats.UpdatedTs, updatedTs)
	if pinned {
		stats.PinnedUIDs = append(stats.PinnedUIDs, uid)
	}

	if len(payload) == 0 {
		return
	}
	var parsed memoStatsPayload
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return
	}
	// One memo counts a tag once however many times its payload repeats it.
	seen := make(map[string]struct{}, len(parsed.Tags))
	for _, tag := range parsed.Tags {
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		stats.TagCounts[tag]++
	}
	if property := parsed.Property; property != nil {
		if property.HasLink {
			stats.LinkCount++
		}
		if property.HasCode {
			stats.CodeCount++
		}
		if property.HasTaskList {
			stats.TodoCount++
		}
		if property.HasIncompleteTasks {
			stats.UndoCount++
		}
	}
}

// List returns the accumulated stats ordered by creator ID.
func (a *MemoStatsAccumulator) List() []*MemoStats {
	list := make([]*MemoStats, 0, len(a.byCreator))
	for _, stats := range a.byCreator {
		list = append(list, stats)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatorID < list[j].CreatorID })
	return list
}
