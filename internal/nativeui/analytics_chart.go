package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"sort"
	"time"

	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

type analyticsChartColumn struct {
	key, label   string
	sessions, p0 int
	cost         float64
}

// Long histories are grouped just as in the former JS chart, rather than
// squeezing hundreds of hairline bars into a normal workbench window.
func analyticsChartColumns(daily []store.DailyBucket) (string, []analyticsChartColumn) {
	grain := i18n.T("by_day")
	if len(daily) > 182 {
		grain = i18n.T("by_month")
	} else if len(daily) > 62 {
		grain = i18n.T("by_week")
	}
	grouped := map[string]analyticsChartColumn{}
	for _, day := range daily {
		key := day.Date
		if grain == i18n.T("by_month") && len(key) >= 7 {
			key = key[:7]
		} else if grain == i18n.T("by_week") {
			if date, err := time.Parse("2006-01-02", key); err == nil {
				offset := (int(date.Weekday()) + 6) % 7
				key = date.AddDate(0, 0, -offset).Format("2006-01-02")
			}
		}
		column := grouped[key]
		column.key, column.label = key, key
		if len(key) >= 7 {
			column.label = key[5:]
		}
		column.sessions += day.Sessions
		column.p0 += day.P0Count
		column.cost += day.CostUSD
		grouped[key] = column
	}
	columns := make([]analyticsChartColumn, 0, len(grouped))
	for _, column := range grouped {
		columns = append(columns, column)
	}
	sort.Slice(columns, func(i, j int) bool { return columns[i].key < columns[j].key })
	return grain, columns
}

func analyticsAxisLabel(index, total int) bool {
	if total <= 12 || index == 0 || index == total-1 {
		return true
	}
	step := 5
	if total > 24 {
		step = 7
	}
	return index%step == 0 && total-1-index >= step
}

func analyticsBarHeight(value, maximum float64) float32 {
	if value <= 0 {
		return 0
	}
	return max(4, float32(value/maximum*128))
}

func (a *App) renderDailyActivity(c *ui.Context, dash *store.AnalyticsDashboard) {
	t := c.Theme()
	p := designPalette(c)
	sessionColor, costColor, riskColor := designSemanticColor(c, "request"), designSemanticColor(c, "usage"), designSemanticColor(c, "file-delete")
	windowWidth, _ := c.Size()
	plotWidth := min(windowWidth, float32(1120)) - 56 - 36
	if windowWidth >= 900 {
		plotWidth -= 208
	}
	grain, columns := analyticsChartColumns(dash.Daily)
	root := designPanel(c, ui.Column(c.Key("analytics-daily-chart")).FillWidth().Gap(14).Padding(18))
	active := ui.Local(root, "active-column", func() string { return "" })
	dataOpen := ui.Local(root, "data-open", func() bool { return false })
	phase := float32(1)
	if !c.Preferences().ReduceMotion && !c.Preferences().HighContrast {
		phase = root.Keyframes("activity-appear", []ui.Keyframe{{Value: 0}, {Value: 1, At: 280 * time.Millisecond, Ease: ui.EaseOut}})
	}
	root.Children(func() {
		ui.Row(c).Wrap().Gap(12).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, i18n.T("daily_activity")).Bold().FontSize(14).Tooltip(grain + i18n.T("display_each_metric_scaled_independently_cost"))
			})
			ui.Row(c).Gap(12).Children(func() {
				for _, legend := range []struct {
					label string
					color ui.Color
				}{{i18n.T("session"), sessionColor}, {i18n.T("estimated_cost"), costColor}, {i18n.T("p0_hits"), riskColor}} {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(8, 8).Radius(2).Background(legend.color)
						ui.Text(c, legend.label).FontSize(12).TextColor(t.TextMuted)
					})
				}
			})
		})
		maxSessions, maxP0, maxCost := 1, 1, 0.01
		hasActivity := false
		for _, column := range columns {
			maxSessions, maxP0, maxCost = max(maxSessions, column.sessions), max(maxP0, column.p0), max(maxCost, column.cost)
			hasActivity = hasActivity || column.sessions > 0 || column.cost > 0 || column.p0 > 0
		}
		if !hasActivity {
			ui.Text(c, i18n.T("no_daily_activity_in_the_selected")).Padding(28, 10).TextColor(t.TextMuted).FontSize(12)
			return
		}
		ui.ScrollHorizontal(c).FillWidth().Height(172).Children(func() {
			row := ui.Row(c).Height(162).Gap(8).AlignItems(ui.End)
			if len(columns) <= 16 {
				row = row.Width(max(0, plotWidth))
			}
			row.Children(func() {
				for index, column := range columns {
					cell := ui.Column(c.Key("analytics-chart-" + column.key)).Width(40).Height(160).Gap(6).AlignItems(ui.Center)
					if len(columns) <= 16 {
						cell = cell.Grow(1).MinWidth(28)
					}
					title := fmt.Sprintf(i18n.T("s_d_sessions_est_cost_s"), column.key, column.sessions, analyticsUSD(column.cost), column.p0)
					designEntrance(c, cell, "analytics-chart-"+column.key).Tooltip(title).Children(func() {
						ui.Row(c).FillWidth().Height(128).Gap(4).AlignItems(ui.End).Justify(ui.Center).Children(func() {
							analyticsChartBar(c, "sessions", 10, analyticsBarHeight(float64(column.sessions), float64(maxSessions))*phase, sessionColor)
							analyticsChartBar(c, "cost", 10, analyticsBarHeight(column.cost, maxCost)*phase, costColor)
							if column.p0 > 0 {
								ui.Box(c.Key("p0")).Width(7).Height(analyticsBarHeight(float64(column.p0), float64(maxP0)) * phase).Radius(2).Background(riskColor)
							}
						})
						label := " "
						if analyticsAxisLabel(index, len(columns)) {
							label = column.label
						}
						auditTextButton(c, "analytics-chart-select-"+column.key, label).Label(title).Padding(3, 1).FontSize(12).TextColor(t.TextMuted).OnClick(func() { *active = column.key })
					})
					if cell.Hovered() {
						*active = column.key
					}
				}
			})
		})
		ui.Divider(c)
		for _, column := range columns {
			if column.key == *active {
				ui.Textf(c, i18n.T("s_d_sessions_cost_s_p0"), column.key, column.sessions, analyticsUSD(column.cost), column.p0).Wrap().FontSize(12).TextColor(t.TextMuted)
			}
		}
		ui.Collapsible(c, i18n.T("view_trend_table"), dataOpen, func() {
			ui.Column(c).FillWidth().Gap(8).Padding(8).Background(t.Background).Border(1, t.Border).Radius(t.Radius).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, i18n.T("date")).Grow(1).Bold().FontSize(12)
					ui.Text(c, i18n.T("session")).Width(48).Bold().FontSize(12)
					ui.Text(c, i18n.T("estimated_usd")).Width(88).Bold().FontSize(12)
					ui.Text(c, "P0").Width(36).Bold().FontSize(12)
				})
				ui.Divider(c)
				ui.Scroll(c).FillWidth().MaxHeight(240).Children(func() {
					ui.Column(c).Gap(8).Children(func() {
						for index, column := range columns {
							background := p.Card
							if index%2 == 0 {
								background = p.Canvas
							}
							ui.Row(c.Key("analytics-table-"+column.key)).Gap(8).Padding(6, 5).Background(background).Radius(4).Children(func() {
								ui.Text(c, column.key).Grow(1).FontSize(12)
								ui.Text(c, fmt.Sprint(column.sessions)).Width(48).FontSize(12).TextColor(sessionColor)
								ui.Text(c, analyticsUSD(column.cost)).Width(88).FontSize(12).TextColor(costColor)
								ui.Text(c, fmt.Sprint(column.p0)).Width(36).FontSize(12).TextColor(colorWhen(column.p0 > 0, riskColor, t.TextMuted))
							})
						}
					})
				})
			})
		})
	})
}

// Only chart ink uses a light gradient. High contrast retains opaque flat ink.
func analyticsChartBar(c *ui.Context, key string, width, height float32, color ui.Color) {
	bar := ui.Box(c.Key(key)).Width(width).Height(height).Radius(3).Background(color)
	if !c.Preferences().HighContrast {
		bar.Gradient(color, color.Mix(designPalette(c).Card, .22), 90)
	}
}
