package i18n

import "testing"

func TestLookupByKey(t *testing.T) {
	Set(English)
	for key, want := range map[string]string{"settings": "Settings", "just_now": "Just now", "search_events": "Search events"} {
		if got := T(key); got != want {
			t.Errorf("en %s -> %q, want %q", key, got, want)
		}
	}
	Set(Chinese)
	if got := T("settings"); got != "设置" {
		t.Errorf("zh settings -> %q", got)
	}
	if got := T("no_such_key"); got != "no_such_key" {
		t.Errorf("missing key -> %q", got)
	}
}

func TestTextTranslatesGeneratedSourceText(t *testing.T) {
	Set(English)
	cases := map[string]string{
		"设置":           "Settings",
		"相同工具操作出现 3 次": "Same tool action occurred 3 times",
		`工具参数涉及敏感路径 "/home/a/.ssh"`: `Tool arguments involve sensitive path "/home/a/.ssh"`,
		"推断 · 相同工具操作出现 3 次":         "Inference · Same tool action occurred 3 times",
		"推断 · 我自己写的说明":              "Inference · 我自己写的说明",
		"我自己写的规则名":                  "我自己写的规则名",
		"[图片附件]":                    "[Image attachment]",
	}
	for in, want := range cases {
		if got := Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
	Set(Chinese)
	if got := Text("相同工具操作出现 3 次"); got != "相同工具操作出现 3 次" {
		t.Errorf("zh Text changed source: %q", got)
	}
}
