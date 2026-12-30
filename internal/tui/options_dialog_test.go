package tui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"

	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func TestOptionsSQLScriptFolder(t *testing.T) {
	scratchConfigHome(t)
	a := newTestApp()
	d := withScreen(NewOptionsDialog(a), a.screen)
	root := t.TempDir()
	for _, tc := range []struct {
		value, want string
		button      int
		refused     bool
	}{
		{root, "", 1, false},
		{filepath.Join(root, "missing"), "", 0, true},
		{root, root, 0, false},
		{"", "", 0, false},
	} {
		d.Show()
		if got := d.fScriptFolder.Value(); got != a.cfg.SQLScriptFolder {
			t.Fatalf("Options opened with %q, want %q", got, a.cfg.SQLScriptFolder)
		}
		d.fScriptFolder.SetValue(tc.value)
		pressOptionsButton(d, tc.button)
		a.FlushSaves(5 * time.Second)
		if d.Visible() != tc.refused || a.cfg.SQLScriptFolder != tc.want {
			t.Fatalf("input %q: visible=%v, configured=%q", tc.value, d.Visible(), a.cfg.SQLScriptFolder)
		}
		if saved := config.Load().SQLScriptFolder; saved != tc.want {
			t.Fatalf("saved folder = %q, want %q", saved, tc.want)
		}
	}
	// A saved folder deleted since is kept, not a reason to refuse OK.
	gone := filepath.Join(root, "gone")
	a.cfg.SQLScriptFolder = gone
	d.Show()
	pressOptionsButton(d, 0)
	if d.Visible() || a.cfg.SQLScriptFolder != gone {
		t.Fatalf("unchanged missing folder: visible=%v, configured=%q", d.Visible(), a.cfg.SQLScriptFolder)
	}
}

// internal/config can't import tuikit, so it carries its own copy of the
// indent-width default and ceiling. This package imports both and is where
// they are held together.
func TestIndentWidthConstantsAgree(t *testing.T) {
	if config.DefaultIndentWidth != editor.DefaultIndentWidth {
		t.Errorf("config.DefaultIndentWidth = %d, editor.DefaultIndentWidth = %d — they must agree",
			config.DefaultIndentWidth, editor.DefaultIndentWidth)
	}
	if config.MaxIndentWidth != editor.MaxIndentWidth {
		t.Errorf("config.MaxIndentWidth = %d, editor.MaxIndentWidth = %d — they must agree",
			config.MaxIndentWidth, editor.MaxIndentWidth)
	}
}

// A new query panel starts at the configured width.
func TestQueryPanelEditorTakesConfiguredIndentWidth(t *testing.T) {
	a := newTestApp()
	a.cfg.IndentWidth = 2
	qp := NewQueryPanel(a, "Query 1")
	if got := qp.editor.IndentWidth(); got != 2 {
		t.Fatalf("editor IndentWidth() = %d, want 2", got)
	}
}

// OK pushes the new width into every open query panel — unlike the other
// Options settings, this one lives in the Editor, not read from cfg at use
// time — and into the default new editors are seeded from.
func TestOptionsApplyPushesIndentWidthToOpenPanels(t *testing.T) {
	scratchConfigHome(t)
	t.Cleanup(func() { editor.SetDefaultIndentWidth(editor.DefaultIndentWidth) })

	a := newTestApp()
	a.cfg.IndentWidth = config.DefaultIndentWidth
	qp := NewQueryPanel(a, "Query 1")
	a.panels.AddPanel(qp)

	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	if got := d.fIndentWidth.Value(); got != "4" {
		t.Fatalf("Show() pre-filled the field with %q, want \"4\"", got)
	}
	d.fIndentWidth.SetValue("2")
	d.apply()

	if got := a.cfg.IndentWidth; got != 2 {
		t.Errorf("cfg.IndentWidth = %d, want 2", got)
	}
	if got := qp.editor.IndentWidth(); got != 2 {
		t.Errorf("open panel's editor IndentWidth() = %d, want 2 — apply must push it", got)
	}
	if got := editor.NewEditor(nil).IndentWidth(); got != 2 {
		t.Errorf("new editor IndentWidth() = %d, want 2 — apply must move the default too", got)
	}
}

// Anything unparseable or out of range falls back to the default rather than
// storing a width no editor would accept.
func TestOptionsApplyClampsIndentWidth(t *testing.T) {
	scratchConfigHome(t)
	t.Cleanup(func() { editor.SetDefaultIndentWidth(editor.DefaultIndentWidth) })

	for _, in := range []string{"", "0", "-1", "99", "two"} {
		a := newTestApp()
		d := withScreen(NewOptionsDialog(a), a.screen)
		d.Show()
		d.fIndentWidth.SetValue(in)
		d.apply()
		if got := a.cfg.IndentWidth; got != config.DefaultIndentWidth {
			t.Errorf("apply(%q): cfg.IndentWidth = %d, want the default %d", in, got, config.DefaultIndentWidth)
		}
	}
}

// The Agent job-step Command box is the one writable editor that is not a
// QueryPanel — it is an EditorRow on a property-sheet page — so apply has to
// reach it through the open dialogs, not through a.panels.
func TestOptionsApplyPushesIndentWidthToOpenSheetEditors(t *testing.T) {
	scratchConfigHome(t)
	t.Cleanup(func() { editor.SetDefaultIndentWidth(editor.DefaultIndentWidth) })

	a := newTestApp()
	a.cfg.IndentWidth = config.DefaultIndentWidth

	step := a.jobStepDialog()
	step.show(jobStepDialogSpec{sc: &db.ServerConn{}, step: newJobStepEdit()})
	panel := step.panel
	if got := panel.commandEditor.IndentWidth(); got != config.DefaultIndentWidth {
		t.Fatalf("setup: command editor IndentWidth() = %d, want %d", got, config.DefaultIndentWidth)
	}

	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	d.fIndentWidth.SetValue("2")
	d.apply()

	if got := panel.commandEditor.IndentWidth(); got != 2 {
		t.Errorf("open job-step editor IndentWidth() = %d, want 2 — apply must reach the open sheets", got)
	}
}

// Options pre-fills the text-column cap and applies it, falling back to SSMS's
// default for anything that is not a positive number.
func TestOptionsApplyMaxTextColumnLength(t *testing.T) {
	scratchConfigHome(t)
	t.Cleanup(func() { editor.SetDefaultIndentWidth(editor.DefaultIndentWidth) })

	for _, tc := range []struct {
		in   string
		want int
	}{
		{"1024", 1024},
		{"", config.DefaultMaxTextColumnLength},
		{"0", config.DefaultMaxTextColumnLength},
		{"-3", config.DefaultMaxTextColumnLength},
		{"wide", config.DefaultMaxTextColumnLength},
	} {
		a := newTestApp()
		a.cfg.MaxTextColumnLength = 300
		d := withScreen(NewOptionsDialog(a), a.screen)
		d.Show()
		if got := d.fMaxTextLen.Value(); got != "300" {
			t.Fatalf("Show() pre-filled %q, want \"300\"", got)
		}
		d.fMaxTextLen.SetValue(tc.in)
		d.apply()
		if got := a.cfg.MaxTextColumnLength; got != tc.want {
			t.Errorf("apply(%q): MaxTextColumnLength = %d, want %d", tc.in, got, tc.want)
		}
	}
}

// Max fetch rows takes a positive number; anything else is 0, unlimited.
func TestOptionsApplyMaxFetchRows(t *testing.T) {
	scratchConfigHome(t)
	t.Cleanup(func() { editor.SetDefaultIndentWidth(editor.DefaultIndentWidth) })

	for _, tc := range []struct {
		in   string
		want int
	}{
		{"1000", 1000},
		{"", 0},
		{"0", 0},
		{"-3", 0},
		{"many", 0},
	} {
		a := newTestApp()
		a.cfg.MaxFetchRows = 50
		d := withScreen(NewOptionsDialog(a), a.screen)
		d.Show()
		if got := d.fMaxFetchRows.Value(); got != "50" {
			t.Fatalf("Show() pre-filled %q, want \"50\"", got)
		}
		d.fMaxFetchRows.SetValue(tc.in)
		d.apply()
		if got := a.cfg.MaxFetchRows; got != tc.want {
			t.Errorf("apply(%q): MaxFetchRows = %d, want %d", tc.in, got, tc.want)
		}
	}
}

// Options pre-selects the configured theme, and OK both records the choice and
// swaps the live palette: styles are read from it at draw time, so nothing
// else has to be rebuilt.
func TestOptionsApplySwitchesColorTheme(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)

	a := newTestApp()
	a.cfg.Theme = config.ThemeLight
	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	if got := d.ddTheme.Selected(); got != 1 {
		t.Fatalf("Show() selected theme %d, want 1 (Light)", got)
	}
	d.apply()
	if a.cfg.Theme != config.ThemeLight || theme.Active().Background != theme.Light.Background {
		t.Errorf("apply(Light): Theme = %v, Background = %v", a.cfg.Theme, theme.Active().Background)
	}
	d.ddTheme.SetSelected(0)
	d.apply()
	if a.cfg.Theme != config.ThemeDark || theme.Active().Background != theme.Default.Background {
		t.Errorf("apply(Dark): Theme = %v, Background = %v", a.cfg.Theme, theme.Active().Background)
	}
	d.ddTheme.SetSelected(2)
	d.apply()
	if a.cfg.Theme != config.ThemeClassic || *theme.Active() != theme.Classic {
		t.Errorf("apply(Classic): Theme = %v, Background = %v", a.cfg.Theme, theme.Active().Background)
	}
	d.ddTheme.SetSelected(3)
	d.apply()
	if a.cfg.Theme != config.ThemeMC || theme.Active().Background != theme.MC.Background {
		t.Errorf("apply(mc): Theme = %v, Background = %v", a.cfg.Theme, theme.Active().Background)
	}
	d.ddTheme.SetSelected(4)
	d.apply()
	if a.cfg.Theme != config.ThemeMCRetro || theme.Active().Background != theme.MCRetro.Background {
		t.Errorf("apply(Midnight Blue): Theme = %v, Background = %v", a.cfg.Theme, theme.Active().Background)
	}
	d.ddTheme.SetSelected(5)
	d.apply()
	if a.cfg.Theme != config.ThemeNorton || *theme.Active() != theme.Norton {
		t.Errorf("apply(Norton): Theme = %v, Background = %v", a.cfg.Theme, theme.Active().Background)
	}
}

// The Tree style dropdown follows the selected theme: each theme shows its own
// style (lines for the mc themes, [+] otherwise, until changed), an edit sticks
// to the theme it was made on, and OK saves every theme's and redraws the tree.
func TestOptionsTreeStylePerTheme(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	scratchConfigHome(t)

	a := newTestApp()
	a.cfg.Theme = config.ThemeDark
	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	lines := slices.Index(config.AllTreeStyles(), config.TreeStyleLines)
	plus := slices.Index(config.AllTreeStyles(), config.TreeStylePlus)
	if got := d.ddTreeStyle.Selected(); got != plus {
		t.Fatalf("Dark shows tree style %d, want [+]", got)
	}
	// Pick lines for Dark, then visit mc (its default, lines) and set it to [+].
	d.ddTreeStyle.Edit(lines)
	if got := d.ddTreeStyle.Selected(); got != lines {
		t.Fatalf("picking lines selected %d", got)
	}
	d.ddTheme.Edit(1) // Light
	if got := d.ddTreeStyle.Selected(); got != plus {
		t.Fatalf("Light shows %d, want [+]", got)
	}
	d.ddTheme.Edit(slices.Index(config.AllColorThemes(), config.ThemeMC))
	if got := d.ddTreeStyle.Selected(); got != lines {
		t.Fatalf("mc shows %d, want lines", got)
	}
	d.ddTreeStyle.Edit(plus)
	d.ddTheme.Edit(0)
	if got := d.ddTreeStyle.Selected(); got != lines {
		t.Fatalf("back on Dark shows %d, want the lines picked for it", got)
	}
	d.apply()
	savesInFlight.Wait()
	if a.cfg.TreeStyleFor(config.ThemeDark) != config.TreeStyleLines ||
		a.cfg.TreeStyleFor(config.ThemeMC) != config.TreeStylePlus ||
		a.cfg.TreeStyleFor(config.ThemeLight) != config.TreeStylePlus ||
		a.cfg.TreeStyleFor(config.ThemeMCRetro) != config.TreeStyleLines {
		t.Fatalf("saved tree styles = %v", a.cfg.TreeStyles)
	}
	if !a.explorer.connectedBranches() {
		t.Fatalf("Dark with lines: explorer not drawing connected branches")
	}
	a.cfg.Theme = config.ThemeMC
	if a.explorer.connectedBranches() {
		t.Fatalf("mc with [+]: explorer still drawing connected branches")
	}
}

// Options pre-selects the configured SQL format style, falling back to the
// default for an empty or stale ID (what Format Document would use), and OK
// records the chosen style's ID.
func TestOptionsApplySQLFormatStyle(t *testing.T) {
	styles := format.Styles(format.LangSQL)
	if len(styles) < 2 {
		t.Fatalf("want at least two SQL styles, have %d", len(styles))
	}
	for _, tc := range []struct{ cfg, want string }{
		{"", styles[0].ID}, {"no-such-style", styles[0].ID}, {styles[1].ID, styles[1].ID},
	} {
		a := newTestApp()
		a.cfg.SQLFormatStyle = tc.cfg
		d := withScreen(NewOptionsDialog(a), a.screen)
		d.Show()
		if got := styles[d.ddSQLStyle.Selected()].ID; got != tc.want {
			t.Errorf("config %q: Show() selected %q, want %q", tc.cfg, got, tc.want)
		}
	}
	a := newTestApp()
	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	d.ddSQLStyle.SetSelected(1)
	d.apply()
	if a.cfg.SQLFormatStyle != styles[1].ID {
		t.Errorf("apply(): SQLFormatStyle = %q, want %q", a.cfg.SQLFormatStyle, styles[1].ID)
	}
}

// The export checkbox reads the inverted config flag: a fresh config shows it
// checked (formulas neutralized), and unchecking it records ExportKeepFormulas.
func TestOptionsExportNeutralizeFormulas(t *testing.T) {
	a := newTestApp()
	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	if !d.cbNeutralize.Checked() {
		t.Fatal("a fresh config shows formula neutralization off")
	}
	d.cbNeutralize.SetChecked(false)
	d.apply()
	if !a.cfg.ExportKeepFormulas {
		t.Error("unchecking left ExportKeepFormulas false")
	}
	d.Show()
	if d.cbNeutralize.Checked() {
		t.Error("reopened dialog shows the box checked after it was turned off")
	}
}

// Auto-reconnect is off in a fresh config; the box follows the setting both ways
// and shows it again on reopening.
func TestOptionsAutoReconnect(t *testing.T) {
	a := newTestApp()
	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	if d.cbReconnect.Checked() {
		t.Fatal("a fresh config shows auto-reconnect on")
	}
	for _, on := range []bool{true, false} {
		d.cbReconnect.SetChecked(on)
		d.apply()
		d.Show()
		if a.cfg.AutoReconnect != on || d.cbReconnect.Checked() != on {
			t.Errorf("set %v: AutoReconnect = %v, reopened box = %v", on, a.cfg.AutoReconnect, d.cbReconnect.Checked())
		}
	}
}

// Names for pressOptionsButton's buttons, in row order.
const (
	optionsOK = iota
	optionsCancel
	optionsApply
)

// pressOptionsButton presses a button of a freshly shown dialog, whose focus is
// on the page list: Backtab to the row, Left to its first button, Right along
// it, Enter.
func pressOptionsButton(d *OptionsDialog, button int) {
	d.SelectPage(0)
	key := func(k tcell.Key) { d.HandleKey(tcell.NewEventKey(k, "", tcell.ModNone)) }
	key(tcell.KeyBacktab)
	for range optionsApply {
		key(tcell.KeyLeft)
	}
	for range button {
		key(tcell.KeyRight)
	}
	key(tcell.KeyEnter)
}

// showOptions shows the dialog on a w x h screen and draws it.
func showOptions(t *testing.T, w, h int) (*OptionsDialog, *tuikittest.Screen) {
	t.Helper()
	scratchConfigHome(t)
	saved := *theme.Active()
	t.Cleanup(func() {
		theme.SetPalette(saved)
		editor.SetDefaultIndentWidth(editor.DefaultIndentWidth)
	})
	a := newTestApp() // its own screen stays nil: OK restyles it, which the fake can't
	s := tuikittest.NewScreen(w, h)
	d := withScreen(NewOptionsDialog(a), s)
	d.Show()
	d.Draw(s)
	return d, s
}

// Each group is a page, and on the smallest supported terminal every page
// shows all its rows without scrolling and no Script Changes button.
func TestOptionsPagesFitAnEightyColumnScreen(t *testing.T) {
	d, s := showOptions(t, 80, 24)
	for i, rows := range [][]string{
		{"Color theme", "Tree style", "Object Explorer icons", "Always use the built-in file dialog"},
		{"SQL format style", "Indent size", "Enable IntelliSense", "Underline unknown", "Confirm destructive",
			"Files (blank uses the working directory)", "SQL script folder", "Browse..."},
		{"Max default cell length", "Max column characters (text)", "Max fetch rows (0 = unlimited)", "Neutralize spreadsheet formulas"},
		{"Viewer holds"},
	} {
		if i > 0 {
			d.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
		}
		s.Clear()
		d.Draw(s)
		if d.CurrentPage() != i {
			t.Fatalf("Down in the page list shows page %d, want %d", d.CurrentPage(), i)
		}
		for _, want := range append(rows, append([]string{"Apply", "Esc Cancel"}, optionsPages...)...) {
			if s.RowOf(want) < 0 {
				t.Errorf("%s: %q is not on screen:\n%s", optionsPages[i], want, s.Snapshot())
			}
		}
		if s.RowOf("Script Changes") >= 0 {
			t.Errorf("%s offers Script Changes", optionsPages[i])
		}
	}
}

// Tab walks page list, every control of the page, buttons, page list.
func TestOptionsKeyboardWalk(t *testing.T) {
	d, _ := showOptions(t, 100, 40)
	d.SelectPage(optionsPageEditor)
	form := d.PageForm(optionsPageEditor)
	tab := func() { d.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone)) }
	for i, want := range []propsheet.Row{d.ddSQLStyle, d.fIndentWidth, d.cbIntelliSense, d.cbUnknown, d.cbDestructive, d.fScriptFolder} {
		tab()
		if !form.Focused() || form.FocusedRow() != want {
			t.Fatalf("Tab %d focused %T, want row %d of the page", i+1, form.FocusedRow(), i)
		}
	}
	tab() // Browse...
	if !d.btnFolder.Focused() {
		t.Fatal("Tab past the folder did not reach Browse")
	}
	tab() // the button row, on OK
	if form.Focused() {
		t.Fatal("Tab past the last control stayed on the page")
	}
	d.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if d.Visible() {
		t.Error("Enter on OK did not close the dialog")
	}
}

// OK saves every page's edits, visited or not, and the next showing starts
// on the first page again.
func TestOptionsOKSavesEveryPage(t *testing.T) {
	d, _ := showOptions(t, 100, 40)
	d.fMaxCellLen.Edit("512")
	d.cbUnknown.Edit(!d.app.cfg.MarkUnknownTables)
	want := !d.app.cfg.MarkUnknownTables
	d.SelectPage(optionsPageXEvents)
	pressOptionsButton(d, optionsOK)
	if d.Visible() || d.app.cfg.MaxCellLength != 512 || d.app.cfg.MarkUnknownTables != want {
		t.Fatalf("after OK: visible=%v, MaxCellLength=%d, MarkUnknownTables=%v", d.Visible(), d.app.cfg.MaxCellLength, d.app.cfg.MarkUnknownTables)
	}
	d.Show()
	if d.CurrentPage() != 0 || d.fMaxCellLen.Value() != "512" {
		t.Errorf("reopened on page %d with cell length %s", d.CurrentPage(), d.fMaxCellLen.Value())
	}
}

// Apply saves and leaves the dialog open and clean, on the page it was on,
// with the values as stored; Cancel after it does not undo them.
func TestOptionsApplyButtonKeepsTheDialogOpen(t *testing.T) {
	d, _ := showOptions(t, 100, 40)
	d.fMaxCellLen.Edit("512")
	d.fIndentWidth.Edit("99")
	d.SelectPage(optionsPageResults)
	d.OnApply()
	d.app.FlushSaves(5 * time.Second)
	if !d.Visible() || d.Dirty() || d.CurrentPage() != optionsPageResults || d.PageForm(optionsPageResults) == nil {
		t.Fatalf("after Apply: visible=%v dirty=%v page=%d", d.Visible(), d.Dirty(), d.CurrentPage())
	}
	if got := d.fIndentWidth.Value(); got != fmt.Sprint(config.DefaultIndentWidth) {
		t.Errorf("Indent size shows %q after Apply, want the default stored for an invalid one", got)
	}
	d.fMaxCellLen.Edit("9")
	pressOptionsButton(d, optionsCancel)
	if d.Visible() || d.app.cfg.MaxCellLength != 512 || config.Load().MaxCellLength != 512 {
		t.Errorf("after Cancel: visible=%v, MaxCellLength=%d", d.Visible(), d.app.cfg.MaxCellLength)
	}
}

// A refused folder brings its page forward with the reason.
func TestOptionsBadFolderShowsItsPage(t *testing.T) {
	d, _ := showOptions(t, 100, 40)
	for _, button := range []int{optionsOK, optionsApply} {
		d.Show()
		d.fScriptFolder.Edit(filepath.Join(t.TempDir(), "missing"))
		pressOptionsButton(d, button)
		if !d.Visible() || d.CurrentPage() != optionsPageEditor || !strings.Contains(d.Message(), "existing directory") {
			t.Fatalf("button %d: visible=%v, page=%d, message=%q", button, d.Visible(), d.CurrentPage(), d.Message())
		}
	}
}

// Ctrl+Z on Appearance reverts the tree styles of themes not on show too; F5,
// with nothing to re-read, keeps the edits and the focus.
func TestOptionsRevertAndRefresh(t *testing.T) {
	d, _ := showOptions(t, 100, 40)
	start, tree := d.ddTheme.Selected(), d.ddTreeStyle.Selected()
	other := (start + 1) % len(config.AllColorThemes())
	d.ddTreeStyle.Edit(1 - tree)
	d.ddTheme.Edit(other)
	d.ddTreeStyle.Edit(1 - d.ddTreeStyle.Selected())
	d.ddTheme.Edit(start)

	d.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	d.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", tcell.ModNone))
	if !d.PageForm(0).Focused() || d.ddTreeStyle.Selected() != 1-tree {
		t.Fatal("F5 dropped the edits or the focus")
	}
	d.ddTheme.Edit(other)
	d.HandleKey(tcell.NewEventKey(tcell.KeyCtrlZ, "", tcell.ModNone))
	if d.ddTheme.Selected() != start || d.ddTreeStyle.Selected() != tree || d.Dirty() {
		t.Fatalf("Ctrl+Z left theme %d, tree style %d, dirty %v", d.ddTheme.Selected(), d.ddTreeStyle.Selected(), d.Dirty())
	}
	for _, th := range config.AllColorThemes() {
		if d.treeStyles[th] != d.app.cfg.TreeStyleFor(th) {
			t.Errorf("Ctrl+Z kept %s's tree style edit", config.ColorThemeName(th))
		}
	}
}

// The SQL style list drops over the rows below it; a click on one of its
// items picks the item rather than the row underneath.
func TestOptionsOpenSQLStyleListTakesTheClick(t *testing.T) {
	d, s := showOptions(t, 100, 40)
	d.SelectPage(optionsPageEditor)
	d.Draw(s)
	x, y, ok := s.Find("SQL format style")
	if !ok {
		t.Fatalf("no SQL format style row:\n%s", s.Snapshot())
	}
	x += propsheet.LabelWidth + 3
	click := func(x, y int) {
		d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
		d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
		d.Draw(s)
	}
	click(x, y)
	if !d.ddSQLStyle.OverlayActive() {
		t.Fatal("a click on the SQL style dropdown did not open it")
	}
	before := d.cbIntelliSense.Checked()
	click(x, y+2) // the second item, over the IntelliSense checkbox row
	if d.ddSQLStyle.OverlayActive() || d.ddSQLStyle.Selected() != 1 || d.cbIntelliSense.Checked() != before {
		t.Errorf("after clicking item 2: open %v, selected %d, checkbox changed %v",
			d.ddSQLStyle.OverlayActive(), d.ddSQLStyle.Selected(), d.cbIntelliSense.Checked() != before)
	}
}

// The box is off by default, and OK records it for the next local file prompt.
func TestOptionsBuiltInFileDialog(t *testing.T) {
	d, _ := showOptions(t, 100, 40)
	a := d.app
	if d.cbBuiltInFiles.Checked() || a.localFileDialog().NoNative {
		t.Fatal("the built-in file dialog is forced by default")
	}
	d.cbBuiltInFiles.Edit(true)
	d.OnOK()
	if !a.cfg.BuiltInFileDialog || !a.localFileDialog().NoNative {
		t.Error("checking the box did not turn the desktop's file window off")
	}
}

// The desktop's picker leaves Options usable: a folder picked for one showing
// must not land in a later one, whose OK would save it.
func TestOptionsBrowsedFolderLandsInItsOwnShowing(t *testing.T) {
	for _, tc := range []struct {
		name  string
		under func(d *OptionsDialog)
		lands bool
	}{
		{"same showing", func(*OptionsDialog) {}, true},
		{"after Apply", func(d *OptionsDialog) { d.OnApply() }, true}, // which rebuilds the rows
		{"closed", func(d *OptionsDialog) { d.Dismiss() }, false},
		{"reopened", func(d *OptionsDialog) { d.Dismiss(); d.Show() }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			z := newFakeZenity(t)
			d, _ := showOptions(t, 100, 40)
			d.browseScriptFolder()
			tc.under(d)
			folder, want := t.TempDir(), ""
			if tc.lands {
				want = folder
			}
			z.pick(t, d.app, folder)
			if got := d.fScriptFolder.Value(); got != want {
				t.Errorf("SQL script folder = %q, want %q", got, want)
			}
		})
	}
}
