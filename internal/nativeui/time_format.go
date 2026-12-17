package nativeui

import (
	"fmt"
	"time"

	"github.com/amlun/agentlens/internal/i18n"
)

// readableTime is shared by session rows and message rows. Only presentation
// depends on now; the logged timestamp remains unchanged for details and copy.
func readableTime(value string, now time.Time) string {
	stamp := parseTime(value)
	if stamp.IsZero() {
		return "—"
	}
	stamp, now = stamp.Local(), now.Local()
	delta := now.Sub(stamp)
	if delta > -time.Minute && delta < time.Minute {
		return i18n.T("just_now")
	}
	if delta >= time.Minute && delta < time.Hour {
		return relativeWrite(value, now)
	}
	sy, sm, sd := stamp.Date()
	ny, nm, nd := now.Date()
	if sy == ny && sm == nm && sd == nd {
		return stamp.Format("15:04")
	}
	yy, ym, yd := now.AddDate(0, 0, -1).Date()
	if sy == yy && sm == ym && sd == yd {
		return i18n.T("yesterday_2") + stamp.Format("15:04")
	}
	if sy == ny {
		return stamp.Format("01-02 15:04")
	}
	return stamp.Format("2006-01-02 15:04")
}

// Keep exact local time in inspectors and tooltips, including seconds.
func monitorListTimestamp(value string) string {
	stamp := parseTime(value)
	if stamp.IsZero() {
		return "—"
	}
	return stamp.Local().Format("2006-01-02 15:04:05")
}

func monitorListTimeTooltip(value, subject string) string {
	subject = i18n.Text(subject)
	if parseTime(value).IsZero() {
		return fmt.Sprintf(i18n.T("no_recorded_s_time"), subject)
	}
	return fmt.Sprintf(i18n.T("recorded_s_time_s_local_original"), subject, monitorListTimestamp(value), value)
}
