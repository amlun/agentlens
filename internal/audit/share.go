package audit

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
	"github.com/amlun/agentlens/internal/store"
)

const ShareSchemaVersion = "1"

var omittedCategories = []string{"提示词和目标", "命令", "工具输出和代码正文", "路径和敏感文件名", "诊断原文"}

// BuildSessionReport uses the same Turn analysis as the desktop review card.
// A redacted report suppresses whole source fields rather than guessing which
// fragments of a prompt or command might be sensitive.
func BuildSessionReport(s model.Session, summary session.Summary, digest analyze.Digest, eval guardrails.Evaluation, redact bool) Report {
	report := buildSessionReport(s, summary, digest, eval, false)
	reviews := analyze.ComputeTurnReviews(s)
	payload := decodeObject(report.JSON)
	payload["turnReviews"] = reviewPayload(reviews)
	payload["coverage"] = map[string]any{
		"status": store.SessionIndexStatus(s), "records": s.Coverage.Records, "ignored": s.Coverage.Ignored, "unknown": s.Coverage.Unknown,
		"unknownTypes": nonNil(s.Coverage.UnknownTypes), "warnings": nonNil(s.Warnings),
		"countingNote": "records 为非空源记录数；unknown/ignored 可按内容块或投影计数，不用于计算记录覆盖百分比",
	}
	manifest := decodeObject(marshal(sessionManifest(s, reviews)))
	if redact {
		payload = redactShareValue(payload, "").(map[string]any)
		manifest = redactShareValue(manifest, "").(map[string]any)
		report.Title = "AgentLens 任务证据报告"
	}
	report.Redacted = redact
	if redact {
		report.Markdown = redactedMarkdown(report, payload)
	} else {
		report.Markdown += reviewMarkdown(payload["turnReviews"])
	}
	return finishShareReport(report, payload, manifest)
}

// Project reports contain index aggregates, not re-read source-log evidence.
func BuildProjectReport(dash store.AnalyticsDashboard, redact bool) Report {
	report := buildProjectReport(dash, false)
	payload := decodeObject(report.JSON)
	payload["turnReviews"] = []any{}
	manifest := map[string]any{
		"aggregateOnly": true, "format": "index", "turns": []any{},
		"note": "仅包含索引聚合，未读取源日志；不提供逐任务来源证据或日志覆盖百分比",
	}
	if redact {
		payload = redactShareValue(payload, "").(map[string]any)
	}
	report.Redacted = redact
	if redact {
		report.Markdown = redactedMarkdown(report, payload)
	}
	return finishShareReport(report, payload, manifest)
}

func decodeObject(text string) map[string]any {
	var value map[string]any
	_ = json.Unmarshal([]byte(text), &value)
	if value == nil {
		value = map[string]any{}
	}
	return value
}

func reviewPayload(reviews []analyze.TurnReview) any {
	var value any
	_ = json.Unmarshal([]byte(marshal(nonNil(reviews))), &value)
	return lowerCamelFields(value)
}

// Analysis structs intentionally have no wire-format tags. Keep this schema
// local to audit rather than coupling the analysis model to an export format.
func lowerCamelFields(value any) any {
	switch value := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			key = strings.ReplaceAll(strings.ReplaceAll(key, "ID", "Id"), "CWD", "Cwd")
			r, size := utf8.DecodeRuneInString(key)
			key = string(unicode.ToLower(r)) + key[size:]
			out[key] = lowerCamelFields(item)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for index, item := range value {
			out[index] = lowerCamelFields(item)
		}
		return out
	default:
		return value
	}
}

func opaqueID(value string) string {
	if value == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(value))
	return "id-" + hex.EncodeToString(sum[:12])
}

func redactShareValue(value any, key string) any {
	switch value := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for name, item := range value {
			out[name] = redactShareValue(item, name)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for index, item := range value {
			out[index] = redactShareValue(item, key)
		}
		return out
	case []string:
		out := make([]string, len(value))
		for index, item := range value {
			out[index], _ = redactShareValue(item, key).(string)
		}
		return out
	case string:
		if value == "" {
			return value
		}
		switch key {
		case "objective":
			return "[已省略提示词]"
		case "command", "actionCmd":
			return "[已省略命令]"
		case "output":
			return "[已省略工具输出]"
		case "path", "cwd", "resolvedPath", "resourceKey", "project", "projectFilter", "sessionPath", "latestSessionPath", "verifiedSessionPath", "unresolvedSessionPath", "targets":
			return "[已省略路径]"
		case "title":
			switch value {
			case "验证", "文件修改", "失败与恢复", "工具结果", "日志解析":
				return value
			}
			return "[已省略诊断原文]"
		case "whyItMatters", "prediction", "trigger", "suggestion", "message", "pricingNote", "warnings":
			return "[已省略诊断原文]"
		case "unknownTypes":
			return opaqueID(value)
		case "agent", "format":
			switch value {
			case "codex", "claude", "cursor", "index":
				return value
			default:
				return "unknown"
			}
		case "version":
			return "[版本原文已省略]"
		case "id", "ruleId", "turnId", "eventId", "sessionId", "latestEventId", "evidenceIds":
			return opaqueID(value)
		case "toolName":
			switch strings.ToLower(value) {
			case "shell", "bash", "exec", "exec_command", "write_stdin", "wait", "read", "readfile", "read_file", "write", "edit", "multiedit", "file_change", "apply_patch", "grep", "glob", "web.search", "web.run":
				return value
			default:
				return "其他工具"
			}
		case "record":
			return "[源记录类型已省略]"
		}
		return value
	default:
		return value
	}
}

func reviewMarkdown(value any) string {
	var md strings.Builder
	md.WriteString("\n### 任务审查\n\n")
	reviews, _ := value.([]any)
	if len(reviews) == 0 {
		md.WriteString("没有可归属的任务。\n")
	}
	for index, item := range reviews {
		review, _ := item.(map[string]any)
		fmt.Fprintf(&md, "#### T%d · %v\n\n- 状态：%v\n- 目标：%s\n- 结论：%s\n- 消息数：%v\n", index+1, review["turnId"], review["status"], cell(fmt.Sprint(review["objective"])), cell(fmt.Sprint(review["summary"])), review["messageCount"])
		checks, _ := review["checks"].([]any)
		for _, item := range checks {
			check, _ := item.(map[string]any)
			fmt.Fprintf(&md, "- 检查：%s · %v — %s\n", cell(fmt.Sprint(check["title"])), check["status"], cell(fmt.Sprint(check["detail"])))
			refs, _ := check["evidence"].([]any)
			for _, item := range refs {
				ref, _ := item.(map[string]any)
				fmt.Fprintf(&md, "  - 证据：%v · #L%v\n", ref["eventId"], ref["line"])
			}
		}
		fmt.Fprintf(&md, "- 文件 / 验证 / 调用总数：%v / %v / %v（明细有上限，完整计数见 JSON）\n\n", review["fileCount"], review["verificationCount"], review["operationCount"])
	}
	return md.String()
}

func redactedMarkdown(report Report, payload map[string]any) string {
	var md strings.Builder
	fmt.Fprintf(&md, "## %s\n\n已脱敏：省略提示词、命令、工具输出和代码正文、路径和敏感文件名、诊断原文。标识使用匿名引用；状态、退出码、计数和来源行保留。\n\n", report.Title)
	if report.Scope == "session" {
		verification, _ := payload["verification"].(map[string]any)
		fmt.Fprintf(&md, "- 修改文件：%v\n- 验证运行 / 通过：%v / %v\n- 未恢复失败：%v\n", verification["filesModified"], verification["verifyRuns"], verification["verifyPassed"], verification["unresolvedFailures"])
		md.WriteString(reviewMarkdown(payload["turnReviews"]))
		md.WriteString("\n" + sessionFooter + "\n")
	} else {
		dashboard, _ := payload["dashboard"].(map[string]any)
		fmt.Fprintf(&md, "- 会话总数：%v\n- 已完整解析 / 部分 / 失败：%v / %v / %v\n- 未恢复失败：%v\n\n仅包含索引聚合，不提供逐任务来源证据。存在部分或失败会话时，不能据此判断无风险；无完整变更会话可评估时不计算验证闭环率。\n", dashboard["totalSessions"], dashboard["readySessions"], dashboard["partialSessions"], dashboard["failedSessions"], dashboard["unresolvedFailures"])
		md.WriteString("\n" + projectFooter + "\n")
	}
	return md.String()
}

func sessionManifest(s model.Session, reviews []analyze.TurnReview) map[string]any {
	type sourceKey struct {
		eventID string
		line    uint64
	}
	sources := make(map[sourceKey]model.SourceReference, len(s.Events))
	addSource := func(id string, source model.SourceReference) {
		if id == "" || source.Line == 0 {
			return
		}
		key := sourceKey{id, source.Line}
		if existing, ok := sources[key]; ok {
			if source.Format == "" {
				source.Format = existing.Format
			}
			if source.Record == "" {
				source.Record = existing.Record
			}
			if source.Digest == ([16]byte{}) {
				source.Digest = existing.Digest
			}
		}
		sources[key] = source
	}
	for _, event := range s.Events {
		addSource(event.ID, event.Source)
		if event.Tool == nil {
			continue
		}
		addSource(event.ID, event.Tool.ResultSource)
		// Folded exec/wait results no longer have their own canonical event.
		// Their original digest remains on the outcome evidence reference.
		var collectSources func(*model.ToolOutcome)
		collectSources = func(outcome *model.ToolOutcome) {
			if outcome == nil {
				return
			}
			for _, ref := range outcome.EvidenceRefs {
				format := event.Source.Format
				if format == "" {
					format = s.Agent
				}
				addSource(ref.EventID, model.SourceReference{Line: ref.Line, Format: format, Digest: ref.Digest})
			}
			collectSources(outcome.Execution)
		}
		collectSources(event.Tool.Outcome)
	}
	turns := make([]any, 0, len(reviews))
	for _, review := range reviews {
		var refs []map[string]any
		seen := map[string]bool{}
		var collect func(any)
		collect = func(value any) {
			switch value := value.(type) {
			case map[string]any:
				if id, ok := value["eventId"].(string); ok {
					line, _ := value["line"].(float64)
					if id == "" || line <= 0 {
						return
					}
					key := fmt.Sprintf("%s:%d", id, uint64(line))
					if !seen[key] {
						seen[key] = true
						ref := map[string]any{"eventId": id, "line": uint64(line)}
						source := sources[sourceKey{id, uint64(line)}]
						if source.Line == uint64(line) {
							ref["format"], ref["record"] = source.Format, source.Record
							if source.Digest != ([16]byte{}) {
								ref["digest"] = hex.EncodeToString(source.Digest[:])
							}
						}
						refs = append(refs, ref)
					}
				}
				for _, item := range value {
					collect(item)
				}
			case []any:
				for _, item := range value {
					collect(item)
				}
			}
		}
		collect(reviewPayload([]analyze.TurnReview{review}))
		sort.Slice(refs, func(i, j int) bool {
			left, right := refs[i]["line"].(uint64), refs[j]["line"].(uint64)
			if left != right {
				return left < right
			}
			return refs[i]["eventId"].(string) < refs[j]["eventId"].(string)
		})
		count := len(refs)
		if len(refs) > 64 {
			refs = refs[:64]
		}
		turns = append(turns, map[string]any{"turnId": review.TurnID, "status": review.Status, "evidenceCount": count, "evidence": nonNil(refs)})
	}
	return map[string]any{
		"aggregateOnly": false, "format": s.Agent,
		"coverage": map[string]any{"records": s.Coverage.Records, "ignored": s.Coverage.Ignored, "unknown": s.Coverage.Unknown, "unknownTypes": nonNil(s.Coverage.UnknownTypes), "warnings": nonNil(s.Warnings)},
		"turns":    turns, "note": "仅包含来源引用与日志摘要，不包含原始日志；引用本身不证明代码正确，unknown 为未识别项次数，不是记录覆盖率",
	}
}

func finishShareReport(report Report, payload, manifest map[string]any) Report {
	for _, target := range []map[string]any{payload, manifest} {
		target["schemaVersion"], target["parserVersion"] = ShareSchemaVersion, adapter.ParserVersion
		target["title"], target["generatedAt"], target["scope"], target["redacted"] = report.Title, report.GeneratedAt, report.Scope, report.Redacted
		target["redaction"] = map[string]any{"enabled": report.Redacted, "omittedCategories": []string{}}
		if report.Redacted {
			target["redaction"].(map[string]any)["omittedCategories"] = append([]string(nil), omittedCategories...)
		}
	}
	report.JSON = marshal(payload)
	report.HTML = renderShareHTML(report)
	files := []any{}
	for _, file := range reportFiles(report)[:3] {
		sum := sha256.Sum256([]byte(file.data))
		files = append(files, map[string]any{"name": file.name, "sha256": hex.EncodeToString(sum[:]), "bytes": len(file.data)})
	}
	manifest["files"] = files
	report.Manifest = marshal(manifest)
	return report
}

var shareHTML = template.Must(template.New("report").Parse(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Title}}</title><style>body{margin:0 auto;padding:24px;max-width:960px;font:16px/1.6 system-ui,sans-serif;color:#1b332e;background:#f2f7f4}pre{white-space:pre-wrap;overflow-wrap:anywhere;font:inherit}</style></head><body><h1>{{.Title}}</h1><p>{{.GeneratedAt}}</p><pre>{{.Markdown}}</pre></body></html>`))

func renderShareHTML(report Report) string {
	var buf bytes.Buffer
	if err := shareHTML.Execute(&buf, report); err != nil {
		return ""
	}
	return buf.String()
}

type reportFile struct{ name, data string }

func reportFiles(report Report) []reportFile {
	return []reportFile{{"report.md", report.Markdown}, {"report.json", report.JSON}, {"report.html", report.HTML}, {"evidence-manifest.json", report.Manifest}}
}

// BuildShareArchive validates the snapshot and bundles only generated files.
// It neither opens source logs nor reads workspace paths. Manifest hashes
// reject mixing stale text/JSON/HTML from different previews.
func BuildShareArchive(report Report) ([]byte, error) {
	if report.Title == "" || report.GeneratedAt == "" || report.HTML != renderShareHTML(report) {
		return nil, fmt.Errorf("incomplete or inconsistent report snapshot")
	}
	for _, file := range reportFiles(report) {
		if strings.TrimSpace(file.data) == "" {
			return nil, fmt.Errorf("missing %s", file.name)
		}
	}
	manifest := decodeObject(report.Manifest)
	for _, text := range []string{report.JSON, report.Manifest} {
		var meta struct {
			SchemaVersion, ParserVersion, Title, GeneratedAt, Scope string
			Redacted                                                bool
		}
		if err := json.Unmarshal([]byte(text), &meta); err != nil || meta.SchemaVersion != ShareSchemaVersion || meta.ParserVersion != adapter.ParserVersion || meta.Title != report.Title || meta.GeneratedAt != report.GeneratedAt || meta.Scope != report.Scope || meta.Redacted != report.Redacted {
			return nil, fmt.Errorf("inconsistent report metadata")
		}
		object := decodeObject(text)
		redaction, _ := object["redaction"].(map[string]any)
		if redacted, ok := object["redacted"].(bool); !ok || redacted != report.Redacted || redaction["enabled"] != report.Redacted {
			return nil, fmt.Errorf("inconsistent redaction metadata")
		}
	}
	files := reportFiles(report)
	hashes, _ := manifest["files"].([]any)
	if len(hashes) != 3 {
		return nil, fmt.Errorf("incomplete report manifest")
	}
	for index, item := range hashes {
		entry, _ := item.(map[string]any)
		sum := sha256.Sum256([]byte(files[index].data))
		if entry["name"] != files[index].name || entry["sha256"] != hex.EncodeToString(sum[:]) {
			return nil, fmt.Errorf("report differs from preview manifest")
		}
	}
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for _, file := range files {
		header := &zip.FileHeader{Name: file.name, Method: zip.Deflate}
		header.SetMode(0600)
		writer, err := archive.CreateHeader(header)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(writer, file.data); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
