package html

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func TestRenderIsOfflineAndEscapesEventText(t *testing.T) {
	session := model.Session{
		ID:    "s",
		Agent: "codex",
		Events: []model.Event{{
			Type:     model.UserMessage,
			Text:     `<script src="https://evil.example/a.js"></script>`,
			Sequence: 1,
			Source:   model.SourceReference{Line: 1},
		}},
	}
	var out bytes.Buffer
	if err := Render(&out, session, 200); err != nil {
		t.Fatal(err)
	}
	body := out.String()
	if strings.Contains(body, "<script") || strings.Contains(body, "<link") || strings.Contains(body, "url(") {
		t.Fatalf("page requests external content:\n%s", body)
	}
	if !strings.Contains(body, "&lt;script") {
		t.Fatalf("event text was not escaped:\n%s", body)
	}
}
