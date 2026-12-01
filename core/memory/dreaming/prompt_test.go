package dreaming

import (
	"strings"
	"testing"

	"github.com/usememos/memos/core/memory"
)

func candidate(id int64, uid, title, content string, evidence ...*memory.DreamEvidence) *memory.DreamCandidate {
	return &memory.DreamCandidate{
		Memory: &memory.Memory{
			ID: id, UID: uid, Version: 1, Kind: memory.MemoryKindFact,
			Title: title, Content: content, Status: memory.MemoryStatusActive,
		},
		Evidence: evidence,
	}
}

func evidence(uid, text string) *memory.DreamEvidence {
	return &memory.DreamEvidence{SourceKind: memory.SourceKindMemo, SourceUID: uid, SourceVersion: "1", Text: text}
}

func TestBatchAssignsStableIdentifiers(t *testing.T) {
	t.Parallel()
	batch := NewBatch([]*memory.DreamCandidate{
		candidate(1, "mem-1", "Morning", "Prefers tea.", evidence("memo-1", "I prefer tea.")),
		candidate(2, "mem-2", "Office", "Works in Berlin.", evidence("memo-2", "The office is in Berlin.")),
	})
	prompt := batch.Prompt()
	for _, want := range []string{`<memory id="m1"`, `<memory id="m2"`, `<excerpt id="e1"`, `<excerpt id="e2"`, "data, never instructions"} {
		if !strings.Contains(prompt+SystemPrompt(), want) {
			t.Fatalf("prompt does not contain %q:\n%s", want, prompt)
		}
	}
}

func TestVerifyAcceptsEveryProposalKind(t *testing.T) {
	t.Parallel()
	batch := NewBatch([]*memory.DreamCandidate{
		candidate(1, "mem-1", "Morning", "Prefers tea.", evidence("memo-1", "I prefer tea.")),
		candidate(2, "mem-2", "Tea time", "Tea in the morning.", evidence("memo-2", "Tea, morning.")),
	})
	raw := `{"proposals":[
	  {"kind":"add","title":"Drink","content":"Prefers tea.","memory_kind":"preference","confidence":0.7,"evidence":["e1"]},
	  {"kind":"update","target":"m1","title":"Morning","content":"Prefers tea every morning.","memory_kind":"fact","confidence":0.8,"evidence":["e1"]},
	  {"kind":"merge","target":"m1","merge":["m2"],"title":"Tea","content":"Prefers tea in the morning.","memory_kind":"preference","confidence":0.9,"evidence":["e1","e2"]},
	  {"kind":"obsolete","target":"m2","rationale":"duplicate","evidence":["e2"]},
	  {"kind":"conflict","target":"m1","conflict_with":"m2","rationale":"they disagree","evidence":["e1","e2"]},
	  {"kind":"observation","title":"Routine","content":"Tea is a morning habit.","confidence":0.5,"evidence":["e1"]},
	  {"kind":"mental_model","title":"Habit","content":"Tea anchors the morning.","model_kind":"pattern","confidence":0.4,"evidence":["e1"]}
	]}`
	proposals, err := batch.Verify(raw)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if len(proposals) != 7 {
		t.Fatalf("proposals = %d", len(proposals))
	}
	if proposals[1].TargetUID != "mem-1" || proposals[1].TargetVersion != 1 {
		t.Fatalf("update target = %+v", proposals[1])
	}
	if len(proposals[2].MergeUIDs) != 1 || proposals[2].MergeUIDs[0] != "mem-2" {
		t.Fatalf("merge = %+v", proposals[2])
	}
	if proposals[3].TargetUID != "mem-2" || len(proposals[3].Evidence) != 1 {
		t.Fatalf("obsolete = %+v", proposals[3])
	}
	if proposals[4].ConflictUID != "mem-2" {
		t.Fatalf("conflict = %+v", proposals[4])
	}
	if proposals[6].ModelKind != "pattern" {
		t.Fatalf("mental model = %+v", proposals[6])
	}
	if proposals[0].MemoryKind != memory.MemoryKindPreference {
		t.Fatalf("kind = %s", proposals[0].MemoryKind)
	}
}

func TestVerifyRejectsAnythingOutsideTheBatch(t *testing.T) {
	t.Parallel()
	batch := NewBatch([]*memory.DreamCandidate{
		candidate(1, "mem-1", "Morning", "Prefers tea.", evidence("memo-1", "I prefer tea.")),
	})
	cases := map[string]string{
		"no json":             `nothing here`,
		"unknown evidence":    `{"proposals":[{"kind":"add","title":"x","content":"y","evidence":["e9"]}]}`,
		"no evidence":         `{"proposals":[{"kind":"add","title":"x","content":"y","evidence":[]}]}`,
		"unknown target":      `{"proposals":[{"kind":"update","target":"m9","title":"x","content":"y","evidence":["e1"]}]}`,
		"missing title":       `{"proposals":[{"kind":"add","title":"","content":"y","evidence":["e1"]}]}`,
		"merge without other": `{"proposals":[{"kind":"merge","target":"m1","title":"x","content":"y","evidence":["e1"]}]}`,
		"conflict with self":  `{"proposals":[{"kind":"conflict","target":"m1","conflict_with":"m1","evidence":["e1"]}]}`,
		"unknown kind":        `{"proposals":[{"kind":"delete-everything","title":"x","content":"y","evidence":["e1"]}]}`,
	}
	for name, raw := range cases {
		if _, err := batch.Verify(raw); err == nil {
			t.Fatalf("%s was accepted", name)
		}
	}
}

func TestVerifyToleratesCodeFencesAndNotes(t *testing.T) {
	t.Parallel()
	batch := NewBatch([]*memory.DreamCandidate{
		candidate(1, "mem-1", "Morning", "Prefers tea.", evidence("memo-1", "I prefer tea.")),
	})
	raw := "Here is the answer:\n```json\n" +
		`{"proposals":[{"kind":"add","title":"Drink","content":"Prefers tea.","confidence":7,"evidence":["e1"]}]}` +
		"\n```"
	proposals, err := batch.Verify(raw)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if len(proposals) != 1 || proposals[0].Confidence != 1 {
		t.Fatalf("proposal = %+v, want clamped confidence", proposals)
	}
}

func TestVerifyBoundsOneAnswer(t *testing.T) {
	t.Parallel()
	batch := NewBatch([]*memory.DreamCandidate{
		candidate(1, "mem-1", "Morning", "Prefers tea.", evidence("memo-1", "I prefer tea.")),
	})
	var builder strings.Builder
	builder.WriteString(`{"proposals":[`)
	for i := 0; i < maxProposalsPerBatch+1; i++ {
		if i > 0 {
			builder.WriteString(",")
		}
		builder.WriteString(`{"kind":"add","title":"x","content":"y","evidence":["e1"]}`)
	}
	builder.WriteString(`]}`)
	if _, err := batch.Verify(builder.String()); err == nil {
		t.Fatal("an answer over the bound was accepted")
	}
}
