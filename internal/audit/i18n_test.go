package audit

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/i18n"
	"github.com/amlun/agentlens/internal/store"
)

func TestMain(m *testing.M) {
	i18n.Set(i18n.Chinese)
	os.Exit(m.Run())
}

func TestReportsUseCurrentLanguageAndPreserveSnapshot(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })
	han := regexp.MustCompile("[一-龥]")
	for _, lang := range []i18n.Lang{i18n.English, i18n.Chinese} {
		i18n.Set(lang)
		for _, redact := range []bool{false, true} {
			s, summary := syntheticShareSession()
			digest, evaluation := evaluate(s, summary)
			reports := []Report{BuildSessionReport(s, summary, digest, evaluation, redact), BuildProjectReport(store.AnalyticsDashboard{TotalSessions: 1, PartialSessions: 1}, redact)}
			for _, report := range reports {
				for name, text := range map[string]string{"title": report.Title, "markdown": report.Markdown, "json": report.JSON, "html": report.HTML, "manifest": report.Manifest} {
					if redact && strings.Contains(text, "PRIVATE") {
						t.Errorf("%s %s leaked private source data", report.Scope, name)
					}
					if lang == i18n.English && han.MatchString(text) {
						t.Errorf("English %s %s (redact=%v) contains Chinese: %s", report.Scope, name, redact, text)
					}
					if lang == i18n.Chinese && !han.MatchString(text) {
						t.Errorf("Chinese %s %s lost source text", report.Scope, name)
					}
				}
				if !strings.Contains(report.HTML, "lang=\""+string(lang)+"\"") {
					t.Errorf("wrong HTML language: %s", report.HTML)
				}
				i18n.Set(i18n.English)
				if lang == i18n.English {
					i18n.Set(i18n.Chinese)
				}
				if _, err := BuildShareArchive(report); err != nil {
					t.Errorf("language switch invalidated snapshot: %v", err)
				}
				i18n.Set(lang)
			}
		}
	}
}

func TestReportLocalizationPreservesSourceFields(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })
	i18n.Set(i18n.English)
	source := "设置"
	payload := map[string]any{"title": source, "summary": source, "objective": source, "command": source, "output": source, "path": source, "status": "verified"}
	localizeShareValue(payload)
	for _, key := range []string{"objective", "command", "output", "path"} {
		if payload[key] != source {
			t.Errorf("source field %s changed: %v", key, payload[key])
		}
	}
	if payload["title"] != "Settings" || payload["summary"] != "Settings" || payload["status"] != "verified" {
		t.Fatalf("localized labels or status mismatch: %v", payload)
	}
}
