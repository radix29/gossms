package tui

import (
	"fmt"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// Add Lakehouse (a Fabric DW's External Data Sources folder) creates an
// external data source at a Lakehouse's OneLake root — the root the query
// editor's LOCATION IntelliSense inserts (completion_lakehouse.go), from the
// same cached list. An edsDialog (add_external_data_source_dialog.go).

// AddLakehouseDialog is the Add Lakehouse dialog.
type AddLakehouseDialog struct {
	*edsDialog
	ddLakehouse  *widgets.DropDown
	rowLakehouse *propsheet.FieldRow
	lakehouses   []fabricLakehouse
	// autoName is the Lakehouse name last filled into an empty Name, which a
	// later pick may replace; anything typed stays.
	autoName string
}

// NewAddLakehouseDialog creates the dialog.
func NewAddLakehouseDialog(app *App) *AddLakehouseDialog {
	d := &AddLakehouseDialog{}
	d.edsDialog = newEDSDialog(app, "Add Lakehouse", "Creates an external data source at its OneLake root.", d.accept)
	d.ddLakehouse = widgets.NewDropDown(edsLabel("Lakehouse"), nil, profileValueWidth)
	d.ddLakehouse.OnChange = d.nameFromLakehouse
	d.rowLakehouse = propsheet.NewFieldRow(d.ddLakehouse)
	return d
}

// showAddLakehouseDialog is the External Data Sources folder's entry point.
func (a *App) showAddLakehouseDialog(sc *db.ServerConn, node *explorerNode) {
	if !a.requireConn(sc) {
		return
	}
	a.addLakehouseDialog().show(sc, node)
}

// show opens the dialog on node's database and lists the workspace's
// Lakehouses into the dropdown, from the LOCATION IntelliSense's cached list.
func (d *AddLakehouseDialog) show(sc *db.ServerConn, node *explorerNode) {
	d.autoName = ""
	d.open(sc, node, d.rowLakehouse)
	d.fill()
}

// fill lists sc's cached Lakehouses, starting their load if there is none;
// lakehousesSettled finishes a load this waits on.
func (d *AddLakehouseDialog) fill() {
	d.lakehouses = nil
	if !d.sc.IsOpen() {
		d.settled(nil)
		return
	}
	dir := d.app.ensureLakehouses(d.sc)
	if !dir.loading {
		d.settled(dir)
		return
	}
	d.ddLakehouse.SetItems([]string{"Loading..."})
	d.ddLakehouse.SetSelected(0)
	d.ddLakehouse.SetEnabled(false)
	d.status.Clear()
}

// settled shows a finished list; nil is a load that died without one.
func (d *AddLakehouseDialog) settled(dir *lakehouseDirectory) {
	d.ddLakehouse.SetItems(nil)
	switch {
	case dir == nil:
		d.status.SetError("The workspace's Lakehouses could not be listed.")
	case dir.err != nil:
		d.status.SetError("The workspace's Lakehouses could not be listed: " + dir.err.Error())
	case len(dir.list) == 0:
		d.status.SetError("The workspace has no Lakehouse.")
	default:
		d.lakehouses = dir.list
		names := make([]string, len(dir.list))
		for i, lh := range dir.list {
			names[i] = lh.Name
		}
		d.ddLakehouse.SetItems(names)
		d.ddLakehouse.SetSelected(0)
		d.ddLakehouse.SetEnabled(true)
		d.status.Clear()
		d.nameFromLakehouse(0)
	}
}

// nameFromLakehouse names the data source after Lakehouse i while Name is
// empty or still the name filled last.
func (d *AddLakehouseDialog) nameFromLakehouse(i int) {
	if i < 0 || i >= len(d.lakehouses) {
		return
	}
	if v := d.fName.Value(); v != "" && v != d.autoName {
		return
	}
	d.autoName = d.lakehouses[i].Name
	d.fName.SetValue(d.autoName)
}

// accept validates, then creates the data source.
func (d *AddLakehouseDialog) accept() {
	if d.creating {
		return
	}
	name := d.name()
	if name == "" {
		return
	}
	i := d.ddLakehouse.Selected()
	if i < 0 || i >= len(d.lakehouses) {
		d.status.SetError("Choose a Lakehouse.")
		return
	}
	lh := d.lakehouses[i]
	d.create(gosmo.CreateExternalDataSourceRequest{Name: name, Location: lh.Root},
		fmt.Sprintf("External data source %q created on Lakehouse %s", name, lh.Name))
}
