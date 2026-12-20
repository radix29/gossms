package tui

import (
	"strings"

	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// Profile dialog geometry. The labels are padded to profileLabelWidth so the
// two value boxes line up.
const (
	profileDialogW    = 64
	profileDialogH    = 14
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
// (docs/ui-rules.md § Dialogs).
type ProfileDialog struct {
	*propsheet.FormDialog

	connection  *propsheet.NoteRow
	fName       *widgets.InputField
	ddAllow     *widgets.DropDown
	allowChoice *widgets.DropDownBinding[config.AllowClass]

	status *propsheet.HintRow

	// onAccept applies the name and class; an error keeps the dialog open
	// with it shown (a duplicate name, a failed check).
	onAccept func(name string, allow config.AllowClass) error
}

// NewProfileDialog creates the dialog.
func NewProfileDialog() *ProfileDialog {
	d := &ProfileDialog{}
	d.connection = propsheet.DynamicNote("")
	d.status = propsheet.Hint()
	label := func(s string) string { return core.PadRight(s, profileLabelWidth) }
	d.fName = widgets.NewInputField(label("Profile Name"), profileValueWidth, false)
	d.fName.OnChange = func(string) { d.status.Clear() }
	d.ddAllow = widgets.NewDropDown(label("Allowed Operations"), nil, profileValueWidth)
	d.allowChoice = widgets.BindDropDown(d.ddAllow, config.AllAllowClasses(), config.AllowClassLabel)
	form := propsheet.NewForm(
		d.connection,
		propsheet.Note(""),
		propsheet.NewFieldRow(d.fName),
		propsheet.NewFieldRow(d.ddAllow),
		propsheet.Note(""),
		propsheet.Note("The command line uses it: gossms profile test <name>"),
		propsheet.Note("An empty name makes it a plain recent connection."),
		d.status,
	)
	d.FormDialog = propsheet.NewFormDialog("Connection Profile", profileDialogW, profileDialogH, form, profileButtons)
	d.OnButton = d.doButton
	return d
}

// ShowProfile opens the dialog on conn, pre-filled with its current name and
// ceiling (Admin for an unnamed one, the config default). onAccept runs on OK.
func (d *ProfileDialog) ShowProfile(conn config.Connection, onAccept func(string, config.AllowClass) error) {
	d.connection.SetText(conn.GeneratedName())
	d.onAccept = onAccept
	d.status.Clear()
	d.fName.SetValue(conn.Profile)
	d.fName.SelectAll()
	d.ddAllow.SetSelected(0)
	d.allowChoice.Select(conn.Ceiling())
	d.Show()
}

func (d *ProfileDialog) allow() config.AllowClass {
	allow, _ := d.allowChoice.Selected()
	return allow
}

// accept validates and applies. A refusal stays open with the reason.
func (d *ProfileDialog) accept() {
	name := strings.TrimSpace(d.fName.Value())
	if err := config.ValidateProfileName(name); err != nil {
		d.status.SetError(err.Error())
		return
	}
	if d.onAccept != nil {
		if err := d.onAccept(name, d.allow()); err != nil {
			d.status.SetError(err.Error())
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
