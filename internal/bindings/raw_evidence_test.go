package bindings

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func TestExecutionEvidenceSourcesAreReadRecursivelyAndValidated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic.jsonl")
	records := []string{
		`{"synthetic":"request"}`,
		`{"synthetic":"final result"}`,
		`{"synthetic":"outer proof"}`,
		`{"synthetic":"nested proof"}`,
		`{"synthetic":"deep proof"}`,
	}
	raw := strings.Join(records, "\n") + "\n"
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	refs := make([]model.SourceReference, len(records))
	var offset int64
	for index, record := range records {
		bytes := []byte(record + "\n")
		sum := sha256.Sum256(bytes)
		ref := model.SourceReference{Line: uint64(index + 1), Offset: offset, Length: int64(len(bytes))}
		copy(ref.Digest[:], sum[:16])
		refs[index] = ref
		offset += ref.Length
	}
	evidence := func(index int) model.OutcomeEvidence {
		ref := refs[index]
		return model.OutcomeEvidence{EventID: "folded-proof", Line: ref.Line, Offset: ref.Offset, Length: ref.Length, Digest: ref.Digest}
	}
	event := model.Event{ID: "canonical-owner", Type: model.ToolEvent, Source: refs[0], Tool: &model.ToolOperation{
		Name: "exec", ResultLine: 2, ResultSource: refs[1], Outcome: &model.ToolOutcome{
			EvidenceRefs: []model.OutcomeEvidence{evidence(2)},
			Execution: &model.ToolOutcome{
				EvidenceRefs: []model.OutcomeEvidence{evidence(2), evidence(3)},
				Execution:    &model.ToolOutcome{EvidenceRefs: []model.OutcomeEvidence{evidence(4)}},
			},
		},
	}}
	app := NewApp(nil)
	defer app.Close()
	app.cachedPath = path
	app.cached = &model.Session{Path: path, Events: []model.Event{event}}
	detail, err := app.GetEvent(path, event.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.RawLine != records[0]+"\n" || detail.ResultRawLine != records[1]+"\n" || len(detail.EvidenceRawLines) != 3 {
		t.Fatalf("missing original or recursive proof chain: %+v", detail)
	}
	for index, proof := range detail.EvidenceRawLines {
		if proof.Line != uint64(index+3) || proof.RawLine != records[index+2]+"\n" {
			t.Errorf("unexpected proof %d: %+v", index, proof)
		}
	}
	// A folded nested result has the same digest protection as the call.
	if err := os.WriteFile(path, []byte(strings.Replace(raw, "nested proof", "tamper proof", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.GetEvent(path, event.ID); !errors.Is(err, errSourceChanged) {
		t.Fatalf("displayed stale nested source: %v", err)
	}
}
