package nativeui

import (
	"context"
	"errors"
	"github.com/amlun/agentlens/internal/i18n"
	"path/filepath"
	"time"

	"github.com/amlun/agentlens/internal/attention"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/session"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *App) startAttention() {
	path, err := themePreferencePath()
	if err == nil {
		var observer *attention.Observer
		observer, err = attention.NewObserver(filepath.Join(filepath.Dir(path), "attention.json"))
		if err == nil {
			a.mu.Lock()
			a.attention = observer
			a.mu.Unlock()
		}
	}
	if err != nil {
		a.setAttentionError(i18n.T("无法读取本机提醒记录，提醒未启动。"))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.attentionCancel = cancel
	a.attentionDone = make(chan struct{})
	go func() {
		defer close(a.attentionDone)
		scan := func() {
			listed, err := session.List("", time.Now())
			if err != nil {
				a.setAttentionError(i18n.T("无法扫描提醒来源。"))
				return
			}
			paths := make([]string, 0, len(listed.Sessions))
			for _, s := range listed.Sessions {
				paths = append(paths, s.Path)
			}
			rules, err := a.backend.ListGuardrailRules()
			if err != nil {
				a.setAttentionError(i18n.T("无法读取提醒规则。"))
				return
			}
			notes, err := a.attention.Scan(paths, rules)
			if err != nil {
				// A source failure still returns notes from healthy sessions.
				// Those notes stay pending until delivery is accepted.
				a.setAttentionError(i18n.T("部分提醒来源无法读取，或提醒记录无法保存。"))
			}
			for _, n := range notes {
				if ctx.Err() != nil {
					return
				}
				prefs := a.attention.Preferences()
				if !prefs.Enabled || prefs.Denied {
					break
				}
				if a.notificationPermission != nil && !a.notificationPermission.CanDeliver() {
					break
				}
				if n.OptIn && !prefs.NotifyEnd {
					continue
				}
				// Authorization can wait while the user changes a rule.
				currentRules, err := a.backend.ListGuardrailRules()
				if err != nil {
					continue
				}
				if n.RuleID != "" && !attentionRuleEnabled(currentRules, n.RuleID) {
					continue
				}
				err = mygo.NewNotification(mygo.NotificationOptions{ID: n.ID, Title: "AgentLens", Body: n.Body}).ShowContext(ctx)
				if errors.Is(err, mygo.ErrNotificationsDenied) {
					if a.notificationPermission != nil {
						a.notificationPermission.resolve(notificationPermissionDenied)
					} else if saveErr := a.attention.MarkDenied(); saveErr != nil {
						a.setAttentionError(i18n.T("系统拒绝通知；权限状态保存失败。"))
					}
					break
				}
				if err != nil {
					if ctx.Err() == nil {
						a.setAttentionError(i18n.T("系统通知未发送，稍后重试。"))
					}
					continue
				}
				if err := a.attention.CompleteDelivery(n.ID); err != nil {
					a.setAttentionError(i18n.T("提醒发送记录保存失败，可能会再次发送。"))
				}
			}
		}
		scan()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				scan()
			}
		}
	}()
}
func (a *App) setAttentionError(message string) {
	a.mu.Lock()
	a.attentionError = message
	a.mu.Unlock()
}
func (a *App) notificationClick(id string) {
	a.mu.Lock()
	if a.window == nil || a.attention == nil {
		a.pendingNotification = id
		a.mu.Unlock()
		return
	}
	observer := a.attention
	window := a.window
	a.mu.Unlock()
	routeNotification(observer, id, window.Show, func(path, eventID string) { a.openSessionAt(path, eventID); a.setView(viewMonitor) })
}
func (a *App) renderAttentionSettings(c *ui.Context) {
	a.mu.RLock()
	observer, message := a.attention, a.attentionError
	a.mu.RUnlock()
	if observer == nil {
		if message != "" {
			ui.Text(c, message).Wrap()
		}
		return
	}
	p := observer.Preferences()
	auditSection(c, "attention", i18n.T("事中提醒"), "", func() {
		auditRow(c, "attention-enabled", "rules", i18n.T("发送事中提醒"), i18n.T("关闭窗口后仍继续观察。"), designPalette(c).Accent, true, func() {
			enabled := p.Enabled
			if ui.Switch(c.Key("attention-enabled"), &enabled).Label(i18n.T("发送事中提醒")).Changed() {
				if err := observer.UpdatePreferences(func(p *attention.AttentionPreferences) { p.Enabled = enabled }); err != nil {
					a.setAttentionError(i18n.T("提醒设置保存失败。"))
				}
			}
		})
		auditRow(c, "attention-end", "rules", i18n.T("任务结束时也提醒"), i18n.T("默认只提醒需要核查的结束；开启后也提醒已验证的正常结束。"), designPalette(c).Accent, false, func() {
			enabled := p.NotifyEnd
			if ui.Switch(c.Key("attention-end"), &enabled).Label(i18n.T("任务结束时也提醒")).Changed() {
				if err := observer.UpdatePreferences(func(p *attention.AttentionPreferences) { p.NotifyEnd = enabled }); err != nil {
					a.setAttentionError(i18n.T("提醒设置保存失败。"))
				}
			}
		})
		if p.Denied {
			ui.Text(c, i18n.T("系统已拒绝通知权限。请在 macOS 系统设置中允许 AgentLens 通知，然后在这里确认。")).Wrap()
			ui.Button(c.Key("attention-permission-restored"), i18n.T("已在系统设置允许通知")).OnClick(func() {
				a.refreshNotificationPermission()
			})
		}
		if message != "" {
			ui.Text(c, message).Wrap()
		}
	})
}

func routeNotification(observer *attention.Observer, id string, show func(), open func(string, string)) {
	if n, ok := observer.Lookup(id); ok {
		show()
		open(n.Path, n.EventID)
	}
}

func attentionRuleEnabled(rules []guardrails.Rule, id string) bool {
	for _, r := range rules {
		if r.ID == id {
			return r.Enabled && r.BuiltIn
		}
	}
	return false
}
