package planview

// HasSelection and the SelectedText, Cut, Paste and SelectAll beside it let a
// host wire PlanView into its App-level Copy/Cut/Paste (see
// internal/tui/clipboard.go's clipboardTarget interface); PlanPanel and
// LivePlanPanel name it as their core.ClipboardHost target. The XML tab forwards to its editor's selection; the Plan and Tree
// tabs report the selected operator's details (details.go's formatDetailsText).
// Detail values' Show Value viewer takes precedence while open, followed by
// the summary grid's popup: DataGrid is
// then a clipboard target backed by the popup's read-only editor, so Ctrl+C
// copies its selected text. Its HasSelection is false when the popup is closed,
// so this falls through (the fall-back contract DataGrid documents for
// propsheet.GridRow).
func (v *PlanView) HasSelection() bool {
	if v.detailViewer.OverlayActive() {
		return v.detailViewer.HasSelection()
	}
	if v.summaryVisible() && v.summarySt.grid.HasSelection() {
		return true
	}
	switch {
	case v.activeTab == TabXML:
		return v.xml.HasSelection()
	case v.activeTab == TabTree, v.activeTab == TabPlan:
		return v.selectedNode() != nil
	}
	return false
}
func (v *PlanView) SelectedText() string {
	if v.detailViewer.OverlayActive() {
		return v.detailViewer.SelectedText()
	}
	if v.summaryVisible() && v.summarySt.grid.HasSelection() {
		return v.summarySt.grid.SelectedText()
	}
	switch {
	case v.activeTab == TabXML:
		return v.xml.SelectedText()
	case v.activeTab == TabTree, v.activeTab == TabPlan:
		if n := v.selectedNode(); n != nil {
			return formatDetailsText(n, v.currentStatement(), v.liveCountersPtr(n))
		}
	}
	return ""
}
func (v *PlanView) Cut() string       { return "" } // read-only: nothing cut (Copy takes the text)
func (v *PlanView) Paste(text string) {}

// CanCopy, CanCut and CanPaste implement core.ClipboardTarget: the view is
// read-only throughout, copied from wherever HasSelection finds something.
func (v *PlanView) CanCopy() bool  { return v.HasSelection() }
func (v *PlanView) CanCut() bool   { return false }
func (v *PlanView) CanPaste() bool { return false }

// CanSelectAll follows SelectAll below: an open value popup, or the XML tab's text.
func (v *PlanView) CanSelectAll() bool {
	return v.detailViewer.OverlayActive() || (v.summaryVisible() && v.summarySt.grid.OverlayActive()) || v.activeTab == TabXML
}

// SelectAll gates on OverlayActive, not the HasSelection its siblings use:
// nothing is selected yet when Select All is invoked, so HasSelection is false
// exactly when this must route to the popup. DataGrid.SelectAll is a no-op
// unless its viewer is open, so the wider gate costs nothing.
func (v *PlanView) SelectAll() {
	if v.detailViewer.OverlayActive() {
		v.detailViewer.SelectAll()
		return
	}
	if v.summaryVisible() && v.summarySt.grid.OverlayActive() {
		v.summarySt.grid.SelectAll()
		return
	}
	if v.activeTab == TabXML {
		v.xml.SelectAll()
	}
}
