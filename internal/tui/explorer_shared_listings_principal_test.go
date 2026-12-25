package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/tuikit/propsheet"
)

func TestTablesSharedRoleMembersSaveRetiresVisibility(t *testing.T) {
	for _, outcome := range []string{"OK", "Apply", "user-membership", "failure", "partial", "cancelled"} {
		t.Run(outcome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				membership := membershipResponses()
				for i := range membership {
					switch membership[i].match {
					case "FROM   sys.database_role_members rm":
						membership[i].rows = membership[i].rows[:1]
					case "r.type = 'R'":
						membership[i].rows[2][4] = jsonNames("alice")
					case principalsListRead:
						membership[i].rows[2][13] = jsonNames("alice")
					}
				}
				responses := append([]fakeResponse{
					{match: "WHERE  r.type = 'R' AND r.name = @p1", arg: "salesrole", err: errors.New("General is not under test")},
					{match: "sp.sid = dp.sid", arg: "carol", err: errors.New("General is not under test")},
				}, membership...)
				for i, match := range []string{
					"AND t.is_ms_shipped = 1",
					"AND t.is_ms_shipped = 0 AND t.is_filetable = 1",
					"AND t.is_ms_shipped = 0 AND t.is_external = 1",
					"AND t.is_ms_shipped = 0 AND (t.is_node = 1 OR t.is_edge = 1)",
				} {
					name := []string{"SystemEntry", "FileEntry", "ExternalEntry", "GraphEntry"}[i]
					family := tablesListResp(tableRow(10+i, "dbo", name, i == 0, i == 1, i == 2, i == 3))
					family.match = match
					responses = append(responses, family)
				}
				responses = append(responses,
					dbByNameResp("otherdb", 6),
					tablesPresenceResp(true, true, true, true),
					tablesListResp(tableRow(1, "dbo", "VisibleA")),
					fakeResponse{match: "SUM(p.rows)", cols: 2},
					fakeResponse{match: "AS reserved_kb", cols: 7},
				)
				if outcome == "failure" {
					responses = append([]fakeResponse{{match: "ADD MEMBER [carol]", err: errRefused}}, responses...)
				}
				if outcome == "partial" {
					responses = append([]fakeResponse{{match: "ADD MEMBER [bob]", err: errRefused}}, responses...)
				}
				if outcome == "cancelled" {
					responses = append([]fakeResponse{{match: "ADD MEMBER [carol]", blockExec: make(chan struct{})}}, responses...)
					// A cancelled write may have changed any right: the server's are read again.
					responses = append(responses, capabilityResponses(true, nil, nil, nil, nil)...)
				}
				sc, inst := newGConn(t, responses...)
				other, _ := newGConn(t, responses...)
				a, folder := sharedTableApp(t, sc, NodeTables)
				a.connections = append(a.connections, sc, other)
				installDialog(a, NewPropDialog(a))
				root := folder.Parent
				nodes := []*explorerNode{folder}
				for _, kind := range []NodeType{NodeSystemTables, NodeFileTables, NodeExternalTables, NodeGraphTables} {
					nodes = append(nodes, &explorerNode{label: nodeTypeName(kind), data: nodeData{
						Type: kind, DBName: "appdb", conn: sc,
					}})
				}
				nodes = append(nodes,
					&explorerNode{label: "other database", data: nodeData{Type: NodeTables, DBName: "otherdb", conn: sc}},
					&explorerNode{label: "other connection", data: nodeData{Type: NodeTables, DBName: "appdb", conn: other}},
				)
				a.explorer.SetChildren(root, nodes)
				raw := make([]*listingRaw, len(nodes))
				for i, node := range nodes {
					a.detailBrowser.ShowNodeDetails(a, node)
					drainUntil(t, a, a.detailBrowser.run.Idle, "old Details raw")
					raw[i] = a.detailBrowser.cache[node].raw
					if raw[i] == nil || node.Loaded {
						t.Fatal("fixture must hold raw without expanding the tree")
					}
				}
				a.detailBrowser.ShowNodeDetails(a, nil)
				page := 1
				if outcome == "user-membership" {
					a.showUserPropertiesFor(sc, "appdb", "carol")
					page = 2
				} else {
					a.showRolePropertiesFor(sc, "appdb", "salesrole")
				}
				d := a.propDialog()
				d.SelectPage(page)
				drainUntil(t, a, func() bool {
					return len(d.pageRuns) == 0 && d.PageState(page) == propsheet.PageReady
				}, "actual Role Members page")
				form := d.PageForm(page)
				if outcome == "user-membership" {
					toggleByName(t, toggleGrid(t, form), "salesrole", 0)
				} else {
					chooseSelect(t, form, "Add member", "carol")
					clickButton(t, form, "Add")
				}
				if outcome == "partial" {
					chooseSelect(t, form, "Add member", "bob")
					clickButton(t, form, "Add")
				}
				// The catalog answer after a committed membership addition exposes B.
				fresh := slices.Clone(responses)
				wantVisible := outcome == "OK" || outcome == "Apply" || outcome == "user-membership" || outcome == "partial"
				if wantVisible {
					for i := range fresh {
						if fresh[i].match == tablesListResp().match {
							fresh[i] = tablesListResp(tableRow(1, "dbo", "VisibleA"), tableRow(2, "dbo", "NewlyVisibleB"))
						}
					}
				}
				inst.OnExec("ADD MEMBER [carol]", func(gosmotest.Query) gosmotest.Result {
					inst.Rescript(fresh)
					return gosmotest.Result{}
				})
				runAndWait(t, d, func() {
					if outcome == "Apply" {
						d.OnApply()
					} else {
						d.OnOK()
					}
					if outcome == "cancelled" {
						drainUntil(t, a, func() bool {
							return len(statementsContaining(inst, "ADD MEMBER")) == 1
						}, "membership Exec to block")
						d.OnCancelApply()
					}
				})
				drainUntil(t, a, func() bool { return len(d.pageRuns) == 0 }, "post-save page reload")
				writes := statementsContaining(inst, "ADD MEMBER")
				wantWrites := 1
				if outcome == "partial" {
					wantWrites = 2
				}
				if len(writes) != wantWrites {
					t.Fatalf("actual Members write path: %q", writes)
				}
				if len(inst.StatementsIn("appdb")) != wantWrites ||
					!strings.Contains(writes[0], "ALTER ROLE [salesrole] ADD MEMBER [carol]") {
					t.Fatalf("membership saved the wrong role/member/database: %q", writes)
				}
				if outcome == "partial" && !strings.Contains(writes[1], "ALTER ROLE [salesrole] ADD MEMBER [bob]") {
					t.Fatalf("partial case did not reach the second membership write: %q", writes)
				}
				for i, old := range raw {
					wantRetired := outcome != "failure" && i < 5
					if old.source.retired != wantRetired {
						t.Errorf("scope %d: raw retired=%t, want %t", i, old.source.retired, wantRetired)
					}
					if !wantRetired {
						if cached := a.detailBrowser.cache[nodes[i]]; cached == nil || cached.raw != old ||
							!a.listingSourceLive(old.source) {
							t.Errorf("scope %d: unrelated/noncommitting source was not preserved", i)
						}
					}
				}
				before := len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)"))
				folder.Expanded = true
				a.loadChildren(folder)
				drainUntil(t, a, func() bool { return folder.Loaded }, "first actual tree expansion")
				found := slices.ContainsFunc(folder.Children, func(n *explorerNode) bool {
					return n.data.Type == NodeTable && n.data.Name == "NewlyVisibleB"
				})
				if found != wantVisible {
					t.Errorf("first expansion contains newly visible table=%t, want %t", found, wantVisible)
				}
				wantReads := before
				if outcome != "failure" {
					wantReads++
				}
				if got := len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")); got != wantReads {
					t.Errorf("listing reads=%d, want %d", got, wantReads)
				}
				d.Dismiss()
			})
		})
	}
}

func TestTablesSharedDatabasePrincipalDependencyScope(t *testing.T) {
	for _, source := range []NodeType{NodeDatabase, NodeUser, NodeUsers, NodeDatabaseRole, NodeDatabaseRoles,
		NodeApplicationRole, NodeApplicationRoles, NodeSchema, NodeSchemas} {
		t.Run(nodeTypeName(source), func(t *testing.T) {
			match := principalDetailDependents(nodeData{Type: source, DBName: "appdb"})
			for _, kind := range []NodeType{NodeTables, NodeSystemTables, NodeFileTables, NodeExternalTables, NodeGraphTables,
				NodeViews, NodeSystemViews, NodeStoredProcedures, NodeSystemProcedures,
				NodeFunctions, NodeSystemFunctions, NodeExternalFunctions, NodeUsers} {
				for _, db := range []string{"appdb", "otherdb"} {
					for _, grouped := range []bool{false, true} {
						data := nodeData{Type: kind, DBName: db}
						if grouped {
							data.Type, data.GroupOf = NodeSchemaGroup, kind
						}
						if got, want := match(data), db == "appdb"; got != want {
							t.Errorf("kind=%v db=%s grouped=%t: dependency=%t, want %t", kind, db, grouped, got, want)
						}
					}
				}
			}
			if match(nodeData{Type: NodeSequences, DBName: "appdb"}) {
				t.Fatal("expanded shared-listing policy into an unrelated family")
			}
		})
	}
}
