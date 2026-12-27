package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// extendedPropertyColumns heads the extended-properties grid, rebuilt from
// four call sites.
var extendedPropertyColumns = []string{"Name", "Value"}

// extPropEdit tracks one extended property's pending state: an existing
// property whose value changed, or a brand-new one pending Add.
type extPropEdit struct {
	name      string
	origValue string
	value     string
	propsheet.PendingState
}

// pageExtendedProperties is the Extended Properties page as every Properties
// dialog for an object *inside* a database uses it — schema, table, index,
// primary/unique key, statistic, user, database role. Only the
// ExtendedPropertyLevel naming that object differs between them, and it's supplied
// as a closure rather than a value because a rename on the General page changes it
// while the dialog is open (the level literals that read a *string). The database
// itself is the exception, having no level to name and its own read method — see
// pageDatabaseExtendedProperties in database_props_permissions.go.
func pageExtendedProperties(sc *db.ServerConn, dbName string, level func() gosmo.ExtendedPropertyLevel) propPage {
	return propPage{
		title: "Extended Properties",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			d, err := sc.Server.DatabaseByName(ctx, dbName)
			if err != nil {
				return nil, nil, err
			}
			lvl := level()
			props, err := d.ExtendedProperties(ctx, lvl)
			if err != nil {
				return nil, nil, err
			}
			f, apply := buildExtendedPropertiesForm(sc, dbName, databaseCollation(d),
				func() gosmo.ExtendedPropertyLevel { return lvl }, props)
			return f, apply, nil
		},
	}
}

// buildExtendedPropertiesForm builds the Extended Properties page every
// object-Properties dialog shares: a Name/Value grid, a "selected property" field
// pair below it for editing, and Add/Remove — level determines which object the
// Add/Set/DropExtendedProperty calls target (empty for database-level,
// SCHEMA+TABLE for a table, also usable for column-level with SCHEMA+TABLE+COLUMN
// once a caller needs that). props is whatever the caller already fetched
// (DatabaseExtendedProperties for database-level, ExtendedProperties(level) for
// anything narrower; nil for an object a New dialog is about to create); this
// function only builds the UI and the apply closure. level is a closure because
// a New dialog's object is only named when the user types it.
func buildExtendedPropertiesForm(sc *db.ServerConn, dbName, collation string, level func() gosmo.ExtendedPropertyLevel, props []*gosmo.ExtendedProperty) (*propsheet.Form, propApply) {
	loaded := slicex.Map(props, func(p *gosmo.ExtendedProperty) *extPropEdit {
		return &extPropEdit{name: p.Name, origValue: p.Value, value: p.Value}
	})
	edits := newPendingEdits(collation, loaded,
		func(e *extPropEdit) string { return e.name },
		func(e *extPropEdit) bool { return e.value != e.origValue },
		func(e *extPropEdit) { e.value = e.origValue })
	visible := edits.Visible
	rowsFor := func() [][]string {
		vis := visible()
		return slicex.Map(vis, func(e *extPropEdit) []string { return []string{e.name, e.value} })
	}

	grid := controls.NewDataGrid()
	grid.SetData(extendedPropertyColumns, rowsFor())

	nameField := propsheet.Text("Name", "", 24)
	nameField.SetValidate(propsheet.NotAdded("property", "Add"))
	valueField := propsheet.Text("Value", "", 30)
	selected := func() *extPropEdit {
		vis := visible()
		i := grid.SelectedRow()
		if i < 0 || i >= len(vis) {
			return nil
		}
		return vis[i]
	}
	// current tracks whichever edit the fields below the grid are
	// currently showing, so a value typed into valueField can be
	// committed back into it before the selection moves on (a plain
	// OnSelectRow callback only tells us the *new* selection, not which
	// edit the still-visible field text belongs to).
	var current *extPropEdit
	// Another name typed over the selected one makes the value the new
	// property's, for Add: committing it would overwrite the selected
	// property's, which OK did before refusing the name.
	commitCurrent := func() {
		if current != nil && (!nameField.Dirty() || strings.TrimSpace(nameField.Value()) == "") {
			current.value = valueField.Value()
		}
	}
	// With nothing selected only Add reads the value.
	valueField.SetValidate(func(v string) error {
		if current == nil && strings.TrimSpace(v) != "" {
			return fmt.Errorf("%s %q is typed but not added: press Add, or clear the field", valueField.Label(), v)
		}
		return nil
	})
	syncFieldsFromSelection := func() {
		current = selected()
		if current != nil {
			nameField.SetValue(current.name)
			valueField.SetValue(current.value)
		} else {
			nameField.SetValue("")
			valueField.SetValue("")
		}
	}
	// BindGridDetail seeds `current` for the initial selection (row 0), and
	// redraws after the commit, so the row moved off shows what Apply will
	// send rather than its loaded value.
	propsheet.BindGridDetail(grid, extendedPropertyColumns, rowsFor, commitCurrent, syncFieldsFromSelection)
	onDetailEdit([]propsheet.Row{nameField, valueField}, func() {
		previewEdit(current, commitCurrent, func() { redrawGrid(grid, extendedPropertyColumns, rowsFor()) })
	})

	hint := propsheet.Hint()
	var addBtn, removeBtn *widgets.Button
	addBtn = widgets.NewButton("Add", func() {
		// Deliberately does NOT call commitCurrent(): valueField doubles as
		// the previously-selected property's live edit box, and
		// commitCurrent() writes its text into that property's .value, so a
		// value typed here for the brand-new property being Added would
		// overwrite the previously selected property's instead. Any
		// not-yet-applied edit to that property is left as last synced from
		// its own selection (same as the Files page's Add).
		name := nameField.Value()
		if name == "" {
			hint.Set("Type a property name first.")
			return
		}
		if i := edits.Index(name); i >= 0 {
			// Already present — say so and select it, rather than
			// leaving the button looking broken.
			hint.Set("A property named " + name + " is already listed — its row is selected below.")
			// resetGrid: the row left was showing the value typed over it.
			resetGrid(grid, extendedPropertyColumns, rowsFor(), i)
			syncFieldsFromSelection()
			return
		}
		hint.Clear()
		edits.Add(&extPropEdit{name: name, value: valueField.Value()})
		resetGrid(grid, extendedPropertyColumns, rowsFor(), len(visible())-1)
		syncFieldsFromSelection()
	})
	removeBtn = widgets.NewButton("Remove", func() {
		e := selected()
		if e == nil {
			hint.Set("Select a property in the grid above to remove it.")
			return
		}
		hint.Clear()
		edits.Remove(e)
		current = nil // its old value is void; don't let commitCurrent write back into it
		resetGrid(grid, extendedPropertyColumns, rowsFor(), 0)
		syncFieldsFromSelection()
	})

	gridRow := propsheet.NewGridRow(grid, 12)
	gridRow.DirtyFn = edits.Dirty
	gridRow.RevertFn = func() {
		edits.Revert()
		resetGrid(grid, extendedPropertyColumns, rowsFor(), 0)
		syncFieldsFromSelection()
	}

	f := propsheet.NewForm(
		propsheet.Section("Extended properties"),
		gridRow,
		propsheet.Section("Selected property"),
		nameField, valueField,
		propsheet.Buttons(addBtn, removeBtn),
		hint,
		propsheet.Note("Extended properties are metadata only. They can be scripted via sp_addextendedproperty, sp_updateextendedproperty, and sp_dropextendedproperty."),
	)
	f.SetCommit(commitCurrent)
	apply := func(ctx context.Context) error {
		d, err := sc.Server.DatabaseByName(ctx, dbName)
		if err != nil {
			return err
		}
		level := level()
		for _, e := range edits.All() {
			switch {
			case e.Removing:
				if err := d.DropExtendedProperty(ctx, e.name, level); err != nil {
					return err
				}
			case e.IsNew:
				if err := d.AddExtendedProperty(ctx, e.name, e.value, level); err != nil {
					return err
				}
			case edits.IsChanged(e):
				if err := d.SetExtendedProperty(ctx, e.name, e.value, level); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return f, apply
}
