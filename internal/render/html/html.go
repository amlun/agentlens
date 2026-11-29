package html

import (
	"fmt"
	"html/template"
	"io"
	"strings"

	"github.com/amlun/agentlens/internal/model"
)

type page struct {
	Session model.Session
	Events  []row
}

type row struct {
	Location string
	Label    string
	Detail   string
	Warning  bool
}

func Render(w io.Writer, s model.Session, maxText int) error {
	view := page{Session: s}
	for _, event := range s.Events {
		view.Events = append(view.Events, row{
			Location: location(event),
			Label:    label(event),
			Detail:   detail(event, maxText),
			Warning:  event.Type == model.ParseWarning,
		})
	}
	return pageTemplate.Execute(w, view)
}

func location(event model.Event) string {
	loc := fmt.Sprintf("#%d L%d", event.Sequence, event.Source.Line)
	if event.ToolOrZero().ResultLine != 0 {
		loc += fmt.Sprintf(" -> L%d", event.ToolOrZero().ResultLine)
	}
	return loc
}

func label(event model.Event) string {
	if event.Type != model.ToolEvent {
		return string(event.Type)
	}
	tool := event.ToolOrZero()
	name := tool.Name
	if name == "" {
		name = "result"
	}
	text := fmt.Sprintf("tool %s [%s%s]", name, tool.State, projectionSuffix(event))
	if tool.CallID != "" {
		text += " " + tool.CallID
	}
	return text
}

func projectionSuffix(event model.Event) string {
	if role := event.Projection(); role != "" {
		return " " + role
	}
	return ""
}

func detail(event model.Event, maxText int) string {
	if event.Type == model.ToolEvent {
		tool := event.ToolOrZero()
		parts := []string{}
		if tool.Input != "" {
			parts = append(parts, "in "+compact(tool.Input, maxText))
		}
		if tool.Output != "" {
			parts = append(parts, "out "+compact(tool.Output, maxText))
		}
		if tool.StateEvidence != "" {
			parts = append(parts, "evidence "+tool.StateEvidence)
		}
		for _, touch := range tool.Paths {
			parts = append(parts, string(touch.Direction)+" "+touch.Path)
		}
		return strings.Join(parts, " | ")
	}
	return compact(event.Text, maxText)
}

func compact(value string, max int) string {
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if max > 0 && len(runes) > max {
		return string(runes[:max]) + "…"
	}
	return value
}

var pageTemplate = template.Must(template.New("replay").Parse(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<title>AgentLens {{.Session.ID}}</title>
<style>
body { font: 14px/1.5 ui-sans-serif, sans-serif; margin: 24px; color: #1c1917; background: #fafaf9; }
h1 { font-size: 20px; margin-bottom: 4px; }
.meta, .note { color: #57534e; }
.warning { color: #9a3412; }
table { width: 100%; border-collapse: collapse; margin-top: 16px; }
td { vertical-align: top; padding: 6px 8px; border-top: 1px solid #e7e5e4; }
.loc { white-space: nowrap; color: #78716c; }
</style>
</head>
<body>
<h1>{{.Session.ID}}</h1>
<p class="meta">{{.Session.Agent}} · {{.Session.Path}}</p>
{{if .Session.CWD}}<p class="meta">CWD {{.Session.CWD}}</p>{{end}}
<p class="meta">Coverage: {{.Session.Coverage.Records}} records, {{.Session.Coverage.Ignored}} ignored projections, {{.Session.Coverage.Unknown}} unknown</p>
<p class="note">工具状态只有在日志给出明确的成功或失败证据时才会标成 succeeded 或 failed。有输出但没有这种证据时保持 unknown。exit_code 0 来自命令执行记录，调用上的 completed 状态本身不是成功。</p>
{{range .Session.Turns}}<p>Turn {{.ID}} [{{if .Status}}{{.Status}}{{else}}unknown{{end}}] {{.Model}}</p>{{end}}
{{range .Session.Warnings}}<p class="warning">Warning: {{.}}</p>{{end}}
{{range .Session.Signals}}<p>Signal {{.Kind}} [{{.Level}} {{.Rule}}]: {{.Message}} ({{len .Evidence}} evidence events: {{range $i, $id := .Evidence}}{{if $i}}, {{end}}{{$id}}{{end}})</p>{{end}}
<table>
{{range .Events}}<tr>{{if .Warning}}<td class="loc warning">{{.Location}}</td><td class="warning">{{.Label}}</td><td class="warning">{{.Detail}}</td>{{else}}<td class="loc">{{.Location}}</td><td>{{.Label}}</td><td>{{.Detail}}</td>{{end}}</tr>{{end}}
</table>
</body>
</html>
`))
