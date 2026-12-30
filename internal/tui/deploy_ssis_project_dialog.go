package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/loop"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// deploy_ssis_project_dialog.go is Deploy Project: a project deployment file on
// this machine, or a project already in the catalog, into one of its folders.

// ispacLimit is the largest project deployment file read. The server's own
// limit on a varbinary(max) is 2 GB; one near this is not a project.
const ispacLimit = 512 << 20

type ssisDeployPrefetch struct {
	folders  []string
	projects []*gosmo.SSISProject
}

// ssisDeployRead is a project read and ready to deploy.
type ssisDeployRead struct {
	source string // what it was read from, as sourceKey gives it
	data   []byte
	file   *gosmo.SSISProjectFile
}

// DeploySSISProjectDialog is the Deploy Project dialog.
type DeploySSISProjectDialog struct {
	newObjectDialog[ssisDeployPrefetch]

	at nodeData // the folder it was opened on

	// read is the project last read, nil until one is and while another is read.
	read *ssisDeployRead
	// sourceRead is that read. Another supersedes it; show and close abandon it.
	sourceRead latest
}

// NewDeploySSISProjectDialog creates the dialog and wires its callbacks.
func NewDeploySSISProjectDialog(app *App) *DeploySSISProjectDialog {
	d := &DeploySSISProjectDialog{}
	d.init(app, newObjectConfig[ssisDeployPrefetch]{
		title: "Deploy Project",
		noun:  "Project",
		verb:  "deployed",
		pages: []string{"General"},
		fetch: fetchSSISDeploy,
		build: d.buildPages,
		refresh: func(sc *db.ServerConn) {
			d.app.explorer.ReloadFolders(sc, func(n nodeData) bool { return n.Type == NodeSSISProjects })
		},
	})
	d.OnClose = func() {
		d.sourceRead.Abandon()
		d.read = nil // it may be large
		d.onClose()
	}
	return d
}

func fetchSSISDeploy(ctx context.Context, sc *db.ServerConn) (*ssisDeployPrefetch, error) {
	is := sc.Server.IntegrationServices()
	folders, err := is.Folders(ctx)
	if err != nil {
		return nil, err
	}
	projects, err := is.Projects(ctx)
	if err != nil {
		return nil, err
	}
	return &ssisDeployPrefetch{
		folders:  slicex.Map(folders, func(f *gosmo.SSISFolder) string { return f.Name }),
		projects: projects,
	}, nil
}

// showDeploySSISProjectDialog opens Deploy Project with at's folder as the
// destination.
func (a *App) showDeploySSISProjectDialog(sc *db.ServerConn, at nodeData) {
	if !a.requireConn(sc) {
		return
	}
	d := a.deploySSISProjectDialog()
	d.at, d.read = at, nil
	d.sourceRead.Abandon()
	d.show(sc)
}

// ssisIsProject reports whether p is the project name in folder. SSISDB's names
// are case-insensitive, whatever the server's: it comes from a backup.
func ssisIsProject(p *gosmo.SSISProject, folder, name string) bool {
	return strings.EqualFold(p.Name, name) && strings.EqualFold(p.Folder().Name, folder)
}

func ssisProjectPath(p *gosmo.SSISProject) string { return p.Folder().Name + "\\" + p.Name }

func (d *DeploySSISProjectDialog) buildPages(pf *ssisDeployPrefetch) {
	sc := d.sc
	source := propsheet.Radio("Deploy from", []string{"Project file (.ispac) on this machine", "Project in this catalog"}, 0)
	path := propsheet.Text("Project file", "", 50)
	project := propsheet.Select("Project", slicex.Map(pf.projects, ssisProjectPath), 0)
	project.SetFitItems(true)
	project.SetEnabled(false)
	hint := propsheet.Hint()
	headers := []string{"Object", "Name", "Note"}
	grid := controls.NewDataGrid()
	grid.SetData(headers, nil)
	about := propsheet.DynamicNote("")
	folder := propsheet.Select("Folder", pf.folders, max(0, slices.Index(pf.folders, d.at.SSISFolder)))
	folder.SetFitItems(true)
	name := propsheet.Static("Project name", "")
	meets := propsheet.DynamicNote("")

	fromCatalog := func() bool { return source.Selected() == 1 }
	// sourceKey is what the fields name, so that a read of something else is not
	// taken for it.
	sourceKey := func() string {
		if fromCatalog() {
			return "catalog:" + project.Value()
		}
		return "file:" + strings.TrimSpace(path.Value())
	}
	existing := func() *gosmo.SSISProject {
		if d.read == nil {
			return nil
		}
		for _, p := range pf.projects {
			if ssisIsProject(p, folder.Value(), d.read.file.Name) {
				return p
			}
		}
		return nil
	}
	review := func() {
		if d.read == nil {
			resetGrid(grid, headers, nil, 0)
			about.SetText("")
			name.SetValue("")
			meets.SetText("")
			return
		}
		resetGrid(grid, headers, ssisFileRows(d.read.file), 0)
		about.SetText(ssisFileAbout(d.read.file))
		name.SetValue(d.read.file.Name)
		if p := existing(); p != nil {
			meets.SetText("The folder has this project, deployed " + dashIfZero(p.LastDeployedTime) + ". It gets a new version and keeps the values and references set on the server.")
		} else {
			meets.SetText("The project is new in this folder.")
		}
	}

	readSource := func() {
		d.sourceRead.Abandon() // also when there is nothing to read instead
		d.read = nil
		d.created = false // another project is another deployment
		review()
		key := sourceKey()
		var from *gosmo.SSISProject
		file := strings.TrimSpace(path.Value())
		if fromCatalog() {
			if i := project.Selected(); i >= 0 && i < len(pf.projects) {
				from = pf.projects[i]
			} else {
				hint.SetError("The catalog has no project this login may see.")
				return
			}
		} else if file == "" {
			hint.SetError("Type or browse to a project file first.")
			return
		}
		hint.Set("Reading the project...")
		loop.RunLatest(d.app.runner(), &d.sourceRead, d.ctx, "reading a project to deploy",
			loop.LatestRunOptions{Timeout: serverWriteTimeout}, func(ctx context.Context) (*ssisDeployRead, error) {
				var data []byte
				var err error
				if from != nil {
					data, err = from.Export(ctx)
				} else {
					data, err = readLocalFile(file, "a project file", ispacLimit)
				}
				if err != nil {
					return nil, err
				}
				f, err := gosmo.ParseSSISProject(data)
				if err != nil {
					return nil, err
				}
				return &ssisDeployRead{source: key, data: data, file: f}, nil
			}, func(read *ssisDeployRead, err error) {
				if err != nil {
					hint.SetError(displayError(err).Error())
					return
				}
				d.read = read
				hint.Clear()
				review()
			})
	}
	browse := widgets.NewButton("Browse...", func() {
		ctx := d.ctx // this showing's
		d.app.chooseOpenFile("Deploy Project", strings.TrimSpace(path.Value()), func(p string) {
			source.SetSelected(0)
			path.SetEnabled(true)
			project.SetEnabled(false)
			path.SetValue(p)
			readSource()
		}, func() bool { return d.Visible() && d.ctx == ctx && !d.Applying() })
	})
	var read *ssisDeployRead
	var target string
	// Another project or folder is another deployment too, but going back to the
	// one last made is not.
	var done *ssisDeployRead
	var doneIn string
	d.afterCreate = func() { done, doneIn = read, target }
	again := func() {
		d.created = done != nil && done == d.read && done.source == sourceKey() && doneIn == folder.Value()
	}
	source.SetOnChange(func(int) {
		path.SetEnabled(!fromCatalog())
		project.SetEnabled(fromCatalog())
		again()
		if fromCatalog() && (d.read == nil || d.read.source != sourceKey()) {
			readSource() // the choice is made already, unlike a path's
		}
	})
	path.SetOnChange(func(string) { again() })
	project.SetOnChange(func(string) { readSource() })
	folder.SetOnChange(func(string) {
		again()
		review()
	})

	d.forms[0] = propsheet.NewForm(
		propsheet.Section("Source"),
		source, path, project,
		propsheet.Buttons(browse, widgets.NewButton("Read Project", readSource)),
		hint,
		propsheet.Section("Review"),
		about,
		propsheet.NewGridRow(grid, 8),
		propsheet.Section("Destination"),
		folder, name, meets,
	)
	d.objectName = func() string {
		if d.read == nil {
			return ""
		}
		return d.read.file.Name
	}
	d.preflight = func() error {
		switch {
		case len(pf.folders) == 0:
			return fmt.Errorf("the catalog has no folder: create one first")
		case d.read == nil || d.read.source != sourceKey():
			return fmt.Errorf("read the project first")
		case fromCatalog() && strings.EqualFold(project.Value(), folder.Value()+"\\"+d.read.file.Name):
			return fmt.Errorf("the project is in that folder already")
		}
		read, target = d.read, folder.Value()
		return nil
	}
	d.applyFns[0] = func(ctx context.Context) error {
		f := sc.Server.IntegrationServices().FolderRef(target)
		id, err := f.DeployProject(ctx, read.file.Name, read.data)
		return ssisOperationError(ctx, sc, id, err)
	}
}

// ssisOperationError is err with what the operation id logged as errors: the
// server's own message says only that it failed (Msg 27203).
func ssisOperationError(ctx context.Context, sc *db.ServerConn, id int64, err error) error {
	if err == nil || id == 0 || ctx.Err() != nil {
		return err
	}
	msgs, readErr := sc.Server.IntegrationServices().OperationRef(id).Messages(ctx, gosmo.SSISMessageError)
	if readErr != nil || len(msgs) == 0 {
		return err
	}
	return fmt.Errorf("%s (operation %d): %w", flattenLogText(msgs[0].Text), id, err)
}

func ssisFileRows(f *gosmo.SSISProjectFile) [][]string {
	var rows [][]string
	parameter := func(owner string, p gosmo.SSISProjectFileParameter) {
		note := ""
		if p.Required {
			note = "required"
		}
		if p.Sensitive {
			note = strings.TrimPrefix(note+", sensitive", ", ")
		}
		rows = append(rows, []string{"Parameter", owner + p.Name, note})
	}
	for _, k := range f.Packages {
		note := ""
		if k.EntryPoint {
			note = "entry point"
		}
		rows = append(rows, []string{"Package", k.Name, note})
	}
	for _, p := range f.Parameters {
		parameter("", p)
	}
	for _, k := range f.Packages {
		for _, p := range k.Parameters {
			if !strings.HasPrefix(p.Name, ssisConnectionPrefix) {
				parameter(k.Name+" ▸ ", p)
			}
		}
	}
	return rows
}

func ssisFileAbout(f *gosmo.SSISProjectFile) string {
	s := fmt.Sprintf("%s, version %s, packages: %d.", f.Name, orDefault(f.Version, "unknown"), len(f.Packages))
	if f.Description != "" {
		s += " " + flattenLogText(f.Description)
	}
	switch f.ProtectionLevel {
	case "EncryptSensitiveWithPassword", "EncryptAllWithPassword", "EncryptSensitiveWithUserKey", "EncryptAllWithUserKey":
		s += " Its protection level is " + f.ProtectionLevel + ": the catalog cannot read its sensitive values, which have to be set again after the deployment."
	}
	return s
}

// readLocalFile reads the file at path on this machine, refusing one over limit
// bytes as too large for what it should be.
func readLocalFile(path, what string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = fmt.Errorf("%s is over %d MB, too large for %s", path, limit>>20, what)
	}
	return data, err
}
