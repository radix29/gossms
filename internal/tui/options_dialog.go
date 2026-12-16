package tui

import (
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/widgets"
)

// OptionsDialog is the application's Options/Settings dialog, reachable
// from Tools > Options.
type OptionsDialog struct {
	dialogs.ModalDialog
	app *App

	ddTheme        *widgets.DropDown
	ddTreeStyle    *widgets.DropDown // config.AllTreeStyles, in that order; ddTheme's theme's
	ddIconStyle    *widgets.DropDown // config.AllIconStyles, in that order
	ddSQLStyle     *widgets.DropDown // format.Styles(LangSQL), in registry order
	fMaxCellLen    *widgets.InputField
	fMaxTextLen    *widgets.InputField
	fIndentWidth   *widgets.InputField
	fXECapacity    *widgets.InputField
	fMaxFetchRows  *widgets.InputField
	cbIntelliSense *widgets.CheckBox
	cbNeutralize   *widgets.CheckBox

	// treeStyles is each theme's tree style as edited so far: ddTreeStyle shows
	// the one for ddTheme's selection, and apply saves them all. Show fills it
	// from the config.
	treeStyles map[config.ColorTheme]config.TreeStyle

	form           *propsheet.Form
	buttonsFocused bool
	btnFocus       int
	gesture        core.Gesture[focusable]
}

// NewOptionsDialog creates the Options dialog.
func NewOptionsDialog(app *App) *OptionsDialog {
	d := &OptionsDialog{app: app}
	d.InitModal("Options", optionsWidth, optionsHeight)

	themes := config.AllColorThemes()
	themeLabels := make([]string, len(themes))
	for i, t := range themes {
		themeLabels[i] = config.ColorThemeName(t)
	}
	d.ddTheme = widgets.NewDropDown(optionsLabel("Color theme:"), themeLabels, optionsDropDownWidth)
	d.ddTheme.OnChange = func(int) { d.showTreeStyle() }

	treeStyles := config.AllTreeStyles()
	treeLabels := make([]string, len(treeStyles))
	for i, ts := range treeStyles {
		treeLabels[i] = config.TreeStyleName(ts)
	}
	d.ddTreeStyle = widgets.NewDropDown(optionsLabel("Tree style:"), treeLabels, optionsDropDownWidth)
	d.ddTreeStyle.OnChange = func(i int) {
		if t, ok := d.selectedTheme(); ok && i >= 0 && i < len(treeStyles) {
			d.treeStyles[t] = treeStyles[i]
		}
	}

	styles := config.AllIconStyles()
	iconLabels := make([]string, len(styles))
	for i, st := range styles {
		iconLabels[i] = config.IconStyleName(st)
	}
	d.ddIconStyle = widgets.NewDropDown(optionsLabel("Object Explorer icons:"), iconLabels, optionsDropDownWidth)

	sqlStyles := format.Styles(format.LangSQL)
	sqlStyleLabels := make([]string, len(sqlStyles))
	for i, st := range sqlStyles {
		sqlStyleLabels[i] = st.Name
	}
	d.ddSQLStyle = widgets.NewDropDown(optionsLabel("SQL format style:"), sqlStyleLabels, optionsDropDownWidth)

	d.fIndentWidth = widgets.NewInputField(optionsLabel("Indent size (spaces):"), optionsFieldWidth, false)
	d.cbIntelliSense = widgets.NewCheckBox("Enable IntelliSense (autocomplete)")
	d.fMaxCellLen = widgets.NewInputField(optionsLabel("Max default cell length:"), optionsFieldWidth, false)
	d.fMaxTextLen = widgets.NewInputField(optionsLabel("Max characters per column (text):"), optionsFieldWidth, false)
	d.fMaxFetchRows = widgets.NewInputField(optionsLabel("Max fetch rows (0 = unlimited):"), optionsFieldWidth, false)
	d.cbNeutralize = widgets.NewCheckBox("Neutralize spreadsheet formulas on export")
	d.fXECapacity = widgets.NewInputField(optionsLabel("Viewer holds (events):"), optionsFieldWidth, false)
	// Every field is a non-negative whole number: digits only, which also sets
	// them against the right bracket.
	for _, f := range []*widgets.InputField{d.fIndentWidth, d.fMaxCellLen, d.fMaxTextLen, d.fMaxFetchRows, d.fXECapacity} {
		f.SetInputKind(widgets.InputDigits)
	}
	d.form = propsheet.NewForm()
	for _, section := range []struct {
		title  string
		fields []propsheet.Field
	}{
		{"Appearance", []propsheet.Field{d.ddTheme, d.ddTreeStyle, d.ddIconStyle}},
		{"Query Editor", []propsheet.Field{d.ddSQLStyle, d.fIndentWidth, d.cbIntelliSense}},
		{"Results", []propsheet.Field{d.fMaxCellLen, d.fMaxTextLen, d.fMaxFetchRows, d.cbNeutralize}},
		{"Extended Events", []propsheet.Field{d.fXECapacity}},
	} {
		d.form.Add(propsheet.Section(section.title))
		for _, field := range section.fields {
			d.form.Add(propsheet.NewFieldRow(field))
		}
	}
	return d
}

// Show opens the dialog with OK focused, pre-filling every
// control from the current config.
func (d *OptionsDialog) Show() {
	for i, st := range config.AllIconStyles() {
		if st == d.app.cfg.IconStyle {
			d.ddIconStyle.SetSelected(i)
			break
		}
	}
	for i, t := range config.AllColorThemes() {
		if t == d.app.cfg.Theme {
			d.ddTheme.SetSelected(i)
			break
		}
	}
	d.treeStyles = make(map[config.ColorTheme]config.TreeStyle)
	for _, t := range config.AllColorThemes() {
		d.treeStyles[t] = d.app.cfg.TreeStyleFor(t)
	}
	d.showTreeStyle()
	// StyleByID resolves an empty or unknown ID to the default, so a stale value
	// shows the style Format Document will actually use.
	if cur, ok := format.StyleByID(format.LangSQL, d.app.cfg.SQLFormatStyle); ok {
		for i, st := range format.Styles(format.LangSQL) {
			if st.ID == cur.ID {
				d.ddSQLStyle.SetSelected(i)
				break
			}
		}
	}
	d.fMaxCellLen.SetValue(strconv.Itoa(d.app.cfg.MaxCellLength))
	d.fMaxTextLen.SetValue(strconv.Itoa(d.app.cfg.MaxTextColumnLength))
	d.fIndentWidth.SetValue(strconv.Itoa(d.app.cfg.IndentWidth))
	d.fXECapacity.SetValue(strconv.Itoa(config.ClampXEventStoreCapacity(d.app.cfg.XEventStoreCapacity)))
	d.fMaxFetchRows.SetValue(strconv.Itoa(max(d.app.cfg.MaxFetchRows, 0)))
	d.cbIntelliSense.SetChecked(!d.app.cfg.IntelliSenseDisabled)
	d.cbNeutralize.SetChecked(!d.app.cfg.ExportKeepFormulas)
	d.form.Focus(false)
	// A dismissed press may never deliver its release to the borrowed field.
	release := tcell.NewEventMouse(-1, -1, tcell.ButtonNone, tcell.ModNone)
	for _, row := range d.form.Rows() {
		if field, ok := row.(*propsheet.FieldRow); ok {
			field.HandleMouse(release)
		}
	}
	// Reset scrolling and capture while retaining the native fields and widths.
	d.form = propsheet.NewForm(d.form.Rows()...)
	d.gesture.Release()
	d.buttonsFocused, d.btnFocus = true, 0
	d.ModalDialog.Show()
	d.layout()
}

// selectedTheme is ddTheme's selection.
func (d *OptionsDialog) selectedTheme() (config.ColorTheme, bool) {
	themes := config.AllColorThemes()
	if i := d.ddTheme.Selected(); i >= 0 && i < len(themes) {
		return themes[i], true
	}
	return 0, false
}

// showTreeStyle points ddTreeStyle at the selected theme's tree style.
func (d *OptionsDialog) showTreeStyle() {
	t, ok := d.selectedTheme()
	if !ok {
		return
	}
	cur := d.treeStyles[t]
	for i, ts := range config.AllTreeStyles() {
		if ts == cur {
			d.ddTreeStyle.SetSelected(i)
			return
		}
	}
}

// The Options dialog's geometry. Every labelled control pads its label to
// optionsLabelWidth, so the input boxes and dropdowns line up in one column.
const (
	optionsWidth         = 60
	optionsHeight        = 24
	optionsLabelWidth    = 33 // "Max characters per column (text):", the longest
	optionsDropDownWidth = 16
	optionsFieldWidth    = 9
)

// optionsLabel pads a control label to the shared label column.
func optionsLabel(s string) string {
	return s + strings.Repeat(" ", max(optionsLabelWidth-core.DisplayWidth(s), 0))
}

func (d *OptionsDialog) layout() {
	inner := d.InnerRect()
	d.form.SetBounds(inner.X+3, inner.Y, max(0, inner.W-6), max(0, inner.H-3))
}

// Draw renders the dialog.
func (d *OptionsDialog) Draw(s tcell.Screen) {
	if !d.Visible() {
		return
	}
	d.DrawBase(s)
	d.layout()
	d.form.Draw(s)

	d.DrawSeparator(s)
	activeIdx := -1
	if d.buttonsFocused {
		activeIdx = d.btnFocus
	}
	d.DrawButtons(s, optionsButtons, activeIdx)
	d.form.DrawOverlay(s)
}

// HandleKey leaves row navigation to Form and wraps through the button row.
func (d *OptionsDialog) HandleKey(ev *tcell.EventKey) bool {
	if !d.Visible() {
		return false
	}
	if d.buttonsFocused {
		return dialogs.ButtonRowKey(ev, &d.btnFocus, len(optionsButtons), nil,
			func() { d.doButton(d.btnFocus) }, d.Hide, func(dir int) {
				if dir > 0 {
					d.form.FocusFirst()
				} else {
					d.form.FocusLast()
				}
				d.buttonsFocused, d.btnFocus = false, 0
				d.form.Focus(true)
			})
	}
	return dialogs.FieldRingKey(ev, d.form, func() { d.doButton(0) }, d.Hide, func(int) {
		d.form.Focus(false)
		d.buttonsFocused = true
	})
}

// optionsButtons is the button row, drawn and hit-tested alike.
var optionsButtons = []string{"OK", "Cancel"}

// HandleMouse keeps form gestures away from the dialog's button row.
func (d *OptionsDialog) HandleMouse(ev *tcell.EventMouse) bool {
	if !d.Visible() {
		return false
	}
	d.TrackPress(ev)
	if ev.Buttons() == tcell.ButtonNone {
		d.gesture.Release()
		d.form.HandleMouse(ev)
		return true
	}
	route := func(ev *tcell.EventMouse, owner focusable) {
		if owner == d.form {
			d.form.HandleMouse(ev)
		}
	}
	if d.gesture.Route(ev, route) {
		return true
	}
	if ev.Buttons() != tcell.Button1 && ev.Buttons() != tcell.WheelUp && ev.Buttons() != tcell.WheelDown {
		return true
	}
	if d.form.OverlayActive() {
		d.gesture.Arm(ev, d.form)
		if d.form.HandleMouse(ev) {
			return true
		}
		d.gesture.Release()
	}
	if d.ConsumeOutsideClick(ev) {
		d.gesture.Arm(ev, nil)
		return true
	}
	if i := d.ButtonClicked(ev, optionsButtons); i >= 0 {
		d.form.Focus(false)
		d.buttonsFocused, d.btnFocus = true, i
		d.doButton(i)
		return true
	}
	x, y := ev.Position()
	inForm := d.form.Bounds().Contains(x, y)
	if inForm {
		d.gesture.Arm(ev, d.form)
	} else {
		d.gesture.Arm(ev, nil)
	}
	if inForm {
		if ev.Buttons() == tcell.Button1 {
			d.buttonsFocused = false
			d.form.Focus(true)
		}
		if !d.form.HandleMouse(ev) {
			d.gesture.Cancel()
		}
	}
	return true
}

func (d *OptionsDialog) doButton(btn int) {
	switch btn {
	case 0: // OK
		d.apply()
		d.Hide()
	case 1: // Cancel
		d.Hide()
	}
}

// editorIndentHost is a dialog holding Editors that Options' indent size has to
// reach while open: every propsheet.PropertySheet-based dialog, by promotion.
// Matched structurally rather than by naming the concrete dialogs, since which
// sheets host a writable EditorRow changes with the pages.
type editorIndentHost interface{ SetEditorIndentWidth(n int) }

// apply commits all eleven settings (icon style, color theme, each theme's tree style, SQL format style, max cell length, max text column
// length, indent size, the Extended Events viewer's event limit, max fetch rows,
// IntelliSense enabled, export formula neutralization) to the config, persists it, and rebuilds the Object Explorer so the
// icon change shows immediately. The theme needs only the palette swapped: every
// style is read from it at draw time.
//
// The indent size needs one step the others don't: MaxCellLength,
// MaxTextColumnLength, IntelliSenseDisabled and ExportKeepFormulas are read
// from cfg where used, but
// the width lives in each Editor, so it is pushed into the open query panels and
// property sheets (and the default new editors are seeded from) here.
func (d *OptionsDialog) apply() {
	styles := config.AllIconStyles()
	if i := d.ddIconStyle.Selected(); i >= 0 && i < len(styles) {
		d.app.cfg.IconStyle = styles[i]
	}
	if t, ok := d.selectedTheme(); ok {
		d.app.cfg.Theme = t
		applyColorTheme(d.app.screen, d.app.cfg.Theme)
	}
	for t, ts := range d.treeStyles {
		d.app.cfg.SetTreeStyle(t, ts)
	}
	// Read by Format Document when it runs; nothing open holds a copy.
	if sqlStyles := format.Styles(format.LangSQL); d.ddSQLStyle.Selected() >= 0 && d.ddSQLStyle.Selected() < len(sqlStyles) {
		d.app.cfg.SQLFormatStyle = sqlStyles[d.ddSQLStyle.Selected()].ID
	}
	if n, err := strconv.Atoi(d.fMaxCellLen.Value()); err == nil && n > 0 {
		d.app.cfg.MaxCellLength = n
	} else {
		d.app.cfg.MaxCellLength = config.DefaultMaxCellLength
	}
	if n, err := strconv.Atoi(d.fMaxTextLen.Value()); err == nil && n > 0 {
		d.app.cfg.MaxTextColumnLength = n
	} else {
		d.app.cfg.MaxTextColumnLength = config.DefaultMaxTextColumnLength
	}
	n := config.DefaultIndentWidth
	if v, err := strconv.Atoi(d.fIndentWidth.Value()); err == nil && v >= 1 && v <= config.MaxIndentWidth {
		n = v
	}
	d.app.cfg.IndentWidth = n
	editor.SetDefaultIndentWidth(n)
	for i := range d.app.panels.Count() {
		if qp, ok := d.app.panels.PanelAt(i).(*QueryPanel); ok {
			qp.editor.SetIndentWidth(n)
		}
	}
	// The open property sheets too: the Agent job-step Command box is a writable
	// editor that is not a QueryPanel, so walking the panels alone leaves it on the
	// old width until the page is rebuilt. Every sheet-based dialog answers this, so
	// a future writable EditorRow is covered without another arm here.
	for _, dlg := range d.app.modals.Registered() {
		if h, ok := dlg.(editorIndentHost); ok {
			h.SetEditorIndentWidth(n)
		}
	}
	// A viewer takes the capacity when it opens; open ones keep theirs.
	xeCap, _ := strconv.Atoi(d.fXECapacity.Value())
	d.app.cfg.XEventStoreCapacity = config.ClampXEventStoreCapacity(xeCap)
	// A run reads it when it starts; one in flight keeps its cap. Anything but a
	// positive number (0, negative, not a number) is the default, unlimited.
	if n, err := strconv.Atoi(d.fMaxFetchRows.Value()); err == nil && n > 0 {
		d.app.cfg.MaxFetchRows = n
	} else {
		d.app.cfg.MaxFetchRows = 0
	}
	d.app.cfg.IntelliSenseDisabled = !d.cbIntelliSense.Checked()
	// Read when an export or a Results To File run starts.
	d.app.cfg.ExportKeepFormulas = !d.cbNeutralize.Checked()
	d.app.saveConfig(func(err error) {
		if err != nil {
			d.app.logStatus("save config: %v", err)
		}
	})
	d.app.explorer.rebuild()
}

// FocusClipboardTargetAt implements core.ClipboardFocuser: a right-click on a
// number field focuses it.
func (d *OptionsDialog) FocusClipboardTargetAt(x, y int) bool {
	if !d.form.FocusCopyableAt(x, y) {
		return false
	}
	d.buttonsFocused = false
	d.form.Focus(true)
	return true
}

// FocusedClipboardTarget implements core.ClipboardHost: whichever input field
// has focus. The dropdowns, checkboxes and button row answer nil.
func (d *OptionsDialog) FocusedClipboardTarget() core.ClipboardTarget {
	return d.form.FocusedClipboardTarget()
}

// applyColorTheme makes t's palette the active one, and s's default style its
// ground: a cell drawn without a background (a chart canvas's gaps) takes the
// screen style, which core.Init set from whatever palette was active then. The
// Sync repaints every cell: tcell resolves the screen style only when it emits a
// cell, and one whose content and style are unchanged is never re-emitted, so it
// would keep the old ground. s may be nil (an App from newTestApp).
func applyColorTheme(s tcell.Screen, t config.ColorTheme) {
	switch t {
	case config.ThemeLight:
		theme.SetPalette(theme.Light)
	case config.ThemeMC:
		theme.SetPalette(theme.MC)
	case config.ThemeMCRetro:
		theme.SetPalette(theme.MCRetro)
	default:
		theme.SetPalette(theme.Default)
	}
	if s != nil {
		s.SetStyle(theme.StyleDefault())
		s.Sync()
	}
}
