package i18n

import "testing"

func TestResolveFollowsPreferencesThenFallsBackToEnglish(t *testing.T) {
	cases := []struct {
		prefs []string
		want  Lang
	}{
		{[]string{"zh-Hans-CN", "en-US"}, Chinese},
		{[]string{"zh_CN.UTF-8"}, Chinese},
		{[]string{"zh-Hant-TW"}, Chinese},
		{[]string{"en-GB"}, English},
		{[]string{"ja-JP", "zh-CN"}, Chinese}, // first preference with a catalog
		{[]string{"ja-JP"}, English},
		{[]string{"fr-FR", "de-DE"}, English},
		{[]string{"C", "POSIX"}, English},
		{nil, English},
	}
	for _, c := range cases {
		if got := Resolve(c.prefs); got != c.want {
			t.Errorf("Resolve(%q) = %s, want %s", c.prefs, got, c.want)
		}
	}
}

func TestSetUnknownLanguageFallsBackToEnglish(t *testing.T) {
	Set("ja")
	if Current() != English {
		t.Fatalf("unknown language -> %s", Current())
	}
	Set(Chinese)
	if Current() != Chinese {
		t.Fatalf("zh -> %s", Current())
	}
}

func TestCatalogsShareTheSameKeys(t *testing.T) {
	r := load()
	base := r.catalogs[sourceLanguage]
	if base == nil || r.catalogs[fallbackLanguage] == nil {
		t.Fatal("zh and en catalogs are required")
	}
	for _, tag := range r.tags {
		c := r.catalogs[tag]
		for k := range base.messages {
			if _, ok := c.messages[k]; !ok {
				t.Errorf("%s catalog missing key %q", tag, k)
			}
		}
		for k := range c.messages {
			if _, ok := base.messages[k]; !ok {
				t.Errorf("%s catalog has unknown key %q", tag, k)
			}
		}
	}
}
