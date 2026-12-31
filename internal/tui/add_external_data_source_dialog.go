package tui

import (
	"errors"
	"fmt"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// The External Data Sources folder's two small create dialogs, laid out like
// ProfileDialog: Add External Data Source (a typed LOCATION, and on a server
// that takes one a database scoped credential) and, on Fabric DW, Add
// Lakehouse (add_lakehouse_dialog.go). edsDialog is what they share.

const edsDialogH = 14

var edsDialogButtons = []string{"OK", "Cancel"}

// noCredential is the Credential dropdown's first item: no CREDENTIAL clause.
const noCredential = "(none)"

func edsLabel(s string) string { return core.PadRight(s, profileLabelWidth) }

// edsDialog is a database line, a Name, the caller's rows, a note and a
// status line, with OK creating the data source.
type edsDialog struct {
	*propsheet.FormDialog
	app *App

	database *propsheet.NoteRow
	fName    *widgets.InputField
	rowName  *propsheet.FieldRow
	note     propsheet.Row
	status   *propsheet.HintRow

	sc   *db.ServerConn
	node *explorerNode
	// write is the CREATE in flight: Cancel stops it, and a result landing
	// after the dialog was shown again only reloads the folder.
	write    latest
	creating bool
	// closing stops what the embedding dialog loads for this showing.
	closing func()
}

func newEDSDialog(app *App, title, note string, accept func()) *edsDialog {
	d := &edsDialog{app: app, database: propsheet.DynamicNote(""), status: propsheet.Hint(),
		fName: widgets.NewInputField(edsLabel("Name"), profileValueWidth, false), note: propsheet.Note(note)}
	d.rowName = propsheet.NewFieldRow(d.fName)
	d.FormDialog = propsheet.NewFormDialog(title, profileDialogW, edsDialogH, propsheet.NewForm(), edsDialogButtons)
	d.OnButton = func(btn int) {
		if btn == 0 {
			accept()
			return
		}
		d.close()
	}
	d.OnCancel = d.close
	return d
}

// close is Cancel and Esc: it stops a CREATE in flight — whose result still
// lands, reloading the folder should it have committed — and the showing's
// loads.
func (d *edsDialog) close() {
	d.write.Cancel()
	if d.closing != nil {
		d.closing()
	}
	d.Hide()
}

// open shows the dialog on node's database with fields between Name and the
// note.
func (d *edsDialog) open(sc *db.ServerConn, node *explorerNode, fields ...*propsheet.FieldRow) {
	d.write.Abandon()
	d.sc, d.node, d.creating = sc, node, false
	d.database.SetText("Database: " + node.data.DBName)
	d.fName.SetValue("")
	d.status.Clear()
	rows := []propsheet.Row{d.database, propsheet.Note(""), d.rowName}
	for _, f := range fields {
		rows = append(rows, f)
	}
	d.Form.Reset()
	d.Form.SetRows(append(rows, propsheet.Note(""), d.note, d.status)...)
	d.Show()
}

// name is the trimmed Name, or "" after saying it is required.
func (d *edsDialog) name() string {
	name := strings.TrimSpace(d.fName.Value())
	if name == "" {
		d.status.SetError("Name is required.")
	}
	return name
}

// create sends req's CREATE; a failure stays open with the reason, and a
// success closes the dialog, reloads the folder and reports done.
func (d *edsDialog) create(req gosmo.CreateExternalDataSourceRequest, done string) {
	sc, node := d.sc, d.node
	ctx, token := d.write.Begin(sc.Server.Context())
	d.creating = true
	d.status.Set(fmt.Sprintf("Creating %s...", req.Name))
	d.app.safegoRepair("creating an external data source", func() {
		if d.write.Done(token) {
			d.creating = false
			d.status.SetError("Creating the external data source failed.")
		}
	}, func() {
		_, err := sc.Server.DatabaseRef(node.data.DBName).CreateExternalDataSource(ctx, req)
		d.app.postAndWake(func() { d.created(token, sc, node, done, err) })
	})
}

// created lands a CREATE: on the showing that asked, a failure stays open
// with the reason; a success, even one cancelled or superseded too late to
// stop, reloads the folder.
func (d *edsDialog) created(token int, sc *db.ServerConn, node *explorerNode, done string, err error) {
	if d.write.Done(token) {
		d.creating = false
		if err != nil {
			d.status.SetError(err.Error())
			return
		}
		d.Hide()
	}
	if err != nil {
		return
	}
	d.app.detailBrowser.batchInvalidations(d.app, func() {
		d.app.explorer.ReloadFolders(sc, sameNodeAs(node))
	})
	d.app.setStatus(done)
}

// AddExternalDataSourceDialog creates an external data source at a typed
// URL. Off Fabric DW, which takes no CREDENTIAL, it also offers the
// database's scoped credentials.
type AddExternalDataSourceDialog struct {
	*edsDialog
	fLocation     *widgets.InputField
	rowLocation   *propsheet.FieldRow
	ddCredential  *widgets.DropDown
	rowCredential *propsheet.FieldRow
	load          latest
}

// NewAddExternalDataSourceDialog creates the dialog.
func NewAddExternalDataSourceDialog(app *App) *AddExternalDataSourceDialog {
	d := &AddExternalDataSourceDialog{}
	d.edsDialog = newEDSDialog(app, "Add External Data Source", "LOCATION as the server takes it: abfss://, https://, s3://...", d.accept)
	d.closing = d.load.Abandon
	d.fLocation = widgets.NewInputField(edsLabel("URL"), profileValueWidth, false)
	d.rowLocation = propsheet.NewFieldRow(d.fLocation)
	d.ddCredential = widgets.NewDropDown(edsLabel("Credential"), nil, profileValueWidth)
	d.rowCredential = propsheet.NewFieldRow(d.ddCredential)
	return d
}

// showAddExternalDataSourceDialog is the External Data Sources folder's entry
// point.
func (a *App) showAddExternalDataSourceDialog(sc *db.ServerConn, node *explorerNode) {
	if !a.requireConn(sc) {
		return
	}
	a.addExternalDataSourceDialog().show(sc, node)
}

func (d *AddExternalDataSourceDialog) show(sc *db.ServerConn, node *explorerNode) {
	d.load.Abandon()
	d.fLocation.SetValue("")
	if sc.IsFabricDW() {
		d.open(sc, node, d.rowLocation)
		return
	}
	d.ddCredential.SetItems([]string{"Loading..."})
	d.ddCredential.SetEnabled(false)
	d.open(sc, node, d.rowLocation, d.rowCredential)
	ctx, token := d.load.BeginTimeout(sc.Server.Context(), completionInventoryTimeout)
	d.app.safegoRepair("listing database scoped credentials", func() {
		if d.load.Done(token) {
			d.credentials(nil, errors.New("the listing failed"))
		}
	}, func() {
		creds, err := sc.Server.DatabaseRef(node.data.DBName).DatabaseScopedCredentials(ctx)
		d.app.postAndWake(func() {
			if d.load.Done(token) {
				d.credentials(creds, err)
			}
		})
	})
}

// credentials fills the dropdown; a list that could not be read leaves
// (none), which needs no credential, and says why.
func (d *AddExternalDataSourceDialog) credentials(creds []*gosmo.DatabaseScopedCredential, err error) {
	items := []string{noCredential}
	for _, c := range creds {
		items = append(items, c.Name)
	}
	d.ddCredential.SetItems(items)
	d.ddCredential.SetEnabled(true)
	switch {
	case err != nil:
		d.status.SetError("The database scoped credentials could not be listed: " + err.Error())
	case len(creds) == 0:
		d.status.Set("No credential visible: listing and binding one needs CONTROL on the database.")
	}
}

// implicitDataSourceType is the TYPE a location needs where the server takes
// one, the dialog having no TYPE field: on SQL Server, Managed Instance and
// Azure SQL Database an https:// URL is Blob Storage for BULK INSERT and
// OPENROWSET, which without TYPE the server reads as a PolyBase GENERIC
// source and, lacking PolyBase, refuses (46530). Connector prefixes (abs://,
// s3://, sqlserver://...) take none, and Synapse and Fabric DW, which read an
// https:// location as is, refuse BLOB_STORAGE.
func implicitDataSourceType(edition gosmo.EngineEdition, location string) string {
	if edition == gosmo.EngineAzureSynapse || edition == gosmo.EngineAzureSynapseSrvls {
		return ""
	}
	if len(location) >= 8 && strings.EqualFold(location[:8], "https://") {
		return "BLOB_STORAGE"
	}
	return ""
}

func (d *AddExternalDataSourceDialog) accept() {
	if d.creating {
		return
	}
	name := d.name()
	if name == "" {
		return
	}
	req := gosmo.CreateExternalDataSourceRequest{Name: name, Location: strings.TrimSpace(d.fLocation.Value())}
	if req.Location == "" {
		d.status.SetError("URL is required.")
		return
	}
	if !d.sc.IsFabricDW() {
		if !d.ddCredential.Enabled() {
			d.status.SetError("The credentials are still loading.")
			return
		}
		// By position: (none) is always first, and a credential may bear its name.
		if d.ddCredential.Selected() > 0 {
			req.Credential = d.ddCredential.Value()
		}
	}
	req.Type = implicitDataSourceType(d.sc.Server.Info().EngineEdition, req.Location)
	d.create(req, fmt.Sprintf("External data source %q created at %s", name, req.Location))
}
