package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/radix29/tuikit/propsheet"
)

// A name typed in a list page's Add field and never added used to be dropped by
// an OK that reported success. The pages on propsheet.ListEditor get the refusal
// from it; the ones that build their own Add field set it themselves.
func TestTypedNameNotAddedIsRefused(t *testing.T) {
	refused := func(t *testing.T, f *propsheet.Form, label, want string) {
		t.Helper()
		if err := f.Validate(); err != nil {
			t.Fatalf("refused before anything was typed: %v", err)
		}
		editText(t, f, label, "extra")
		if err := f.Validate(); err == nil || err.Error() != want {
			t.Errorf("Validate = %v, want %q", err, want)
		}
		textRow(t, f, label).Edit("")
		if err := f.Validate(); err != nil {
			t.Errorf("a cleared name is still refused: %v", err)
		}
	}

	t.Run("policy category", func(t *testing.T) {
		f, _, _ := loadCategories(t)
		refused(t, f, "New category name", "the category extra is typed but not added: press Add, or clear the name")
	})
	const filegroup = "the filegroup extra is typed but not added: press Add, or clear the name"
	t.Run("filegroup", func(t *testing.T) {
		sc, inst := newGConn(t, filegroupsPageResponses()...)
		f, _ := loadPageG(t, pageDatabaseFilegroups(sc, "appdb"), inst)
		refused(t, f, "New filegroup name", filegroup)
	})
	t.Run("new database filegroup", func(t *testing.T) {
		d, _ := newDatabaseDialog(t)
		f, _ := d.page(t, "Filegroups")
		refused(t, f, "New filegroup name", filegroup)
	})
	t.Run("new availability group replica", func(t *testing.T) {
		d := &NewAGDialog{replicas: newAGReplicaPair()}
		rows, _ := d.replicaRows(true)
		refused(t, propsheet.NewForm(rows...), "Instance to add",
			"the replica extra is typed but not added: press Add Replica, or clear the name")
	})
	t.Run("new endpoint instance", func(t *testing.T) {
		d := &NewEndpointDialog{instances: []*newEndpointInstance{{name: "UBUSQL1", local: true}}}
		rows, _ := d.instanceRows()
		refused(t, propsheet.NewForm(rows...), "Instance name",
			"the instance extra is typed but not added: press Add Instance, or clear the name")
	})
	t.Run("extended property", func(t *testing.T) {
		_, _, f, _, _ := loadExtPropPage(t)
		refused(t, f, "Name", "the property extra is typed but not added: press Add, or clear the name")
	})
	t.Run("stopword", func(t *testing.T) {
		f, _, _ := loadStopwords(t)
		refused(t, f, "Stopword", "the stopword extra is typed but not added: press Add, or clear the name")
	})

	// The other fields an Add button reads: typed alone, they were lost too.
	field := func(t *testing.T, f *propsheet.Form, button string, values map[string]string) {
		t.Helper()
		for label, v := range values {
			textRow(t, f, label).Edit(v)
			want := fmt.Sprintf("%s %q is typed but not added: press %s, or clear the field", label, v, button)
			if err := f.Validate(); err == nil || err.Error() != want {
				t.Errorf("Validate = %v, want %q", err, want)
			}
			textRow(t, f, label).Edit("")
			if err := f.Validate(); err != nil {
				t.Errorf("%s cleared is still refused: %v", label, err)
			}
		}
	}
	t.Run("listener address", func(t *testing.T) {
		_, _, f := loadAGListenerPage(t)
		field(t, f, "Add Address", map[string]string{"IP address": "10.0.0.9", "Subnet mask": "255.0.0.0"})
	})
	t.Run("search property", func(t *testing.T) {
		sc, inst := newGConn(t, propListResps()...)
		f, _ := loadPageG(t, searchPropertyListPropPages(sc, "AppDB", "doc_props")[1], inst)
		refused(t, f, "Property name", "the property extra is typed but not added: press Add, or clear the name")
		field(t, f, "Add", map[string]string{"Property set GUID": "F29F85E0", "Property int ID": "2", "Description": "d"})
	})
	t.Run("new database first file", func(t *testing.T) {
		d, _ := newDatabaseDialog(t)
		f, _ := d.page(t, "Filegroups")
		field(t, f, "Add", map[string]string{"First file logical name": "f1", "First file path": "/x.ndf",
			"First file initial size": "8", "First file growth": "4"})
	})
	t.Run("extended property value with nothing selected", func(t *testing.T) {
		f, _ := buildExtendedPropertiesForm(nil, "db", "", nil, nil)
		field(t, f, "Add", map[string]string{"Value": "v"})
	})
}

// OK commits the detail fields before it validates. A value typed for a new
// property was committed into the selected one, so pressing Add after the
// refusal, as it says, overwrote the selected property too.
func TestExtendedPropertyRefusalLeavesTheSelectedPropertyAlone(t *testing.T) {
	inst, apply, f, grid, _ := loadExtPropPage(t)
	editText(t, f, "Name", "Review_Date")
	editText(t, f, "Value", "2026-12-01")
	if got := grid.Row(0)[1]; got != "Application administrators" {
		t.Errorf("the grid shows the new property's value on the selected one: %q", got)
	}
	f.Commit()
	if err := f.Validate(); err == nil {
		t.Fatal("the typed property was not refused")
	}
	clickButton(t, f, "Add")
	f.Commit()
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	stmts := inst.StatementsIn(principalDatabase)
	if len(stmts) != 1 || !strings.Contains(stmts[0], "sp_addextendedproperty") {
		t.Errorf("want only the add, got:\n%s", strings.Join(stmts, "\n"))
	}
}
