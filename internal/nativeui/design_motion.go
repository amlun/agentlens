package nativeui

import (
	"github.com/egoist/mygo/ui"
	"time"
)

const (
	designHoverDuration = 140 * time.Millisecond
	designEnterDuration = 240 * time.Millisecond
)

// No tickers or global clocks: MyGo schedules frames only until these finite
// state transitions settle. Stable caller keys retain their animation identity.
func designFeedback(c *ui.Context, e ui.Element) ui.Element {
	if c.Preferences().ReduceMotion || c.Preferences().HighContrast {
		return e
	}
	e = e.Transition(ui.ElementTransition{Duration: designHoverDuration, Colors: true, Shadows: true})
	target := float32(1)
	if e.Pressed() {
		target = .98
	}
	scale := e.AnimateTo("optical-press", target, ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut})
	return e.Scale(scale, scale)
}

func designEntrance(c *ui.Context, e ui.Element, key string) ui.Element {
	e = e.Key(key)
	if c.Preferences().ReduceMotion || c.Preferences().HighContrast {
		return e
	}
	return e.Transition(ui.ElementTransition{
		Duration: designEnterDuration, Colors: true,
		Enter:        &ui.Motion{Opacity: 0, Y: 5},
		ExitDuration: 100 * time.Millisecond,
		Exit:         &ui.Motion{Opacity: 0},
	})
}

func designSelection(c *ui.Context, e ui.Element, match any) ui.Element {
	if c.Preferences().ReduceMotion || c.Preferences().HighContrast {
		return e
	}
	return e.Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Position: true, Colors: true, Match: match})
}
