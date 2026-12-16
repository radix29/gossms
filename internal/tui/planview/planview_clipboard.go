package planview

import "github.com/radix29/tuikit/core"

func (v *PlanView) FocusedClipboardTarget() core.ClipboardTarget {
	if v.menu.OverlayActive() {
		return nil
	}
	if v.findClipboard() {
		return v.find
	}
	return v.tabs.FocusedClipboardTarget()
}

func (v *PlanView) operatorText() string {
	return formatDetailsText(v.selectedNode(), v.currentStatement(), v.liveCountersPtr(v.selectedNode()), v.liveOn)
}

func (v *PlanView) findClipboard() bool {
	return v.active && !v.OverlayActive() && v.focus == focusFind && v.findRect.H > 0 && v.findRect.W >= 10
}

func (v *PlanView) SelectedText() string {
	text, _ := core.ClipboardCopyText(v.FocusedClipboardTarget())
	return text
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
	if target := v.FocusedClipboardTarget(); target != nil {
		return target.CanSelectAll()
	}
	return false
}

func (v *PlanView) SelectAll() {
	if target := v.FocusedClipboardTarget(); target != nil && target.CanSelectAll() {
		target.SelectAll()
	}
}
