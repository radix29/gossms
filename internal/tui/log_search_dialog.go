package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/propsheet"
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
	*propsheet.FormDialog
	app *App

	fText1 *widgets.InputField
	fText2 *widgets.InputField
	fFrom  *widgets.InputField
	fTo    *widgets.InputField

	// onApply receives the search when Search or Clear is pressed. Cleared on
	// close so a dismissed showing cannot deliver into the next panel.
	onApply func(gosmo.LogSearch)
}

// NewLogSearchDialog builds the dialog.
func NewLogSearchDialog(app *App) *LogSearchDialog {
	d := &LogSearchDialog{app: app}
	d.fText1 = widgets.NewInputField("Contains:     ", logSearchFieldW, false)
	d.fText2 = widgets.NewInputField("And contains: ", logSearchFieldW, false)
	d.fFrom = widgets.NewInputField("From:         ", logSearchFieldW, false)
	d.fTo = widgets.NewInputField("To:           ", logSearchFieldW, false)
	form := propsheet.NewForm()
	for _, field := range d.inputFields() {
		form.Add(propsheet.NewFieldRow(field))
	}
	form.Add(
		propsheet.Note("Both texts must appear in the same entry."),
		propsheet.Note("Dates: YYYY-MM-DD or YYYY-MM-DD HH:MM:SS."),
	)
	d.FormDialog = propsheet.NewFormDialog("Search Log", logSearchDialogW, logSearchDialogH,
		form, []string{"Search", "Clear", "Cancel"})
	d.StatusLine = true
	d.OnButton, d.OnCancel = d.pressButton, d.dismiss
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
	d.Status, d.StatusError = "", false
	d.Show()
}

func (d *LogSearchDialog) inputFields() []*widgets.InputField {
	return []*widgets.InputField{d.fText1, d.fText2, d.fFrom, d.fTo}
}

func (d *LogSearchDialog) pressButton(i int) {
	switch d.Buttons[i] {
	case "Search":
		search, err := d.parse()
		if err != nil {
			d.Status, d.StatusError = err.Error(), true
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
