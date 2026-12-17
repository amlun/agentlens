package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"path/filepath"
	"sort"

	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

func analyticsHotspotValue(file store.HotspotFile, metric int) int {
	switch metric {
	case 1:
		return file.TotalReads
	case 2:
		return file.SessionsTouched
	default:
		return file.TotalWrites + file.TotalDeletes
	}
}

func analyticsHotspotMetricLabel(metric int) string {
	switch metric {
	case 1:
		return i18n.T("read_3")
	case 2:
		return i18n.T("sessions_involved")
	default:
		return i18n.T("writes_deletes")
	}
}

func analyticsHotspotInk(c *ui.Context, metric int) ui.Color {
	switch metric {
	case 1:
		return designSemanticColor(c, "file-read")
	case 2:
		return designSemanticColor(c, "usage")
	default:
		return designSemanticColor(c, "file-write")
	}
}

// The legend and cells share this scale and the maximum of the selected real
// metric. Zero is neutral; aggregate write/delete heat is not a risk verdict.
func analyticsHotspotColor(c *ui.Context, metric, value, maximum int) ui.Color {
	p := designPalette(c)
	if value <= 0 {
		return p.Card
	}
	ink := analyticsHotspotInk(c, metric)
	if metric == 0 {
		ink = p.Sand.Mix(p.Terra, .35)
	}
	if c.Preferences().HighContrast {
		ink = p.Text
	}
	intensity := .04 + .16*float32(min(value, max(1, maximum)))/float32(max(1, maximum))
	return p.Card.Mix(ink, intensity)
}

func analyticsHotspotLegendValue(level, maximum int) int {
	// Round upward to real integer counts; small ranges legitimately repeat.
	return (max(0, min(level, 4))*max(0, maximum) + 3) / 4
}

func (a *App) renderHotspots(c *ui.Context, dash *store.AnalyticsDashboard, selected *store.HotspotFile) {
	t := c.Theme()
	width, _ := c.Size()
	root := designPanel(c, ui.Column(c.Key("analytics-hotspot-section")).FillWidth().Gap(16).Padding(18))
	metric := ui.Local(root, "heat-metric", func() int { return 0 })
	files := append([]store.HotspotFile(nil), dash.Hotspots...)
	sort.SliceStable(files, func(i, j int) bool {
		left, right := analyticsHotspotValue(files[i], *metric), analyticsHotspotValue(files[j], *metric)
		if left != right {
			return left > right
		}
		return files[i].Path < files[j].Path
	})
	maximum := 0
	for _, file := range files {
		maximum = max(maximum, analyticsHotspotValue(file, *metric))
	}
	metricInk := analyticsHotspotInk(c, *metric)
	root.Children(func() {
		ui.Text(c, i18n.T("file_touch_hotspots")).Bold().FontSize(14).Tooltip(i18n.T("color_shows_relative_touch_intensity_click"))
		ui.Row(c).Wrap().Gap(12).Children(func() {
			ui.Row(c).Gap(2).Padding(3).Border(1, t.Border).Radius(t.Radius).Children(func() {
				for index := range 3 {
					button := auditTextButton(c, fmt.Sprintf("hotspot-metric-%d", index), analyticsHotspotMetricLabel(index)).OnClick(func() { *metric = index })
					if *metric == index {
						background := analyticsHotspotColor(c, index, 1, 1)
						button.Background(background).TextColor(designReadableColor(analyticsHotspotInk(c, index), t.Text, background))
					}
				}
			})
			ui.Spacer(c)
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "0").FontSize(12).TextColor(t.TextMuted)
				for level := range 5 {
					value := analyticsHotspotLegendValue(level, maximum)
					label := fmt.Sprintf("%s · %d", analyticsHotspotMetricLabel(*metric), value)
					ui.Box(c.Key(fmt.Sprintf("hotspot-legend-%d", level))).Label(label).Tooltip(label).Size(12, 12).Radius(2).Background(analyticsHotspotColor(c, *metric, value, maximum)).Border(1, t.Border)
				}
				ui.Textf(c, i18n.T("d_high"), maximum).FontSize(12).TextColor(t.TextMuted)
			})
		})
		if len(files) == 0 {
			ui.Text(c, i18n.T("no_file_touch_records_in_the")).Padding(28, 8).TextColor(t.TextMuted).FontSize(12)
			return
		}
		columns := 4
		if width < 1250 {
			columns = 3
		}
		if width < 700 {
			columns = 2
		}
		if width < 460 {
			columns = 1
		}
		unit := i18n.T("touches")
		if *metric == 1 {
			unit = i18n.T("reads")
		} else if *metric == 2 {
			unit = i18n.T("sessions_2")
		}
		ui.Grid(c).FillWidth().Columns(columns).Gap(10).Children(func() {
			for _, file := range files {
				value := analyticsHotspotValue(file, *metric)
				background := analyticsHotspotColor(c, *metric, value, maximum)
				ink := t.TextMuted
				if value > 0 {
					ink = metricInk
				}
				ink = designReadableColor(ink, t.Text, background)
				muted := designReadableColor(t.TextMuted, t.Text, background)
				designFeedback(c, ui.Button(c.Key("hotspot-"+file.ResourceKey), "").FillWidth().MinWidth(0).MinHeight(116).Padding(13).Background(background).Border(1, t.Border).Radius(12)).
					Label(fmt.Sprintf("%s · %s %d", file.Path, analyticsHotspotMetricLabel(*metric), value)).
					Tooltip(fmt.Sprintf(i18n.T("s_write_d_delete_d_read"), file.Path, file.TotalWrites, file.TotalDeletes, file.TotalReads, file.SessionsTouched)).
					OnClick(func() { a.mu.Lock(); copy := file; a.selectedHotspot = &copy; a.mu.Unlock() }).Children(func() {
					ui.Column(c).FillWidth().Gap(12).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							designGlyph(c, "file", 14, ink)
							ui.Text(c, filepath.Base(file.Path)).Grow(1).MinWidth(0).SingleLine().FontSize(13).Bold().TextColor(t.Text)
						})
						parent := filepath.Dir(file.Path)
						if parent == "." {
							parent = file.Project
						}
						ui.Text(c, parent).SingleLine().FontSize(12).TextColor(muted)
						ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
							ui.Text(c, fmt.Sprint(value)).Bold().FontSize(22).TextColor(ink)
							ui.Spacer(c)
							ui.Text(c, unit).FontSize(12).TextColor(muted)
						})
					})
				})
			}
		})
	})
	if selected != nil {
		open := true
		modal := auditDialog(c, "hotspot-detail-modal", &open, 570, 0, func() {
			ui.Text(c, i18n.T("file_touch_details")).Bold().FontSize(20).Tooltip(i18n.T("log_records_in_the_selected_stats"))
			ui.Column(c).Padding(14).Gap(6).FillWidth().Background(t.Background).Border(1, t.Border).Radius(t.Radius).Children(func() {
				ui.Text(c, selected.Path).Wrap().Bold().FontSize(13)
				if selected.ResolvedPath != selected.Path {
					ui.Text(c, selected.ResolvedPath).Wrap().FontSize(12).TextColor(t.TextMuted)
				}
				ui.Text(c, selected.Project).Wrap().FontSize(12).TextColor(t.TextMuted)
			})
			ui.Grid(c).FillWidth().Columns(2).Gap(10).Children(func() {
				for _, item := range []struct {
					label, semantic string
					value           int
				}{{i18n.T("write_3"), "file-write", selected.TotalWrites}, {i18n.T("delete_3"), "file-delete", selected.TotalDeletes}, {i18n.T("read_3"), "file-read", selected.TotalReads}, {i18n.T("sessions_involved"), "usage", selected.SessionsTouched}} {
					color := t.TextMuted
					if item.value > 0 {
						color = designSemanticColor(c, item.semantic)
					}
					ui.Column(c).Padding(12).Gap(6).Border(1, t.Border).Radius(t.Radius).Children(func() {
						ui.Text(c, item.label).FontSize(12).TextColor(t.TextMuted)
						ui.Text(c, fmt.Sprint(item.value)).FontSize(20).Bold().TextColor(color)
					})
				}
			})
			ui.Row(c).Wrap().Gap(12).Children(func() {
				if selected.Sensitive {
					ui.Text(c, i18n.T("sensitive_paths")).FontSize(12).TextColor(t.Danger)
				}
				if selected.OutsideWorkspace {
					ui.Text(c, i18n.T("outside_workspace")).FontSize(12).TextColor(t.Warning)
				}
				if selected.AssociatedFailures > 0 {
					ui.Textf(c, i18n.T("d_link_failures"), selected.AssociatedFailures).FontSize(12).TextColor(t.Warning)
				}
			})
			ui.Row(c).Wrap().Gap(8).Children(func() {
				a.analyticsCopy(c, "copy-hotspot-path", i18n.T("copy_path"), selected.Path, i18n.T("path_copied"))
				ui.Spacer(c)
				if selected.LatestSessionPath != "" {
					ui.Button(c.Key("open-hotspot-latest"), fmt.Sprintf(i18n.T("view_latest_touch_line_d"), selected.LatestLine)).OnClick(func() {
						a.mu.Lock()
						a.selectedHotspot = nil
						a.mu.Unlock()
						a.openSessionAt(selected.LatestSessionPath, selected.LatestEventID)
						a.setView(viewMonitor)
					})
				}
				ui.Button(c.Key("close-hotspot-detail"), i18n.T("close")).OnClick(func() { a.mu.Lock(); a.selectedHotspot = nil; a.mu.Unlock() })
			})
		})
		if modal.Dismissed() {
			a.mu.Lock()
			a.selectedHotspot = nil
			a.mu.Unlock()
		}
	}
}
