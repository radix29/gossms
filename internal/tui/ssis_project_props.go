package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// ssis_project_props.go is Project Properties of the Integration Services
// catalog, which Configure opens at the parameters: SSMS has the two as separate
// dialogs.

// ssisPageParameters is the Parameters page's index in ssisProjectPropPages.
const ssisPageParameters = 1

func ssisProjectPropPages(sc *db.ServerConn, n nodeData) []propPage {
	p := func() *gosmo.SSISProject { return ssisProjectOf(sc, n) }
	modify := ssisRefusal(sc, ssisNeeds(ssisRightsOf(p), ssisMayModify, "Modify"))
	parameters := pageSSISParameters(p, "Parameters", false)
	parameters.refusal = modify
	connections := pageSSISParameters(p, "Connection Managers", true)
	connections.refusal = modify
	references := pageSSISReferences(sc, p, n)
	references.refusal = modify
	permissions := pageSSISPermissions(sc, gosmo.SSISObjectProject, p)
	permissions.refusal = ssisRefusal(sc, ssisNeeds(ssisRightsOf(p), ssisMayManagePermissions, "Manage Permissions"))
	return []propPage{pageSSISProjectGeneral(sc, n), parameters, connections, references, permissions}
}

// showSSISProjectPropertiesFor opens Project Properties at page.
func (a *App) showSSISProjectPropertiesFor(sc *db.ServerConn, n nodeData, page int) {
	d := a.propDialog()
	if d.showWith(sc, "", "Project Properties", "Project: "+n.SSISProject, "Server: "+sc.Opts.Server,
		func() []propPage { return ssisProjectPropPages(sc, n) }, nil) {
		d.SelectPage(page)
	}
}

func pageSSISProjectGeneral(sc *db.ServerConn, n nodeData) propPage {
	return propPage{
		title: "General",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			p, err := ssisFolderOf(sc, n).ProjectByName(ctx, n.SSISProject)
			if err != nil {
				return nil, nil, err
			}
			return propsheet.NewForm(
				propsheet.Section("Project"),
				propsheet.Static("Name", p.Name),
				propsheet.Static("Folder", n.SSISFolder),
				propsheet.Static("Project ID", strconv.FormatInt(p.ProjectID, 10)),
				propsheet.Static("Description", flattenLogText(p.Description)),
				propsheet.Section("Deployment"),
				propsheet.Static("Version", strconv.FormatInt(p.VersionLSN, 10)),
				propsheet.Static("Created", dashIfZero(p.CreatedTime)),
				propsheet.Static("Last deployed", dashIfZero(p.LastDeployedTime)),
				propsheet.Static("Deployed by", p.DeployedBy),
				propsheet.Section("Validation"),
				propsheet.Static("Last validation", p.Validation.String()),
				propsheet.Static("Last validated", dashIfZero(p.LastValidationTime)),
				propsheet.Note("The name and the description come from the deployed project."),
			), nil, nil
		},
	}
}

// ssisConnectionPrefix starts the name of a parameter that is a connection
// manager's property: CM.<connection manager>.<property>.
const ssisConnectionPrefix = "CM."

func isSSISConnection(p *gosmo.SSISParameter) bool {
	return strings.HasPrefix(p.Name, ssisConnectionPrefix)
}

// ssisParameterName splits a parameter's name for the grid: a connection
// manager and its property, or the name alone.
func ssisParameterName(name string) (owner, property string) {
	rest, ok := strings.CutPrefix(name, ssisConnectionPrefix)
	if !ok {
		return "", name
	}
	if i := strings.LastIndexByte(rest, '.'); i >= 0 {
		return rest[:i], rest[i+1:]
	}
	return rest, ""
}

// ssisParameterScope is what a parameter belongs to, for the grid.
func ssisParameterScope(p *gosmo.SSISParameter) string { return cmp.Or(p.Package, "(project)") }

// ssisValueSource is where a parameter's value comes from.
type ssisValueSource int

const (
	ssisFromProject ssisValueSource = iota
	ssisFromValue
	ssisFromVariable
)

var ssisValueSources = []string{"Deployed project", "Value set here", "Environment variable"}

// ssisParameterEdit is one parameter's row. value, for a sensitive parameter, is
// the new one, empty to keep the stored one.
type ssisParameterEdit struct {
	p gosmo.SSISParameter

	source          ssisValueSource
	value, variable string
	propsheet.PendingState
}

func newSSISParameterEdit(p *gosmo.SSISParameter) *ssisParameterEdit {
	e := &ssisParameterEdit{p: *p}
	e.reset()
	return e
}

func (e *ssisParameterEdit) reset() { e.source, e.value, e.variable = e.stored() }

// stored is what the server has. A value of the parameter's own is shown when it
// comes from the project too, to start an edit from.
func (e *ssisParameterEdit) stored() (source ssisValueSource, value, variable string) {
	switch {
	case e.p.Variable != "":
		source = ssisFromVariable
	case e.p.ValueSet:
		source = ssisFromValue
	}
	if v := e.p.DesignDefault; v != nil {
		value = *v
	}
	if v := e.p.Value; source == ssisFromValue && v != nil {
		value = *v
	}
	return source, value, e.p.Variable
}

func (e *ssisParameterEdit) changed() bool {
	source, value, variable := e.stored()
	switch {
	case e.source != source:
		return true
	case source == ssisFromValue:
		return e.value != value
	case source == ssisFromVariable:
		return e.variable != variable
	}
	return false
}

// shown is the value of the source chosen, for the page. value is kept beside
// it, to come back to.
func (e *ssisParameterEdit) shown() string {
	if e.source == ssisFromProject {
		if e.p.DesignDefault == nil {
			return ""
		}
		return *e.p.DesignDefault
	}
	return e.value
}

func (e *ssisParameterEdit) label() string {
	return ssisParameterScope(&e.p) + " " + e.p.Name
}

func (e *ssisParameterEdit) refusal() error {
	if !e.changed() {
		return nil
	}
	switch e.source {
	case ssisFromVariable:
		if e.variable == "" {
			return fmt.Errorf("%s: choose an environment variable; the environments the project references have none, or it references none", e.label())
		}
	case ssisFromValue:
		// There is no value set here to keep, and an empty one would replace the
		// deployed project's.
		if e.p.Sensitive && e.value == "" {
			return fmt.Errorf("%s: type a value", e.label())
		}
		if err := gosmo.CheckSSISValue(e.p.DataType, e.value); err != nil {
			return fmt.Errorf("%s: %w", e.label(), err)
		}
	}
	return nil
}

func (e *ssisParameterEdit) apply(ctx context.Context) error {
	p := e.p // the handle is updated by what it writes
	switch e.source {
	case ssisFromProject:
		return p.ClearValue(ctx)
	case ssisFromVariable:
		return p.SetVariable(ctx, e.variable)
	}
	return p.SetValue(ctx, e.value)
}

func (e *ssisParameterEdit) cells() []string {
	owner, name := ssisParameterName(e.p.Name)
	value := flattenLogText(e.shown())
	switch {
	case e.source == ssisFromVariable:
		value = "@" + e.variable
	case e.p.Required && e.source == ssisFromProject:
		value = "(required: none set)"
	case e.p.Sensitive:
		value = ssisSensitiveText
		if e.source == ssisFromValue && e.value != "" {
			value += " (new)"
		}
	}
	row := []string{ssisParameterScope(&e.p)}
	if strings.HasPrefix(e.p.Name, ssisConnectionPrefix) {
		row = append(row, owner)
	}
	return append(row, name, e.p.DataType, ssisValueSources[e.source], value)
}

func ssisParameterHeaders(connections bool, rest ...string) []string {
	h := []string{"Scope", "Parameter", "Type"}
	if connections {
		h = []string{"Scope", "Connection manager", "Property", "Type"}
	}
	return append(h, rest...)
}

// pageSSISParameters is the project's parameters with its packages', or their
// connection managers' properties.
func pageSSISParameters(project func() *gosmo.SSISProject, title string, connections bool) propPage {
	return propPage{
		title: title,
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			p := project()
			params, err := p.Parameters(ctx)
			if err != nil {
				return nil, nil, err
			}
			variables, err := ssisReferencedVariables(ctx, p)
			if err != nil {
				return nil, nil, err
			}
			var loaded []*ssisParameterEdit
			for _, q := range params {
				if isSSISConnection(q) == connections {
					loaded = append(loaded, newSSISParameterEdit(q))
				}
			}
			edits := newPendingEdits("", loaded, (*ssisParameterEdit).label, (*ssisParameterEdit).changed, (*ssisParameterEdit).reset)

			source := propsheet.Select("Value from", ssisValueSources, 0)
			values := newSSISValueRows()
			variable := propsheet.Select("Environment variable", nil, 0)
			variable.SetFitItems(true)
			about := propsheet.DynamicNote("")

			show := func(e *ssisParameterEdit) {
				source.SetEnabled(e != nil)
				if e == nil {
					e = &ssisParameterEdit{source: ssisFromProject}
				}
				source.SetSelected(int(e.source))
				values.show(e.shown(), e.p.Sensitive, e.source == ssisFromValue)
				items, at := variables, 0
				if e.variable != "" {
					items, at = propsheet.PreservingItems(variables, e.variable)
				}
				variable.SetItems(items)
				variable.SetSelected(at)
				variable.SetEnabled(e.source == ssisFromVariable)
				about.SetText(ssisParameterAbout(&e.p))
			}
			// take folds the row of the source e is on into e.
			take := func(e *ssisParameterEdit) {
				switch e.source {
				case ssisFromValue:
					e.value = values.value(e.p.Sensitive)
				case ssisFromVariable:
					e.variable = variable.Value()
				}
			}
			list := propsheet.NewListEditor(propsheet.ListEditorSpec[*ssisParameterEdit]{
				Noun:    "parameter",
				Headers: ssisParameterHeaders(connections, "Value from", "Value"), GridHeight: 14,
				Items: edits.Visible,
				Cells: (*ssisParameterEdit).cells,
				Show:  show,
				Commit: func(e *ssisParameterEdit) {
					e.source = ssisValueSource(source.Selected())
					take(e)
				},
				Dirty:  edits.Dirty,
				Revert: edits.Revert,
				Validate: func() error {
					for _, e := range edits.All() {
						if err := e.refusal(); err != nil {
							return err
						}
					}
					return nil
				},
			})
			source.SetOnChange(func(string) {
				e := list.Current()
				if e == nil {
					return
				}
				take(e) // a value just typed is not in e yet, and comes back with its source
				e.source = ssisValueSource(source.Selected())
				if e.source == ssisFromVariable && e.variable == "" && len(variables) > 0 {
					e.variable = variables[0]
				}
				show(e)
				list.Redraw()
			})
			onDetailEdit([]propsheet.Row{values.plain, values.secret, variable}, func() {
				previewEdit(list.Current(), list.Commit, list.Redraw)
			})
			f := list.NewForm(
				propsheet.Section(title), list.GridRow(),
				propsheet.Section("Selected parameter"), about, source, values.plain, values.secret, variable,
				propsheet.Note("A sensitive value is never shown. Left empty, the stored one is kept. An environment variable is looked up in the environment a run chooses, among those on the References page."),
			)
			return f, func(ctx context.Context) error {
				for _, e := range edits.All() {
					if e.changed() {
						if err := e.apply(ctx); err != nil {
							return fmt.Errorf("%s: %w", e.label(), err)
						}
					}
				}
				return nil
			}, nil
		},
	}
}

func ssisParameterAbout(p *gosmo.SSISParameter) string {
	if p.Name == "" {
		return "None."
	}
	s := p.Name + ", " + p.DataType
	if p.Required {
		s += ", required"
	}
	if p.Sensitive {
		s += ", sensitive"
	}
	s += "."
	if p.Description != "" {
		s += " " + flattenLogText(p.Description)
	}
	if p.DesignDefault != nil {
		s += " In the project: " + flattenLogText(*p.DesignDefault)
	}
	return s
}

// ssisReferencedVariables lists the names of the variables in the environments p
// references, for the variable picker. A reference to an environment that is
// gone, or that this login may not read, adds none.
func ssisReferencedVariables(ctx context.Context, p *gosmo.SSISProject) ([]string, error) {
	refs, err := p.References(ctx)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, r := range refs {
		folder := p.Folder()
		if r.Folder != "" {
			folder = p.Folder().Server().IntegrationServices().FolderRef(r.Folder)
		}
		vars, err := folder.EnvironmentRef(r.Environment).Variables(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		for _, v := range vars {
			names = append(names, v.Name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// ssisReferenceEdit is one row of the References page.
type ssisReferenceEdit struct {
	id                  int64
	folder, environment string // folder empty for a relative one
	validation          gosmo.SSISValidationStatus
	propsheet.PendingState
}

func (e *ssisReferenceEdit) text() string { return ssisReferenceText(e.folder, e.environment) }

// pageSSISReferences is the environments a run of the project can choose from.
func pageSSISReferences(sc *db.ServerConn, project func() *gosmo.SSISProject, n nodeData) propPage {
	return propPage{
		title: "References",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			p := project()
			refs, err := p.References(ctx)
			if err != nil {
				return nil, nil, err
			}
			envs, err := sc.Server.IntegrationServices().Environments(ctx)
			if err != nil {
				return nil, nil, err
			}
			loaded := slicex.Map(refs, func(r *gosmo.SSISEnvironmentReference) *ssisReferenceEdit {
				return &ssisReferenceEdit{id: r.ReferenceID, folder: r.Folder, environment: r.Environment, validation: r.Validation}
			})
			edits := newPendingEdits("", loaded, (*ssisReferenceEdit).text,
				func(*ssisReferenceEdit) bool { return false }, func(*ssisReferenceEdit) {})

			// A relative reference first, which is what a move of the project with
			// its environment needs.
			var choices []ssisReferenceEdit
			for _, relative := range []bool{true, false} {
				for _, e := range envs {
					folder := e.Folder().Name
					switch {
					case relative && folder == n.SSISFolder:
						choices = append(choices, ssisReferenceEdit{environment: e.Name})
					case !relative:
						choices = append(choices, ssisReferenceEdit{folder: folder, environment: e.Name})
					}
				}
			}
			pick := propsheet.Select("Environment", slicex.Map(choices, func(e ssisReferenceEdit) string { return e.text() }), 0)
			pick.SetFitItems(true)
			pick.SetDirtyTracked(false)
			pick.SetEnabled(len(choices) > 0)

			list := propsheet.NewListEditor(propsheet.ListEditorSpec[*ssisReferenceEdit]{
				Noun:    "reference",
				Headers: []string{"Environment", "Reference ID", "Last validation"}, GridHeight: 12,
				Items: edits.Visible,
				Cells: func(e *ssisReferenceEdit) []string {
					if e.IsNew {
						return []string{e.text() + " (new)", "", ""}
					}
					return []string{e.text(), strconv.FormatInt(e.id, 10), e.validation.String()}
				},
				Show:   func(*ssisReferenceEdit) {},
				Commit: func(*ssisReferenceEdit) {},
				Dirty:  edits.Dirty,
				Revert: edits.Revert,
			})
			add := widgets.NewButton("Add", func() {
				if len(choices) == 0 {
					list.Hint().Set("The catalog has no environment this login may see.")
					return
				}
				c := choices[pick.Selected()]
				for _, e := range edits.All() {
					if e.folder != c.folder || e.environment != c.environment {
						continue
					}
					if !e.Removing {
						list.Hint().Set("The project references " + c.text() + " already.")
						return
					}
					edits.Restore(e)
					list.Hint().Clear()
					list.Reselect(slices.Index(edits.Visible(), e))
					return
				}
				c.IsNew = true
				edits.Add(&c)
				list.Hint().Clear()
				list.Reselect(len(edits.Visible()) - 1)
			})
			remove := widgets.NewButton("Remove", func() {
				e := list.Current()
				if e == nil {
					list.Hint().Set("Select a reference in the grid above to remove it.")
					return
				}
				edits.Remove(e)
				list.Hint().Clear()
				if !e.IsNew {
					list.Hint().Set("The reference is removed on Apply. A job that names it by id fails from then on.")
				}
				list.Reselect(0)
			})
			f := list.NewForm(
				propsheet.Section("Environments a run can use"), list.GridRow(),
				pick, propsheet.Buttons(add, remove), list.Hint(),
				propsheet.Note("A parameter bound to an environment variable takes its value from the one environment a run chooses here."),
			)
			return f, func(ctx context.Context) error {
				for _, e := range edits.All() {
					var err error
					switch {
					case e.Removing:
						err = p.ReferenceRef(e.id).Drop(ctx)
					case e.IsNew:
						_, err = p.AddReference(ctx, e.folder, e.environment)
					}
					if err != nil {
						return fmt.Errorf("%s: %w", e.text(), err)
					}
				}
				return nil
			}, nil
		},
	}
}
