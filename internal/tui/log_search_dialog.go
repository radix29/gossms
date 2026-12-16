package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/widgets"
)

// log_search_dialog.go is the Log File Viewer's server-side search (SSMS's
// "Filter..."). It edits the four arguments xp_readerrorlog takes (two
// substrings and a date range) and hands them back for the next read.
//
// This is not the panel's Filter box: that narrows what was already read,
// instantly, with no round trip. A search here changes what the *server*
// returns, which a log too large to read in one go needs.

const (
	logSearchDialogW = 62
	logSearchDialogH = 14
	// logSearchFieldW leaves room for a full "YYYY-MM-DD HH:MM:SS" and then
	// some, inside logSearchDialogW.
	logSearchFieldW = 38
)

// LogSearchDialog edits one gosmo.LogSearch.
type LogSearchDialog struct {
	dialogs.ModalDialog
	app *App

	fText1 *widgets.InputField
	fText2 *widgets.InputField
	fFrom  *widgets.InputField
	fTo    *widgets.InputField

	// onApply receives the search when Search or Clear is pressed. Cleared on
	// close so a dismissed showing cannot deliver into the next panel.
	onApply func(gosmo.LogSearch)

	form           *propsheet.Form
	buttonsFocused bool
	btnFocus       int
	gesture        core.Gesture[focusable]

	status    string
	statusErr bool
	statusY   int
}

// NewLogSearchDialog builds the dialog.
func NewLogSearchDialog(app *App) *LogSearchDialog {
	d := &LogSearchDialog{app: app}
	d.InitModal("Search Log", logSearchDialogW, logSearchDialogH)
	d.fText1 = widgets.NewInputField("Contains:     ", logSearchFieldW, false)
	d.fText2 = widgets.NewInputField("And contains: ", logSearchFieldW, false)
	d.fFrom = widgets.NewInputField("From:         ", logSearchFieldW, false)
	d.fTo = widgets.NewInputField("To:           ", logSearchFieldW, false)
	d.form = propsheet.NewForm()
	for _, field := range d.inputFields() {
		d.form.Add(propsheet.NewFieldRow(field))
	}
	d.form.Add(
		propsheet.Note("Both texts must appear in the same entry."),
		propsheet.Note("Dates: YYYY-MM-DD or YYYY-MM-DD HH:MM:SS."),
	)
	return d
}

// ShowLogSearch opens the dialog seeded with the search currently in force,
// not a blank form.
func (d *LogSearchDialog) ShowLogSearch(current gosmo.LogSearch, onApply func(gosmo.LogSearch)) {
	d.onApply = onApply
	d.fText1.SetValue(current.Text1)
	d.fText2.SetValue(current.Text2)
	d.fFrom.SetValue(formatLogSearchTime(current.From))
	d.fTo.SetValue(formatLogSearchTime(current.To))
	d.status, d.statusErr = "", false
	d.form.Focus(false)
	release := tcell.NewEventMouse(-1, -1, tcell.ButtonNone, tcell.ModNone)
	for _, row := range d.form.Rows() {
		if field, ok := row.(*propsheet.FieldRow); ok {
			field.HandleMouse(release)
		}
	}
	d.form = propsheet.NewForm(d.form.Rows()...)
	d.gesture.Release()
	d.buttonsFocused, d.btnFocus = false, 0
	d.form.Focus(true)
	d.Show()
	d.layout()
}

func (d *LogSearchDialog) buttons() []string { return []string{"Search", "Clear", "Cancel"} }

func (d *LogSearchDialog) inputFields() []*widgets.InputField {
	return []*widgets.InputField{d.fText1, d.fText2, d.fFrom, d.fTo}
}

// Draw renders the dialog.
func (d *LogSearchDialog) Draw(s tcell.Screen) {
	if !d.Visible() {
		return
	}
	d.DrawBase(s)
	d.layout()

	hint := theme.StyleDialogDim()
	inner := d.InnerRect()

	d.form.Draw(s)

	st := hint
	if d.statusErr {
		st = theme.StyleDialogWarning()
	}
	core.DrawTextClipped(s, inner.X+1, d.statusY, inner.W-2, st, d.status)

	d.DrawSeparator(s)
	active := -1
	if d.buttonsFocused {
		active = d.btnFocus
	}
	d.DrawButtons(s, d.buttons(), active)
	d.form.DrawOverlay(s)
}

func (d *LogSearchDialog) layout() {
	inner := d.InnerRect()
	d.statusY = d.ButtonRowY() - 3
	d.form.SetBounds(inner.X+1, inner.Y+1, max(0, inner.W-2), max(0, d.statusY-inner.Y-1))
}

// HandleKey leaves row navigation to Form and wraps through the button row.
func (d *LogSearchDialog) HandleKey(ev *tcell.EventKey) bool {
	if !d.Visible() {
		return false
	}
	if d.buttonsFocused {
		return dialogs.ButtonRowKey(ev, &d.btnFocus, len(d.buttons()), nil,
			func() { d.pressButton(d.btnFocus) }, d.dismiss, func(dir int) {
				if dir > 0 {
					d.form.FocusFirst()
				} else {
					d.form.FocusLast()
				}
				d.buttonsFocused, d.btnFocus = false, 0
				d.form.Focus(true)
			})
	}
	return dialogs.FieldRingKey(ev, d.form, func() { d.pressButton(0) }, d.dismiss, func(int) {
		d.form.Focus(false)
		d.buttonsFocused = true
	})
}

// HandleMouse keeps form gestures away from the dialog's button row.
func (d *LogSearchDialog) HandleMouse(ev *tcell.EventMouse) bool {
	if !d.Visible() {
		return false
	}
	d.TrackPress(ev)
	if ev.Buttons() == tcell.ButtonNone {
		d.gesture.Release()
		d.form.HandleMouse(ev)
		return true
	}
	if d.gesture.Route(ev, func(ev *tcell.EventMouse, owner focusable) {
		if owner == d.form {
			d.form.HandleMouse(ev)
		}
	}) {
		return true
	}
	if ev.Buttons() != tcell.Button1 && ev.Buttons() != tcell.WheelUp && ev.Buttons() != tcell.WheelDown {
		return true
	}
	if d.ConsumeOutsideClick(ev) {
		d.gesture.Arm(ev, nil)
		return true
	}
	if i := d.ButtonClicked(ev, d.buttons()); i >= 0 {
		d.form.Focus(false)
		d.buttonsFocused, d.btnFocus = true, i
		d.pressButton(i)
		return true
	}
	x, y := ev.Position()
	if !d.form.Bounds().Contains(x, y) {
		d.gesture.Arm(ev, nil)
		return true
	}
	d.gesture.Arm(ev, d.form)
	if ev.Buttons() == tcell.Button1 {
		d.buttonsFocused = false
		d.form.Focus(true)
	}
	if !d.form.HandleMouse(ev) {
		d.gesture.Cancel()
	}
	return true
}

func (d *LogSearchDialog) pressButton(i int) {
	switch d.buttons()[i] {
	case "Search":
		search, err := d.parse()
		if err != nil {
			d.status, d.statusErr = err.Error(), true
			return
		}
		d.deliver(search)
	case "Clear":
		// Clears the fields too: the dialog is seeded from what is in force, so
		// leaving them filled would re-apply the cleared search on the next Enter.
		for _, f := range d.inputFields() {
			f.SetValue("")
		}
		d.deliver(gosmo.LogSearch{})
	case "Cancel":
		d.dismiss()
	}
}

// deliver hands the search to the panel and closes. onApply is read and
// cleared first, as ConfirmDialog.finish does: it starts a read that can
// itself report back into the UI.
func (d *LogSearchDialog) deliver(search gosmo.LogSearch) {
	onApply := d.onApply
	d.dismiss()
	if onApply != nil {
		onApply(search)
	}
}

func (d *LogSearchDialog) dismiss() {
	d.onApply = nil
	d.Hide()
}

// parse turns the four fields into a LogSearch, rejecting an unparseable date
// rather than sending it to the server.
func (d *LogSearchDialog) parse() (gosmo.LogSearch, error) {
	// Capitalized on purpose: the dialog draws err.Error() verbatim as its status
	// line, so the leading word is the field's label. Nothing wraps them.
	from, err := parseLogSearchTime(d.fFrom.Value())
	if err != nil {
		//lint:ignore ST1005 the capital is the "From" field's label
		return gosmo.LogSearch{}, fmt.Errorf("From: %w", err)
	}
	to, err := parseLogSearchTime(d.fTo.Value())
	if err != nil {
		//lint:ignore ST1005 the capital is the "To" field's label
		return gosmo.LogSearch{}, fmt.Errorf("To: %w", err)
	}
	if !from.IsZero() && !to.IsZero() && to.Before(from) {
		//lint:ignore ST1005 both capitals are field labels
		return gosmo.LogSearch{}, errors.New("To is before From")
	}
	return gosmo.LogSearch{
		Text1: strings.TrimSpace(d.fText1.Value()),
		Text2: strings.TrimSpace(d.fText2.Value()),
		From:  from,
		To:    to,
	}, nil
}

// logSearchTimeLayouts are what a date bound may be typed as. A bare date is
// midnight, which is what "From 2026-08-20" means.
var logSearchTimeLayouts = []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"}

// parseLogSearchTime parses one bound; an empty field is no bound at all.
func parseLogSearchTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	for _, layout := range logSearchTimeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("expected YYYY-MM-DD or YYYY-MM-DD HH:MM:SS")
}

// formatLogSearchTime renders a bound back into its field, and "" for none.
func formatLogSearchTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(logSearchTimeLayouts[0])
}

// FocusClipboardTargetAt implements core.ClipboardFocuser: a right-click on a
// search field focuses it.
func (d *LogSearchDialog) FocusClipboardTargetAt(x, y int) bool {
	if !d.form.FocusCopyableAt(x, y) {
		return false
	}
	d.buttonsFocused = false
	d.form.Focus(true)
	return true
}

// FocusedClipboardTarget implements core.ClipboardHost — every field here is
// text the user pastes into.
func (d *LogSearchDialog) FocusedClipboardTarget() core.ClipboardTarget {
	return d.form.FocusedClipboardTarget()
}
