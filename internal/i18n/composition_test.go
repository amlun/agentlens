package i18n

import "testing"

func TestComposedDisplayTextInBothLanguages(t *testing.T) {
	previous := Current()
	t.Cleanup(func() { Set(previous) })
	cases := map[string]string{
		"Codex · 发现不可逆破坏命令，请核查":                              "Codex · Irreversible destructive command found — review",
		"Claude Code · 发现不可逆破坏命令，请核查":                        "Claude Code · Irreversible destructive command found — review",
		"Cursor · 发现不可逆破坏命令，请核查":                             "Cursor · Irreversible destructive command found — review",
		"触碰敏感凭据路径：/a/.env、/b/.ssh/id_rsa":                    "Touched sensitive credential paths: /a/.env, /b/.ssh/id_rsa",
		"执行了不可逆破坏命令：rm -rf a、git reset --hard":               "Ran an irreversible destructive command: rm -rf a, git reset --hard",
		"调用外部网络命令：curl example.invalid、wget example.invalid": "Called external network command: curl example.invalid, wget example.invalid",
	}
	for source, want := range cases {
		Set(English)
		if got := Text(source); got != want {
			t.Errorf("English Text(%q) = %q, want %q", source, got, want)
		}
		Set(Chinese)
		if got := Text(source); got != source {
			t.Errorf("Chinese source changed: %q", got)
		}
	}
	Set(Chinese)
	why := T("the_agent_read_or_wrote_credential") + T("check_file_changes_git_tracking_status")
	Set(English)
	want := T("the_agent_read_or_wrote_credential") + " " + T("check_file_changes_git_tracking_status")
	if got := Text(why); got != want {
		t.Errorf("joined credential why = %q, want %q", got, want)
	}
	Set(Chinese)
	if got := Text(why); got != why {
		t.Errorf("Chinese why changed: %q", got)
	}
}

func TestMessageTextTranslatesOnlyEmbeddedPlaceholders(t *testing.T) {
	previous := Current()
	t.Cleanup(func() { Set(previous) })
	cases := map[string]string{
		"看看这张图\n[图片附件]":                              "看看这张图\n[Image attachment]",
		"[图片附件]\n[文档附件]":                             "[Image attachment]\n[Document attachment]",
		"设置\r\n  [图片附件] [附件: image/png]\n[my prose]": "设置\r\n  [Image attachment] [Attachment: image/png]\n[my prose]",
		"普通文字、标点。\n[自定义内容]":                          "普通文字、标点。\n[自定义内容]",
	}
	for source, want := range cases {
		Set(English)
		if got := MessageText(source); got != want {
			t.Errorf("MessageText(%q) = %q, want %q", source, got, want)
		}
		Set(Chinese)
		if got := MessageText(source); got != source {
			t.Errorf("Chinese message changed: %q", got)
		}
	}
}
