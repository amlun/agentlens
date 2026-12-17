package i18n

import "testing"

func TestDetectEnglishAndChinese(t *testing.T) {
	if got := detect([]string{"en_US.UTF-8"}); got != English {
		t.Fatalf("en -> %s", got)
	}
	if got := detect([]string{"zh_CN.UTF-8"}); got != Chinese {
		t.Fatalf("zh -> %s", got)
	}
	if got := detect([]string{"C", "fr_FR"}); got != Chinese {
		t.Fatalf("fallback -> %s", got)
	}
}

func TestTIdentityInChinese(t *testing.T) {
	Set(Chinese)
	if T("设置") != "设置" {
		t.Fatal("chinese identity")
	}
}
