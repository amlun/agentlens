//go:build darwin && !ios

package nativeui

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

const notificationAuthorizationOptions = 1<<0 | 1<<1 | 1<<2 // alert, sound, badge

type systemNotificationPermissionBackend struct{}

func newSystemNotificationPermissionBackend() notificationPermissionBackend {
	return systemNotificationPermissionBackend{}
}

func (systemNotificationPermissionBackend) Start(done func(notificationPermissionStatus)) {
	mygo.RunOnMain(func() {
		if !mygo.NotificationsSupported() {
			done(notificationPermissionUnknown)
			return
		}
		center := objc.Send[objc.ID](objc.ID(objc.GetClass("UNUserNotificationCenter")), objc.RegisterName("currentNotificationCenter"))
		var settingsBlock objc.Block
		settingsBlock = objc.NewBlock(func(_ objc.Block, settings objc.ID) {
			defer settingsBlock.Release()
			status := objc.Send[int](settings, objc.RegisterName("authorizationStatus"))
			switch status {
			case 1:
				mygo.RunOnMain(func() { done(notificationPermissionDenied) })
			case 2, 3, 4: // authorized, provisional, ephemeral
				mygo.RunOnMain(func() { done(notificationPermissionAuthorized) })
			case 0:
				mygo.RunOnMain(func() { requestNotificationAuthorization(center, done) })
			default:
				mygo.RunOnMain(func() { done(notificationPermissionUnknown) })
			}
		})
		center.Send(objc.RegisterName("getNotificationSettingsWithCompletionHandler:"), uintptr(settingsBlock))
	})
}

func requestNotificationAuthorization(center objc.ID, done func(notificationPermissionStatus)) {
	var authorizationBlock objc.Block
	authorizationBlock = objc.NewBlock(func(_ objc.Block, granted bool, err objc.ID) {
		defer authorizationBlock.Release()
		status := notificationPermissionDenied
		if err != 0 {
			status = notificationPermissionUnknown
		} else if granted {
			status = notificationPermissionAuthorized
		}
		mygo.RunOnMain(func() { done(status) })
	})
	center.Send(objc.RegisterName("requestAuthorizationWithOptions:completionHandler:"), notificationAuthorizationOptions, uintptr(authorizationBlock))
}
