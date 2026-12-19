package tui

import (
	"slices"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/widgets"
)

// Profile dialog geometry. The labels are padded to profileLabelWidth so the
// two value boxes line up.
const (
	profileDialogW    = 64
	profileDialogH    = 15
	profileLabelWidth = 19
	profileValueWidth = 36
)

var profileButtons = []string{"OK", "Cancel"}

// ProfileDialog names a saved connection for the command line (`gossms profile
// test <name>`) and sets the highest operation class the command line may run
// through it — the Connect dialog's Profile... button, on the History row
// selected. An empty name turns the entry back into a plain recent connection.
//
// The focus ring is the name, then the dropdown, then the button row
// (docs/ui-rules.md § Dialogs); propsheet.FormDialog owns it, and its default
// button is OK, so Enter from the name field accepts.
type ProfileDialog struct {
	*propsheet.FormDialog

	conn    string // the connection's generated name, shown at the top
	header  *styledLinesRow
	fName   *widgets.InputField
	ddAllow *widgets.DropDown

	// onAccept applies the name and class; an error keeps the dialog open
	// with it shown (a duplicate name, a failed check).
	onAccept func(name string, allow config.AllowClass) error
}

// NewProfileDialog creates the dialog.
func NewProfileDialog() *ProfileDialog {
	d := &ProfileDialog{header: &styledLinesRow{}}
	label := func(s string) string { return core.PadRight(s, profileLabelWidth) }
	d.fName = widgets.NewInputField(label("Profile Name"), profileValueWidth, false)
	classes := config.AllAllowClasses()
	items := make([]string, len(classes))
	for i, c := range classes {
		items[i] = config.AllowClassLabel(c)
	}
	d.ddAllow = widgets.NewDropDown(label("Allowed Operations"), items, profileValueWidth)
	form := propsheet.NewForm(
		d.header,
		propsheet.NewFieldRow(d.fName),
		propsheet.NewFieldRow(d.ddAllow),
		&styledLinesRow{lines: [][]textSpan{nil}},
		propsheet.Note("The command line uses it: gossms profile test <name>"),
		propsheet.Note("An empty name makes it a plain recent connection."),
	)
	d.FormDialog = propsheet.NewFormDialog("Connection Profile", profileDialogW, profileDialogH, form, profileButtons)
	d.StatusLine = true
	d.OnButton = d.doButton
	return d
}

// ShowProfile opens the dialog on conn, pre-filled with its current name and
// ceiling (Admin for an unnamed one, the config default). onAccept runs on OK.
func (d *ProfileDialog) ShowProfile(conn config.Connection, onAccept func(string, config.AllowClass) error) {
	d.conn = conn.GeneratedName()
	d.header.lines = [][]textSpan{
		{{style: func() tcell.Style { return theme.StyleDialog().Bold(true) }, text: d.conn}},
		nil,
	}
	d.onAccept = onAccept
	d.setStatus("")
	d.fName.SetValue(conn.Profile)
	d.ddAllow.SetSelected(max(slices.Index(config.AllAllowClasses(), conn.Ceiling()), 0))
	d.Show()
	d.fName.SelectAll()
}

func (d *ProfileDialog) setStatus(msg string) { d.Status, d.StatusError = msg, msg != "" }

func (d *ProfileDialog) allow() config.AllowClass {
	return config.AllAllowClasses()[d.ddAllow.Selected()]
}

// accept validates and applies. A refusal stays open with the reason.
func (d *ProfileDialog) accept() {
	name := strings.TrimSpace(d.fName.Value())
	if err := config.ValidateProfileName(name); err != nil {
		d.setStatus(err.Error())
		return
	}
	if d.onAccept != nil {
		if err := d.onAccept(name, d.allow()); err != nil {
			d.setStatus(err.Error())
			return
		}
	}
	d.Hide()
}

func (d *ProfileDialog) doButton(btn int) {
	if btn == 0 {
		d.accept()
		return
	}
	d.Hide()
}

// HandleKey is the FormDialog's: the focused widget gets every key first, so
// an open dropdown takes Escape and the arrows, and a closed one opens on
// Enter; Enter anywhere else is OK. Editing the name clears a refusal shown
// from the last OK.
func (d *ProfileDialog) HandleKey(ev *tcell.EventKey) bool {
	name := d.fName.Value()
	handled := d.FormDialog.HandleKey(ev)
	if d.fName.Value() != name {
		d.setStatus("")
	}
	return handled
}
