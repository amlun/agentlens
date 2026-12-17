package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"

	"github.com/amlun/agentlens/internal/audit"
)

func reportSelectedFormat(state reportPreviewState) string {
	if state.Format != "" {
		return state.Format
	}
	if state.JSON {
		return "json"
	}
	return "markdown"
}

func reportExportData(report audit.Report, format string) ([]byte, string, string, error) {
	var content, ext, label string
	switch format {
	case "markdown":
		content, ext, label = report.Markdown, ".md", "Markdown"
	case "json":
		content, ext, label = report.JSON, ".json", "JSON"
	case "html":
		content, ext, label = report.HTML, ".html", "HTML"
	case "manifest":
		content, ext, label = report.Manifest, ".json", i18n.T("evidence_list_json")
	case "zip":
		data, err := audit.BuildShareArchive(report)
		return data, ".zip", i18n.T("evidence_share_package_zip"), err
	default:
		return nil, "", "", fmt.Errorf("%s", fmt.Sprintf(i18n.T("unknown_report_format_s"), format))
	}
	if content == "" {
		return nil, ext, label, fmt.Errorf("%s", i18n.T("report_not_generated_yet_regenerate_the"))
	}
	return []byte(content), ext, label, nil
}
