package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

const policySubscriptionRead = "FROM   msdb.dbo.syspolicy_policy_category_subscriptions s"

// policyCategoryReads is four categories: Installed holds a system policy,
// Used a user policy, Subscribed a subscription, and Free nothing.
func policyCategoryReads() []fakeResponse {
	inCategory := func(row []driver.Value, id int64, name string) []driver.Value {
		row[10], row[11] = id, name
		return row
	}
	return []fakeResponse{
		dbByNameResp("msdb", 4),
		{match: policySubscriptionRead, cols: 5, rows: [][]driver.Value{{int64(1), "DATABASE", "sales", int64(3), "Subscribed"}}},
		{match: policyListRead, cols: 23, rows: [][]driver.Value{
			inCategory(policyRow(1, "AlwaysOnHealth", false, true, 0), 1, "Installed"),
			inCategory(policyRow(20, "no_autoclose", false, false, 0), 2, "Used"),
			policyRow(21, "uncategorised", false, false, 0),
		}},
		{match: policyCategoryRead, cols: 3, rows: [][]driver.Value{
			{int64(4), "Free", false}, {int64(1), "Installed", true}, {int64(3), "Subscribed", false}, {int64(2), "Used", true}}},
	}
}

func loadCategories(t *testing.T, responses ...fakeResponse) (*propsheet.Form, propApply, *gFake) {
	t.Helper()
	sc, inst := newGConn(t, append(responses, policyCategoryReads()...)...)
	f, apply := loadPageG(t, policyCategoryPropPages(sc)[0], inst)
	return f, apply, inst
}

// categoryWrites is the category procedure calls sent, in order.
func categoryWrites(inst *gFake) []string {
	return slices.DeleteFunc(inst.Statements(), func(s string) bool { return !strings.Contains(s, "sp_syspolicy_") })
}

func TestPolicyCategoriesUnedited(t *testing.T) {
	f, apply, inst := loadCategories(t)
	g := plainGrid(t, f)
	for i, want := range []string{"Free|No|0|0", "Installed|Yes|1|0", "Subscribed|No|0|1", "Used|Yes|1|0"} {
		if got := strings.Join(g.Row(i), "|"); got != want {
			t.Errorf("row %d is %q, want %q", i, got, want)
		}
		g.SetSelectedRow(i)
		g.OnSelectRow(i)
		if ro := textRow(t, f, "Category name").ReadOnly(); ro != strings.HasPrefix(want, "Installed") {
			t.Errorf("%s: name read-only %v", want, ro)
		}
	}
	f.Commit()
	if err := apply(context.Background()); err != nil || f.Dirty() || len(categoryWrites(inst)) != 0 {
		t.Errorf("dirty %v, err %v, wrote %q", f.Dirty(), err, categoryWrites(inst))
	}
}

func TestPolicyCategoriesApply(t *testing.T) {
	f, apply, inst := loadCategories(t)
	g := plainGrid(t, f)
	selectGridRow(t, g, 0, "Free")
	clickButton(t, f, "Remove")
	selectGridRow(t, g, 0, "Used")
	editText(t, f, "Category name", " Naming ")
	editCheck(t, f, "Mandate for every database", false)
	editText(t, f, "New category name", "It's new")
	clickButton(t, f, "Add")
	f.Commit()
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	// The created category is read back by name, which the fake cannot answer.
	_ = apply(context.Background())
	got := categoryWrites(inst)
	want := [][]string{
		{"sp_syspolicy_delete_policy_category", "@name = N'Free'"},
		{"sp_syspolicy_update_policy_category", "@name = N'Used'", "@mandate_database_subscriptions = 0"},
		{"sp_syspolicy_rename_policy_category", "@name = N'Used'", "@new_name = N'Naming'"},
		{"sp_syspolicy_add_policy_category", "@name = N'It''s new'", "@mandate_database_subscriptions = 1"},
	}
	if len(got) != len(want) {
		t.Fatalf("sent %q", got)
	}
	for i, parts := range want {
		for _, p := range parts {
			if !strings.Contains(got[i], p) {
				t.Errorf("statement %d is %q, want %q in it", i, got[i], p)
			}
		}
	}
}

func TestPolicyCategoryInUseIsNotRemoved(t *testing.T) {
	f, _, _ := loadCategories(t)
	for _, name := range []string{"Installed", "Subscribed", "Used"} {
		selectGridRow(t, plainGrid(t, f), 0, name)
		clickButton(t, f, "Remove")
		if f.Dirty() || plainGrid(t, f).Row(3) == nil {
			t.Errorf("%s was taken off the list", name)
		}
	}
}

func TestPolicyCategoryNames(t *testing.T) {
	for _, tc := range []struct{ name, rename, want string }{
		{"empty", "  ", "every category needs a name"},
		{"taken", "used", "two categories are named"},
		{"too long", strings.Repeat("x", 129), "the server keeps 128"},
	} {
		f, _, _ := loadCategories(t)
		selectGridRow(t, plainGrid(t, f), 0, "Free")
		editText(t, f, "Category name", tc.rename)
		f.Commit()
		if err := f.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
	f, _, _ := loadCategories(t)
	editText(t, f, "New category name", "USED")
	clickButton(t, f, "Add")
	if plainGrid(t, f).Row(4) != nil {
		t.Error("Add took a listed name")
	}
}

func TestPolicyCategoriesFailureStops(t *testing.T) {
	f, apply, inst := loadCategories(t, fakeResponse{match: "sp_syspolicy_delete_policy_category", err: errors.New("in use")})
	selectGridRow(t, plainGrid(t, f), 0, "Free")
	clickButton(t, f, "Remove")
	selectGridRow(t, plainGrid(t, f), 0, "Used")
	editCheck(t, f, "Mandate for every database", false)
	f.Commit()
	if err := apply(context.Background()); err == nil || len(categoryWrites(inst)) != 1 {
		t.Errorf("err %v, sent %q", err, categoryWrites(inst))
	}
}

func TestManageCategoriesMenu(t *testing.T) {
	sc, _ := newGConn(t)
	for name, c := range map[string]*db.ServerConn{"sysadmin": sc, "no rights": deniedEverythingConn(t)} {
		n := policyLeaf(c, NodePolicyManagement, "", false)
		if !itemEnabled(itemNamed(t, n, "Manage Categories...")) {
			t.Errorf("%s: Manage Categories is withheld", name)
		}
	}
}
