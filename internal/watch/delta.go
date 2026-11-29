package watch

import (
	"reflect"

	"github.com/amlun/agentlens/internal/model"
)

// Delta returns events that are new or whose correlated contents changed since
// the previous parse. Tool results can update an earlier call's event, so line
// number alone is not a sufficient cursor.
func Delta(previous map[string]model.Event, events []model.Event) ([]model.Event, map[string]model.Event) {
	next := make(map[string]model.Event, len(events))
	changed := make([]model.Event, 0)
	for _, event := range events {
		stored := clone(event)
		next[event.ID] = stored
		if old, ok := previous[event.ID]; !ok || !reflect.DeepEqual(old, stored) {
			changed = append(changed, event)
		}
	}
	return changed, next
}

func clone(event model.Event) model.Event {
	if event.Tool != nil {
		tool := *event.Tool
		tool.Outcome = tool.Outcome.Clone()
		if len(tool.Paths) > 0 {
			tool.Paths = append([]model.PathTouch(nil), tool.Paths...)
		}
		event.Tool = &tool
	}
	return event
}
