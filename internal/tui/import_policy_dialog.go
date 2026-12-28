package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/loop"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// import_policy_dialog.go is Import Policy (Policy Management ▸ Policies), built
// on newObjectDialog. A file is read and validated whole, and compared with the
// server, before anything can be imported: the grid says what each object in it
// meets there. Replacing something is asked for when the import runs. gosmo
// imports in one transaction. How it differs from SSMS's dialog is in
// docs/policy-management.md.

// policyFileLimit is far above any policy: what is larger is another file.
const policyFileLimit = 16 << 20

// policyImportStates are the Policy state choices; importing nothing enabled
// is the default.
var policyImportStates = []struct {
	label string
	state gosmo.PolicyImportState
}{
	{"Disabled", gosmo.PolicyImportDisable},
	{"As in the file", gosmo.PolicyImportPreserve},
	{"Enabled", gosmo.PolicyImportEnable},
}

// policyImportRead is a file read and compared with the server.
type policyImportRead struct {
	path string
	*gosmo.PolicyImportPlan
	// others are the policies, besides the one replaced, that use a condition
	// the file would change, by the condition's name.
	others map[string][]string
}

// ImportPolicyDialog is the Import Policy dialog.
type ImportPolicyDialog struct {
	newObjectDialog[struct{}]

	// read is the file last read, nil until one is, and while another is read.
	read *policyImportRead
	// fileRead is that read. Another supersedes it; show and close abandon it.
	fileRead latest
}

// NewImportPolicyDialog creates the dialog and wires its callbacks.
func NewImportPolicyDialog(app *App) *ImportPolicyDialog {
	d := &ImportPolicyDialog{}
	d.init(app, newObjectConfig[struct{}]{
		title: "Import Policy",
		noun:  "Policy",
		verb:  "imported",
		pages: []string{"General"},
		fetch: func(context.Context, *db.ServerConn) (*struct{}, error) { return &struct{}{}, nil },
		build: func(*struct{}) { d.buildPages() },
		refresh: func(sc *db.ServerConn) {
			d.app.explorer.ReloadFolders(sc, folderOf("", NodePolicies, NodePolicyConditions, NodeAgentSchedules))
			d.app.stalePolicyDetails(sc, nodeData{Type: NodePolicyCondition})
		},
	})
	d.OnApply = func() { d.confirmReplace(func() { d.runApply(false) }) }
	d.OnOK = func() { d.confirmReplace(func() { d.runApply(true) }) }
	d.OnClose = func() {
		d.fileRead.Abandon()
		d.onClose()
	}
	return d
}

func (d *ImportPolicyDialog) show(sc *db.ServerConn) {
	d.read = nil
	d.fileRead.Abandon()
	d.newObjectDialog.show(sc)
}

func (d *ImportPolicyDialog) buildPages() {
	sc := d.sc
	pathRow := propsheet.Text("Policy file", "", 48)
	hint := propsheet.Hint()
	labels := make([]string, len(policyImportStates))
	for i, s := range policyImportStates {
		labels[i] = s.label
	}
	stateRow := propsheet.Select("Policy state", labels, 0)

	headers := []string{"Object", "Name", "On this server"}
	grid := controls.NewDataGrid()
	grid.SetData(headers, nil)
	about := propsheet.DynamicNote("")

	readFile := func() {
		d.read = nil
		d.created = false // another file is another import
		resetGrid(grid, headers, nil, 0)
		about.SetText("")
		path := strings.TrimSpace(pathRow.Value())
		if path == "" {
			d.fileRead.Abandon()
			hint.SetError("Type or browse to a policy file first.")
			return
		}
		hint.Set("Reading the file...")
		loop.RunLatest(d.app.runner(), &d.fileRead, d.ctx, "reading a policy file",
			loop.LatestRunOptions{Timeout: propFetchTimeout}, func(ctx context.Context) (*policyImportRead, error) {
				return readPolicyImport(ctx, sc, path)
			}, func(read *policyImportRead, err error) {
				if err != nil {
					hint.SetError(displayError(err).Error())
					return
				}
				d.read = read
				hint.Set("")
				resetGrid(grid, headers, read.rows(), 0)
				about.SetText(read.about())
			})
	}
	browse := widgets.NewButton("Browse...", func() {
		ctx := d.ctx // this showing's
		d.app.chooseOpenFile("Import Policy", strings.TrimSpace(pathRow.Value()), func(path string) {
			pathRow.SetValue(path)
			readFile()
		}, func() bool { return d.Visible() && d.ctx == ctx && !d.Applying() })
	})

	d.forms[0] = propsheet.NewForm(
		propsheet.Section("File"),
		pathRow,
		propsheet.Buttons(browse, widgets.NewButton("Read File", readFile)),
		hint,
		propsheet.Note("An XML file from SSMS's or goSSMS's Export Policy, on this machine."),
		propsheet.Section("Contents"),
		propsheet.NewGridRow(grid, 10),
		about,
		propsheet.Section("Import"),
		stateRow,
		propsheet.Note("A policy evaluated on demand is never enabled. One that prevents changes does so, server-wide, as soon as it is enabled."),
	)

	var file *gosmo.PolicyFile
	var opts gosmo.PolicyImportOptions
	d.objectName = func() string {
		if d.read == nil {
			return ""
		}
		return d.read.File.Policy.Name
	}
	d.preflight = func() error {
		if d.read == nil || d.read.path != strings.TrimSpace(pathRow.Value()) {
			return fmt.Errorf("read the policy file first")
		}
		if name := d.read.system(); name != "" {
			return fmt.Errorf("the file would change %s, which SQL Server installed", name)
		}
		file = d.read.File
		opts = gosmo.PolicyImportOptions{Replace: d.read.replaces(), State: policyImportStates[stateRow.Selected()].state}
		return nil
	}
	d.applyFns[0] = func(ctx context.Context) error {
		_, err := sc.Server.Policies().ImportPolicy(ctx, file, opts)
		return err
	}
}

// confirmReplace asks before an import that changes what the server has. A
// request preflight refuses goes on, to be refused there.
func (d *ImportPolicyDialog) confirmReplace(proceed func()) {
	if d.created || d.preflight == nil || d.preflight() != nil || !d.read.replaces() {
		proceed()
		return
	}
	d.app.confirmDialog().ShowConfirm("Replace Existing Objects", d.read.question(), func(ok bool) {
		if ok {
			proceed()
		}
	})
}

// readPolicyImport reads and validates the file at path and compares it with
// the server.
func readPolicyImport(ctx context.Context, sc *db.ServerConn, path string) (*policyImportRead, error) {
	data, err := readPolicyFile(path)
	if err != nil {
		return nil, err
	}
	f, err := gosmo.ParsePolicyFile(data)
	if err != nil {
		return nil, err
	}
	plan, err := sc.Server.Policies().PlanImport(ctx, f)
	if err != nil {
		return nil, err
	}
	read := &policyImportRead{path: path, PolicyImportPlan: plan, others: map[string][]string{}}
	for _, c := range plan.Conditions {
		if !c.Differs() {
			continue
		}
		users, err := c.Existing.DependentPolicies(ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range users {
			if plan.Policy == nil || p.ID != plan.Policy.ID {
				read.others[c.Request.Name] = append(read.others[c.Request.Name], p.Name)
			}
		}
	}
	return read, nil
}

func readPolicyFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, policyFileLimit+1))
	if err == nil && len(data) > policyFileLimit {
		err = fmt.Errorf("%s is over %d MB, too large for a policy file", path, policyFileLimit>>20)
	}
	return data, err
}

// replaces reports whether the import would change something on the server.
func (r *policyImportRead) replaces() bool {
	return r.Policy != nil || slices.ContainsFunc(r.Conditions, gosmo.PolicyImportCondition.Differs)
}

// system names a system object the import would change, "" for none. The server
// would let it; goSSMS protects them as SSMS does.
func (r *policyImportRead) system() string {
	if r.Policy != nil && r.Policy.IsSystem {
		return fmt.Sprintf("the policy %q", r.Policy.Name)
	}
	for _, c := range r.Conditions {
		if c.Differs() && c.Existing.IsSystem {
			return fmt.Sprintf("the condition %q", c.Existing.Name)
		}
	}
	return ""
}

// rows are the grid's: each object in the file and what it meets.
func (r *policyImportRead) rows() [][]string {
	meets := "New"
	if r.Policy != nil {
		meets = "Exists: will be replaced"
	}
	rows := [][]string{{"Policy", r.File.Policy.Name, meets}}
	for _, c := range r.Conditions {
		meets := "New"
		switch others := r.others[c.Request.Name]; {
		case c.Differs() && len(others) > 0:
			meets = fmt.Sprintf("Differs: will be replaced, also for %s", strings.Join(others, ", "))
		case c.Differs():
			meets = "Differs: will be replaced"
		case c.Same:
			meets = "The same: used as it is"
		}
		rows = append(rows, []string{"Condition", c.Request.Name, meets})
	}
	if name := r.File.Policy.Category; name != "" {
		meets := "Exists"
		if r.NewCategory {
			meets = "New: mandated for every database"
		}
		rows = append(rows, []string{"Category", name, meets})
	}
	if r.ScheduleUID != "" {
		name, meets := r.ScheduleUID, "Exists"
		if s := r.File.Schedule; s != nil && s.Name != "" {
			name = s.Name
		}
		switch {
		case r.NewSchedule && r.ScheduleUID != r.File.Policy.ScheduleUID:
			meets = "Runs at other times: will be added as another"
		case r.NewSchedule:
			meets = "New"
		}
		rows = append(rows, []string{"Schedule", name, meets})
	}
	return rows
}

// about is a line on the policy itself.
func (r *policyImportRead) about() string {
	p := r.File.Policy
	state := "disabled"
	if p.IsEnabled {
		state = "enabled"
	}
	return fmt.Sprintf("Facet %s, evaluation %q, %s in the file.", policyFacetName(p.Facet), p.EvaluationMode, state)
}

// question is confirmReplace's.
func (r *policyImportRead) question() string {
	var parts []string
	if r.Policy != nil {
		parts = append(parts, fmt.Sprintf("Policy %q already exists.", r.Policy.Name))
	}
	for _, c := range r.Conditions {
		if !c.Differs() {
			continue
		}
		s := fmt.Sprintf("Condition %q already exists and differs", c.Existing.Name)
		if others := r.others[c.Request.Name]; len(others) > 0 {
			s += ". Replacing it also changes " + strings.Join(others, ", ")
		}
		parts = append(parts, s+".")
	}
	return strings.Join(parts, " ") + " Replace with what the file has?"
}

// importPolicyItem is Import Policy, on the Policies folder.
func importPolicyItem(a *App, sc *db.ServerConn) controls.MenuItem {
	return gate.Item(controls.MenuItem{Label: "Import Policy...", Action: func() { a.showImportPolicyDialog(sc) }},
		sc, "", gate.PolicyWriteRights()...)
}
