package tui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"

	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
	"github.com/radix29/tuikit/widgets"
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
		d.doButton(tc.button)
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
	d.doButton(0)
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

	panel := newJobStepPanel(unchangedDatabaseItem, []string{"master"}, a.cfg.IndentWidth)
	sheet := withScreen(propsheet.NewPropertySheet("Job Properties"), tuikittest.NewScreen(120, 40))
	pd := installDialog(a, &PropDialog{PropertySheet: sheet, app: a, pages: []propPage{{title: "Steps"}}})
	a.modals.Register(pd)
	pd.SetPages([]string{"Steps"})
	pd.OnLoadPage = func(page, seq int) {
		pd.SetPageForm(page, seq, propsheet.NewForm(panel.rows()...))
	}
	pd.Show()
	pd.SelectPage(0)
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

// optionsFocusName names what has keyboard focus on the Options dialog.
func optionsFocusName(d *OptionsDialog) string {
	if i := d.FocusedButton(); i >= 0 {
		return fmt.Sprintf("button%d", i)
	}
	switch d.Form.FocusedField() {
	case d.ddTheme:
		return "theme"
	case d.ddTreeStyle:
		return "tree"
	case d.ddIconStyle:
		return "icons"
	case d.ddSQLStyle:
		return "sqlstyle"
	case d.fMaxCellLen:
		return "cell"
	case d.fMaxTextLen:
		return "text"
	case d.fIndentWidth:
		return "indent"
	case d.fXECapacity:
		return "xecap"
	case d.fMaxFetchRows:
		return "fetchrows"
	case d.cbIntelliSense:
		return "intellisense"
	case d.cbUnknown:
		return "unknown"
	case d.cbDestructive:
		return "destructive"
	case d.fScriptFolder:
		return "folder"
	case d.btnFolder:
		return "browse"
	case d.cbNeutralize:
		return "neutralize"
	}
	return "?"
}

// The keyboard walk through the Options dialog: after each key, what has
// focus, whether the dialog consumed the key, and whether Copy/Paste has a
// target. Pins the shared ring (dialogs.FieldRingKey, ButtonRowKey): Tab and
// Backtab wrap through the button row as one stop, Right/Left walk the row,
// Up/Down leave it as Backtab/Tab do, and leaving it resets OK; the focused
// control gets Up/Down first (an open dropdown moves in its list) and Up/Down
// move focus when it declines, Escape on an open list closes the list only,
// and every key is consumed.
func TestOptionsDialogKeyboardWalk(t *testing.T) {
	a := newTestApp()
	a.setScreen(tuikittest.NewScreen(100, 40))
	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	d.Draw(a.screen)
	type key struct {
		n string
		k tcell.Key
	}
	tab, backtab := key{"Tab", tcell.KeyTab}, key{"Backtab", tcell.KeyBacktab}
	up, down := key{"Up", tcell.KeyUp}, key{"Down", tcell.KeyDown}
	left, right := key{"Left", tcell.KeyLeft}, key{"Right", tcell.KeyRight}
	enter, esc, f5 := key{"Enter", tcell.KeyEnter}, key{"Esc", tcell.KeyEscape}, key{"F5", tcell.KeyF5}
	keys := []key{
		tab,                                                                            // from the default OK button to the first field
		tab, tab, tab, tab, tab, tab, tab, tab, tab, tab, tab, tab, tab, tab, tab, tab, // every stop, round to theme
		backtab, right, left, left, tab, backtab, // the row: Tab off resets OK
		up, up, down, down, f5, // Up/Down leave the row as Backtab/Tab; it swallows the rest
		backtab, up, up, down, // fields: Up/Down move focus
		tab, tab, tab, // round to the first dropdown
		enter, down, esc, // an open list takes Down; Escape closes it only
		down, up, // a closed dropdown declines Up/Down
	}
	var b strings.Builder
	b.WriteString(optionsFocusName(d))
	for _, k := range keys {
		ok := d.HandleKey(tcell.NewEventKey(k.k, "", tcell.ModNone))
		fmt.Fprintf(&b, " %s>%s(%v,%v)", k.n, optionsFocusName(d), ok, d.FocusedClipboardTarget() != nil)
		if k == enter && !d.Form.OverlayActive() {
			t.Fatalf("Enter on a dropdown left its list closed")
		}
	}
	if !d.Visible() {
		t.Fatalf("Escape on an open list closed the dialog")
	}
	const want = "button0 Tab>theme(true,false) Tab>tree(true,false) Tab>icons(true,false) Tab>sqlstyle(true,false) Tab>indent(true,true) " +
		"Tab>intellisense(true,false) Tab>unknown(true,false) Tab>destructive(true,false) Tab>folder(true,true) Tab>browse(true,false) Tab>cell(true,true) Tab>text(true,true) Tab>fetchrows(true,true) " +
		"Tab>neutralize(true,false) Tab>xecap(true,true) " +
		"Tab>button0(true,false) Tab>theme(true,false) Backtab>button0(true,false) Right>button1(true,false) " +
		"Left>button0(true,false) Left>button0(true,false) Tab>theme(true,false) Backtab>button0(true,false) " +
		"Up>xecap(true,true) Up>neutralize(true,false) Down>xecap(true,true) Down>button0(true,false) " +
		"F5>button0(true,false) Backtab>xecap(true,true) Up>neutralize(true,false) Up>fetchrows(true,true) " +
		"Down>neutralize(true,false) Tab>xecap(true,true) Tab>button0(true,false) Tab>theme(true,false) " +
		"Enter>theme(true,false) Down>theme(true,false) Esc>theme(true,false) Down>tree(true,false) " +
		"Up>theme(true,false)"
	if got := b.String(); got != want {
		t.Errorf("keyboard walk:\n got %s\nwant %s", got, want)
	}
}

func TestOptionsDialogShowFocusesOK(t *testing.T) {
	scratchConfigHome(t)
	saved := *theme.Active()
	t.Cleanup(func() {
		theme.SetPalette(saved)
		editor.SetDefaultIndentWidth(editor.DefaultIndentWidth)
	})
	for _, tc := range []struct {
		name     string
		keys     []tcell.Key
		disabled bool
	}{
		{"initial", nil, false},
		{"initial-disabled", nil, true},
		{"after-field", []tcell.Key{tcell.KeyTab}, false},
		{"after-cancel", []tcell.Key{tcell.KeyRight}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.cfg.MaxCellLength = 128
			a.cfg.IntelliSenseDisabled = tc.disabled
			a.cfg.MarkUnknownTables = tc.disabled
			d := withScreen(NewOptionsDialog(a), a.screen)
			d.Show()
			if len(tc.keys) > 0 {
				for _, key := range tc.keys {
					d.HandleKey(tcell.NewEventKey(key, "", tcell.ModNone))
				}
				d.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
				d.Show()
			}
			if got := optionsFocusName(d); got != "button0" {
				t.Fatalf("Show() focused %s, want OK", got)
			}
			d.fMaxCellLen.SetValue("512")
			d.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
			if d.Visible() {
				t.Error("Enter on the default OK button did not close the dialog")
			}
			if got := a.cfg.MaxCellLength; got != 512 {
				t.Errorf("Enter did not apply MaxCellLength: got %d, want 512", got)
			}
			if a.cfg.IntelliSenseDisabled != tc.disabled {
				t.Error("accepting the dialog changed the IntelliSense setting")
			}
			if a.cfg.MarkUnknownTables != tc.disabled {
				t.Error("accepting the dialog changed the unknown-tables setting")
			}
		})
	}
}

// A press focuses whatever it lands on, found through the focus slice: each
// input field, and the checkbox, which takes the press itself.
func TestOptionsDialogPressFocusesTheControlUnderIt(t *testing.T) {
	a := newTestApp()
	a.setScreen(tuikittest.NewScreen(100, 40))
	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	d.Draw(a.screen)

	press := func(x, y int) {
		d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
		d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	}
	for _, tc := range []struct {
		name string
		x, y int
	}{
		{"indent", d.fIndentWidth.InputX() + 1, d.fIndentWidth.Bounds().Y},
		{"text", d.fMaxTextLen.InputX() + 1, d.fMaxTextLen.Bounds().Y},
		{"intellisense", d.cbIntelliSense.Bounds().X + 1, d.cbIntelliSense.Bounds().Y},
		{"icons", d.ddIconStyle.Bounds().Right() - 3, d.ddIconStyle.Bounds().Y}, // the value box, not the label
		{"cell", d.fMaxCellLen.InputX() + 1, d.fMaxCellLen.Bounds().Y},
	} {
		press(tc.x, tc.y)
		if got := optionsFocusName(d); got != tc.name {
			t.Errorf("a press on %s focused %s", tc.name, got)
		}
	}
}

func TestOptionsDialogShortViewportKeepsFieldsReachable(t *testing.T) {
	a := newTestApp()
	s := tuikittest.NewScreen(100, 16)
	a.setScreen(s)
	d := withScreen(NewOptionsDialog(a), s)
	d.Show()
	d.Draw(s)
	if s.RowOf("Viewer holds (events):") >= 0 {
		t.Fatal("the last field is already visible; the fixture does not need scrolling")
	}

	key := func(k tcell.Key) {
		t.Helper()
		if !d.HandleKey(tcell.NewEventKey(k, "", tcell.ModNone)) {
			t.Fatalf("key %v was not consumed", k)
		}
		d.Draw(s)
	}
	key(tcell.KeyUp)
	y := s.RowOf("Viewer holds (events):")
	if y < d.InnerRect().Y || y >= d.ButtonRowY()-1 {
		t.Fatalf("last field at row %d is not visible above the buttons:\n%s", y, s.Snapshot())
	}
	if d.FocusedClipboardTarget() != d.fXECapacity {
		t.Fatal("the visible last field is not the clipboard target")
	}
	if !d.FocusClipboardTargetAt(d.fXECapacity.InputX()+1, y) {
		t.Fatal("the scrolled last field cannot be focused for the clipboard")
	}

	key(tcell.KeyTab)
	if d.FocusedClipboardTarget() != nil {
		t.Fatal("the button row exposes the previous field as its clipboard target")
	}
	key(tcell.KeyTab)
	if s.RowOf("Color theme:") < d.InnerRect().Y || optionsFocusName(d) != "theme" {
		t.Fatalf("wrapping from the buttons did not reveal the first field:\n%s", s.Snapshot())
	}

	key(tcell.KeyBacktab)
	key(tcell.KeyBacktab)
	d.Hide()
	d.Show()
	d.Draw(s)
	if optionsFocusName(d) != "button0" || s.RowOf("Appearance") < d.InnerRect().Y {
		t.Fatalf("reopening did not reset the form and focus OK:\n%s", s.Snapshot())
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
	// A pick as a key or a click makes it: the selection, then OnChange.
	pick := func(dd *widgets.DropDown, i int) {
		dd.SetSelected(i)
		dd.OnChange(i)
	}
	// Pick lines for Dark, then visit mc (its default, lines) and set it to [+].
	pick(d.ddTreeStyle, lines)
	if got := d.ddTreeStyle.Selected(); got != lines {
		t.Fatalf("picking lines selected %d", got)
	}
	pick(d.ddTheme, 1) // Light
	if got := d.ddTreeStyle.Selected(); got != plus {
		t.Fatalf("Light shows %d, want [+]", got)
	}
	pick(d.ddTheme, slices.Index(config.AllColorThemes(), config.ThemeMC))
	if got := d.ddTreeStyle.Selected(); got != lines {
		t.Fatalf("mc shows %d, want lines", got)
	}
	pick(d.ddTreeStyle, plus)
	pick(d.ddTheme, 0)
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

// The SQL style list drops over the input fields below it; a click on one of
// its items picks the item rather than focusing the field underneath.
func TestOptionsDialogOpenSQLStyleListTakesTheClick(t *testing.T) {
	s, err := tcell.NewTerminfoScreenFromTty(vt.NewMockTerm(vt.MockOptSize{X: 100, Y: 40}))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fini)
	a := newTestApp()
	a.setScreen(s)
	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	d.Draw(s)                                                        // positions the controls
	x, y := d.ddSQLStyle.Bounds().Right()-6, d.ddSQLStyle.Bounds().Y // the value box, not the label
	click := func(x, y int) {
		d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
		d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	}
	click(x, y)
	if !d.ddSQLStyle.OverlayActive() {
		t.Fatal("a click on the SQL style dropdown did not open it")
	}
	click(x+1, y+2) // the second item, over the IntelliSense checkbox row
	if d.ddSQLStyle.OverlayActive() || d.ddSQLStyle.Selected() != 1 || optionsFocusName(d) != "sqlstyle" {
		t.Errorf("after clicking item 2: open %v, selected %d, focus %s; want closed, 1, sqlstyle",
			d.ddSQLStyle.OverlayActive(), d.ddSQLStyle.Selected(), optionsFocusName(d))
	}
}

func TestOptionsDialogRightClickDoesNotFocusThroughOpenList(t *testing.T) {
	a := newTestApp()
	s := tuikittest.NewScreen(100, 40)
	a.setScreen(s)
	d := withScreen(NewOptionsDialog(a), s)
	d.Show()
	d.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	d.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	d.Draw(s)
	if !d.ddTheme.OverlayActive() {
		t.Fatal("the theme list did not open")
	}
	x, y := d.ddTheme.Bounds().Right()-3, d.ddTheme.Bounds().Y+1
	if d.FocusClipboardTargetAt(x, y) {
		t.Fatal("the open list exposed a covered clipboard target")
	}
	d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button2, tcell.ModNone))
	d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	if !d.ddTheme.OverlayActive() || optionsFocusName(d) != "theme" {
		t.Fatalf("right-click through the list: open=%v, focus=%s",
			d.ddTheme.OverlayActive(), optionsFocusName(d))
	}
}

func TestOptionsDialogReopenClearsBorrowedPressLatches(t *testing.T) {
	for _, control := range []string{"checkbox", "dropdown"} {
		t.Run(control, func(t *testing.T) {
			d := newOptionsForDrag(t)
			var x, y int
			if control == "checkbox" {
				x, y = d.cbIntelliSense.Bounds().X+1, d.cbIntelliSense.Bounds().Y
				d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
			} else {
				x, y = d.ddTheme.Bounds().Right()-3, d.ddTheme.Bounds().Y
				d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
				d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
				d.Draw(d.app.screen)
				if !d.ddTheme.OverlayActive() {
					t.Fatal("the theme list did not open")
				}
				d.HandleMouse(tcell.NewEventMouse(x, y+1, tcell.Button1, tcell.ModNone))
				if d.ddTheme.OverlayActive() {
					t.Fatal("the theme list did not close after picking an item")
				}
			}
			d.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
			if d.Visible() {
				t.Fatal("Escape did not dismiss Options mid-press")
			}
			d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
			d.Show()
			d.Draw(d.app.screen)
			d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
			before := d.cbIntelliSense.Checked()
			d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
			d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
			if control == "checkbox" && d.cbIntelliSense.Checked() == before {
				t.Fatal("the first fresh checkbox click after reopening was ignored")
			}
			if control == "dropdown" && !d.ddTheme.OverlayActive() {
				t.Fatal("the first fresh dropdown click after reopening was ignored")
			}
		})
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
