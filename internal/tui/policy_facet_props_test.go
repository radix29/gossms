package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

func loadFacet(t *testing.T, page int, facet string, responses ...fakeResponse) *propsheet.Form {
	t.Helper()
	sc, inst := newGConn(t, responses...)
	f, apply := loadPageG(t, policyFacetPropPages(sc, facet)[page], inst)
	if apply != nil {
		t.Errorf("page %d can be applied", page)
	}
	return f
}

// General is the catalogue's: it comes up with nothing read from the server.
func TestFacetPropertiesGeneral(t *testing.T) {
	f := loadFacet(t, 0, "IDatabaseOptions")
	if got, want := staticValue(t, f, "Evaluation modes"), "On demand, On schedule, On change: log only"; got != want {
		t.Errorf("modes %q, want %q", got, want)
	}
	if got := staticValue(t, f, "Applies to"); got != "Database" {
		t.Errorf("applies to %q", got)
	}
	g := plainGrid(t, f)
	for _, tc := range []struct{ name, typ, operators, values string }{
		{"AutoClose", "System.Boolean", "=, !=", "True, False"},
		{"RecoveryModel", "Microsoft.SqlServer.Management.Smo.RecoveryModel", "=, !=", "Full, BulkLogged, Simple"},
		{"ID", "System.Int32", "", ""},
	} {
		i := gridRowIndex(t, g, 0, tc.name)
		selectGridRow(t, g, 0, tc.name)
		if got, want := g.Row(i)[1], tc.typ[strings.LastIndexByte(tc.typ, '.')+1:]; got != want {
			t.Errorf("%s: type column %q, want %q", tc.name, got, want)
		}
		if got := staticValue(t, f, "Type"); got != tc.typ {
			t.Errorf("%s: type %q", tc.name, got)
		}
		if got := staticValue(t, f, "Values"); got != tc.values {
			t.Errorf("%s: values %q, want %q", tc.name, got, tc.values)
		}
		if got := staticValue(t, f, "Operators"); tc.operators != "" && got != tc.operators || !strings.Contains(got, "=") {
			t.Errorf("%s: operators %q", tc.name, got)
		}
	}
}

func TestFacetPropertiesDependents(t *testing.T) {
	names := func(f *propsheet.Form) (out []string) {
		g := plainGrid(t, f)
		for i := 0; g.Row(i) != nil; i++ {
			out = append(out, g.Row(i)[0])
		}
		return out
	}
	for _, tc := range []struct {
		page  int
		rows  fakeResponse
		want  []string
		empty string
	}{
		{1, policyRows(), []string{"AlwaysOnHealth", "no_autoclose", "no_xp"}, "No policy checks"},
		{2, policyConditionRows(), []string{"IsHadrEnabled", "autoclose_off"}, "No condition is on"},
	} {
		f := loadFacet(t, tc.page, "IDatabaseOptions", tc.rows)
		if got := names(f); !slices.Equal(got, tc.want) || strings.Contains(formNotes(f), tc.empty) {
			t.Errorf("page %d: %q, want %q; notes %q", tc.page, got, tc.want, formNotes(f))
		}
		f = loadFacet(t, tc.page, "Login", tc.rows)
		if got := names(f); len(got) != 0 || !strings.Contains(formNotes(f), tc.empty) {
			t.Errorf("page %d for Login: %q, notes %q", tc.page, got, formNotes(f))
		}
	}
	sc, _ := newGConn(t, fakeResponse{match: policyConditionRead, err: errors.New("Msg 916")})
	if _, _, err := policyFacetPropPages(sc, "Login")[2].load(t.Context()); err == nil {
		t.Error("a failed read shows as no dependents")
	}
}

// A facet's menu opens each dialog on that facet, and the folder's, opened
// after it on the same retained dialog, on none.
func TestFacetMenuSeedsTheNewDialogs(t *testing.T) {
	sc, _ := newGConn(t, policyRows(), noObjectSets, policySchedules(), policyCategories(), policyTestConditions(t))
	a := newTestApp()
	facet := policyLeaf(sc, NodePolicyFacet, "IMultipartNameFacet", false)
	for _, tc := range []struct {
		item   string
		folder NodeType
		facet  func() string
		loaded func() bool
	}{
		{"New Condition...", NodePolicyConditions,
			func() string { return a.newPolicyConditionDialog().facet }, func() bool { return a.newPolicyConditionDialog().prefetch != nil }},
		{"New Policy...", NodePolicies,
			func() string { return a.newPolicyDialog().facet }, func() bool { return a.newPolicyDialog().prefetch != nil }},
	} {
		for _, from := range []struct {
			node *explorerNode
			want string
		}{{facet, "IMultipartNameFacet"}, {policyLeaf(sc, tc.folder, "", false), ""}} {
			eventSessionMenuItem(t, a, from.node, tc.item).Action()
			drainUntil(t, a, tc.loaded, tc.item)
			if got := tc.facet(); got != from.want {
				t.Errorf("%s: facet %q, want %q", tc.item, got, from.want)
			}
			a.modals.Sync()
		}
	}
}

func TestNewConditionFromAFacet(t *testing.T) {
	d := &NewPolicyConditionDialog{facet: "Login"}
	buildNew(t, &d.newObjectDialog, 2, func() { d.buildPages(&policyConditionPrefetch{existingNames: newNameSet("")}) })
	f := d.forms[0]
	if got := selectRow(t, f, "Facet").Value(); got != "Login" {
		t.Fatalf("facet %q", got)
	}
	editText(t, f, "Condition name", "c1")
	clickButton(t, f, "Add")
	chooseSelect(t, f, "Field", "@Name")
	typeInto(t, f, "Value", "sa")
	d.applyFns = d.applyFns[:1]
	if got := strings.Join(scriptRun(t, &d.newObjectDialog), "\n"); !strings.Contains(got, "@facet = N'Login'") {
		t.Errorf("wrote %s", got)
	}
}

func TestNewPolicyFromAFacet(t *testing.T) {
	open := func(facet string) *propsheet.Form {
		sc, _ := newGConn(t, policyRows(), noObjectSets, policySchedules(), policyCategories(), policyTestConditions(t))
		pf, err := fetchPolicyPrefetch(t.Context(), sc)
		if err != nil {
			t.Fatal(err)
		}
		d := &NewPolicyDialog{facet: facet}
		buildNew(t, &d.newObjectDialog, 2, func() { d.sc = sc; d.buildPages(pf) })
		return d.forms[0]
	}
	plain := selectRow(t, open(""), "Check condition").Items()
	f := open("IMultipartNameFacet")
	row := selectRow(t, f, "Check condition")
	got := row.Items()
	// Nothing is chosen, Down reaches the facet's own first, and none is lost.
	if row.Value() != "" || got[1] != "Multipart Name: multi" || plain[1] == got[1] || len(got) != len(plain) {
		t.Errorf("chosen %q of %q; without a facet %q", row.Value(), got, plain)
	}
	if !strings.Contains(formNotes(f), "Multipart Name are listed first") {
		t.Errorf("notes %q", formNotes(f))
	}
	if notes := formNotes(open("Login")); !strings.Contains(notes, "none on Login yet") {
		t.Errorf("no condition on the facet: notes %q", notes)
	}
}

func TestFacetMenu(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	node := func(sc *db.ServerConn) *explorerNode { return policyLeaf(sc, NodePolicyFacet, "Login", false) }
	labels := labelsOf(a.contextMenuItemsForNode(node(sc)))
	denied := node(deniedEverythingConn(t))
	for _, label := range []string{"New Policy...", "New Condition...", "Refresh", "Properties..."} {
		if !slices.Contains(labels, label) {
			t.Errorf("no %s in %q", label, labels)
			continue
		}
		if write := strings.HasPrefix(label, "New"); itemEnabled(itemNamed(t, denied, label)) == write {
			t.Errorf("%s: offered %v to a login without the role", label, !write)
		}
	}
}
