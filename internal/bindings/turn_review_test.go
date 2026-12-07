package bindings

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
)

func TestTurnReviewDetailDTOPreservesEvidenceAndOwnsSlices(t *testing.T) {
	stamp, err := time.Parse(time.RFC3339Nano, "2026-12-04T10:15:30.123456789+05:30")
	if err != nil {
		t.Fatal(err)
	}
	exitCode := int64(1)
	request := analyze.ReviewEvidence{EventID: "request", Line: 12}
	result := analyze.ReviewEvidence{EventID: "request", Line: 15}
	recovered := analyze.ReviewEvidence{EventID: "recovery", Line: 18}
	input := analyze.TurnReview{
		TurnID: "turn", Status: analyze.ReviewFailed, FileCount: 1, VerificationCount: 1, OperationCount: 1,
		Files:         []analyze.ReviewFile{{Path: "parser.go", ResourceKey: "/tmp/synthetic/parser.go", Reads: 1, Writes: 2, Deletes: 1, LastTouchedAt: stamp, LastModifiedAt: stamp, LastEvidence: request, LastModifiedEvidence: result}},
		Verifications: []analyze.ReviewVerification{{Evidence: request, ResultEvidence: []analyze.ReviewEvidence{result}, Command: "go test ./pkg", Family: "go test", CWD: "/tmp/synthetic", Status: analyze.ReviewFailed, ExitCode: &exitCode, Output: "synthetic failure", OutputTruncated: true, Scope: analyze.ReviewVerificationScope{Kind: "targets", Targets: []string{"./pkg"}, Narrowed: true}}},
		Operations:    []analyze.ReviewOperation{{Evidence: request, ResultEvidence: []analyze.ReviewEvidence{result}, ToolName: "shell", Command: "go test ./pkg", Category: analyze.CategoryVerify, State: model.Failed, RetryOf: &request, RecoveredBy: &recovered}},
	}
	dto := turnReviewDTO(input)
	if dto.FileCount != 1 || dto.VerificationCount != 1 || dto.OperationCount != 1 || len(dto.Files) != 1 || len(dto.Verifications) != 1 || len(dto.Operations) != 1 {
		t.Fatalf("detail counts=%+v", dto)
	}
	file, verification, operation := dto.Files[0], dto.Verifications[0], dto.Operations[0]
	if file.LastModifiedAt != "2026-12-04T10:15:30.123456789+05:30" || file.LastModifiedEvidence.Line != 15 || file.Reads != 1 || file.Writes != 2 || file.Deletes != 1 {
		t.Fatalf("file/time evidence=%+v", file)
	}
	if verification.Status != "failed" || verification.ExitCode == nil || *verification.ExitCode != 1 || verification.ResultEvidence[0].Line != 15 || !verification.OutputTruncated || !reflect.DeepEqual(verification.Scope.Targets, []string{"./pkg"}) {
		t.Fatalf("verification evidence=%+v", verification)
	}
	if operation.State != "failed" || operation.RetryOf == nil || operation.RecoveredBy == nil || operation.RecoveredBy.EventID != "recovery" {
		t.Fatalf("operation evidence=%+v", operation)
	}
	// DTO edits must not mutate cached analysis or source event evidence.
	*dto.Verifications[0].ExitCode = 0
	dto.Verifications[0].Scope.Targets[0] = "different"
	dto.Verifications[0].ResultEvidence[0].Line = 99
	dto.Operations[0].RetryOf.Line = 99
	if exitCode != 1 || input.Verifications[0].Scope.Targets[0] != "./pkg" || input.Verifications[0].ResultEvidence[0].Line != 15 || request.Line != 12 {
		t.Fatal("DTO aliases analysis metadata")
	}
}

func TestSourceTimeDTOIsLosslessAcrossJSON(t *testing.T) {
	for _, value := range []string{"2026-12-04T10:15:30.123456789+05:30", "2026-07-04T22:15:30.000000001-07:00", "2026-12-04T10:15:30Z"} {
		t.Run(value, func(t *testing.T) {
			stamp, err := time.Parse(time.RFC3339Nano, value)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(Event{ID: "synthetic", Time: formatTime(stamp)})
			if err != nil {
				t.Fatal(err)
			}
			var decoded Event
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatal(err)
			}
			if decoded.Time != value {
				t.Fatalf("source time=%q, want %q", decoded.Time, value)
			}
		})
	}
	if formatTime(time.Time{}) != "" {
		t.Fatal("missing source time must remain empty")
	}
}

func TestSessionViewRecoveryMatchesTurnReview(t *testing.T) {
	for _, tc := range []struct {
		sameDirectory, requestDirectory bool
	}{{true, false}, {false, false}, {true, true}, {false, true}} {
		sameDirectory := tc.sameDirectory
		name, successCWD, wantStatus := "different directory", "/synthetic/two", "failed"
		if sameDirectory {
			name, successCWD, wantStatus = "same directory", "/synthetic/one", "verified"
		}
		if tc.requestDirectory {
			name += " in request"
		}
		t.Run(name, func(t *testing.T) {
			source := model.Session{
				ID: "synthetic", CWD: "/synthetic/final",
				Turns: []model.Turn{{ID: "task", Status: "completed"}},
				Events: []model.Event{
					{ID: "failed", TurnID: "task", Type: model.ToolEvent, Source: model.SourceReference{Line: 1}, Context: &model.EventContext{CWD: "/synthetic/one"}, Tool: &model.ToolOperation{Name: "shell", Input: "go test ./pkg/example", State: model.Failed}},
					{ID: "passed", TurnID: "task", Type: model.ToolEvent, Source: model.SourceReference{Line: 2}, Context: &model.EventContext{CWD: successCWD}, Tool: &model.ToolOperation{Name: "shell", Input: "go test ./...", State: model.Succeeded, ResultLine: 3}},
				},
			}
			if tc.requestDirectory {
				for index, cwd := range []string{"/synthetic/one", successCWD} {
					event := &source.Events[index]
					raw, err := json.Marshal(map[string]string{"cmd": event.Tool.Input, "workdir": cwd})
					if err != nil {
						t.Fatal(err)
					}
					event.Tool.Name, event.Tool.Input, event.Context = "exec_command", string(raw), &model.EventContext{CWD: "/synthetic/base"}
				}
			}
			view := sessionView(source, SessionSummary{Activity: "ended"})
			if len(view.Digest.Failures) != 1 || view.Digest.Failures[0].Resolved != sameDirectory || view.Turns[0].Review.Status != wantStatus {
				t.Fatalf("session and task recovery differ: %+v / %+v", view.Digest, view.Turns[0].Review)
			}
			if cwd := view.Turns[0].Review.Verifications[1].CWD; cwd != successCWD {
				t.Fatalf("incorrect verification directory: %q, want %q", cwd, successCWD)
			}
			operation := view.Turns[0].Review.Operations[0]
			if sameDirectory && (view.Digest.Failures[0].ResolvedLine != 3 || operation.RecoveredBy == nil || operation.RecoveredBy.Line != 3) {
				t.Fatalf("lost result evidence: %+v / %+v", view.Digest.Failures[0], operation)
			}
			if !sameDirectory && (view.Digest.UnresolvedFailures != 1 || operation.RecoveredBy != nil) {
				t.Fatal("different directory hid a failure")
			}
		})
	}
}
