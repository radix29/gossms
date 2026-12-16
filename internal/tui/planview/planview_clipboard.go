package planview

import "github.com/radix29/tuikit/core"

func (v *PlanView) FocusedClipboardTarget() core.ClipboardTarget {
	if v.findClipboard() {
		return v.find
	}
	return v
}

func (v *PlanView) operatorText() string {
	return formatDetailsText(v.selectedNode(), v.currentStatement(), v.liveCountersPtr(v.selectedNode()), v.liveOn)
}

func (v *PlanView) findClipboard() bool {
	return !v.OverlayActive() && v.focus == focusFind && v.findRect.H > 0 && v.findRect.W >= 10
}

func (v *PlanView) SelectedText() string {
	if v.menu.OverlayActive() {
		return ""
	}
	if v.summaryOverlayActive() {
		return v.summarySt.grid.SelectedText()
	}
	if v.findClipboard() {
		return v.find.SelectedText()
	}
	if v.focus == focusDetails && v.details.Bounds().W > 0 && v.details.Bounds().H > 0 {
		text, _ := v.details.CopyText()
		return text
	}
	if v.focus != focusSurface || v.contentRect.W <= 0 || v.contentRect.H <= 0 {
		return ""
	}
	switch v.activeTab {
	case TabXML:
		return v.xml.SelectedText()
	case TabSummary:
		return v.summarySt.grid.SelectedCellsText()
	default:
		return v.operatorText()
	}
}

func (v *PlanView) HasSelection() bool { return v.SelectedText() != "" }
func (v *PlanView) CanCopy() bool      { return v.HasSelection() }
func (v *PlanView) CanCut() bool       { return v.findClipboard() && v.find.CanCut() }
func (v *PlanView) CanPaste() bool     { return v.findClipboard() && v.find.CanPaste() }

func (v *PlanView) Cut() string {
	if v.CanCut() {
		return v.find.Cut()
	}
	return ""
}

func (v *PlanView) Paste(text string) {
	if v.CanPaste() {
		v.find.Paste(text)
	}
}

func (v *PlanView) CanSelectAll() bool {
	if v.menu.OverlayActive() {
		return false
	}
	if v.summaryOverlayActive() {
		return v.summarySt.grid.CanSelectAll()
	}
	return v.findClipboard() || v.focus == focusSurface && v.activeTab == TabXML
}

func (v *PlanView) SelectAll() {
	switch {
	case !v.CanSelectAll():
	case v.summaryOverlayActive():
		v.summarySt.grid.SelectAll()
	case v.findClipboard():
		v.find.SelectAll()
	case v.activeTab == TabXML:
		v.xml.SelectAll()
	}
}
