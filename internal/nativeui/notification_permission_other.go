//go:build !darwin || ios

package nativeui

type systemNotificationPermissionBackend struct{}

func newSystemNotificationPermissionBackend() notificationPermissionBackend {
	return systemNotificationPermissionBackend{}
}

func (systemNotificationPermissionBackend) Start(done func(notificationPermissionStatus)) {
	done(notificationPermissionAuthorized)
}
