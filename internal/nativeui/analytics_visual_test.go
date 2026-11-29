package nativeui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/audit"
	"github.com/egoist/mygo/ui"
)

// Snapshots are opt-in and contain exclusively generated demonstration data.
// AGENTLENS_UI_SNAPSHOT_DIR lets reviewers capture them without writing fixture
// images or session data into the repository during ordinary tests.
func TestAuditVisualSnapshots(t *testing.T) {
	dir := os.Getenv("AGENTLENS_UI_SNAPSHOT_DIR")
	if dir == "" {
		t.Skip("set AGENTLENS_UI_SNAPSHOT_DIR to capture sanitized native views")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	analytics := &App{theme: "dark", analyticsDays: 7, analyticsLevel: "all", analytics: sanitizedAnalyticsDashboard()}
	settings := sanitizedSettingsApp()
	settings.theme = "dark"
	settings.newCustomRule()
	settings.ruleEditor.Draft.Name = "生产配置检查（示例）"
	settings.ruleEditor.Draft.Pattern = `(?i)demo\.conf`
	report := &App{theme: "dark", analyticsDays: 7, analytics: sanitizedAnalyticsDashboard(), report: reportPreviewState{
		Open: true, Scope: "project", Project: "/tmp/agentlens-demo", Days: 7, Redact: true,
		Report: &audit.Report{Redacted: true, GeneratedAt: "2026-11-28T12:00:00Z", Markdown: "# Demo project audit\n\nScope: sanitized demonstration\n\n## Summary\n\n8 local sessions · 4 mutating sessions · 3 verified sessions.\n\n## Evidence\n\nAll project paths and session content in this image are fictitious.\n\nEstimated cost: $0.12 (not an invoice)."},
	}}
	commands := &App{theme: "dark", commandOpen: true, analytics: sanitizedAnalyticsDashboard(), analyticsDays: 7}
	for _, snapshot := range []struct {
		name          string
		app           *App
		width, height int
		view          func(*ui.Context)
	}{
		{"analytics-overview.png", analytics, 1280, 850, analytics.renderAnalytics},
		{"analytics-narrow.png", analytics, 760, 700, analytics.renderAnalytics},
		{"settings-rule-editor.png", settings, 760, 620, settings.renderSettings},
		{"report-preview.png", report, 1280, 850, func(c *ui.Context) { report.renderAnalytics(c); report.reportPreview(c) }},
		{"command-palette.png", commands, 760, 620, func(c *ui.Context) { commands.renderAnalytics(c); commands.commandPalette(c) }},
	} {
		t.Run(snapshot.name, func(t *testing.T) {
			tester := ui.NewTester(func(c *ui.Context) { snapshot.app.applyWorkbenchTheme(c); snapshot.view(c) }, snapshot.width, snapshot.height)
			tester.Advance(500 * time.Millisecond)
			file, err := os.Create(filepath.Join(dir, snapshot.name))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, tester.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
