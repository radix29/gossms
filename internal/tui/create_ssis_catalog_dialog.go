package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// create_ssis_catalog_dialog.go is Create Catalog, on Integration Services
// Catalogs. gosmo does the work, a step at a time; the dialog says beforehand
// what is missing, what will be done and what it changes outside SSISDB.

// CreateSSISCatalogDialog is the Create Catalog dialog.
type CreateSSISCatalogDialog struct {
	newObjectDialog[gosmo.SSISSetup]
}

// NewCreateSSISCatalogDialog creates the dialog and wires its callbacks.
func NewCreateSSISCatalogDialog(app *App) *CreateSSISCatalogDialog {
	d := &CreateSSISCatalogDialog{}
	d.init(app, newObjectConfig[gosmo.SSISSetup]{
		title: "Create Catalog",
		noun:  "Catalog",
		pages: []string{"General"},
		fetch: func(ctx context.Context, sc *db.ServerConn) (*gosmo.SSISSetup, error) {
			setup, err := sc.Server.IntegrationServices().Setup(ctx)
			return &setup, err
		},
		build:   d.buildPages,
		refresh: func(sc *db.ServerConn) { d.app.reloadAfterSSISCatalog(sc) },
	})
	return d
}

func (a *App) showCreateSSISCatalogDialog(sc *db.ServerConn) {
	if a.requireConn(sc) {
		a.createSSISCatalogDialog().show(sc)
	}
}

// ssisSetupRefusal is why no catalog can be created on the server, whatever the
// dialog is given, or "".
func ssisSetupRefusal(s *gosmo.SSISSetup) string {
	switch {
	case s.CatalogExists:
		return "a database named SSISDB already exists on this server"
	case !s.Sysadmin:
		return "creating a catalog needs membership in sysadmin"
	case s.InstallPath == "" || !s.BackupFileFound:
		return "Integration Services is not installed on the server for this version: add it with SQL Server setup"
	}
	return ""
}

func (d *CreateSSISCatalogDialog) buildPages(setup *gosmo.SSISSetup) {
	sc := d.sc
	backup := "found: " + setup.BackupFile
	if !setup.BackupFileFound {
		backup = cmp.Or(setup.BackupFile, "Integration Services") + " not found on the server"
	}
	clr, agent := "on", "running"
	if !setup.CLREnabled {
		clr = "off"
	}
	if !setup.AgentRunning {
		agent = "not running, or not visible to this login"
	}

	enableCLR := propsheet.Check("Enable CLR integration", setup.CLREnabled)
	enableCLR.SetReadOnly(setup.CLREnabled)
	startup := propsheet.Check("Clean up at server startup", true)
	pass := propsheet.Password("Password", 40)
	confirm := propsheet.Password("Confirm password", 40)
	steps := propsheet.DynamicNote("")

	request := func() gosmo.CreateSSISCatalogRequest {
		return gosmo.CreateSSISCatalogRequest{
			Password:     pass.Value(),
			EnableCLR:    enableCLR.Checked() && !setup.CLREnabled,
			RunAtStartup: startup.Checked(),
		}
	}
	list := func(bool) {
		steps.SetText(ssisStepsText(gosmo.SSISCreateSteps(request())))
	}
	enableCLR.SetOnChange(list)
	startup.SetOnChange(list)
	list(false)

	rows := []propsheet.Row{
		propsheet.Section("Server"),
		propsheet.Static("Catalog backup", backup),
		propsheet.Static("CLR integration", clr),
		propsheet.Static("SQL Server Agent", agent),
	}
	refusal := ssisSetupRefusal(setup)
	if refusal != "" {
		rows = append(rows, propsheet.Note("The catalog cannot be created: "+refusal+"."))
	}
	if !setup.AgentRunning {
		rows = append(rows, propsheet.Note("The maintenance job that removes old operations and versions runs only while Agent does."))
	}
	rows = append(rows,
		propsheet.Section("Catalog SSISDB"),
		enableCLR,
		propsheet.Note("The catalog's procedures are CLR code. This turns 'clr enabled' on for the whole server, and stays on if the catalog is deleted."),
		startup,
		propsheet.Note("Runs a procedure whenever SQL Server starts, which ends the executions a restart cut off."),
		propsheet.Section("Master key password"),
		pass, confirm,
		propsheet.Note("It protects the sensitive values in the catalog. Keep it: SSISDB cannot be restored on another server without it or a backup of the key, and nothing recovers it."),
		propsheet.Section("What this does"),
		steps,
	)
	d.forms[0] = propsheet.NewForm(rows...)

	d.objectName = func() string { return gosmo.SSISCatalogName }
	var req gosmo.CreateSSISCatalogRequest
	d.preflight = func() error {
		switch {
		case refusal != "":
			return errors.New(refusal)
		case !enableCLR.Checked():
			return fmt.Errorf("the catalog needs CLR integration: tick Enable CLR integration")
		case pass.Value() == "":
			return fmt.Errorf("a password for the master key is required")
		case pass.Value() != confirm.Value():
			return fmt.Errorf("passwords do not match")
		}
		req = request()
		return nil
	}
	d.applyFns[0] = func(ctx context.Context) error {
		req := req
		if !gosmo.Scripting(ctx) {
			req.Progress = func(s gosmo.SSISCreateStep) {
				d.post(func() {
					if d.Applying() {
						d.SetApplyingLabel(s.String() + "...")
					}
				})
			}
		}
		_, err := sc.Server.IntegrationServices().CreateCatalog(ctx, req)
		return err
	}
	d.afterCreate = func() { d.app.offerSSISMasterKeyBackup(sc) }
}

// ssisStepsText is the summary: the steps, in order.
func ssisStepsText(steps []gosmo.SSISCreateStep) string {
	return strings.Join(slicex.Map(steps, gosmo.SSISCreateStep.String), "; ") + "."
}

// offerSSISMasterKeyBackup asks, once a catalog exists, for the one thing that
// brings it back on another server.
func (a *App) offerSSISMasterKeyBackup(sc *db.ServerConn) {
	a.confirmDialog().ShowConfirm("Catalog Created",
		"SSISDB was created. Back up its master key now? A restore of SSISDB on another server needs that backup, or the password.",
		func(ok bool) {
			if ok {
				a.backUpSSISMasterKey(sc)
			}
		})
}
