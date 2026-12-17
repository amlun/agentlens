package nativeui

import (
	"bytes"
	"encoding/json"
	"github.com/amlun/agentlens/internal/i18n"
	"regexp"
	"strings"
	"unicode"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/model"
)

// Presentation is derived from canonical types, path directions and adapter
// outcomes. Glyph is an existing source name, not a result-state assertion.
type messagePresentation struct {
	Label, Glyph, Semantic, Format string
}

func monitorMessagePresentation(event bindings.Event) messagePresentation {
	switch model.EventType(event.Type) {
	case model.UserMessage:
		return messagePresentation{i18n.T("用户请求"), "user", "request", "request"}
	case model.AssistantMessage:
		return messagePresentation{i18n.T("代理回复"), "assistant", "assistant", "prose"}
	case model.ReasoningSummary:
		return messagePresentation{i18n.T("推理摘要"), "reasoning", "reasoning", "reasoning"}
	case model.SystemMessage:
		if event.Record == "error" {
			return messagePresentation{i18n.T("Agent 错误"), "warning", "warning", "notice"}
		}
		return messagePresentation{i18n.T("系统记录"), "system", "unknown", "notice"}
	case model.ParseWarning:
		return messagePresentation{i18n.T("解析警告"), "warning", "warning", "warning"}
	case model.Lifecycle:
		label := i18n.T("生命周期")
		switch event.Text {
		case "task_started":
			label = i18n.T("任务开始")
		case "task_complete":
			label = i18n.T("任务结束")
		case "task_failed":
			label = i18n.T("任务失败")
		case "task_ended":
			label = i18n.T("任务已停止")
		case "turn_aborted":
			label = i18n.T("任务中止")
		case "compacted":
			label = i18n.T("上下文压缩")
		case "subagent activity":
			label = i18n.T("子代理活动")
		}
		return messagePresentation{label, "system", "unknown", "notice"}
	case model.ToolEvent:
		return monitorToolPresentation(event.Tool)
	default:
		return messagePresentation{i18n.T("未知事件"), "info", "unknown", "notice"}
	}
}

func monitorToolPresentation(tool *bindings.Tool) messagePresentation {
	if tool == nil {
		return messagePresentation{i18n.T("工具记录"), "terminal", "unknown", "notice"}
	}
	if strings.EqualFold(tool.Name, "web.search") {
		return messagePresentation{i18n.T("网页搜索"), "search", "assistant", "code"}
	}
	// Authorization is an adapter outcome, not a substring of a command or
	// guessed metadata. It never proves the command ran or succeeded.
	if tool.Outcome != nil && tool.Outcome.Kind == string(model.OutcomeAuthorization) {
		return messagePresentation{i18n.T("权限记录"), "rules", "permission", "code"}
	}
	switch tool.Category {
	case analyze.CategoryGit:
		return messagePresentation{i18n.T("Git 操作"), "git", "git", "command"}
	case analyze.CategoryVerify:
		return messagePresentation{i18n.T("验证"), "check", "verify", "command"}
	}
	// Mixed changes retain every per-path direction in the file card. A read
	// alongside a write must not make the whole operation look read-only.
	direction := ""
	for _, touch := range tool.Paths {
		switch model.PathDirection(touch.Direction) {
		case model.PathDelete:
			direction = string(model.PathDelete)
		case model.PathWrite:
			if direction != string(model.PathDelete) {
				direction = string(model.PathWrite)
			}
		case model.PathRead:
			if direction == "" {
				direction = string(model.PathRead)
			}
		}
	}
	switch model.PathDirection(direction) {
	case model.PathRead:
		return messagePresentation{i18n.T("读取文件"), "search", "file-read", "file"}
	case model.PathWrite:
		return messagePresentation{i18n.T("写入文件"), "file", "file-write", "file"}
	case model.PathDelete:
		return messagePresentation{i18n.T("删除文件"), "stop", "file-delete", "file"}
	}
	if len(tool.Paths) > 0 || tool.Category == analyze.CategoryMutate {
		return messagePresentation{i18n.T("文件操作"), "file", "unknown", "file"}
	}
	if monitorIsShellTool(tool.Name) {
		return messagePresentation{i18n.T("命令"), "terminal", "command", "command"}
	}
	if tool.Name == "" && tool.Output != "" {
		return messagePresentation{i18n.T("工具结果"), "terminal", "command", "code"}
	}
	return messagePresentation{i18n.T("工具调用"), "terminal", "command", "code"}
}

func monitorIsShellTool(name string) bool {
	switch strings.ToLower(name) {
	case "exec", "exec_command", "shell", "shell_command", "bash", "zsh", "terminal":
		return true
	default:
		return false
	}
}

// No usage EventType exists: Codex token_count is ignored by the adapter and
// token_usage_record contributes to Session.Usage. Keep usage on the session
// strip, never manufacture a timeline event from raw JSON or record names.

// Summary changes only the display string. Short messages keep their original
// whitespace, and the original DTO is always retained for detail and copying.
func monitorMessageSummary(text string) (string, bool) {
	runes := []rune(text)
	if len(runes) <= 640 && strings.Count(text, "\n") <= 14 {
		return text, false
	}
	if end := strings.Index(text, "\n\n"); end > 0 && len([]rune(text[:end])) <= 480 && strings.Count(text[:end], "\n") < 8 {
		return text[:end] + "\n…", true
	}
	limit := min(480, len(runes))
	lines := 0
	for index, char := range runes[:limit] {
		if char == '\n' {
			lines++
			if lines == 8 {
				limit = index
				break
			}
		}
	}
	// Prefer a sentence, line or word boundary without collapsing code spaces.
	for index := limit - 1; index >= limit/2; index-- {
		if unicode.IsSpace(runes[index]) || strings.ContainsRune("。！？.!?", runes[index]) {
			limit = index + 1
			break
		}
	}
	return strings.TrimRightFunc(string(runes[:limit]), unicode.IsSpace) + "…", true
}

// These are verbatim output excerpts, not inferred diagnoses. Keep all recorded
// error-bearing lines and the final nonempty line outside a long preview so a
// crucial failure is not silently hidden by the default fold.
func monitorMessageErrorLines(text, preview string) []string {
	var excerpts []string
	lines := strings.Split(text, "\n")
	last := -1
	for index, line := range lines {
		if strings.TrimSpace(line) != "" {
			last = index
		}
	}
	seen := map[string]bool{}
	for index, line := range lines {
		if line == "" || strings.Contains(preview, line) || seen[line] {
			continue
		}
		lower := strings.ToLower(line)
		important := index == last
		for _, word := range []string{"error", "fatal", "panic", "fail", "exception", "denied", i18n.T("错误"), i18n.T("失败")} {
			important = important || strings.Contains(lower, word)
		}
		if important {
			excerpts = append(excerpts, line)
			seen[line] = true
		}
	}
	return excerpts
}

func monitorPresentationCode(text string) string {
	var pretty bytes.Buffer
	if json.Indent(&pretty, []byte(text), "", "  ") == nil {
		return pretty.String()
	}
	return text
}

// A plus/minus prefix alone is not a diff. Color only lines inside a recorded
// patch hunk, leaving headers, ordinary logs and unknown text neutral.
var monitorUnifiedHunk = regexp.MustCompile(`^@@ -[0-9]+(?:,[0-9]+)? \+[0-9]+(?:,[0-9]+)? @@(?:.*)?$`)

func monitorPatchLineSemantics(text string) []string {
	lines := strings.Split(text, "\n")
	semantics := make([]string, len(lines))
	patch, unified := false, false
	for index, line := range lines {
		switch {
		case line == "*** Begin Patch":
			patch = true
		case line == "*** End Patch":
			patch, unified = false, false
		case strings.HasPrefix(line, "diff --git ") || strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ "):
			unified = false
		case monitorUnifiedHunk.MatchString(line):
			unified = true
		case strings.HasPrefix(line, "*** Add File: ") || strings.HasPrefix(line, "*** Update File: ") || strings.HasPrefix(line, "*** Delete File: "):
			// Patch file directives are context, not an addition/deletion line.
		case (patch || unified) && strings.HasPrefix(line, "+"):
			semantics[index] = "file-write"
		case (patch || unified) && strings.HasPrefix(line, "-"):
			semantics[index] = "file-delete"
		case unified && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, `\`):
			unified = false
		}
	}
	return semantics
}

func monitorPathPresentation(direction string) (string, string) {
	switch model.PathDirection(direction) {
	case model.PathRead:
		return i18n.T("读 ←"), "file-read"
	case model.PathWrite:
		return i18n.T("写 →"), "file-write"
	case model.PathDelete:
		return i18n.T("删 −"), "file-delete"
	default:
		return i18n.T("未知 ·"), "unknown"
	}
}
