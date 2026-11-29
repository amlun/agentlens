package nativeui

import (
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func TestReadableTimeUsesLocalCalendarAndExistingRelativeFormat(t *testing.T) {
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	previous := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = previous })
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, zone)
	for _, tc := range []struct{ input, want string }{
		{"", "—"}, {"not-a-time", "—"},
		{"2026-11-29T01:59:50Z", "刚刚"},
		{"2026-11-29T01:50:00Z", "10 分钟前"},
		{"2026-11-29T00:00:00Z", "08:00"},
		{"2026-11-28T17:30:00Z", "01:30"},
		{"2026-11-28T14:00:00Z", "昨天 22:00"},
		{"2026-11-27T02:00:00Z", "11-27 10:00"},
		{"2025-11-29T02:00:00Z", "2025-11-29 10:00"},
		{"2026-11-29T02:05:00Z", "10:05"},
	} {
		if got := readableTime(tc.input, now); got != tc.want {
			t.Errorf("readableTime(%q) = %q want %q", tc.input, got, tc.want)
		}
	}
}

func TestReadableYesterdayAcrossDaylightSaving(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	previous := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = previous })
	for _, tc := range []struct{ now, input, want string }{
		{"2026-03-09T00:30:00-04:00", "2026-03-08T01:45:00-05:00", "昨天 01:45"},
		{"2026-11-02T00:30:00-05:00", "2026-11-01T01:30:00-04:00", "昨天 01:30"},
	} {
		now, err := time.Parse(time.RFC3339, tc.now)
		if err != nil {
			t.Fatal(err)
		}
		if got := readableTime(tc.input, now); got != tc.want {
			t.Errorf("DST readable time = %q want %q", got, tc.want)
		}
	}
}

func TestExploreClusterUsesSharedReadableTime(t *testing.T) {
	now := time.Now()
	first := bindings.Event{ID: "read-first", Type: "tool", Time: now.Add(-3 * time.Minute).Format(time.RFC3339), Tool: &bindings.Tool{Name: "Read", State: "succeeded"}}
	last := first
	last.ID, last.Time = "read-last", now.Add(-2*time.Minute).Format(time.RFC3339)
	a := &App{}
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.exploreCluster(c, "demo", []bindings.Event{first, last}, false) })
	}, 400, 200)
	want := readableTime(first.Time, now) + " → " + readableTime(last.Time, now)
	if !tester.HasText(want) {
		t.Fatalf("cluster lost readable times: %q", tester.Texts())
	}
}
