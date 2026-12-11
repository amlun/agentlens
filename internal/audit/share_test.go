package audit

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
)

func syntheticShareSession() (model.Session, session.Summary) {
	started := time.Date(2026, 12, 4, 10, 0, 0, 0, time.FixedZone("synthetic", 7200))
	digest := sha256.Sum256([]byte("synthetic-source-bytes"))
	var sourceDigest [16]byte
	copy(sourceDigest[:], digest[:16])
	code := int64(0)
	s := model.Session{
		ID: "SESSION_PRIVATE_MARKER", Agent: "codex", Path: "/synthetic/PATH_PRIVATE_MARKER/session.jsonl", CWD: "/synthetic/PATH_PRIVATE_MARKER",
		Coverage: model.Coverage{Records: 8, Ignored: 2, Unknown: 1, UnknownTypes: []string{"UNKNOWN_PRIVATE_MARKER"}},
		Warnings: []string{"WARNING_PRIVATE_MARKER /synthetic/.env.credentials"},
		Turns:    []model.Turn{{ID: "TURN_PRIVATE_MARKER", CWD: "/synthetic/PATH_PRIVATE_MARKER", StartedAt: started, EndedAt: started.Add(time.Minute), Status: "completed"}},
		Events: []model.Event{
			{ID: "PROMPT_PRIVATE_ID", TurnID: "TURN_PRIVATE_MARKER", Type: model.UserMessage, Sequence: 1, Time: started, Text: "PROMPT_PRIVATE_MARKER <script>alert('synthetic')</script>", Source: model.SourceReference{Line: 1, Format: "codex", Digest: sourceDigest}},
			{ID: "WRITE_PRIVATE_ID", TurnID: "TURN_PRIVATE_MARKER", Type: model.ToolEvent, Sequence: 2, Time: started, Source: model.SourceReference{Line: 2, Format: "codex", Digest: sourceDigest}, Tool: &model.ToolOperation{Name: "Write", Input: "CODE_PRIVATE_MARKER", State: model.Succeeded, Paths: []model.PathTouch{{Path: ".env.SENSITIVE_PRIVATE_MARKER", Direction: model.PathWrite}}}},
			{ID: "VERIFY_PRIVATE_ID", TurnID: "TURN_PRIVATE_MARKER", Type: model.ToolEvent, Sequence: 3, Time: started, Context: &model.EventContext{CWD: "/synthetic/PATH_PRIVATE_MARKER"}, Source: model.SourceReference{Line: 3, Format: "codex", Digest: sourceDigest}, Tool: &model.ToolOperation{Name: "shell", Input: "COMMAND_PRIVATE_MARKER=1 go test ./...", Output: "OUTPUT_PRIVATE_MARKER", State: model.Succeeded, ResultLine: 4, ResultSource: model.SourceReference{Line: 4, Format: "codex", Record: "function_call_output", Digest: sourceDigest}, Outcome: &model.ToolOutcome{Kind: model.OutcomeExecution, Phase: model.PhaseFinished, State: model.Succeeded, Complete: true, EvidenceKind: model.EvidenceExitCode, ExitCode: &code}}},
		},
	}
	summary := session.Summary{ID: s.ID, Agent: s.Agent, CWD: s.CWD, Path: s.Path, Objective: s.Events[0].Text, Activity: "ended"}
	return s, summary
}

func TestShareReportFormatsUseTurnAnalysisAndManifest(t *testing.T) {
	s, summary := syntheticShareSession()
	digest, evaluation := evaluate(s, summary)
	report := BuildSessionReport(s, summary, digest, evaluation, false)
	payload, manifest := decodeObject(report.JSON), decodeObject(report.Manifest)
	if payload["schemaVersion"] != ShareSchemaVersion || payload["parserVersion"] != adapter.ParserVersion || manifest["parserVersion"] != adapter.ParserVersion {
		t.Fatal("missing schema/parser version metadata")
	}
	reviews, ok := payload["turnReviews"].([]any)
	if !ok || len(reviews) != 1 {
		t.Fatalf("missing turn reviews: %s", report.JSON)
	}
	actual := reviews[0].(map[string]any)
	expected := analyze.ComputeTurnReviews(s)[0]
	if actual["turnId"] != expected.TurnID || actual["status"] != string(expected.Status) || actual["messageCount"] != float64(expected.MessageCount) || actual["verificationCount"] != float64(expected.VerificationCount) {
		t.Fatalf("export changed analysis result: %+v / %+v", actual, expected)
	}
	if !strings.Contains(report.Markdown, string(expected.Status)) || !strings.Contains(report.Markdown, "#L3") {
		t.Fatalf("Markdown missing Turn state/evidence: %s", report.Markdown)
	}
	if !strings.Contains(report.JSON, "OUTPUT_PRIVATE_MARKER") || !strings.Contains(report.JSON, "COMMAND_PRIVATE_MARKER") {
		t.Fatal("unredacted verification details missing")
	}
	if strings.Contains(report.HTML, "<script>") || strings.Contains(report.HTML, "<img") || !strings.Contains(report.HTML, "&lt;script&gt;") || strings.Contains(report.HTML, "src=") {
		t.Fatalf("HTML did not escape raw session fields: %s", report.HTML)
	}
	if !strings.Contains(report.Manifest, "digest") || strings.Contains(report.Manifest, "OUTPUT_PRIVATE_MARKER") {
		t.Fatalf("manifest should contain source references, not body: %s", report.Manifest)
	}
	refs := manifest["turns"].([]any)[0].(map[string]any)["evidence"].([]any)
	foundResult := false
	for _, value := range refs {
		ref := value.(map[string]any)
		foundResult = foundResult || ref["line"] == float64(4)
	}
	if !foundResult {
		t.Fatal("manifest lost paired result source line")
	}
	assertLowerCamelKeys(t, payload)
}

func TestShareReportRecoveryUsesLoggedDirectory(t *testing.T) {
	for _, sameDirectory := range []bool{true, false} {
		name, successCWD, wantReview, wantVerification := "different directory", "/synthetic/other", "failed", "unverified"
		wantResolved, wantUnresolved := float64(0), float64(1)
		if sameDirectory {
			name, successCWD, wantReview, wantVerification = "same directory", "/synthetic/repo", "verified", "verified"
			wantResolved, wantUnresolved = 1, 0
		}
		t.Run(name, func(t *testing.T) {
			s, summary := fixtureSession("/synthetic/repo", toolEvent("write", 1, "Write", "main.go", model.PathWrite))
			s.Turns = []model.Turn{{ID: "t1", Status: "completed"}}
			s.Events = append(s.Events,
				model.Event{ID: "failure", TurnID: "t1", Type: model.ToolEvent, Source: model.SourceReference{Line: 2}, Context: &model.EventContext{CWD: s.CWD}, Tool: &model.ToolOperation{Name: "shell", Input: "go test ./pkg/example", State: model.Failed}},
				model.Event{ID: "success", TurnID: "t1", Type: model.ToolEvent, Source: model.SourceReference{Line: 3}, Context: &model.EventContext{CWD: successCWD}, Tool: &model.ToolOperation{Name: "shell", Input: "go test ./...", State: model.Succeeded}},
			)
			digest, evaluation := evaluate(s, summary)
			hasUnverifiedFinding := false
			for _, finding := range evaluation.Findings {
				hasUnverifiedFinding = hasUnverifiedFinding || finding.RuleID == "unverified_changes"
			}
			if hasUnverifiedFinding == sameDirectory {
				t.Fatalf("guardrail disagrees with recovery: %+v", evaluation.Findings)
			}
			for _, redacted := range []bool{true, false} {
				report := BuildSessionReport(s, summary, digest, evaluation, redacted)
				payload := decodeObject(report.JSON)
				verification := payload["verification"].(map[string]any)
				review := payload["turnReviews"].([]any)[0].(map[string]any)
				if verification["status"] != wantVerification || verification["resolvedFailures"] != wantResolved || verification["unresolvedFailures"] != wantUnresolved || review["status"] != wantReview {
					t.Fatalf("report recovery disagrees: %+v / %+v", verification, review)
				}
				if _, err := BuildShareArchive(report); err != nil {
					t.Fatalf("invalid share snapshot: %v", err)
				}
			}
		})
	}
}

func assertLowerCamelKeys(t *testing.T, value any) {
	t.Helper()
	switch value := value.(type) {
	case map[string]any:
		for key, item := range value {
			if len(key) > 0 && key[0] >= 'A' && key[0] <= 'Z' {
				t.Errorf("non lowerCamel JSON key %q", key)
			}
			assertLowerCamelKeys(t, item)
		}
	case []any:
		for _, item := range value {
			assertLowerCamelKeys(t, item)
		}
	}
}

func TestShareStrictRedactionAcrossAllFormats(t *testing.T) {
	s, summary := syntheticShareSession()
	digest, evaluation := evaluate(s, summary)
	evaluation.Findings = append(evaluation.Findings, guardrails.Finding{RuleID: "RULE_PRIVATE_MARKER", Title: "FINDING_PRIVATE_MARKER", WhyItMatters: "WHY_PRIVATE_MARKER", ActionCmd: "ACTION_PRIVATE_MARKER"})
	report := BuildSessionReport(s, summary, digest, evaluation, true)
	markers := []string{"SESSION_PRIVATE_MARKER", "TURN_PRIVATE_MARKER", "PROMPT_PRIVATE_ID", "WRITE_PRIVATE_ID", "VERIFY_PRIVATE_ID", "PROMPT_PRIVATE_MARKER", "COMMAND_PRIVATE_MARKER", "OUTPUT_PRIVATE_MARKER", "CODE_PRIVATE_MARKER", "PATH_PRIVATE_MARKER", "SENSITIVE_PRIVATE_MARKER", "UNKNOWN_PRIVATE_MARKER", "WARNING_PRIVATE_MARKER", "FINDING_PRIVATE_MARKER", "RULE_PRIVATE_MARKER", "WHY_PRIVATE_MARKER", "ACTION_PRIVATE_MARKER", ".env", ".env.credentials"}
	for _, file := range reportFiles(report) {
		for _, marker := range markers {
			if strings.Contains(file.data, marker) {
				t.Errorf("%s leaked %q: %s", file.name, marker, file.data)
			}
		}
	}
	if !strings.Contains(report.Markdown, "已脱敏") || !strings.Contains(report.JSON, "omittedCategories") {
		t.Fatal("missing omission notice")
	}
	payload := decodeObject(report.JSON)
	review := payload["turnReviews"].([]any)[0].(map[string]any)
	verification := review["verifications"].([]any)[0].(map[string]any)
	if verification["exitCode"] != float64(0) || verification["status"] != "verified" || verification["command"] != "[已省略命令]" || verification["output"] != "[已省略工具输出]" {
		t.Fatalf("redaction lost structured evidence: %+v", verification)
	}
	manifest := decodeObject(report.Manifest)
	turn := manifest["turns"].([]any)[0].(map[string]any)
	if review["turnId"] != turn["turnId"] || turn["status"] != review["status"] {
		t.Fatal("anonymous identities or states do not match between formats")
	}
	if s.Events[0].Text != "PROMPT_PRIVATE_MARKER <script>alert('synthetic')</script>" || s.Events[1].Tool.Paths[0].Path != ".env.SENSITIVE_PRIVATE_MARKER" {
		t.Fatal("report generation mutated source session")
	}
}

func TestShareArchiveContainsOnlySnapshotFiles(t *testing.T) {
	s, summary := syntheticShareSession()
	digest, evaluation := evaluate(s, summary)
	for _, redacted := range []bool{true, false} {
		report := BuildSessionReport(s, summary, digest, evaluation, redacted)
		raw, err := BuildShareArchive(report)
		if err != nil {
			t.Fatal(err)
		}
		reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil || len(reader.File) != 4 {
			t.Fatalf("invalid archive: %v", err)
		}
		for index, file := range reader.File {
			expected := reportFiles(report)[index]
			if file.Name != expected.name || file.Mode().Perm() != 0600 {
				t.Fatalf("unsafe archive file: %s %v", file.Name, file.Mode())
			}
			stream, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			content, err := io.ReadAll(stream)
			stream.Close()
			if err != nil || string(content) != expected.data {
				t.Fatalf("archive differs from preview: %s %v", file.Name, err)
			}
		}
	}
}

func TestShareArchiveRejectsIncompleteOrMixedPreviews(t *testing.T) {
	s, summary := syntheticShareSession()
	digest, evaluation := evaluate(s, summary)
	original := BuildSessionReport(s, summary, digest, evaluation, true)
	for _, tc := range []struct {
		name string
		edit func(*Report)
	}{
		{"missing format", func(report *Report) { report.Manifest = "" }},
		{"malformed JSON", func(report *Report) { report.JSON = "{bad" }},
		{"stale Markdown", func(report *Report) { report.Markdown += "stale"; report.HTML = renderShareHTML(*report) }},
		{"injected HTML", func(report *Report) { report.HTML += "<script>bad</script>" }},
		{"redaction flag changed", func(report *Report) { report.Redacted = false }},
		{"source JSON mixed", func(report *Report) { report.JSON = BuildSessionReport(s, summary, digest, evaluation, false).JSON }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := original
			tc.edit(&report)
			if _, err := BuildShareArchive(report); err == nil {
				t.Fatal("accepted incomplete or mixed snapshot")
			}
		})
	}
}

func TestProjectShareFormatsAreAggregateOnlyAndRedacted(t *testing.T) {
	dash := dashboard()
	dash.Projects[0].Project = "PROJECT_PRIVATE_MARKER"
	dash.Findings[0].Objective = "PROMPT_PRIVATE_MARKER"
	dash.Findings[0].Message = "OUTPUT_PRIVATE_MARKER"
	dash.Findings[0].ActionCmd = "COMMAND_PRIVATE_MARKER"
	dash.Findings[0].RuleID = "RULE_PRIVATE_MARKER"
	report := BuildProjectReport(dash, true)
	for _, file := range reportFiles(report) {
		for _, marker := range []string{"PROJECT_PRIVATE_MARKER", "PROMPT_PRIVATE_MARKER", "OUTPUT_PRIVATE_MARKER", "COMMAND_PRIVATE_MARKER", "RULE_PRIVATE_MARKER", "/Users/alice", ".env", "internal/app.go"} {
			if strings.Contains(file.data, marker) {
				t.Errorf("project %s leaked %q", file.name, marker)
			}
		}
	}
	if decodeObject(report.Manifest)["aggregateOnly"] != true || !strings.Contains(report.Markdown, "数据来源：本机索引聚合") {
		t.Fatal("project export claims raw evidence")
	}
	if _, err := BuildShareArchive(report); err != nil {
		t.Fatal(err)
	}
}

func TestShareManifestOmitsMissingEvidenceReferences(t *testing.T) {
	s, summary := syntheticShareSession()
	s.Events[1].Tool.State = model.Unknown
	s.Events = append(s.Events, model.Event{ID: "missing-source", TurnID: s.Turns[0].ID, Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "Read", State: model.Unknown}})
	digest, evaluation := evaluate(s, summary)
	for _, redact := range []bool{false, true} {
		report := BuildSessionReport(s, summary, digest, evaluation, redact)
		manifest := decodeObject(report.Manifest)
		turn := manifest["turns"].([]any)[0].(map[string]any)
		refs := turn["evidence"].([]any)
		for _, value := range refs {
			ref := value.(map[string]any)
			if ref["eventId"] == "" || ref["line"].(float64) <= 0 {
				t.Fatalf("manifest counted missing reference: %+v", ref)
			}
		}
		if turn["evidenceCount"] != float64(len(refs)) {
			t.Fatalf("missing references affected total count: %+v", turn)
		}
	}
}

func TestShareManifestRetainsFoldedContinuationSources(t *testing.T) {
	s, summary := syntheticShareSession()
	firstDigest := sha256.Sum256([]byte("synthetic exec result"))
	waitDigest := sha256.Sum256([]byte("synthetic wait result"))
	nestedDigest := sha256.Sum256([]byte("synthetic nested execution result"))
	refs := []model.OutcomeEvidence{
		{EventID: "folded-exec-result", Line: 4, Digest: [16]byte(firstDigest[:16])},
		{EventID: "folded-wait-result", Line: 6, Digest: [16]byte(waitDigest[:16])},
		{EventID: "folded-nested-result", Line: 8, Digest: [16]byte(nestedDigest[:16])},
	}
	tool := s.Events[2].Tool
	tool.ResultLine, tool.ResultSource.Line = 8, 8
	tool.ResultSource.Digest = refs[2].Digest
	tool.Outcome.EvidenceRefs = refs[:2]
	tool.Outcome.Execution = &model.ToolOutcome{EvidenceRefs: refs[2:]}
	digest, evaluation := evaluate(s, summary)
	for _, redact := range []bool{false, true} {
		report := BuildSessionReport(s, summary, digest, evaluation, redact)
		manifest := decodeObject(report.Manifest)
		items := manifest["turns"].([]any)[0].(map[string]any)["evidence"].([]any)
		for _, expected := range refs {
			id := expected.EventID
			if redact {
				id = opaqueID(id)
			}
			found := false
			for _, item := range items {
				ref := item.(map[string]any)
				if ref["eventId"] == id && ref["line"] == float64(expected.Line) {
					found = true
					if ref["digest"] != hex.EncodeToString(expected.Digest[:]) || ref["format"] != "codex" {
						t.Errorf("folded result lost original source: %+v", ref)
					}
				}
			}
			if !found {
				t.Errorf("missing folded source %s at line %d (redact=%v)", id, expected.Line, redact)
			}
		}
	}
}
