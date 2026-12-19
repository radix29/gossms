package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/tui/planview"
)

// menuState is the open context menu's entries, label → enabled, and their
// order (dividers as "-").
func menuState(a *App) (order []string, enabled map[string]bool) {
	enabled = map[string]bool{}
	for _, it := range a.contextMenu.Items() {
		if it.Divider {
			order = append(order, "-")
			continue
		}
		order = append(order, it.Label)
		enabled[it.Label] = it.Enabled == nil || it.Enabled()
	}
	return order, enabled
}

// connectDialogOnStack is twoPaneConnectDialog as the frontmost dialog of its
// App, so handleMouse routes to it.
func connectDialogOnStack(t *testing.T) (*App, *ConnectDialog) {
	t.Helper()
	d := twoPaneConnectDialog(t)
	a := d.app
	installDialog(a, d)
	a.modals.Register(d)
	a.modals.Sync()
	return a, d
}

func rightPress(a *App, x, y int) {
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button2, tcell.ModNone))
	a.events.SetLastButtons(tcell.Button2)
}

// A right-click on any dialog text field is one route (App.openDialogClipboardMenu
// over core.ClipboardFocuser): it focuses the field it landed on, keeps that
// field's selection, and opens Cut/Copy/Paste/Select All there.
func TestRightClickOnADialogFieldFocusesItAndOpensTheClipboardMenu(t *testing.T) {
	a, d := connectDialogOnStack(t)
	d.fUser.SetValue("sa")
	d.fUser.SelectAll()
	if d.focusedWidget() == focusable(d.fUser) {
		t.Fatal("setup: the user field already has focus")
	}

	rightPress(a, d.fUser.InputX()+1, d.fUser.Bounds().Y)

	if !a.contextMenu.OverlayActive() {
		t.Fatal("right-click on the User Name field opened no menu")
	}
	if d.focusedWidget() != focusable(d.fUser) {
		t.Errorf("focus = %T, want the right-clicked field", d.focusedWidget())
	}
	if !d.fUser.HasSelection() {
		t.Error("the right-click dropped the field's selection")
	}
	order, enabled := menuState(a)
	if want := []string{"Cut", "Copy", "Paste", "-", "Select All"}; !slices.Equal(order, want) {
		t.Fatalf("menu = %v, want %v", order, want)
	}
	if !enabled["Cut"] || !enabled["Copy"] || !enabled["Paste"] {
		t.Errorf("enabled = %v, want Cut, Copy and Paste on with a selection", enabled)
	}
	if a.activeClipboardTarget() != clipboardTarget(d.fUser) {
		t.Errorf("the menu's actions would act on %T, not the right-clicked field", a.activeClipboardTarget())
	}

	// A password field gives nothing to the clipboard, so Copy and Cut stay grey.
	a.contextMenu.Hide()
	a.events.SetLastButtons(tcell.ButtonNone)
	d.fPassword.SetValue("hunter2")
	d.fPassword.SelectAll()
	rightPress(a, d.fPassword.InputX()+1, d.fPassword.Bounds().Y)
	if _, enabled := menuState(a); enabled["Copy"] || enabled["Cut"] || !enabled["Paste"] {
		t.Errorf("password field menu enabled = %v, want Paste only", enabled)
	}
}

func TestConnectHiddenFormDoesNotInterceptSharedEditorClipboardMenu(t *testing.T) {
	a, screen := newStatusTestApp(t, 120, 24)
	a.setScreen(&reviewResizeScreen{screen})
	d := withScreen(NewConnectDialog(a), a.screen)
	d.Show()
	installDialog(a, d)
	a.modals.Register(d)
	a.modals.Sync()
	resize := func(height int) {
		screen.SetSize(120, height)
		a.handleEvent(tcell.NewEventResize(120, height))
		a.modals.Sync()
		d.Draw(screen)
	}
	resize(24)
	if d.properties.Bounds().H <= 0 {
		t.Fatal("fixture did not draw the connection properties form")
	}
	x, y := d.fServer.InputX()+1, d.fServer.Bounds().Y
	resize(11)
	if d.properties.Bounds().H != 0 || !d.fExtraProps.Bounds().Contains(x, y) {
		t.Fatal("fixture did not place the shared editor over the hidden field")
	}
	rightPress(a, x, y)
	if !a.contextMenu.OverlayActive() || !d.fExtraProps.Focused() ||
		a.activeClipboardTarget() != clipboardTarget(d.fExtraProps) {
		t.Fatal("hidden form intercepted the shared editor's clipboard menu")
	}
	if order, _ := menuState(a); !slices.Equal(order, []string{"Cut", "Copy", "Paste", "-", "Select All"}) {
		t.Fatalf("shared editor clipboard menu = %v", order)
	}
	a.contextMenu.Hide()
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	a.events.SetLastButtons(tcell.ButtonNone)
	resize(24)
	rightPress(a, d.fServer.InputX()+1, d.fServer.Bounds().Y)
	if !a.contextMenu.OverlayActive() || a.activeClipboardTarget() != clipboardTarget(d.fServer) {
		t.Fatal("restored form field did not open its clipboard menu")
	}
}

// The preview keeps its own menu (Copy Connection String): the generic route
// declines it, so the dialog's right-click handler still runs.
func TestConnectPreviewKeepsItsOwnRightClickMenu(t *testing.T) {
	a, d := connectDialogOnStack(t)
	d.fServer.SetValue("myhost")
	d.tabs.SetActiveIndex(connectTabString)
	d.layoutFields()
	r := d.fConnStrPreview.Bounds()
	rightPress(a, r.X+2, r.Y)
	if _, enabled := menuState(a); !enabled["Copy Connection String"] {
		t.Errorf("preview menu = %v, want its own Copy Connection String", a.contextMenu.Items())
	}
}

// A greyed field is not a right-click target, as it is not a left-click or Tab
// one: with Entra Default, a right-click on Password opens no menu and
// leaves focus where it was, instead of parking it on a field that refuses
// every key.
func TestRightClickOnADisabledFieldOpensNoClipboardMenu(t *testing.T) {
	a, d := connectDialogOnStack(t)
	d.ddAuth.SetSelected(slices.Index(config.AllAuthMethods(), config.AuthEntraDefault))
	d.applyAuthFields()
	if d.fPassword.Enabled() {
		t.Fatal("setup: Password is enabled under Entra Default")
	}
	before := d.focusedWidget()

	rightPress(a, d.fPassword.InputX()+1, d.fPassword.Bounds().Y)

	if a.contextMenu.OverlayActive() {
		t.Error("a right-click on the greyed Password field opened the clipboard menu")
	}
	if d.focusedWidget() != before {
		t.Errorf("focus moved to %T, want it left on %T", d.focusedWidget(), before)
	}
}

// FilterDialog's hit test (propsheet.FieldsRow.FocusClipboardTargetAt) skips
// a disabled value field.
func TestFilterDialogRightClickSkipsADisabledValueField(t *testing.T) {
	d := showTestFilterDialogOnScreen(t, 120, 30)
	v := d.rows[1].value
	v.SetEnabled(false)
	before := filterFocusStop(d)
	r := v.Bounds()
	if d.FocusClipboardTargetAt(v.InputX()+1, r.Y) {
		t.Error("a right-click on a disabled value field was taken for the clipboard")
	}
	if filterFocusStop(d) != before {
		t.Errorf("focus stop = %d, want %d unchanged", filterFocusStop(d), before)
	}
	v.SetEnabled(true)
	if !d.FocusClipboardTargetAt(v.InputX()+1, r.Y) || filterFocusStop(d) != 3 {
		t.Errorf("an enabled value field: focus stop = %d, want 3", filterFocusStop(d))
	}
}

// An open dropdown list is drawn over the fields below it: a right-click on a
// list entry must not focus the field underneath and open the clipboard menu
// over the still-open list.
func TestRightClickOnAnOpenDropdownListOpensNoClipboardMenu(t *testing.T) {
	a, d := connectDialogOnStack(t)
	d.focusWidget(d.ddAuth)
	d.ddAuth.HandleKey(tcell.NewEventKey(tcell.KeyF4, "", tcell.ModNone))
	if !d.ddAuth.OverlayActive() {
		t.Fatal("setup: F4 did not open the Authentication list")
	}

	rightPress(a, d.fPassword.InputX()+1, d.fPassword.Bounds().Y)

	if a.contextMenu.OverlayActive() {
		t.Error("a right-click on the open list opened the clipboard menu")
	}
	if d.focusedWidget() != focusable(d.ddAuth) {
		t.Errorf("focus moved to %T, want it left on the Authentication dropdown", d.focusedWidget())
	}
}

// FilterDialog's hit test (propsheet.Form.FocusCopyableAt) refuses too while
// an operator list is open over the value fields of the rows below.
func TestFilterDialogRightClickIgnoredWhileAnOperatorListIsOpen(t *testing.T) {
	d := showTestFilterDialogOnScreen(t, 120, 30)
	focusFilterStop(d, 0)
	d.rows[0].op.HandleKey(tcell.NewEventKey(tcell.KeyF4, "", tcell.ModNone))
	if !d.rows[0].op.OverlayActive() {
		t.Fatal("setup: F4 did not open the operator list")
	}
	v := d.rows[1].value
	if d.FocusClipboardTargetAt(v.InputX()+1, v.Bounds().Y) {
		t.Error("a right-click through the open operator list focused a value field")
	}
	if filterFocusStop(d) != 0 {
		t.Errorf("focus stop = %d, want 0 unchanged", filterFocusStop(d))
	}
}

// A right-click on a button is not the clipboard's: no menu, and the click is
// the dialog's to route.
func TestRightClickOffAFieldOpensNoClipboardMenu(t *testing.T) {
	a, d := connectDialogOnStack(t)
	if a.openDialogClipboardMenu(d.Rect().X, d.Rect().Y) {
		t.Error("a right-click on the dialog's border was taken for the clipboard")
	}
	if a.contextMenu.OverlayActive() {
		t.Error("a menu opened")
	}
}

// A read-only view offers Copy and Select All, never a Cut or Paste it would
// refuse.
func TestReadOnlyViewsGetACopyOnlyMenu(t *testing.T) {
	// Every read-only target the app hands showClipboardMenu must say so
	// through core.ClipboardTarget's Can* methods. The panels used to lack
	// them and were taken as editable, so their menu offered Cut and Paste.
	a := newClipboardTestApp()
	plan := NewPlanPanel(a, "Plan", loadTestPlan(t))
	plan.SetBounds(0, 0, 100, 30)
	plan.planView.SetActive(true)
	plan.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	for _, target := range []clipboardTarget{&DeviceCodeDialog{}, planview.New(),
		plan.FocusedClipboardTarget(), a.newDetailBrowser().grid} {
		if target.CanCut() || target.CanPaste() {
			t.Errorf("%T: CanCut=%v CanPaste=%v, want both false", target, target.CanCut(), target.CanPaste())
		}
	}
	a.showClipboardMenu(a.newDetailBrowser().grid, 0, 0)
	if order, _ := menuState(a); slices.Contains(order, "Cut") || slices.Contains(order, "Paste") {
		t.Errorf("Object Explorer Details menu = %v, want no Cut or Paste", order)
	}
	qp := focusedQueryPanel(t, a)
	a.showClipboardMenu(qp.messages, 0, 0)
	if order, _ := menuState(a); !slices.Equal(order, []string{"Copy", "-", "Select All"}) {
		t.Errorf("Messages menu = %v, want Copy and Select All", order)
	}
	a.showClipboardMenu(qp.editor, 0, 0)
	if order, _ := menuState(a); !slices.Equal(order, []string{"Cut", "Copy", "Paste", "-", "Select All"}) {
		t.Errorf("SQL editor menu = %v, want the full menu", order)
	}
}

// The Log Viewer's filter box is a text field like any other: Ctrl+C/X/V and a
// terminal paste reach it while it has the keyboard. Before, the resolver never
// asked the panel and a paste into it was dropped.
func TestLogViewerFilterIsAClipboardTarget(t *testing.T) {
	a := newClipboardTestApp()
	lv := newTestLogViewer()
	lv.app = a
	a.panels.AddPanel(lv)
	a.focusPanels()
	lv.SetBounds(0, 1, 140, 30)
	if !lv.FieldVisible() {
		t.Fatal("setup: the filter box is not laid out")
	}
	lv.SetFieldFocused(true)
	if got := a.activeClipboardTarget(); got != clipboardTarget(lv.filter) {
		t.Fatalf("target = %T, want the filter box", got)
	}
	bracketedPaste(a, "error")
	if lv.filter.Value() != "error" {
		t.Errorf("filter = %q after a terminal paste, want %q", lv.filter.Value(), "error")
	}
	lv.SetFieldFocused(false)
	if got := a.activeClipboardTarget(); got != nil {
		t.Errorf("target = %T with the grid focused, want nil", got)
	}
}

func TestLogViewerFocusLossDropsClipboardDelivery(t *testing.T) {
	for _, pending := range []bool{false, true} {
		t.Run(map[bool]string{false: "terminal paste", true: "late native paste"}[pending], func(t *testing.T) {
			a := newClipboardTestApp()
			lv := newTestLogViewer()
			lv.app = a
			a.panels.AddPanel(lv)
			a.focusPanels()
			lv.SetBounds(0, 1, 240, 30)
			lv.SetFieldFocused(true)
			lv.filter.SetValue("kept")
			target := a.activeClipboardTarget()
			if target != clipboardTarget(lv.filter) {
				t.Fatal("setup did not focus the actual filter clipboard target")
			}
			a.focusExplorer()
			if lv.filter.Focused() {
				t.Fatal("setup did not transfer actual keyboard focus to Explorer")
			}
			if pending {
				a.clip().Deliver(target, nil, "foreign")
			} else {
				bracketedPaste(a, "foreign")
			}
			if got := lv.filter.Value(); got != "kept" {
				t.Fatalf("paste changed the inactive filter to %q", got)
			}
			a.focusPanels()
			bracketedPaste(a, "fresh")
			if !strings.Contains(lv.filter.Value(), "fresh") {
				t.Fatal("returning focus did not restore the first fresh filter paste")
			}
		})
	}
}

func TestClipboardMenuDetachedActionDoesNotTargetAReplacementLogPanel(t *testing.T) {
	a := newClipboardTestApp()
	old := newTestLogViewer()
	old.app = a
	oldIndex := a.panels.AddPanel(old)
	a.focusPanels()
	old.SetBounds(0, 1, 240, 30)
	old.SetFieldFocused(true)
	old.filter.SetValue("old filter")
	a.showClipboardMenu(old.filter, 100, 2)
	selectAllAction := func() func() {
		for _, item := range a.contextMenu.Items() {
			if item.Label == "Select All" {
				return item.Action
			}
		}
		t.Fatal("setup did not create the actual clipboard Select All action")
		return nil
	}
	detached := selectAllAction()
	a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	if a.contextMenu.OverlayActive() || a.clipboardMenuTarget != nil ||
		len(a.clipboardMenuItems) != 0 || len(a.contextMenu.Items()) != 0 {
		t.Fatal("dismissed clipboard menu retained its captured field or actions")
	}
	a.closePanelAt(oldIndex)

	current := newTestLogViewer()
	current.app = a
	a.panels.AddPanel(current)
	a.focusPanels()
	current.SetBounds(0, 1, 240, 30)
	current.SetFieldFocused(true)
	current.filter.SetValue("replacement filter")
	if a.activeClipboardTarget() != clipboardTarget(current.filter) {
		t.Fatal("setup did not focus the replacement panel's actual native field")
	}
	detached()
	if current.filter.HasSelection() {
		t.Fatal("detached clipboard action selected text in a replacement panel")
	}
	if old.filter.HasSelection() {
		t.Fatal("detached clipboard action selected text in the closed panel")
	}
	a.showClipboardMenu(current.filter, 100, 2)
	selectAllAction()()
	if !current.filter.HasSelection() {
		t.Fatal("the current clipboard action did not select the replacement field")
	}
}

// A panel answering core.ClipboardHost names the actual focused child.
func TestAPanelThatIsAClipboardHostIsAsked(t *testing.T) {
	a := newClipboardTestApp()
	pp := NewPlanPanel(a, "Plan", loadTestPlan(t))
	a.panels.AddPanel(pp)
	a.focus = focusOnPanels
	pp.SetBounds(0, 0, 100, 30)
	pp.SetActive(true)
	pp.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	want := pp.planView.FocusedClipboardTarget()
	if got := a.activeClipboardTarget(); got == nil || got != want || !got.CanCopy() {
		t.Errorf("target = %T, want the focused operator child with copyable content", got)
	}
}

// A panel of several grids names the one with the keyboard, a different target
// per grid. That is what lets clipboard.Dispatcher.Deliver's identity check drop a paste aimed at
// one grid that arrives after focus moved to the other, with no
// core.ClipboardTargetTokener; a panel answering with itself would need one.
// The target being the grid itself also gives Ctrl+C there the results grid's
// behaviour: its native clipboard capability copies the cell under the cursor
// without a viewer, where the forwarding panel copied nothing.
func TestAGridPanelNamesItsFocusedGrid(t *testing.T) {
	a := newClipboardTestApp()
	plan := mustParsePlan(t, comparePlanXML("IX_date", 10, 1))
	p := NewPlanComparePanel(a, "Compare", plan, plan)
	a.panels.AddPanel(p)
	a.focus = focusOnPanels
	p.SetBounds(0, 0, 100, 30)
	p.SetActive(true)

	p.regions.Select(true)
	if got := a.activeClipboardTarget(); got != clipboardTarget(p.ops) {
		t.Errorf("operators focused: target = %T, want the operators grid", got)
	}
	p.regions.Select(false)
	if got := a.activeClipboardTarget(); got != clipboardTarget(p.props) {
		t.Errorf("properties focused: target = %T, want the properties grid", got)
	}

	qs, _, _ := newQSPanel(t, "Top Resource Consuming Queries")
	qs.regions.Select(qsFocusPlans)
	if got := qs.FocusedClipboardTarget(); got != clipboardTarget(qs.plansGrid) {
		t.Errorf("Query Store plans focused: target = %T, want the plans grid", got)
	}
	qs.regions.Select(qsFocusReport)
	if got := qs.FocusedClipboardTarget(); got != clipboardTarget(qs.grid) {
		t.Errorf("Query Store report focused: target = %T, want the report grid", got)
	}

	rm := NewReplicationMonitorPanel(newTestApp(), nil)
	rm.SetBounds(0, 0, 100, 60)
	rm.SetActive(true)
	if got := rm.FocusedClipboardTarget(); got == nil || got != clipboardTarget(rm.pubsGrid) {
		t.Errorf("Replication Monitor: target = %T, want its focused grid", got)
	}
}

// A nil grid is a nil target, not a non-nil interface holding a nil pointer,
// which activeClipboardTarget's callers would call through.
func TestGridClipboardTargetOfANilGridIsNil(t *testing.T) {
	if got := gridClipboardTarget(nil); got != nil {
		t.Errorf("gridClipboardTarget(nil) = %#v, want a nil interface", got)
	}
}

func TestGridPanelClipboardBindingIsInactiveAfterBlur(t *testing.T) {
	a := newTestApp()
	plan := mustParsePlan(t, comparePlanXML("IX_date", 10, 1))
	p := NewPlanComparePanel(a, "Compare", plan, plan)
	p.SetBounds(0, 0, 120, 40)
	p.SetActive(true)
	p.regions.Select(true)
	if p.FocusedClipboardTarget() != p.ops {
		t.Fatal("the active group did not expose its focused operator grid")
	}
	p.SetActive(false)
	if p.FocusedClipboardTarget() != nil {
		t.Fatal("the inactive panel exposed its retained operator preference")
	}
	p.SetActive(true)
	if p.FocusedClipboardTarget() != p.ops {
		t.Fatal("reactivation did not restore the actual selected child")
	}
}

// Object Explorer Details is a target only while its grid's "Show Value"
// viewer is open: otherwise Ctrl+C there leaves the clipboard alone rather
// than copying the cell under the cursor, as it always has.
func TestDetailBrowserIsATargetOnlyWithItsViewerOpen(t *testing.T) {
	a := newClipboardTestApp()
	db := a.newDetailBrowser()
	db.SetBounds(0, 0, 100, 30)
	db.grid.SetData([]string{"Name"}, [][]string{{"alpha"}})
	if got := db.FocusedClipboardTarget(); got != nil {
		t.Errorf("no viewer open: target = %T, want nil", got)
	}
	db.grid.ShowValue()
	db.grid.SelectAll()
	if got := db.FocusedClipboardTarget(); got != clipboardTarget(db.grid) {
		t.Errorf("viewer open: target = %T, want the grid", got)
	}
}
