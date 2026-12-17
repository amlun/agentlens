package i18n

import "testing"

func TestEnglishCatalogCoversCommonUI(t *testing.T) {
	Set(English)
	if got := T("设置"); got != "Settings" {
		t.Fatalf("设置 -> %q", got)
	}
	if got := T("刚刚"); got != "Just now" {
		t.Fatalf("刚刚 -> %q", got)
	}
	if got := T("搜索事件"); got != "Search events" {
		t.Fatalf("搜索事件 -> %q", got)
	}
	Set(Chinese)
	if got := T("设置"); got != "设置" {
		t.Fatalf("chinese identity %q", got)
	}
}
