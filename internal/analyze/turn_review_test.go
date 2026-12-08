package analyze

import (
	"fmt"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

func reviewExecutionEvent(id, turnID string, line uint64, command string, state model.OperationState) model.Event {
	code := int64(0)
	if state == model.Failed {
		code = 1
	}
	return model.Event{
		ID: id, TurnID: turnID, Type: model.ToolEvent, Sequence: line,
		Source: model.SourceReference{Line: line},
		Tool: &model.ToolOperation{
			Name: "shell", Input: command, State: state,
			Outcome: &model.ToolOutcome{Kind: model.OutcomeExecution, Phase: model.PhaseFinished, State: state, Complete: state != model.Unknown, EvidenceKind: model.EvidenceExitCode, ExitCode: &code},
		},
	}
}

func findReviewCheck(t *testing.T, review TurnReview, id string) ReviewCheck {
	t.Helper()
	for _, check := range review.Checks {
		if check.ID == id {
			return check
		}
	}
	t.Fatalf("review %q missing check %q", review.TurnID, id)
	return ReviewCheck{}
}

func TestComputeTurnReviewsVerifiedOnlyAfterLastMutation(t *testing.T) {
	s := model.Session{
		Turns: []model.Turn{{ID: "turn-a", Status: "completed", StartedAt: time.Unix(1, 0), EndedAt: time.Unix(3, 0)}},
		Events: []model.Event{
			{ID: "request-a", TurnID: "turn-a", Type: model.UserMessage, Sequence: 1, Text: "  Update   a sanitized parser  ", Source: model.SourceReference{Line: 1}},
			{ID: "change-a", TurnID: "turn-a", Type: model.ToolEvent, Sequence: 2, Source: model.SourceReference{Line: 2}, Tool: &model.ToolOperation{Name: "file_change", State: model.Succeeded, Paths: []model.PathTouch{{Path: "parser.go", Direction: model.PathWrite}}}},
			reviewExecutionEvent("verify-a", "turn-a", 3, "go test ./...", model.Succeeded),
		},
	}
	reviews := ComputeTurnReviews(s)
	if len(reviews) != 1 {
		t.Fatalf("reviews=%+v", reviews)
	}
	review := reviews[0]
	if review.Status != ReviewVerified || review.Objective != "Update a sanitized parser" || !review.StartedAt.Equal(s.Turns[0].StartedAt) || !review.EndedAt.Equal(s.Turns[0].EndedAt) {
		t.Fatalf("review=%+v", review)
	}
	check := findReviewCheck(t, review, "verification")
	if check.Status != ReviewVerified || len(check.Evidence) != 1 || check.Evidence[0].EventID != "verify-a" || check.Evidence[0].Line != 3 {
		t.Fatalf("verification check=%+v", check)
	}
	changes := findReviewCheck(t, review, "changes")
	if changes.Status != ReviewVerified || len(changes.Evidence) != 1 || changes.Evidence[0].EventID != "change-a" {
		t.Fatalf("change check=%+v", changes)
	}
}

func TestComputeTurnReviewsCountsOnlyUserAndAssistantMessageEvents(t *testing.T) {
	review := ComputeTurnReviews(model.Session{
		Turns: []model.Turn{{ID: "turn-a", Status: "completed"}},
		Events: []model.Event{
			{ID: "user-a", TurnID: "turn-a", Type: model.UserMessage},
			// Multiple text blocks from one source record remain separate messages.
			{ID: "assistant-a", TurnID: "turn-a", Type: model.AssistantMessage, Source: model.SourceReference{Line: 2}},
			{ID: "assistant-a-block-2", TurnID: "turn-a", Type: model.AssistantMessage, Source: model.SourceReference{Line: 2}},
			{ID: "tool-a", TurnID: "turn-a", Type: model.ToolEvent},
			{ID: "system-a", TurnID: "turn-a", Type: model.SystemMessage},
			{ID: "reasoning-a", TurnID: "turn-a", Type: model.ReasoningSummary},
			{ID: "lifecycle-a", TurnID: "turn-a", Type: model.Lifecycle},
			{ID: "warning-a", TurnID: "turn-a", Type: model.ParseWarning},
			{ID: "other-turn", TurnID: "turn-b", Type: model.AssistantMessage},
			{ID: "unassigned", Type: model.UserMessage},
		},
	})[0]
	if review.MessageCount != 3 {
		t.Fatalf("message count=%d, want 3 user/assistant events", review.MessageCount)
	}
}

func TestComputeTurnReviewsKeepsUnknownTurnStatusAfterSuccessfulVerification(t *testing.T) {
	for _, turnStatus := range []string{"unknown", "aborted"} {
		t.Run(turnStatus, func(t *testing.T) {
			review := ComputeTurnReviews(model.Session{
				Turns:  []model.Turn{{ID: "turn-a", Status: turnStatus}},
				Events: []model.Event{reviewExecutionEvent("verify-a", "turn-a", 1, "go test ./...", model.Succeeded)},
			})[0]
			if review.Status != ReviewUnknown {
				t.Fatalf("status=%q, want unknown for Turn status %q", review.Status, turnStatus)
			}
			verification := findReviewCheck(t, review, "verification")
			if verification.Status != ReviewVerified {
				t.Fatalf("verification evidence should remain verified: %+v", verification)
			}
		})
	}
}

func TestComputeTurnReviewsReportsMissingEvidenceAfterLaterChange(t *testing.T) {
	s := model.Session{
		Turns: []model.Turn{{ID: "turn-a", Status: "completed"}},
		Events: []model.Event{
			{ID: "change-a", TurnID: "turn-a", Type: model.ToolEvent, Sequence: 1, Source: model.SourceReference{Line: 5}, Tool: &model.ToolOperation{Name: "file_change", State: model.Succeeded}},
			reviewExecutionEvent("verify-a", "turn-a", 8, "go test ./...", model.Succeeded),
			{ID: "change-b", TurnID: "turn-a", Type: model.ToolEvent, Sequence: 9, Source: model.SourceReference{Line: 9}, Tool: &model.ToolOperation{Name: "Edit", State: model.Succeeded}},
		},
	}
	review := ComputeTurnReviews(s)[0]
	if review.Status != ReviewMissingEvidence {
		t.Fatalf("status=%q, want missing evidence", review.Status)
	}
	check := findReviewCheck(t, review, "verification")
	if check.Status != ReviewMissingEvidence || check.Detail != "成功验证后又有文件修改" {
		t.Fatalf("verification check=%+v", check)
	}
}

func TestComputeTurnReviewsSeparatesTurnResultsAndUsesExplicitToolEvidence(t *testing.T) {
	pending := &model.ToolOperation{Name: "shell", Input: "go test ./...", State: model.Pending, Outcome: &model.ToolOutcome{Kind: model.OutcomeExecution, Phase: model.PhaseRunning, State: model.Unknown}}
	s := model.Session{
		Turns: []model.Turn{{ID: "turn-a", Status: "completed"}, {ID: "turn-b", Status: "running"}, {ID: "turn-c", Status: "unknown"}},
		Events: []model.Event{
			reviewExecutionEvent("verify-a", "turn-a", 1, "go test ./...", model.Succeeded),
			{ID: "change-b", TurnID: "turn-b", Type: model.ToolEvent, Sequence: 2, Source: model.SourceReference{Line: 2}, Tool: &model.ToolOperation{Name: "file_change", State: model.Succeeded}},
			{ID: "pending-b", TurnID: "turn-b", Type: model.ToolEvent, Sequence: 3, Source: model.SourceReference{Line: 3}, Tool: pending},
		},
	}
	reviews := ComputeTurnReviews(s)
	want := []ReviewStatus{ReviewVerified, ReviewWaiting, ReviewUnknown}
	if len(reviews) != len(want) {
		t.Fatalf("reviews=%+v", reviews)
	}
	for i, status := range want {
		if reviews[i].Status != status {
			t.Errorf("turn %s status=%q want %q", reviews[i].TurnID, reviews[i].Status, status)
		}
	}
	toolResults := findReviewCheck(t, reviews[1], "tool_results")
	if toolResults.Status != ReviewWaiting || len(toolResults.Evidence) != 1 || toolResults.Evidence[0].EventID != "pending-b" {
		t.Fatalf("tool result check=%+v", toolResults)
	}
}

func TestComputeTurnReviewsFailureAndUnknownResultEvidence(t *testing.T) {
	failed := reviewExecutionEvent("failed-verify", "turn-f", 12, "go test ./...", model.Failed)
	failed.Tool.StateEvidence = "exit_code 1"
	unknown := reviewExecutionEvent("unknown-call", "turn-u", 18, "go test ./...", model.Unknown)
	unknown.Tool.Outcome = nil
	s := model.Session{
		Turns:  []model.Turn{{ID: "turn-f", Status: "completed"}, {ID: "turn-u", Status: "completed"}},
		Events: []model.Event{failed, unknown},
	}
	reviews := ComputeTurnReviews(s)
	if reviews[0].Status != ReviewFailed {
		t.Fatalf("failed review=%+v", reviews[0])
	}
	failureCheck := findReviewCheck(t, reviews[0], "failures")
	if failureCheck.Status != ReviewFailed || len(failureCheck.Evidence) != 1 || failureCheck.Evidence[0].Line != 12 {
		t.Fatalf("failure check=%+v", failureCheck)
	}
	if reviews[1].Status != ReviewMissingEvidence || findReviewCheck(t, reviews[1], "tool_results").Status != ReviewMissingEvidence {
		t.Fatalf("unknown result was treated as known: %+v", reviews[1])
	}
}

func TestComputeTurnReviewsLinksRecoveredFailureEvidence(t *testing.T) {
	failed := reviewExecutionEvent("failed-verify", "turn-a", 12, "go test ./...", model.Failed)
	failed.Tool.StateEvidence = "exit_code 1"
	recovered := reviewExecutionEvent("passed-verify", "turn-a", 18, "go test ./...", model.Succeeded)
	review := ComputeTurnReviews(model.Session{
		Turns:  []model.Turn{{ID: "turn-a", Status: "completed"}},
		Events: []model.Event{failed, recovered},
	})[0]
	check := findReviewCheck(t, review, "failures")
	if check.Status != ReviewVerified {
		t.Fatalf("recovered failure status=%q, want verified", check.Status)
	}
	seen := map[string]bool{}
	for _, evidence := range check.Evidence {
		seen[evidence.EventID] = true
	}
	if len(check.Evidence) != 2 || !seen["failed-verify"] || !seen["passed-verify"] {
		t.Fatalf("expected both failure and recovery evidence, got %+v", check.Evidence)
	}
}

func TestComputeTurnReviewsVerificationRespectsUnresolvedFailures(t *testing.T) {
	type execution struct {
		command string
		state   model.OperationState
	}
	for _, tc := range []struct {
		name        string
		executions  []execution
		wantReview  ReviewStatus
		wantVerify  ReviewStatus
		wantChanges ReviewStatus
	}{
		{
			name:       "passed then failed",
			executions: []execution{{"go test ./...", model.Succeeded}, {"go test ./...", model.Failed}},
			wantReview: ReviewFailed, wantVerify: ReviewFailed, wantChanges: ReviewMissingEvidence,
		},
		{
			name:       "failed then recovered",
			executions: []execution{{"go test ./...", model.Failed}, {"go test ./...", model.Succeeded}},
			wantReview: ReviewVerified, wantVerify: ReviewVerified, wantChanges: ReviewVerified,
		},
		{
			name:       "other verification family does not recover failure",
			executions: []execution{{"go test ./...", model.Failed}, {"npm test", model.Succeeded}},
			wantReview: ReviewFailed, wantVerify: ReviewFailed, wantChanges: ReviewMissingEvidence,
		},
		{
			name:       "other package does not recover failure",
			executions: []execution{{"go test ./pkg/a", model.Failed}, {"go test ./pkg/b", model.Succeeded}},
			wantReview: ReviewFailed, wantVerify: ReviewFailed, wantChanges: ReviewMissingEvidence,
		},
		{
			name:       "repository wide verification recovers package failure",
			executions: []execution{{"go test ./pkg/a", model.Failed}, {"go test ./...", model.Succeeded}},
			wantReview: ReviewVerified, wantVerify: ReviewVerified, wantChanges: ReviewVerified,
		},
		{
			name:       "recovered then failed again",
			executions: []execution{{"go test ./...", model.Failed}, {"go test ./...", model.Succeeded}, {"go test ./...", model.Failed}},
			wantReview: ReviewFailed, wantVerify: ReviewFailed, wantChanges: ReviewMissingEvidence,
		},
		{
			name:       "non verification failure does not invalidate passed verification",
			executions: []execution{{"cat missing.txt", model.Failed}, {"go test ./...", model.Succeeded}},
			wantReview: ReviewFailed, wantVerify: ReviewVerified, wantChanges: ReviewVerified,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := []model.Event{{
				ID: "change", TurnID: "turn-a", Type: model.ToolEvent, Sequence: 1,
				Source: model.SourceReference{Line: 1},
				Tool:   &model.ToolOperation{Name: "file_change", State: model.Succeeded, Paths: []model.PathTouch{{Path: "sample.go", Direction: model.PathWrite}}},
			}}
			for index, execution := range tc.executions {
				events = append(events, reviewExecutionEvent(fmt.Sprintf("execution-%d", index), "turn-a", uint64(index+2), execution.command, execution.state))
			}
			review := ComputeTurnReviews(model.Session{Turns: []model.Turn{{ID: "turn-a", Status: "completed"}}, Events: events})[0]
			verify := findReviewCheck(t, review, "verification")
			changes := findReviewCheck(t, review, "changes")
			if review.Status != tc.wantReview || verify.Status != tc.wantVerify || changes.Status != tc.wantChanges {
				t.Fatalf("review=%q verification=%q changes=%q, want %q/%q/%q", review.Status, verify.Status, changes.Status, tc.wantReview, tc.wantVerify, tc.wantChanges)
			}
			if tc.wantVerify == ReviewFailed && verify.Detail != "存在尚未恢复的验证失败" {
				t.Fatalf("verification failure reason=%q", verify.Detail)
			}
		})
	}
}

func TestComputeTurnReviewsLinksParseWarnings(t *testing.T) {
	review := ComputeTurnReviews(model.Session{
		Turns: []model.Turn{{ID: "turn-a", Status: "completed"}},
		Events: []model.Event{{
			ID: "parse-warning", TurnID: "turn-a", Type: model.ParseWarning,
			Source: model.SourceReference{Line: 27}, Text: "unsupported record",
		}},
	})[0]
	if review.Status != ReviewMissingEvidence {
		t.Fatalf("status=%q, want missing evidence", review.Status)
	}
	check := findReviewCheck(t, review, "parsing")
	if check.Status != ReviewMissingEvidence || len(check.Evidence) != 1 || check.Evidence[0].EventID != "parse-warning" || check.Evidence[0].Line != 27 {
		t.Fatalf("parse warning evidence=%+v", check)
	}
}

func TestTurnReviewEvidenceIsBoundedAndReportsTotal(t *testing.T) {
	events := make([]model.Event, 12)
	for i := range events {
		line := uint64(i + 1)
		events[i] = model.Event{
			ID: "change-" + string(rune('a'+i)), TurnID: "turn-a", Type: model.ToolEvent,
			Sequence: line, Source: model.SourceReference{Line: line},
			Tool: &model.ToolOperation{Name: "file_change", State: model.Succeeded, Paths: []model.PathTouch{{Path: "file.go", Direction: model.PathWrite}}},
		}
	}
	review := ComputeTurnReviews(model.Session{Turns: []model.Turn{{ID: "turn-a", Status: "completed"}}, Events: events})[0]
	changes := findReviewCheck(t, review, "changes")
	if changes.EvidenceCount != 12 || len(changes.Evidence) != maxTurnReviewEvidence {
		t.Fatalf("evidence count=%d refs=%d", changes.EvidenceCount, len(changes.Evidence))
	}
	if changes.Evidence[0].EventID != events[len(events)-1].ID {
		t.Fatalf("latest evidence not prioritized: %+v", changes.Evidence[0])
	}
}
