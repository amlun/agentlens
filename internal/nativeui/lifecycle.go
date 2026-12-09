package nativeui

import "github.com/egoist/mygo"

// Callbacks run on MyGo's main thread. Hiding retains both the render target
// and the background observers; an explicit application quit may close it.
type windowLifecycle struct {
	quitting bool
	hide     func()
	show     func()
}

func (l *windowLifecycle) beforeQuit(*mygo.QuitEvent) { l.quitting = true }
func (l *windowLifecycle) close(e *mygo.CloseEvent) {
	if !l.quitting {
		e.PreventDefault()
		if l.hide != nil {
			l.hide()
		}
	}
}
func (l *windowLifecycle) activate(visible bool) {
	if !visible && !l.quitting && l.show != nil {
		l.show()
	}
}
func keepRunningWithoutWindows() {}

func (l *windowLifecycle) quitCanceled() { l.quitting = false }
