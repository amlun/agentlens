package analyze

import (
	"encoding/json"
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func TestDigestRecoveryContextAcrossTurns(t *testing.T) {
	for _, tc := range []struct {
		name, failedCWD, successCWD   string
		failedContext, successContext *model.EventContext
		wantResolved                  bool
	}{
		{"session directory fallback", "", "", nil, nil, true},
		{"same Turn directories", "/synthetic/one", "/synthetic/one", nil, nil, true},
		{"different Turn directories", "/synthetic/one", "/synthetic/two", nil, nil, false},
		{"missing Turn directory uses session", "-", "  ", nil, nil, true},
		{"explicit context overrides Turn", "/synthetic/one", "/synthetic/one", nil, &model.EventContext{CWD: "/synthetic/two"}, false},
		{"matching context overrides different Turns", "/synthetic/one", "/synthetic/two", &model.EventContext{CWD: "/synthetic/same"}, &model.EventContext{CWD: "/synthetic/same"}, true},
		{"explicit unknown cannot inherit Turn", "/synthetic/one", "/synthetic/one", &model.EventContext{}, nil, false},
		{"unknown directories cannot cross Turns", "/synthetic/one", "/synthetic/one", &model.EventContext{}, &model.EventContext{}, false},
		{"placeholder directories cannot cross Turns", "", "", &model.EventContext{CWD: "-"}, &model.EventContext{CWD: "-"}, false},
		{"relative directories cannot cross Turns", "", "", &model.EventContext{CWD: "relative"}, &model.EventContext{CWD: "relative"}, false},
		{"lexical absolute directories", "/synthetic/one/../two/", "/synthetic/two", nil, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failed := toolEvent("failure", 1, "first", cmd("go test ./pkg/example", model.Failed))
			passed := toolEvent("success", 2, "second", cmd("go test ./...", model.Succeeded))
			failed.Context, passed.Context = tc.failedContext, tc.successContext
			passed.Tool.ResultLine = 3
			session := model.Session{
				CWD: "/synthetic/session",
				Turns: []model.Turn{
					{ID: "first", CWD: tc.failedCWD, Status: "completed"},
					{ID: "second", CWD: tc.successCWD, Status: "completed"},
				},
				Events: []model.Event{failed, passed},
			}
			digest := ComputeDigest(session)
			if len(digest.Failures) != 1 || digest.Failures[0].Resolved != tc.wantResolved || digest.ResolvedFailures+digest.UnresolvedFailures != 1 {
				t.Fatalf("incorrect session recovery: %+v", digest)
			}
			if tc.wantResolved && (digest.Failures[0].ResolvedByEventID != passed.ID || digest.Failures[0].ResolvedLine != 3) {
				t.Fatalf("lost recovery evidence: %+v", digest.Failures[0])
			}
			// A session aggregate may recover across Turns, but a task review
			// must never borrow success from the following task.
			reviews := ComputeTurnReviews(session)
			if len(reviews) != 2 || reviews[0].Status != ReviewFailed || reviews[1].Status != ReviewVerified || reviews[0].Operations[0].RecoveredBy != nil {
				t.Fatalf("Turn boundary was lost: %+v", reviews)
			}
		})
	}
}

func TestRecoveryUsesShellRequestDirectories(t *testing.T) {
	for _, tc := range []struct {
		name, successBase, wantCWD string
		failedArgs, successArgs    map[string]any
		wantRecovered              bool
	}{
		{"same workdir", "/synthetic/base", "/synthetic/one", map[string]any{"workdir": "/synthetic/one"}, map[string]any{"workdir": "/synthetic/one"}, true},
		{"different workdir", "/synthetic/base", "/synthetic/two", map[string]any{"workdir": "/synthetic/one"}, map[string]any{"workdir": "/synthetic/two"}, false},
		{"explicit versus inherited", "/synthetic/base", "/synthetic/base", map[string]any{"workdir": "/synthetic/base"}, nil, false},
		{"same absolute workdir overrides context", "/synthetic/other", "/synthetic/one", map[string]any{"workdir": "/synthetic/one"}, map[string]any{"workdir": "/synthetic/one"}, true},
		{"different cwd argument", "/synthetic/base", "/synthetic/two", map[string]any{"cwd": "/synthetic/one"}, map[string]any{"cwd": "/synthetic/two"}, false},
		{"different working_directory", "/synthetic/base", "/synthetic/two", map[string]any{"working_directory": "/synthetic/one"}, map[string]any{"working_directory": "/synthetic/two"}, false},
		{"different directory keys", "/synthetic/base", "/synthetic/one", map[string]any{"cwd": "/synthetic/one"}, map[string]any{"workdir": "/synthetic/one"}, false},
		{"same relative request", "/synthetic/base", "", map[string]any{"workdir": "relative"}, map[string]any{"workdir": "relative"}, true},
		{"relative request from different base", "/synthetic/other", "", map[string]any{"workdir": "relative"}, map[string]any{"workdir": "relative"}, false},
		{"empty request stays unknown", "/synthetic/base", "", map[string]any{"workdir": ""}, map[string]any{"workdir": ""}, true},
		{"null request stays unknown", "/synthetic/base", "", map[string]any{"workdir": nil}, map[string]any{"workdir": nil}, true},
		{"ambiguous keys stay unknown", "/synthetic/base", "", map[string]any{"workdir": "/synthetic/one", "cwd": "/synthetic/two"}, map[string]any{"workdir": "/synthetic/one", "cwd": "/synthetic/two"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := func(args map[string]any) string {
				input := map[string]any{"cmd": "go test ./..."}
				for key, value := range args {
					input[key] = value
				}
				raw, err := json.Marshal(input)
				if err != nil {
					t.Fatal(err)
				}
				return string(raw)
			}
			failed := reviewExecutionEvent("failed", "task", 1, request(tc.failedArgs), model.Failed)
			passed := reviewExecutionEvent("passed", "task", 2, request(tc.successArgs), model.Succeeded)
			failed.Tool.Name, passed.Tool.Name = "exec_command", "exec_command"
			failed.Context, passed.Context = &model.EventContext{CWD: "/synthetic/base"}, &model.EventContext{CWD: tc.successBase}
			session := model.Session{CWD: "/synthetic/base", Turns: []model.Turn{{ID: "task", Status: "completed"}}, Events: []model.Event{failed, passed}}
			digest, review := ComputeDigest(session), ComputeTurnReviews(session)[0]
			if len(digest.Failures) != 1 || digest.Failures[0].Resolved != tc.wantRecovered || (review.Operations[0].RecoveredBy != nil) != tc.wantRecovered || (review.Operations[1].RetryOf != nil) != tc.wantRecovered {
				t.Fatalf("request directories mixed: %+v / %+v", digest, review.Operations)
			}
			if review.Verifications[1].CWD != tc.wantCWD {
				t.Fatalf("incorrect displayed directory: %q, want %q", review.Verifications[1].CWD, tc.wantCWD)
			}
			wantStatus := ReviewFailed
			if tc.wantRecovered {
				wantStatus = ReviewVerified
			}
			if review.Status != wantStatus {
				t.Fatalf("incorrect review state: %+v", review)
			}
			if !tc.wantRecovered || tc.wantCWD == "" {
				// Missing or relative request directories do not establish
				// recovery in a different task, even with the same session cwd.
				session.Turns = append(session.Turns, model.Turn{ID: "later", Status: "completed"})
				session.Events[1].TurnID = "later"
				if digest := ComputeDigest(session); digest.UnresolvedFailures != 1 || digest.ResolvedFailures != 0 {
					t.Fatalf("unproven request directory recovered across tasks: %+v", digest)
				}
			}
		})
	}
}

func TestUnknownDirectoryRecoveryStaysWithinTurn(t *testing.T) {
	for _, cwd := range []string{"", " ", "-", "relative"} {
		t.Run("cwd="+cwd, func(t *testing.T) {
			failed := toolEvent("failure", 1, "task", cmd("go test ./pkg/example", model.Failed))
			passed := toolEvent("success", 2, "task", cmd("go test ./...", model.Succeeded))
			failed.Context, passed.Context = &model.EventContext{CWD: cwd}, &model.EventContext{CWD: cwd}
			session := model.Session{CWD: "/synthetic/final", Turns: []model.Turn{{ID: "task", Status: "completed"}}, Events: []model.Event{failed, passed}}
			digest := ComputeDigest(session)
			if digest.ResolvedFailures != 1 || digest.UnresolvedFailures != 0 || ComputeTurnReviews(session)[0].Status != ReviewVerified {
				t.Fatalf("same-Turn compatibility lost: %+v", digest)
			}
		})
	}
}

func TestDigestDoesNotRecoverFromRunningNestedExecution(t *testing.T) {
	for _, phase := range []model.OutcomePhase{model.PhaseRunning, model.PhaseAccepted} {
		t.Run(string(phase), func(t *testing.T) {
			failed := toolEvent("failure", 1, "task", cmd("cat synthetic.txt", model.Failed))
			started := toolEvent("started", 2, "task", cmd("cat synthetic.txt", model.Succeeded))
			started.Tool.Outcome = &model.ToolOutcome{
				Kind: model.OutcomeTool, Phase: model.PhaseFinished, State: model.Succeeded, Complete: true, EvidenceKind: model.EvidenceToolResult,
				Execution: &model.ToolOutcome{
					Kind: model.OutcomeExecution, Phase: model.PhaseFinished, State: model.Succeeded, Complete: true, EvidenceKind: model.EvidenceExitCode,
					Execution: &model.ToolOutcome{Kind: model.OutcomeExecution, Phase: phase},
				},
			}
			digest := ComputeDigest(model.Session{CWD: "/synthetic/repo", Events: []model.Event{failed, started}})
			if digest.UnresolvedFailures != 1 || digest.ResolvedFailures != 0 || digest.Failures[0].Resolved {
				t.Fatalf("running execution was treated as recovery: %+v", digest)
			}
		})
	}
}
