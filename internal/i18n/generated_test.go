package i18n

import (
	"regexp"
	"testing"
)

var han = regexp.MustCompile(`[\x{4e00}-\x{9fff}]`)

func TestTextTranslatesGeneratedAnalysis(t *testing.T) {
	Set(English)
	defer Set(Chinese)
	samples := []string{
		"相同操作在重复",
		"触碰敏感凭据路径：~/.ssh/id_rsa、~/.aws/credentials 等 3 项",
		"疑似重试风暴：同一命令连续失败 3 次（npm test）；相同工具操作重复 4 次",
		"会话结束时：没有任何通过的验证命令；仍有 2 个失败未恢复。当前代码状态没有被测试或构建证实，直接提交可能把回归带进主干。",
		"估算成本 $1.20 已达到预算 $1.00",
		"会话已结束，4 个文件的改动未经有效验证",
		"日志里有 4 个文件的写入或删除，之后没有看到退出码为 0 的测试或构建。",
		"任务结束：已验证",
		"发现不可逆破坏命令，请核查",
		"单会话估算成本已达到预算 $2.00，需要核查",
		"[附件: image/png]",
		"[未支持的 Cursor 内容块: foo]",
		"用户已允许",
		"数据库路径不能为空",
		"自定义规则需要名称",
	}
	if got := Text("命中规则「禁止删除」：rm -rf"); got != "Matched rule “禁止删除”: rm -rf" {
		t.Errorf("custom rule name should stay as written, got %q", got)
	}
	for _, s := range samples {
		got := Text(s)
		if han.MatchString(got) {
			t.Errorf("Text(%q) still Chinese: %q", s, got)
		} else {
			t.Logf("%q -> %q", s, got)
		}
	}
}
