package nativeui

import (
	"github.com/amlun/agentlens/internal/i18n"
	"sync"

	"github.com/amlun/agentlens/internal/attention"
)

type notificationPermissionStatus uint8

const (
	notificationPermissionUnknown notificationPermissionStatus = iota
	notificationPermissionAuthorized
	notificationPermissionWaiting
	notificationPermissionDenied
)

type notificationPermissionBackend interface {
	Start(func(notificationPermissionStatus))
}

type notificationPermissionManager struct {
	mu      sync.RWMutex
	status  notificationPermissionStatus
	started bool
	backend notificationPermissionBackend
	changed func(notificationPermissionStatus)
}

func newNotificationPermissionManager(backend notificationPermissionBackend, changed func(notificationPermissionStatus)) *notificationPermissionManager {
	return &notificationPermissionManager{status: notificationPermissionWaiting, backend: backend, changed: changed}
}

func (p *notificationPermissionManager) Prepare() {
	p.mu.Lock()
	if !p.started {
		p.status = notificationPermissionWaiting
	}
	p.mu.Unlock()
}

func (p *notificationPermissionManager) Start() {
	p.mu.Lock()
	if p.started {
		p.mu.Unlock()
		return
	}
	p.started = true
	p.status = notificationPermissionWaiting
	p.mu.Unlock()
	p.backend.Start(p.resolve)
}

func (p *notificationPermissionManager) Refresh() {
	p.backend.Start(p.resolve)
}

func (p *notificationPermissionManager) CanDeliver() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.status == notificationPermissionAuthorized
}

func (p *notificationPermissionManager) resolve(status notificationPermissionStatus) {
	p.mu.Lock()
	p.status = status
	p.mu.Unlock()
	if p.changed != nil {
		p.changed(status)
	}
}

func (a *App) notificationPermissionChanged(status notificationPermissionStatus) {
	a.mu.RLock()
	observer := a.attention
	a.mu.RUnlock()
	if observer == nil {
		return
	}
	switch status {
	case notificationPermissionAuthorized:
		if err := observer.UpdatePreferences(func(p *attention.AttentionPreferences) { p.Denied = false }); err != nil {
			a.setAttentionError(i18n.T("权限状态保存失败。"))
		}
	case notificationPermissionDenied:
		if err := observer.MarkDenied(); err != nil {
			a.setAttentionError(i18n.T("系统拒绝通知；权限状态保存失败。"))
		}
	}
}

func (a *App) refreshNotificationPermission() {
	if a.notificationPermission != nil {
		a.notificationPermission.Refresh()
	}
}

func (a *App) startNotificationPermission() {
	if a.notificationPermission != nil {
		a.notificationPermission.Start()
	}
}

func (a *App) prepareNotificationPermission() {
	if a.notificationPermission != nil {
		a.notificationPermission.Prepare()
	}
}
