package nativeui

import (
	"github.com/egoist/mygo"
	"testing"
)

func TestWindowCloseKeepsProcessAndDockRestoresWindow(t *testing.T) {
	hidden, shown := 0, 0
	lifecycle := &windowLifecycle{hide: func() { hidden++ }, show: func() { shown++ }}
	e := &mygo.CloseEvent{}
	lifecycle.close(e)
	keepRunningWithoutWindows()
	if !e.DefaultPrevented() || hidden != 1 || lifecycle.quitting {
		t.Fatal("window close must hide without starting quit")
	}
	lifecycle.activate(true)
	if shown != 0 {
		t.Fatal("visible window was unnecessarily restored")
	}
	lifecycle.activate(false)
	if shown != 1 {
		t.Fatal("Dock activation did not restore hidden window")
	}
	lifecycle.beforeQuit(&mygo.QuitEvent{})
	e = &mygo.CloseEvent{}
	lifecycle.close(e)
	if e.DefaultPrevented() || hidden != 1 {
		t.Fatal("Cmd+Q / App.Quit must be allowed to close the window")
	}
	lifecycle.activate(false)
	if shown != 1 {
		t.Fatal("activation resurrected a quitting window")
	}
	lifecycle.quitCanceled()
	e = &mygo.CloseEvent{}
	lifecycle.close(e)
	if !e.DefaultPrevented() {
		t.Fatal("canceled quit left window close in quit mode")
	}
}
