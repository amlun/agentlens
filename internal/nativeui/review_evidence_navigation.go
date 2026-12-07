package nativeui

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// Review result references can name records folded into a canonical tool
// call. Navigate by that call, then reveal the referenced source line.
type reviewEvidenceLocation struct {
	Path, OwnerID            string
	Line, Request, Selection uint64
	Pending                  bool
}

func (a *App) jumpToReviewResult(ownerID string, line uint64) {
	if ownerID == "" {
		return
	}
	a.mu.Lock()
	path := a.selected
	if path == "" && a.session != nil {
		path = a.session.Summary.Path
	}
	a.reviewEvidenceLocation = reviewEvidenceLocation{
		Path: path, OwnerID: ownerID, Line: line,
		Request: a.reviewEvidenceLocation.Request + 1, Pending: line > 0,
	}
	request := a.reviewEvidenceLocation.Request
	a.mu.Unlock()
	a.jumpToEvent(ownerID)
	a.mu.Lock()
	if a.reviewEvidenceLocation.Request == request {
		a.reviewEvidenceLocation.Selection = a.selectionTicket
	}
	a.mu.Unlock()
}

func (a *App) reviewSourceLocation(ownerID string) reviewEvidenceLocation {
	a.mu.RLock()
	defer a.mu.RUnlock()
	path := a.selected
	if path == "" && a.session != nil {
		path = a.session.Summary.Path
	}
	location := a.reviewEvidenceLocation
	if location.OwnerID != ownerID || location.Path != path || ownerID != a.selectedID || location.Selection != a.selectionTicket {
		return reviewEvidenceLocation{}
	}
	return location
}

func (a *App) reviewSourceEvidence(c *ui.Context, ownerID string, line uint64, title, raw string) {
	box := ui.Column(c.Key("source-record-" + title)).Label(fmt.Sprintf("原始证据 · 第 %d 行", line)).FillWidth().MinWidth(0)
	box.Children(func() { a.inspectorCodeEvidence(c, title, raw) })
	location := a.reviewSourceLocation(ownerID)
	if !location.Pending || location.Line != line || raw == "" {
		return
	}
	box.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
	a.mu.Lock()
	if a.reviewEvidenceLocation.Request == location.Request {
		a.reviewEvidenceLocation.Pending = false
	}
	a.mu.Unlock()
}
