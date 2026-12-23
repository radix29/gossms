package tui

import (
	"database/sql/driver"
	"slices"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
)

func policyDetail(t *testing.T, sc *db.ServerConn, data nodeData) (cols []string, rows [][]string, objs []nodeData) {
	t.Helper()
	cols, rows, err := fetchNodeDetails(t.Context(), sc, &explorerNode{data: data}, &objs)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if len(r) != len(cols) {
			t.Errorf("%s: row %q has %d cells for %d columns", nodeTypeName(data.Type), r, len(r), len(cols))
		}
	}
	return cols, rows, objs
}

// Each folder's grid lists the tree's children, in its order and by its keys:
// that is what makes a row drill into its node.
func TestPolicyFolderDetailsMatchTheTree(t *testing.T) {
	sc, _ := newGConn(t, policyRows(), policyConditionRows())
	filter := &nodeFilter{criteria: []filterCriterion{{prop: filterProps(NodePolicies)[0], op: opContains, value: "no_xp"}}}
	for _, data := range []nodeData{
		{Type: NodePolicies}, {Type: NodeSystemPolicies}, {Type: NodePolicyConditions},
		{Type: NodeSystemPolicyConditions}, {Type: NodePolicyFacets}, {Type: NodePolicies, Filter: filter},
	} {
		_, rows, objs := policyDetail(t, sc, data)
		children, err := childLoaders[data.Type](loaderCtx{ctx: t.Context(), sc: sc}, &explorerNode{data: data})
		if err != nil {
			t.Fatal(err)
		}
		children = filterChildren(data.Filter, children)
		if len(rows) != len(children) || len(objs) != len(children) {
			t.Fatalf("%s: %d rows, %d objects, %d children", nodeTypeName(data.Type), len(rows), len(objs), len(children))
		}
		for i, c := range children {
			if objs[i].key() != c.data.key() || objs[i].IsSystem != c.data.IsSystem || objs[i].dimmed() != c.data.dimmed() {
				t.Errorf("%s row %d = %+v, tree has %+v", nodeTypeName(data.Type), i, objs[i], c.data)
			}
		}
	}
}

func TestPolicyFolderDetailCells(t *testing.T) {
	const expr = `<Operator><TypeClass>Bool</TypeClass><OpType>EQ</OpType><Count>2</Count>` +
		`<Attribute><TypeClass>Bool</TypeClass><Name>AutoClose</Name></Attribute>` +
		`<Function><TypeClass>Bool</TypeClass><FunctionType>False</FunctionType><ReturnType>Bool</ReturnType><Count>0</Count></Function></Operator>`
	cond := func(id int64, name, facet, expr string) []driver.Value {
		return []driver.Value{id, name, facet, expr, "", false, int64(0), "", "sa", policyCreated, "", nil}
	}
	sc, _ := newGConn(t, policyRows(), fakeResponse{match: policyConditionRead, cols: 12, rows: [][]driver.Value{
		cond(30, "autoclose_off", "IDatabaseOptions", expr),
		cond(31, "newer", "IFromTheFuture", "<not\nxml"),
	}})
	created := formatSQLDate(policyCreated)

	_, rows, _ := policyDetail(t, sc, nodeData{Type: NodePolicies})
	if want := []string{"no_xp", "Enabled", "On change: prevent", "<Default>", "cond", "Database Options", created}; !slices.Equal(rows[2], want) {
		t.Errorf("policy row = %q, want %q", rows[2], want)
	}
	_, rows, _ = policyDetail(t, sc, nodeData{Type: NodePolicyConditions})
	if want := []string{"autoclose_off", "Database Options", "@AutoClose = False", created}; !slices.Equal(rows[1], want) {
		t.Errorf("condition row = %q, want %q", rows[1], want)
	}
	// An unknown facet keeps its internal name, an unreadable expression its text.
	if want := []string{"newer", "IFromTheFuture", "<not xml", created}; !slices.Equal(rows[2], want) {
		t.Errorf("condition row = %q, want %q", rows[2], want)
	}
}

func TestPolicyFacetDetailListsItsDependents(t *testing.T) {
	sc, _ := newGConn(t, policyRows(), policyConditionRows())
	dependents := func(facet string) (got []string) {
		_, rows, objs := policyDetail(t, sc, nodeData{Type: NodePolicyFacet, Name: facet})
		if len(objs) != 0 {
			t.Errorf("%s: dependents are row objects, so the pane would offer Delete", facet)
		}
		node := &explorerNode{data: nodeData{Type: NodePolicyFacet}}
		seen := map[detailRowID]bool{}
		for i, r := range rows {
			if r[0] == policyDependentCondition || r[0] == policyDependentPolicy {
				got = append(got, r[0]+": "+r[1])
			}
			id := detailRowIDOf(node, rows, nil, i)
			if seen[id] {
				t.Errorf("%s: row %q shares its identity with another", facet, r)
			}
			seen[id] = true
		}
		return got
	}
	want := []string{
		"Dependent condition: IsHadrEnabled", "Dependent condition: autoclose_off",
		"Dependent policy: AlwaysOnHealth (Disabled)", "Dependent policy: no_autoclose (Disabled)", "Dependent policy: no_xp",
	}
	if got := dependents("IDatabaseOptions"); !slices.Equal(got, want) {
		t.Errorf("Database Options: %q, want %q", got, want)
	}
	if got, want := dependents("Login"), []string{"Dependent condition: None", "Dependent policy: None"}; !slices.Equal(got, want) {
		t.Errorf("Login: %q, want %q", got, want)
	}
}

// A write to a policy or condition drops the cached panes that name it, on its
// own connection only.
func TestPolicyWritesStaleTheDetailsNamingThem(t *testing.T) {
	for _, tc := range []struct {
		name  string
		write func(a *App, sc *db.ServerConn, n *explorerNode)
		typ   NodeType
		stale []NodeType
	}{
		{"toggle policy", func(a *App, sc *db.ServerConn, n *explorerNode) {
			n.data.IsEnabled = true
			a.togglePolicy(sc, n)
		}, NodePolicy, []NodeType{NodePolicyFacet}},
		{"delete condition", func(a *App, _ *db.ServerConn, n *explorerNode) { a.deleteObject(n) },
			NodePolicyCondition, []NodeType{NodePolicies, NodeSystemPolicies, NodePolicyFacet}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.detailBrowser = NewDetailBrowser("test")
			back := policyRow(20, "x", false, false, gosmo.PolicyOnChangeLogOnly)
			sc, _ := newGConn(t, fakeResponse{match: policyListRead, cols: len(back), rows: [][]driver.Value{back}})
			other, _ := newGConn(t)
			types := []NodeType{NodePolicies, NodeSystemPolicies, NodePolicyFacet, NodePolicyFacets}
			nodes := map[NodeType]*explorerNode{}
			for _, typ := range types {
				nodes[typ] = policyLeaf(sc, typ, "", false)
				a.detailBrowser.cache[nodes[typ]] = &detailResult{}
			}
			elsewhere := policyLeaf(other, NodePolicyFacet, "", false)
			a.detailBrowser.cache[elsewhere] = &detailResult{}

			tc.write(a, sc, policyLeaf(sc, tc.typ, "x", false))
			if strings.HasPrefix(tc.name, "delete") {
				answerDelete(t, a, false)
			} else {
				answerConfirm(t, a, false)
			}
			waitAndDrain(t, a)
			for _, typ := range types {
				_, cached := a.detailBrowser.cache[nodes[typ]]
				if want := !slices.Contains(tc.stale, typ); cached != want {
					t.Errorf("%s cached = %v, want %v", nodeTypeName(typ), cached, want)
				}
			}
			if a.detailBrowser.cache[elsewhere] == nil {
				t.Error("another server's facet was dropped")
			}
		})
	}
}
