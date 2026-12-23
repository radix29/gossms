package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
)

// The Object Explorer wiring for Management ▸ Policy Management. Statement text
// is gosmo's to test; these pin the system/user split, the labels, and what the
// menus offer on which object and to whom.

// Match text for gosmo's Policy Management reads.
const (
	policyConfigRead    = "FROM msdb.dbo.syspolicy_configuration"
	policyListRead      = "FROM   msdb.dbo.syspolicy_policies p"
	policyConditionRead = "FROM   msdb.dbo.syspolicy_conditions c"
)

var policyCreated = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

func policyConfig(enabled bool) fakeResponse {
	return fakeResponse{match: policyConfigRead, cols: 4, rows: [][]driver.Value{{enabled, int64(0), false, ""}}}
}

// policyRow is one row of the policy read.
func policyRow(id int64, name string, enabled, system bool, mode gosmo.PolicyEvaluationMode) []driver.Value {
	return []driver.Value{id, name, enabled, system, int64(mode), int64(1), "cond", "IDatabaseOptions",
		int64(0), "", int64(0), "", int64(0), "", "", "", "", "", "", "sa", policyCreated, "", nil}
}

func policyRows() fakeResponse {
	return fakeResponse{match: policyListRead, cols: 23, rows: [][]driver.Value{
		policyRow(1, "AlwaysOnHealth", false, true, gosmo.PolicyOnDemand),
		policyRow(20, "no_autoclose", false, false, gosmo.PolicyOnDemand),
		policyRow(21, "no_xp", true, false, gosmo.PolicyOnChangePrevent),
	}}
}

func policyConditionRows() fakeResponse {
	row := func(id int64, name string, system bool) []driver.Value {
		return []driver.Value{id, name, "IDatabaseOptions", "", "", system, int64(0), "", "sa", policyCreated, "", nil}
	}
	return fakeResponse{match: policyConditionRead, cols: 12, rows: [][]driver.Value{
		row(1, "IsHadrEnabled", true), row(30, "autoclose_off", false),
	}}
}

// policyLeaf is a policy or condition node under a folder, on sc.
func policyLeaf(sc *db.ServerConn, typ NodeType, name string, system bool) *explorerNode {
	n := opTestNode(sc, typ, "", name, "")
	n.data.DBName, n.data.IsSystem = "", system
	return n
}

func TestManagementListsPolicyManagementFirst(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config fakeResponse
		want   string
	}{
		{"on", policyConfig(true), "Policy Management"},
		{"off", policyConfig(false), "Policy Management (Disabled)"},
		{"unreadable", fakeResponse{match: policyConfigRead, err: errors.New("Msg 916")}, "Policy Management"},
	} {
		sc := newGConnEdition(t, 3, "16.0.4085.2", tc.config, rgConfig(true), rgStatus(false), mailStatus("STARTED"))
		children, err := loadManagementChildren(loaderCtx{ctx: context.Background(), sc: sc}, &explorerNode{})
		if err != nil {
			t.Fatal(err)
		}
		if n := children[0]; n.data.Type != NodePolicyManagement || n.label != tc.want {
			t.Errorf("%s: first child = %q, want %q", tc.name, n.label, tc.want)
		}
	}
	// Managed Instance has the rest of Management, without this.
	mi, _ := newGConnOnAzureMI(t, rgConfig(true), rgStatus(false), mailStatus("STARTED"))
	children, _ := loadManagementChildren(loaderCtx{ctx: context.Background(), sc: mi}, &explorerNode{})
	if len(children) == 0 || slices.ContainsFunc(children, func(n *explorerNode) bool { return isPolicyNode(n.data.Type) }) {
		t.Errorf("Managed Instance: Management = %v", labelsOfNodes(children))
	}
}

func TestPolicyFoldersSplitSystemFromUser(t *testing.T) {
	sc, _ := newGConn(t, policyRows(), policyConditionRows())
	l := loaderCtx{ctx: context.Background(), sc: sc}
	for _, tc := range []struct {
		folder NodeType
		want   []string
	}{
		{NodePolicyManagement, []string{"Policies", "Conditions", "Facets"}},
		{NodePolicies, []string{"System Policies", "no_autoclose (Disabled)", "no_xp"}},
		{NodeSystemPolicies, []string{"AlwaysOnHealth (Disabled)"}},
		{NodePolicyConditions, []string{"System Conditions", "autoclose_off"}},
		{NodeSystemPolicyConditions, []string{"IsHadrEnabled"}},
	} {
		children, err := childLoaders[tc.folder](l, &explorerNode{})
		if err != nil {
			t.Fatal(err)
		}
		if got := labelsOfNodes(children); !slices.Equal(got, tc.want) {
			t.Errorf("%s = %q, want %q", nodeTypeName(tc.folder), got, tc.want)
		}
		for _, n := range children {
			if isContainerNode(n.data.Type) {
				continue
			}
			system := tc.folder == NodeSystemPolicies || tc.folder == NodeSystemPolicyConditions
			if n.data.IsSystem != system || !n.data.CreateDate.Equal(policyCreated) {
				t.Errorf("%s: IsSystem %v, created %v", n.label, n.data.IsSystem, n.data.CreateDate)
			}
		}
	}
}

// Facets come from gosmo's catalogue: the server's table is refused to a policy
// administrator. SSMS shows 92, by display name.
func TestPolicyFacetsNeedNoRead(t *testing.T) {
	sc, inst := newGConn(t)
	before := inst.QueryCount()
	facets, err := loadPolicyFacetsChildren(loaderCtx{ctx: context.Background(), sc: sc}, &explorerNode{})
	if err != nil {
		t.Fatal(err)
	}
	if len(facets) != 92 {
		t.Errorf("%d facets, want 92", len(facets))
	}
	if !slices.ContainsFunc(facets, func(n *explorerNode) bool {
		return n.label == "Database Options" && n.data.Name == "IDatabaseOptions"
	}) {
		t.Error("no Database Options facet carrying its internal name")
	}
	if inst.QueryCount() != before {
		t.Error("listing the facets read the server")
	}
}

func TestPolicyMenusProtectSystemObjects(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	for _, tc := range []struct {
		typ    NodeType
		script string
	}{{NodePolicy, "Script Policy as"}, {NodePolicyCondition, "Script Condition as"}} {
		user := labelsOf(a.contextMenuItemsForNode(policyLeaf(sc, tc.typ, "mine", false)))
		for _, want := range []string{tc.script, "Rename...", "Delete..."} {
			if !slices.Contains(user, want) {
				t.Errorf("user object: no %q in %q", want, user)
			}
		}
		system := labelsOf(a.contextMenuItemsForNode(policyLeaf(sc, tc.typ, "theirs", true)))
		if !slices.Contains(system, tc.script) {
			t.Errorf("system object: no %q in %q", tc.script, system)
		}
		for _, bad := range []string{"Rename...", "Delete...", "Enable", "Disable"} {
			if slices.Contains(system, bad) {
				t.Errorf("system object offers %q", bad)
			}
		}
	}
}

// Enable is withheld from a policy evaluated on demand, which the server
// refuses to enable; Disable never is.
func TestPolicyToggleFollowsStateAndMode(t *testing.T) {
	sc, _ := newGConn(t)
	for _, tc := range []struct {
		enabled bool
		mode    gosmo.PolicyEvaluationMode
		label   string
		offered bool
	}{
		{false, gosmo.PolicyOnDemand, "Enable", false},
		{false, gosmo.PolicyOnSchedule, "Enable", true},
		{true, gosmo.PolicyOnChangePrevent, "Disable", true},
	} {
		n := policyLeaf(sc, NodePolicy, "p", false)
		n.data.IsEnabled, n.data.PolicyMode = tc.enabled, tc.mode
		if got := itemEnabled(itemNamed(t, n, tc.label)); got != tc.offered {
			t.Errorf("%v, enabled %v: %s offered = %v, want %v", tc.mode, tc.enabled, tc.label, got, tc.offered)
		}
	}
}

// Every write runs its own procedure on the named object, and a policy's
// delete takes the object set with it.
func TestPolicyWritesReachTheServer(t *testing.T) {
	for _, tc := range []struct {
		name string
		typ  NodeType
		run  func(a *App, sc *db.ServerConn, n *explorerNode)
		want string
	}{
		{"delete policy", NodePolicy, func(a *App, _ *db.ServerConn, n *explorerNode) { a.deleteObject(n) }, "sp_syspolicy_delete_object_set"},
		{"delete condition", NodePolicyCondition, func(a *App, _ *db.ServerConn, n *explorerNode) { a.deleteObject(n) }, "sp_syspolicy_delete_condition @name = N'x'"},
		{"disable policy", NodePolicy, func(a *App, sc *db.ServerConn, n *explorerNode) {
			n.data.IsEnabled = true
			a.togglePolicy(sc, n)
		}, "sp_syspolicy_update_policy @name = N'x'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			// Alter reads the policy back after writing.
			back := policyRow(20, "x", false, false, gosmo.PolicyOnChangeLogOnly)
			sc, inst := newGConn(t, fakeResponse{match: policyListRead, cols: len(back), rows: [][]driver.Value{back}})
			tc.run(a, sc, policyLeaf(sc, tc.typ, "x", false))
			if strings.HasPrefix(tc.name, "delete") {
				answerDelete(t, a, false)
			} else {
				answerConfirm(t, a, false)
			}
			waitAndDrain(t, a)
			if got := strings.Join(inst.Statements(), "\n"); !strings.Contains(got, tc.want) {
				t.Errorf("statements %q, want one with %q", got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		typ  NodeType
		want string
	}{{NodePolicy, "sp_syspolicy_rename_policy"}, {NodePolicyCondition, "sp_syspolicy_rename_condition"}} {
		sc, inst := newGConn(t)
		if err := objectOps[tc.typ].rename(context.Background(), sc, nodeData{Type: tc.typ, Name: "x"}, "y"); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(inst.Statements(), "\n"); !strings.Contains(got, tc.want+" @name = N'x', @new_name = N'y'") {
			t.Errorf("rename sent %q", got)
		}
	}
}

// The procedures would cut the name short, and gossms report the full one.
func TestPolicyNameTooLongIsRefused(t *testing.T) {
	long := strings.Repeat("n", 129)
	for _, typ := range []NodeType{NodePolicy, NodePolicyCondition} {
		a := newTestApp()
		sc, inst := newGConn(t)
		a.runRename(sc, policyLeaf(sc, typ, "x", false), objectOpFor(typ), "x", long)
		waitAndDrain(t, a)
		// The reason comes before the name, which runs off the status bar.
		reason, _, _ := strings.Cut(a.statusText, long)
		if !strings.HasPrefix(reason, "Rename failed") || !strings.Contains(reason, "longer than 128") {
			t.Errorf("%v: status %q", typ, a.statusText)
		}
		if got := strings.Join(inst.Statements(), "\n"); strings.Contains(got, "sp_syspolicy_rename") {
			t.Errorf("%v: sent %q", typ, got)
		}
	}
}
