package scripting

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/radix29/gosmo"
)

// Every family from Database to PolicyCondition has a row: a constant without one
// would be a family the command line names and then cannot script.
func TestEveryFamilyHasVerbs(t *testing.T) {
	for f := Database; f <= PolicyCondition; f++ {
		vs := Verbs(f)
		if len(vs) == 0 {
			t.Errorf("family %d has no verbs", f)
		}
		for _, v := range vs {
			if For(f, v) == nil {
				t.Errorf("family %d lists verb %d without a generator", f, v)
			}
		}
	}
	if Verbs(0) != nil || Verbs(PolicyCondition+1) != nil {
		t.Error("a value outside the families has verbs")
	}
}

// SSMS's order: CREATE, ALTER, DROP, DROP And CREATE, then the templates.
func TestVerbOrder(t *testing.T) {
	for _, c := range []struct {
		f    Family
		want []Verb
	}{
		{Database, []Verb{Create, Drop, DropAndCreate}},
		{Table, []Verb{Create, Drop, DropAndCreate, Select, Insert, Update, Delete}},
		{View, []Verb{Create, Alter, Drop, DropAndCreate, Select, Insert, Update, Delete}},
		{StoredProcedure, []Verb{Create, Alter, Drop, DropAndCreate, Execute}},
		{Function, []Verb{Create, Alter, Drop, DropAndCreate, Select}},
		{Trigger, []Verb{Create, Alter, Drop, DropAndCreate}},
		{Index, []Verb{Create, Drop, DropAndCreate, Rebuild, Reorganize, UpdateStatistics}},
		{Statistic, []Verb{Create, Drop, DropAndCreate, UpdateStatistics}},
		{Login, []Verb{Create, Drop, DropAndCreate}},
		{ResourceGovernor, []Verb{Alter}},
		{DatabaseMail, []Verb{Create}},
		{Policy, []Verb{Create, Drop, DropAndCreate}},
		{PolicyCondition, []Verb{Create, Drop, DropAndCreate}},
	} {
		if got := Verbs(c.f); !slices.Equal(got, c.want) {
			t.Errorf("Verbs(%d) = %v, want %v", c.f, got, c.want)
		}
	}
}

// A verb the family lacks is refused before anything is read: srv is nil, so
// reaching a generator would panic.
func TestScriptRefusesAVerbTheFamilyLacks(t *testing.T) {
	_, err := Script(context.Background(), nil, Table, Alter, Target{Schema: "dbo", Name: "t"})
	if !errors.Is(err, ErrNotOffered) {
		t.Errorf("Script(Table, Alter) = %v, want ErrNotOffered", err)
	}
}

func TestOffered(t *testing.T) {
	for _, c := range []struct {
		f        Family
		isSystem bool
		want     bool
	}{
		{Table, false, true},
		{View, true, false},
		{ResourcePool, true, false},
		{Database, true, true},
		{Policy, true, true},
		{PolicyCondition, true, true},
		{0, false, false},
	} {
		if got := Offered(c.f, c.isSystem); got != c.want {
			t.Errorf("Offered(%d, %v) = %v, want %v", c.f, c.isSystem, got, c.want)
		}
	}
}

func TestAzureRefusesOnlyTheBindingsCreate(t *testing.T) {
	for f := Database; f <= PolicyCondition; f++ {
		for _, v := range Verbs(f) {
			want := f == RemoteServiceBinding && (v == Create || v == DropAndCreate)
			if got := AzureRefuses(f, v); got != want {
				t.Errorf("AzureRefuses(%d, %d) = %v, want %v", f, v, got, want)
			}
		}
	}
}

// The count leaves out the principals and permissions blocks and every noted
// entry; the notes name each noted one.
func TestCountScriptedLeavesOutPseudoAndNotedEntries(t *testing.T) {
	objs := []gosmo.ScriptedObject{
		{Kind: gosmo.ScriptedPrincipals, Name: "appdb"},
		{Kind: gosmo.ScriptedSchema, Name: "app"},
		{Kind: gosmo.ScriptedTable, Schema: "app", Name: "t"},
		{Kind: gosmo.ScriptedProcedure, Schema: "app", Name: "p_enc", Note: "encrypted"},
		{Kind: gosmo.ScriptedForeignKey, Schema: "app", Name: "fk", Table: "t"},
		{Kind: gosmo.ScriptedPermissions, Name: "appdb"},
	}
	n, notes := countScripted(objs)
	if n != 3 {
		t.Errorf("objects = %d, want 3 (schema, table, foreign key)", n)
	}
	if !slices.Equal(notes, []string{"[app].[p_enc]: encrypted"}) {
		t.Errorf("notes = %q", notes)
	}
}

// TestDatabaseObjectsStatusSuffix: the status message names the first note
// and counts the warnings, which are otherwise only in the script's header.
func TestDatabaseObjectsStatusSuffix(t *testing.T) {
	for _, tc := range []struct {
		notes, warnings []string
		want            string
	}{
		{nil, nil, ""},
		{[]string{"[dbo].[p]: encrypted", "[dbo].[q]: x"}, nil, " (2 not scripted: [dbo].[p]: encrypted)"},
		{nil, []string{"w"}, " (1 warning: see the script header)"},
		{[]string{"[dbo].[p]: encrypted"}, []string{"w1", "w2"},
			" (1 not scripted: [dbo].[p]: encrypted; 2 warnings: see the script header)"},
	} {
		r := &DatabaseObjectsResult{Notes: tc.notes, Warnings: tc.warnings}
		if got := r.StatusSuffix(); got != tc.want {
			t.Errorf("notes %q, warnings %q: %q, want %q", tc.notes, tc.warnings, got, tc.want)
		}
	}
}
