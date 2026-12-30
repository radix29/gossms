package tui

import (
	"context"
	"fmt"
	"slices"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
)

// explorer_ssis.go is Integration Services Catalogs: the SSISDB catalog, its
// folders, and the projects, packages and environments in them. Delete and
// Rename come from objectOps; the dialogs are in the ssis_*.go files.

// ssisRootLabel is the root folder's label.
const ssisRootLabel = "Integration Services Catalogs"

// ssisNode is a node of the catalog under parent, carrying on the folder, the
// project and the kind of sign-in.
func (l loaderCtx) ssisNode(parent nodeData, label string, t NodeType, name string) *explorerNode {
	n := l.node(label, t, "", name, "")
	n.data.SSISFolder, n.data.SSISProject = parent.SSISFolder, parent.SSISProject
	n.data.SSISSQLLogin = parent.SSISSQLLogin
	return n
}

// loadSSISCatalogsChildren lists the one catalog a server can have, or none.
func loadSSISCatalogsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	access, err := l.sc.Server.IntegrationServices().Access(l.ctx)
	if err != nil {
		return nil, err
	}
	if !access.Exists {
		return nil, nil
	}
	n := l.node(gosmo.SSISCatalogName, NodeSSISCatalog, "", gosmo.SSISCatalogName, "")
	n.data.SSISSQLLogin = access.SQLLogin
	return []*explorerNode{n}, nil
}

func loadSSISCatalogChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	is := l.sc.Server.IntegrationServices()
	access, err := is.Access(l.ctx)
	if err != nil {
		return nil, err
	}
	note := func(text string) []*explorerNode { return []*explorerNode{l.node(text, NodeError, "", "", "")} }
	switch {
	case !access.Exists:
		return note("(SSISDB no longer exists)"), nil
	case !access.Online:
		return note("(SSISDB is not online)"), nil
	case !access.Accessible:
		return note(accessDeniedLabel + "this login has no user in SSISDB."), nil
	}
	return listChildren(func() ([]*gosmo.SSISFolder, error) { return is.Folders(l.ctx) },
		func(f *gosmo.SSISFolder) *explorerNode {
			n := l.ssisNode(node.data, f.Name, NodeSSISFolder, f.Name)
			n.data.SSISFolder = f.Name
			n.data.CreateDate = f.CreatedTime
			return n
		})
}

func loadSSISFolderChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return []*explorerNode{
		l.ssisNode(node.data, "Projects", NodeSSISProjects, ""),
		l.ssisNode(node.data, "Environments", NodeSSISEnvironments, ""),
	}, nil
}

func loadSSISProjectsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return listChildren(func() ([]*gosmo.SSISProject, error) { return ssisFolderOf(l.sc, node.data).Projects(l.ctx) },
		func(p *gosmo.SSISProject) *explorerNode {
			n := l.ssisNode(node.data, p.Name, NodeSSISProject, p.Name)
			n.data.SSISProject = p.Name
			return n
		})
}

func loadSSISProjectChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return listChildren(func() ([]*gosmo.SSISPackage, error) { return ssisProjectOf(l.sc, node.data).Packages(l.ctx) },
		func(k *gosmo.SSISPackage) *explorerNode {
			return l.ssisNode(node.data, k.Name, NodeSSISPackage, k.Name)
		})
}

func loadSSISEnvironmentsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return listChildren(func() ([]*gosmo.SSISEnvironment, error) { return ssisFolderOf(l.sc, node.data).Environments(l.ctx) },
		func(e *gosmo.SSISEnvironment) *explorerNode {
			return l.ssisNode(node.data, e.Name, NodeSSISEnvironment, e.Name)
		})
}

// ssisFolderOf, ssisProjectOf and ssisEnvironmentOf are handles for what a node
// names, or is in.
func ssisFolderOf(sc *db.ServerConn, n nodeData) *gosmo.SSISFolder {
	return sc.Server.IntegrationServices().FolderRef(n.SSISFolder)
}

func ssisProjectOf(sc *db.ServerConn, n nodeData) *gosmo.SSISProject {
	return ssisFolderOf(sc, n).ProjectRef(n.SSISProject)
}

func ssisEnvironmentOf(sc *db.ServerConn, n nodeData) *gosmo.SSISEnvironment {
	return ssisFolderOf(sc, n).EnvironmentRef(n.Name)
}

// ssisContents matches the Projects or Environments folder of each of folders,
// for ReloadFolders.
func ssisContents(t NodeType, folders ...string) func(nodeData) bool {
	return func(d nodeData) bool { return d.Type == t && slices.Contains(folders, d.SSISFolder) }
}

// ssisLoginNote and ssisLoginRefusal say why a change to the catalog's contents
// is withheld from a session signed in with SQL Server authentication, a
// sysadmin's included (Msg 27123).
const (
	ssisLoginNote    = "needs a Windows login"
	ssisLoginRefusal = "The catalog refuses changes from a SQL Server login. Connect with Windows authentication to make them."
)

// ssisItem withholds a change to the catalog's contents, or an export (get_project is
// refused the same way), from a SQL Server login.
// The rest of the catalog's own rights, held per folder, project and
// environment, the server checks: ssis_admin is only one way to them.
func ssisItem(item controls.MenuItem, n nodeData) controls.MenuItem {
	if !n.SSISSQLLogin {
		return item
	}
	item.Enabled = func() bool { return false }
	item.Note = ssisLoginNote
	item.NoteWhen = func() bool { return true }
	return item
}

// ssisLoginRefuses reports whether Rename and Delete of n are among those
// changes. The catalog itself is not: it is dropped as a database.
func ssisLoginRefuses(n nodeData) bool { return n.SSISSQLLogin && n.Type != NodeSSISCatalog }

// ssisOpItem is ssisItem for the Rename and Delete every node type shares.
func ssisOpItem(item controls.MenuItem, n nodeData) controls.MenuItem {
	if !ssisLoginRefuses(n) {
		return item
	}
	return ssisItem(item, n)
}

func ssisCatalogsMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	create := gate.Item(controls.MenuItem{Label: "Create Catalog...", Action: func() { a.showCreateSSISCatalogDialog(sc) }},
		sc, "", gate.Sysadmin)
	create = gateAzure(create, sc)
	if slices.ContainsFunc(node.Children, func(c *explorerNode) bool { return c.data.Type == NodeSSISCatalog }) {
		// A server has one at most.
		create.Enabled = func() bool { return false }
		create.Note = "exists"
		create.NoteWhen = func() bool { return true }
	}
	return folderMenu(newQuery, refresh, create)
}

func ssisCatalogMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	n := node.data
	open := func(label string, v ssisOpsView) controls.MenuItem {
		return controls.MenuItem{Label: label, Action: func() { a.showSSISOperations(sc, v, 0) }}
	}
	return append(folderMenu(newQuery, refresh,
		ssisItem(controls.MenuItem{Label: "New Folder...", Action: func() { a.showNewSSISObjectDialog(sc, n, NodeSSISFolder) }}, n),
		open("Active Operations", ssisOpsView{kind: ssisOpsActive}),
		controls.MenuItem{Label: "Reports", Sub: []controls.MenuItem{
			{Label: "Dashboard", Action: func() { a.showObjectExplorerDetails() }},
			open("All Executions", ssisOpsView{kind: ssisOpsExecutions}),
			open("All Validations", ssisOpsView{kind: ssisOpsValidations}),
			open("All Operations", ssisOpsView{kind: ssisOpsAll}),
		}},
		controls.MenuItem{Label: "Back Up Master Key...", Action: func() { a.backUpSSISMasterKey(sc) }},
	), controls.MenuItem{Label: "Properties...", Action: func() { a.showSSISCatalogPropertiesFor(sc) }})
}

func ssisFolderMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	n := node.data
	return append(folderMenu(newQuery, refresh, deploySSISItem(a, sc, n), newSSISEnvironmentItem(a, sc, n)),
		controls.MenuItem{Label: "Properties...", Action: func() { a.showSSISFolderPropertiesFor(sc, n) }})
}

func deploySSISItem(a *App, sc *db.ServerConn, n nodeData) controls.MenuItem {
	return ssisItem(controls.MenuItem{Label: "Deploy Project...", Action: func() { a.showDeploySSISProjectDialog(sc, n) }}, n)
}

func newSSISEnvironmentItem(a *App, sc *db.ServerConn, n nodeData) controls.MenuItem {
	return ssisItem(controls.MenuItem{Label: "New Environment...", Action: func() { a.showNewSSISObjectDialog(sc, n, NodeSSISEnvironment) }}, n)
}

func ssisProjectsMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh, deploySSISItem(a, sc, node.data))
}

func ssisEnvironmentsMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh, newSSISEnvironmentItem(a, sc, node.data))
}

// ssisProjectMenuItems is a project's menu. Configure opens Properties on the
// parameters, which come up read-only where Configure would be refused.
func ssisProjectMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	n := node.data
	return append(folderMenu(newQuery, refresh,
		controls.MenuItem{Label: "Configure...", Action: func() { a.showSSISProjectPropertiesFor(sc, n, ssisPageParameters) }},
		ssisItem(controls.MenuItem{Label: "Validate...", Action: func() { a.showValidateSSISDialog(sc, n) }}, n),
		controls.MenuItem{Label: "Executions", Action: func() {
			a.showSSISOperations(sc, ssisOpsView{kind: ssisOpsExecutions, folder: n.SSISFolder, project: n.SSISProject}, 0)
		}},
		controls.MenuItem{Divider: true},
		ssisItem(controls.MenuItem{Label: "Versions...", Action: func() { a.showSSISVersions(sc, n) }}, n),
		ssisItem(controls.MenuItem{Label: "Export...", Action: func() { a.exportSSISProject(sc, n) }}, n),
		moveSSISItem(a, sc, node),
	), controls.MenuItem{Label: "Properties...", Action: func() { a.showSSISProjectPropertiesFor(sc, n, 0) }})
}

func ssisPackageMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	n := node.data
	return folderMenu(newQuery, refresh,
		ssisItem(controls.MenuItem{Label: "Execute...", Action: func() { a.showExecuteSSISDialog(sc, n, false) }}, n),
		controls.MenuItem{Label: "Create Job...", Action: func() { a.showExecuteSSISDialog(sc, n, true) }},
		ssisItem(controls.MenuItem{Label: "Validate...", Action: func() { a.showValidateSSISDialog(sc, n) }}, n),
		controls.MenuItem{Label: "Executions", Action: func() {
			a.showSSISOperations(sc, ssisOpsView{kind: ssisOpsExecutions, folder: n.SSISFolder, project: n.SSISProject, pkg: n.Name}, 0)
		}},
	)
}

func ssisEnvironmentMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	n := node.data
	return append(folderMenu(newQuery, refresh, moveSSISItem(a, sc, node)),
		controls.MenuItem{Label: "Properties...", Action: func() { a.showSSISEnvironmentPropertiesFor(sc, n) }})
}

func moveSSISItem(a *App, sc *db.ServerConn, node *explorerNode) controls.MenuItem {
	return ssisItem(controls.MenuItem{Label: "Move to Folder...", Action: func() { a.moveSSISObject(sc, node) }}, node.data)
}

// backUpSSISMasterKey opens Back Up Master Key on SSISDB, whose key is what a
// restore of it on another server needs.
func (a *App) backUpSSISMasterKey(sc *db.ServerConn) {
	a.showBackupMasterKeyDialog(sc, &explorerNode{data: nodeData{Type: NodeMasterKey, DBName: gosmo.SSISCatalogName, conn: sc}})
}

// These four are objectOps' entries for the catalog. A project has no rename: the
// catalog has no procedure for one.
func ssisCatalogOp() objectOp {
	return objectOp{
		noun: "Integration Services Catalog",
		warning: "Every folder, project, environment and execution record in it is deleted, with its startup procedure, " +
			"maintenance job and cleanup login. Sessions in SSISDB are disconnected.",
		typed: true,
		drop: func(ctx context.Context, sc *db.ServerConn, n nodeData) error {
			return sc.Server.IntegrationServices().CatalogRef().Drop(ctx)
		},
	}
}

func ssisFolderOp() objectOp {
	return objectOp{
		noun:    "Folder",
		warning: "The delete is refused while the folder holds a project or an environment.",
		drop: func(ctx context.Context, sc *db.ServerConn, n nodeData) error {
			return ssisFolderOf(sc, n).Drop(ctx)
		},
		rename: func(ctx context.Context, sc *db.ServerConn, n nodeData, newName string) error {
			return ssisFolderOf(sc, n).Rename(ctx, newName)
		},
	}
}

func ssisProjectOp() objectOp {
	return objectOp{
		noun:    "Project",
		warning: "Its packages, versions and settings go with it. Jobs that run its packages fail from then on.",
		drop: func(ctx context.Context, sc *db.ServerConn, n nodeData) error {
			return ssisProjectOf(sc, n).Drop(ctx)
		},
	}
}

func ssisEnvironmentOp() objectOp {
	return objectOp{
		noun:    "Environment",
		warning: "Projects that reference it keep the reference and fail with it.",
		drop: func(ctx context.Context, sc *db.ServerConn, n nodeData) error {
			return ssisEnvironmentOf(sc, n).Drop(ctx)
		},
		renameWarning: "Projects that reference the environment keep its old name and stop finding it. Continue?",
		rename: func(ctx context.Context, sc *db.ServerConn, n nodeData, newName string) error {
			return ssisEnvironmentOf(sc, n).Rename(ctx, newName)
		},
	}
}

// reloadAfterSSISCatalog reloads what a create or a drop of the catalog
// changes: itself, SSISDB, the cleanup login and the maintenance job.
func (a *App) reloadAfterSSISCatalog(sc *db.ServerConn) {
	a.detailBrowser.batchInvalidations(a, func() {
		a.explorer.ReloadFolders(sc, folderOf("", NodeSSISCatalogs, NodeDatabases, NodeLogins, NodeAgentUserJobs))
		a.staleAgentDetails(sc)
	})
}

// moveSSISObject moves a project or an environment to another folder, picked
// from a menu of them.
func (a *App) moveSSISObject(sc *db.ServerConn, node *explorerNode) {
	if !a.requireConn(sc) {
		return
	}
	n := node.data
	x, y, _ := a.explorer.SelectionAnchor()
	a.setStatus("Reading the catalog's folders...")
	a.safegoRepair("listing catalog folders", func() { a.setStatus("") }, func() {
		ctx, cancel := context.WithTimeout(sc.Server.Context(), childFetchTimeout)
		defer cancel()
		folders, err := sc.Server.IntegrationServices().Folders(ctx)
		a.postAndWake(func() {
			a.modals.Sync()
			if node.Retired() || a.modals.Top() != nil || a.contextMenu.OverlayActive() || a.menuBar.OverlayActive() {
				a.setStatus("")
				return
			}
			if err != nil {
				a.setStatus(fmt.Sprintf("Could not list folders: %v", err))
				return
			}
			var items []controls.MenuItem
			for _, f := range folders {
				if f.Name != n.SSISFolder {
					items = append(items, controls.MenuItem{Label: f.Name, Action: func() { a.confirmMoveSSISObject(sc, n, f.Name) }})
				}
			}
			if len(items) == 0 {
				a.setStatus(fmt.Sprintf("%s is the only folder: there is nowhere to move it", n.SSISFolder))
				return
			}
			a.setStatus("")
			a.contextMenu.Show(x, y+1, items)
			a.contextMenu.MarkContext()
		})
	})
}

func (a *App) confirmMoveSSISObject(sc *db.ServerConn, n nodeData, target string) {
	noun, folder := "project", NodeSSISProjects
	move := func(ctx context.Context) error { return ssisProjectOf(sc, n).MoveTo(ctx, target) }
	warning := "Jobs that run its packages name the old folder and fail until they are changed. References to environments beside it look in the new folder."
	if n.Type == NodeSSISEnvironment {
		noun, folder = "environment", NodeSSISEnvironments
		move = func(ctx context.Context) error { return ssisEnvironmentOf(sc, n).MoveTo(ctx, target) }
		warning = "Projects that reference it stop finding it."
	}
	a.confirmDialog().ShowConfirmDefaultNo("Move to Folder",
		fmt.Sprintf("Move %s %q to folder %q? %s", noun, n.Name, target, warning), func(ok bool) {
			if !ok {
				return
			}
			a.runWithProgress(progressJob{title: "Move to Folder", message: "Moving " + n.Name + "...", what: "moving a catalog object", sc: sc},
				func(ctx context.Context, _ progressReport) error { return move(ctx) },
				func(err error, cancelled bool) {
					switch {
					case cancelled:
						a.setStatus("Move cancelled")
					case err != nil:
						a.setStatus(fmt.Sprintf("Move failed: %v", withPermissionAdvice(err)))
					default:
						a.setStatus(fmt.Sprintf("%s moved to %s", n.Name, target))
					}
					a.explorer.ReloadFolders(sc, ssisContents(folder, n.SSISFolder, target))
				})
		})
}
