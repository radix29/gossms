package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/propsheet"
)

// ssis_object_dialogs.go is the small dialogs on the catalog's contents: New
// Folder, New Environment, and a project's Versions and Export.

// NewSSISObjectDialog is New Folder and New Environment, which differ in where
// the object goes.
type NewSSISObjectDialog struct {
	newObjectDialog[struct{}]

	parent nodeData
	typ    NodeType // NodeSSISFolder or NodeSSISEnvironment
}

// NewNewSSISObjectDialog creates the dialog and wires its callbacks.
func NewNewSSISObjectDialog(app *App) *NewSSISObjectDialog {
	d := &NewSSISObjectDialog{}
	d.init(app, newObjectConfig[struct{}]{
		title: "New Folder",
		noun:  "Folder",
		pages: []string{"General"},
		fetch: func(context.Context, *db.ServerConn) (*struct{}, error) { return &struct{}{}, nil },
		build: func(*struct{}) { d.buildPages() },
		refresh: func(sc *db.ServerConn) {
			if d.typ == NodeSSISFolder {
				d.app.explorer.ReloadFolders(sc, folderOf("", NodeSSISCatalog))
				return
			}
			d.app.explorer.ReloadFolders(sc, ssisContents(NodeSSISEnvironments, d.parent.SSISFolder))
		},
	})
	return d
}

// showNewSSISObjectDialog opens New Folder, or New Environment in parent's
// folder.
func (a *App) showNewSSISObjectDialog(sc *db.ServerConn, parent nodeData, typ NodeType) {
	if !a.requireConn(sc) {
		return
	}
	d := a.newSSISObjectDialog()
	d.parent, d.typ = parent, typ
	d.noun = "Folder"
	where := "Catalog: " + gosmo.SSISCatalogName
	if typ == NodeSSISEnvironment {
		d.noun = "Environment"
		where = "Folder: " + parent.SSISFolder
	}
	d.SetTitle("New " + d.noun)
	d.show(sc)
	d.SetHeader("Instance: "+sc.Opts.Server, where)
}

func (d *NewSSISObjectDialog) buildPages() {
	sc := d.sc
	name := propsheet.Text("Name", "", 50)
	desc := propsheet.Text("Description", "", 50)
	rows := []propsheet.Row{propsheet.Section(d.noun), name, desc}
	if d.typ == NodeSSISEnvironment {
		rows = append(rows, propsheet.Note("Its variables are added in the environment's Properties."))
	}
	d.forms[0] = propsheet.NewForm(rows...)
	d.objectName = func() string { return strings.TrimSpace(name.Value()) }
	d.preflight = func() error {
		if d.objectName() == "" {
			return fmt.Errorf("a name is required")
		}
		return nil
	}
	folder, typ := d.parent, d.typ
	d.applyFns[0] = func(ctx context.Context) error {
		var err error
		if typ == NodeSSISEnvironment {
			_, err = ssisFolderOf(sc, folder).CreateEnvironment(ctx,
				gosmo.CreateSSISEnvironmentRequest{Name: d.objectName(), Description: desc.Value()})
		} else {
			_, err = sc.Server.IntegrationServices().CreateFolder(ctx,
				gosmo.CreateSSISFolderRequest{Name: d.objectName(), Description: desc.Value()})
		}
		return err
	}
}

// SSISVersionsDialog lists the versions of a project the catalog still has, and
// makes an older one current.
type SSISVersionsDialog struct {
	*dialogs.ListDialog
	app      *App
	sc       *db.ServerConn
	project  nodeData
	versions []gosmo.SSISProjectVersion
}

// NewSSISVersionsDialog creates the dialog.
func NewSSISVersionsDialog(app *App) *SSISVersionsDialog {
	d := &SSISVersionsDialog{app: app}
	d.ListDialog = dialogs.NewListDialog(dialogs.ListDialogSpec{
		Title: "Project Versions", W: 100, H: 18,
		Buttons:  []string{"Restore", "Close"},
		Empty:    "(no versions)",
		Count:    func() int { return len(d.versions) },
		Item:     func(i int) string { return ssisVersionText(d.versions[i]) },
		OnButton: func(_, sel int) bool { return d.restore(sel) },
	})
	return d
}

func ssisVersionText(v gosmo.SSISProjectVersion) string {
	s := fmt.Sprintf("%6d  deployed %s by %s", v.LSN, dashIfZero(v.CreatedTime), v.CreatedBy)
	if v.Current {
		s += "  (current)"
	}
	if !v.RestoredTime.IsZero() {
		s += fmt.Sprintf("  restored %s by %s", dashIfZero(v.RestoredTime), v.RestoredBy)
	}
	return s
}

// showSSISVersions reads the versions first and then opens the dialog on them.
func (a *App) showSSISVersions(sc *db.ServerConn, n nodeData) {
	if !a.requireConn(sc) {
		return
	}
	var versions []gosmo.SSISProjectVersion
	a.runWithProgress(progressJob{title: "Project Versions", message: "Reading the versions...", what: "reading project versions", sc: sc, timeout: childFetchTimeout},
		func(ctx context.Context, _ progressReport) (err error) {
			versions, err = ssisProjectOf(sc, n).Versions(ctx)
			return err
		},
		func(err error, cancelled bool) {
			if err != nil {
				if !cancelled {
					a.setStatus(fmt.Sprintf("Could not read the versions: %v", withPermissionAdvice(err)))
				}
				return
			}
			d := a.ssisVersionsDialog()
			d.sc, d.project, d.versions = sc, n, versions
			d.Show()
		})
}

// restore asks, and then restores the version on row sel. The dialog closes
// once there is something to ask.
func (d *SSISVersionsDialog) restore(sel int) bool {
	if sel < 0 || sel >= len(d.versions) {
		return false
	}
	a, sc, n, v := d.app, d.sc, d.project, d.versions[sel]
	if v.Current {
		a.setStatus("That version is the current one already")
		return false
	}
	a.confirmDialog().ShowConfirmDefaultNo("Restore Project Version",
		fmt.Sprintf("Make the version of %q deployed %s current? Parameters set on the server keep their values.", n.SSISProject, dashIfZero(v.CreatedTime)),
		func(ok bool) {
			if !ok {
				return
			}
			a.runWithProgress(progressJob{title: "Restore Project Version", message: "Restoring the version...", what: "restoring a project version", sc: sc},
				func(ctx context.Context, _ progressReport) error {
					return ssisProjectOf(sc, n).RestoreVersion(ctx, v.LSN)
				},
				func(err error, cancelled bool) {
					switch {
					case cancelled:
						a.setStatus("Restore cancelled")
					case err != nil:
						a.setStatus(fmt.Sprintf("Restore failed: %v", withPermissionAdvice(err)))
					default:
						a.setStatus(fmt.Sprintf("Project %q is at version %d", n.SSISProject, v.LSN))
					}
					a.reloadSSISProject(sc, n)
				})
		})
	return true
}

// reloadSSISProject reloads a project's folder and its packages, which another
// deployment may have changed.
func (a *App) reloadSSISProject(sc *db.ServerConn, n nodeData) {
	a.explorer.ReloadFolders(sc, ssisContents(NodeSSISProjects, n.SSISFolder))
}

// exportSSISProject writes a project's deployment file to this machine, read
// before the file is asked for.
func (a *App) exportSSISProject(sc *db.ServerConn, n nodeData) {
	if !a.requireConn(sc) {
		return
	}
	var data []byte
	a.runWithProgress(progressJob{title: "Export Project", message: "Reading project " + n.SSISProject + "...", what: "exporting a project", sc: sc},
		func(ctx context.Context, _ progressReport) (err error) {
			data, err = ssisProjectOf(sc, n).Export(ctx)
			return err
		},
		func(err error, cancelled bool) {
			switch {
			case cancelled:
				a.setStatus("Export cancelled")
			case err != nil:
				a.setStatus(fmt.Sprintf("Export failed: %v", withPermissionAdvice(err)))
			default:
				a.chooseSaveFile("Export Project", core.SafeFileName(n.SSISProject)+".ispac", func(path string) {
					a.writeExport(fmt.Sprintf("Project %q", n.SSISProject), path, data)
				}, nil)
			}
		})
}

// ssisReferenceText is an environment reference as the pickers and grids name
// it: a relative one follows its project.
func ssisReferenceText(folder, environment string) string {
	if folder == "" {
		return environment + " (in the project's folder)"
	}
	return folder + "\\" + environment
}

// ssisReferenceNames is ssisReferenceText of each.
func ssisReferenceNames(refs []*gosmo.SSISEnvironmentReference) []string {
	return slicex.Map(refs, func(r *gosmo.SSISEnvironmentReference) string { return ssisReferenceText(r.Folder, r.Environment) })
}
