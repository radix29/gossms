package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// ssis_environment_props.go is Folder Properties and Environment Properties of
// the Integration Services catalog, with the environment's Variables page.

func ssisFolderPropPages(sc *db.ServerConn, n nodeData) []propPage {
	f := func() *gosmo.SSISFolder { return ssisFolderOf(sc, n) }
	general := pageSSISDescription("Folder", func(ctx context.Context) (string, []string, error) {
		f, err := sc.Server.IntegrationServices().FolderByName(ctx, n.SSISFolder)
		if err != nil {
			return "", nil, err
		}
		return f.Description, []string{"Name", f.Name, "Created by", f.CreatedBy, "Created", dashIfZero(f.CreatedTime)}, nil
	}, func(ctx context.Context, text string) error { return f().SetDescription(ctx, text) })
	general.refusal = ssisRefusal(sc, ssisNeeds(ssisRightsOf(f), ssisMayModify, "Modify"))
	permissions := pageSSISPermissions(sc, gosmo.SSISObjectFolder, f)
	permissions.refusal = ssisRefusal(sc, ssisNeeds(ssisRightsOf(f), ssisMayManagePermissions, "Manage Permissions"))
	return []propPage{general, permissions}
}

func (a *App) showSSISFolderPropertiesFor(sc *db.ServerConn, n nodeData) {
	a.propDialog().show(sc, "", "Folder Properties", "Folder: "+n.SSISFolder, "Server: "+sc.Opts.Server,
		func() []propPage { return ssisFolderPropPages(sc, n) })
}

func ssisEnvironmentPropPages(sc *db.ServerConn, n nodeData) []propPage {
	e := func() *gosmo.SSISEnvironment { return ssisEnvironmentOf(sc, n) }
	general := pageSSISDescription("Environment", func(ctx context.Context) (string, []string, error) {
		e, err := ssisFolderOf(sc, n).EnvironmentByName(ctx, n.Name)
		if err != nil {
			return "", nil, err
		}
		return e.Description, []string{"Name", e.Name, "Folder", n.SSISFolder, "Created by", e.CreatedBy, "Created", dashIfZero(e.CreatedTime)}, nil
	}, func(ctx context.Context, text string) error { return e().SetDescription(ctx, text) })
	modify := ssisRefusal(sc, ssisNeeds(ssisRightsOf(e), ssisMayModify, "Modify"))
	general.refusal = modify
	variables := pageSSISVariables(sc, e)
	variables.refusal = modify
	permissions := pageSSISPermissions(sc, gosmo.SSISObjectEnvironment, e)
	permissions.refusal = ssisRefusal(sc, ssisNeeds(ssisRightsOf(e), ssisMayManagePermissions, "Manage Permissions"))
	return []propPage{general, variables, permissions}
}

func (a *App) showSSISEnvironmentPropertiesFor(sc *db.ServerConn, n nodeData) {
	a.propDialog().show(sc, "", "Environment Properties", "Environment: "+n.Name, "Server: "+sc.Opts.Server,
		func() []propPage { return ssisEnvironmentPropPages(sc, n) })
}

// pageSSISDescription is a General page whose one setting is the description;
// read returns it with the page's label and value pairs.
func pageSSISDescription(section string, read func(context.Context) (string, []string, error), set func(context.Context, string) error) propPage {
	return propPage{
		title: "General",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			description, pairs, err := read(ctx)
			if err != nil {
				return nil, nil, err
			}
			desc := propsheet.Text("Description", description, 60)
			rows := []propsheet.Row{propsheet.Section(section)}
			for i := 0; i+1 < len(pairs); i += 2 {
				rows = append(rows, propsheet.Static(pairs[i], pairs[i+1]))
			}
			return propsheet.NewForm(append(rows, desc)...), func(ctx context.Context) error {
				if !desc.Dirty() {
					return nil
				}
				return set(ctx, desc.Value())
			}, nil
		},
	}
}

// ssisVariableEdit is one variable's row. value is what is typed: for a
// sensitive variable the new value, empty to keep the stored one, which the
// catalog does not return.
type ssisVariableEdit struct {
	orig gosmo.SSISVariable // zero for a new one

	name, dataType, value, description string
	sensitive                          bool
	propsheet.PendingState
}

func newSSISVariableEdit(v *gosmo.SSISVariable) *ssisVariableEdit {
	e := &ssisVariableEdit{orig: *v}
	e.reset()
	return e
}

func (e *ssisVariableEdit) reset() {
	e.name, e.dataType, e.description, e.sensitive = e.orig.Name, e.orig.DataType, e.orig.Description, e.orig.Sensitive
	e.value = e.origValue()
}

func (e *ssisVariableEdit) origValue() string {
	if e.orig.Value == nil {
		return ""
	}
	return *e.orig.Value
}

func (e *ssisVariableEdit) changed() bool {
	c := e.changes()
	return c.Name != nil || c.Description != nil || c.DataType != nil || c.Sensitive != nil || c.Value != nil
}

// changes is what differs from the server. The value goes along with a change
// of type or sensitivity when there is one to send, so that the server converts
// nothing it has stored, and decrypts nothing.
func (e *ssisVariableEdit) changes() gosmo.SSISVariableChanges {
	var c gosmo.SSISVariableChanges
	if e.name != e.orig.Name {
		c.Name = new(e.name)
	}
	if e.description != e.orig.Description {
		c.Description = new(e.description)
	}
	if e.dataType != e.orig.DataType {
		c.DataType = new(e.dataType)
	}
	if e.sensitive != e.orig.Sensitive {
		c.Sensitive = new(e.sensitive)
	}
	// Left empty, a sensitive value is the stored one, also when it was stored in
	// the clear until now: sent, it would blank the value being protected.
	typed := e.value != e.origValue() && (!e.sensitive || e.value != "")
	retyped := !e.sensitive && (c.DataType != nil || c.Sensitive != nil)
	if typed || retyped {
		c.Value = new(e.value)
	}
	return c
}

// refusal is why the variable cannot be saved as it is, or nil.
func (e *ssisVariableEdit) refusal() error {
	// A sensitive value left empty is the stored one, except on a new variable.
	if e.sensitive && e.value == "" && (!e.IsNew || e.dataType == "String") {
		return nil
	}
	if e.orig.Sensitive && !e.sensitive && e.value == "" {
		return fmt.Errorf("%s: type its value again. Making it not sensitive would show the stored one to everyone who may read the environment", e.name)
	}
	if !e.IsNew && !e.changed() {
		return nil
	}
	if err := gosmo.CheckSSISValue(e.dataType, e.value); err != nil {
		return fmt.Errorf("%s: %w", e.name, err)
	}
	return nil
}

func (e *ssisVariableEdit) cells() []string {
	value := flattenLogText(e.value)
	if e.sensitive {
		value = ssisSensitiveText
		if e.value != "" {
			value += " (new)"
		}
	}
	return []string{mailEditName(e.orig.Name, e.name, e.IsNew), e.dataType, value, yesNo(e.sensitive), flattenLogText(e.description)}
}

// ssisValueRows is a value typed in the clear or masked, whichever the setting
// calls for: two rows, one of them disabled.
type ssisValueRows struct {
	plain, secret *propsheet.TextRow
}

func newSSISValueRows() ssisValueRows {
	return ssisValueRows{plain: propsheet.Text("Value", "", 50), secret: propsheet.Password("Sensitive value", 50)}
}

func (r ssisValueRows) show(value string, sensitive, enabled bool) {
	r.plain.SetEnabled(enabled && !sensitive)
	r.secret.SetEnabled(enabled && sensitive)
	r.plain.SetValue("")
	r.secret.SetValue("")
	if sensitive {
		r.secret.SetValue(value)
	} else {
		r.plain.SetValue(value)
	}
}

func (r ssisValueRows) value(sensitive bool) string {
	if sensitive {
		return r.secret.Value()
	}
	return r.plain.Value()
}

func ssisDatabaseCollation(ctx context.Context, sc *db.ServerConn) (string, error) {
	d, err := sc.Server.DatabaseByName(ctx, gosmo.SSISCatalogName)
	if err != nil {
		return "", err
	}
	return databaseCollation(d), nil
}

func pageSSISVariables(sc *db.ServerConn, environment func() *gosmo.SSISEnvironment) propPage {
	return propPage{
		title: "Variables",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			env := environment()
			vars, err := env.Variables(ctx)
			if err != nil {
				return nil, nil, err
			}
			collation, err := ssisDatabaseCollation(ctx, sc)
			if err != nil {
				return nil, nil, err
			}
			loaded := make([]*ssisVariableEdit, len(vars))
			for i, v := range vars {
				loaded[i] = newSSISVariableEdit(v)
			}
			edits := newPendingEdits(collation, loaded, func(e *ssisVariableEdit) string { return e.name },
				(*ssisVariableEdit).changed, (*ssisVariableEdit).reset)

			name := propsheet.Text("Name", "", 50)
			dataType := propsheet.Select("Type", gosmo.SSISDataTypes, 0)
			values := newSSISValueRows()
			sensitive := propsheet.Check("Sensitive", false)
			desc := propsheet.Text("Description", "", 50)

			list := propsheet.NewListEditor(propsheet.ListEditorSpec[*ssisVariableEdit]{
				Noun: "variable", NameLabel: "New variable name", NameWidth: 50,
				Headers: []string{"Name", "Type", "Value", "Sensitive", "Description"}, GridHeight: 12,
				Items: edits.Visible,
				Cells: (*ssisVariableEdit).cells,
				Show: func(e *ssisVariableEdit) {
					none := e == nil
					for _, r := range []interface{ SetEnabled(bool) }{name, dataType, sensitive, desc} {
						r.SetEnabled(!none)
					}
					if none {
						e = &ssisVariableEdit{dataType: "String"}
					}
					name.SetValue(e.name)
					dataType.SetSelected(max(0, slices.Index(gosmo.SSISDataTypes, e.dataType)))
					sensitive.SetChecked(e.sensitive)
					desc.SetValue(e.description)
					values.show(e.value, e.sensitive, !none)
				},
				Commit: func(e *ssisVariableEdit) {
					e.value = values.value(e.sensitive)
					e.name, e.dataType, e.description = strings.TrimSpace(name.Value()), dataType.Value(), desc.Value()
				},
				Add: func(name string) (string, bool) {
					name = strings.TrimSpace(name)
					if name == "" {
						return "Type a name for the new variable first.", false
					}
					if edits.Listed(name) {
						return "A variable named " + name + " is already listed.", false
					}
					edits.Add(&ssisVariableEdit{name: name, dataType: "String"})
					return "", true
				},
				Remove: func(e *ssisVariableEdit) (string, bool) {
					edits.Remove(e)
					if e.IsNew {
						return "", true
					}
					return e.orig.Name + " is deleted on Apply. Parameters bound to it stay bound to the name.", true
				},
				Dirty:  edits.Dirty,
				Revert: edits.Revert,
				Validate: func() error {
					if err := pendingRefusal(collation, edits, "variable", func(e *ssisVariableEdit) string { return e.orig.Name }); err != nil {
						return err
					}
					for _, e := range edits.Visible() {
						if err := e.refusal(); err != nil {
							return err
						}
					}
					return nil
				},
			})
			// Sensitive decides which of the two value rows is in use, so it reaches
			// the item at once. A value typed moves to the other row; one the server
			// holds as sensitive has to be typed again.
			sensitive.SetOnChange(func(on bool) {
				e := list.Current()
				if e == nil {
					return
				}
				list.Commit()
				e.sensitive = on
				if e.orig.Sensitive {
					e.value = ""
				}
				values.show(e.value, on, true)
				list.Redraw()
			})
			onDetailEdit([]propsheet.Row{name, dataType, values.plain, values.secret, desc}, func() {
				previewEdit(list.Current(), list.Commit, list.Redraw)
			})
			rows := []propsheet.Row{
				propsheet.Section("Variables"), list.GridRow(),
				propsheet.Section("Selected variable"), name, dataType, sensitive, values.plain, values.secret, desc,
				propsheet.Note("The catalog encrypts a sensitive value and never shows it again. Left empty, the stored one is kept."),
			}
			return list.NewForm(append(rows, list.AddRemoveRows()...)...), ssisVariablesApply(env, edits), nil
		},
	}
}

// ssisVariablesApply writes the page.
func ssisVariablesApply(env *gosmo.SSISEnvironment, edits *propsheet.PendingEdits[*ssisVariableEdit]) propApply {
	return func(ctx context.Context) error {
		for _, e := range edits.All() {
			var err error
			switch {
			case e.Removing:
				err = env.VariableRef(e.orig.Name).Drop(ctx)
			case e.IsNew:
				err = env.AddVariable(ctx, gosmo.SSISVariableSpec{Name: e.name, Description: e.description,
					DataType: e.dataType, Sensitive: e.sensitive, Value: e.value})
			case e.changed():
				v := e.orig // Alter needs its type, and updates the handle it is called on
				err = v.Alter(ctx, e.changes())
			}
			if err != nil {
				return fmt.Errorf("%s: %w", e.name, err)
			}
		}
		return nil
	}
}
