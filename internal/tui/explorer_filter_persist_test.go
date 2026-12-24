package tui

import (
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

func nameFilter(value string) *nodeFilter {
	return &nodeFilter{criteria: []filterCriterion{{prop: nameProp(), op: opContains, value: value}}}
}

// filterObjects is the Detail Browser's half of the filter: its loaders hold
// gosmo objects rather than *explorerNode, so filterChildren can't be reused.
// The pane used to list the whole folder while the tree beside it showed the
// filtered one.
func TestFilterObjectsDropsRejectedObjects(t *testing.T) {
	node := &explorerNode{data: nodeData{Type: NodeTables, Filter: nameFilter("cust")}}
	tables := []*gosmo.Table{
		{Schema: "Sales", Name: "Customer"},
		{Schema: "dbo", Name: "Orders"},
		{Schema: "dbo", Name: "CustomerArchive"},
	}
	key := func(tb *gosmo.Table) nodeData {
		return nodeData{Name: tb.Name, Schema: tb.Schema, CreateDate: tb.CreateDate, IsMemoryOptimized: tb.IsMemoryOptimized}
	}

	got := filterObjects(node.data.Filter, tables, key)
	want := []string{"Customer", "CustomerArchive"}
	if len(got) != len(want) {
		t.Fatalf("kept %d tables, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Name != w {
			t.Errorf("kept[%d] = %q, want %q", i, got[i].Name, w)
		}
	}

	node.data.Filter = nil
	if len(filterObjects(node.data.Filter, tables, key)) != len(tables) {
		t.Error("an unfiltered folder must keep every object")
	}
}

// Every criterion a folder offers has to reach filterObjects, not just Name:
// the Tables folder's Creation Date and Is Memory Optimized come off the
// gosmo object, and a key function that dropped either would filter the tree
// and the detail pane differently.
func TestFilterObjectsReadsEveryTableProperty(t *testing.T) {
	made := time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC)
	tables := []*gosmo.Table{
		{Schema: "dbo", Name: "Hot", CreateDate: made, IsMemoryOptimized: true},
		{Schema: "dbo", Name: "Cold", CreateDate: made.AddDate(0, 0, 1)},
	}
	key := func(tb *gosmo.Table) nodeData {
		return nodeData{Name: tb.Name, Schema: tb.Schema, CreateDate: tb.CreateDate, IsMemoryOptimized: tb.IsMemoryOptimized}
	}
	for _, c := range []filterCriterion{
		{prop: dateProp(), op: opOn, value: "2026-03-04"},
		{prop: memProp(), op: opEquals, value: "True"},
		{prop: schemaProp(), op: opEquals, value: "dbo"},
	} {
		node := &explorerNode{data: nodeData{Type: NodeTables, Filter: &nodeFilter{criteria: []filterCriterion{c}}}}
		got := filterObjects(node.data.Filter, tables, key)
		if c.prop.id == fpSchema {
			if len(got) != 2 {
				t.Errorf("Schema equals dbo kept %d tables, want 2", len(got))
			}
			continue
		}
		if len(got) != 1 || got[0].Name != "Hot" {
			t.Errorf("%s %v %q kept %v, want just Hot", c.prop.name, c.op, c.value, got)
		}
	}
}

func filteredTablesNode(sc *db.ServerConn, dbName string) *explorerNode {
	return &explorerNode{
		label: "Tables",
		data:  nodeData{Type: NodeTables, DBName: dbName, conn: sc},
	}
}

// A filter must outlive the node holding it: disconnecting drops the whole
// subtree, and reconnecting builds fresh nodes that would otherwise come back
// unfiltered.
func TestSavedFilterSurvivesAReconnect(t *testing.T) {
	a := newTestApp()
	sc := addTestConn(a, "server-one")
	node := filteredTablesNode(sc, "HealthClinic")
	a.applyNodeFilter(node, nameFilter("cust"))

	// A fresh connection to the same server, and the fresh nodes its expand
	// would build — one Tables folder in the same database, one in another.
	sc2 := &db.ServerConn{Opts: config.Connection{Server: "server-one"}}
	same := filteredTablesNode(sc2, "HealthClinic")
	other := filteredTablesNode(sc2, "Northwind")
	a.restoreFilters(sc2, []*explorerNode{same, other})

	if !same.data.Filter.active() {
		t.Error("the same folder on a reconnect came back unfiltered")
	}
	if other.data.Filter.active() {
		t.Errorf("a different database's Tables folder picked up the filter: %s", other.data.Filter.summary())
	}

	// A different server must not inherit it either.
	elsewhere := filteredTablesNode(&db.ServerConn{Opts: config.Connection{Server: "server-two"}}, "HealthClinic")
	a.restoreFilters(elsewhere.data.conn, []*explorerNode{elsewhere})
	if elsewhere.data.Filter.active() {
		t.Error("another server's Tables folder picked up the filter")
	}
}

// Remove Filter has to forget the saved copy too, or the filter comes back
// on the next reconnect after the user cleared it.
func TestRemovingAFilterForgetsIt(t *testing.T) {
	a := newTestApp()
	sc := addTestConn(a, "server-one")
	node := filteredTablesNode(sc, "HealthClinic")

	a.applyNodeFilter(node, nameFilter("cust"))
	a.applyNodeFilter(node, nil)

	fresh := filteredTablesNode(sc, "HealthClinic")
	a.restoreFilters(sc, []*explorerNode{fresh})
	if fresh.data.Filter.active() {
		t.Errorf("a removed filter came back on reload: %s", fresh.data.Filter.summary())
	}
	if len(a.savedFilters) != 0 {
		t.Errorf("savedFilters holds %d entries after Remove Filter, want 0", len(a.savedFilters))
	}
}

// A table's own Triggers folder and its database's are the same NodeType in
// the same database — only Schema and TableName tell them apart, so both must
// be in the key.
func TestSavedFilterKeyDistinguishesTableScopedFolders(t *testing.T) {
	a := newTestApp()
	sc := addTestConn(a, "server-one")
	onTable := &explorerNode{
		data: nodeData{Type: NodeTriggers, DBName: "HealthClinic", Schema: "Sales", TableName: "Customer", conn: sc},
	}
	a.applyNodeFilter(onTable, nameFilter("audit"))

	onDatabase := &explorerNode{data: nodeData{Type: NodeTriggers, DBName: "HealthClinic", conn: sc}}
	otherTable := &explorerNode{
		data: nodeData{Type: NodeTriggers, DBName: "HealthClinic", Schema: "Sales", TableName: "Orders", conn: sc},
	}
	a.restoreFilters(sc, []*explorerNode{onDatabase, otherTable})

	if onDatabase.data.Filter.active() {
		t.Error("the database-scoped Triggers folder inherited a table's filter")
	}
	if otherTable.data.Filter.active() {
		t.Error("another table's Triggers folder inherited the filter")
	}
}

func TestSavedFiltersUseProductionTableAndViewFolderOwners(t *testing.T) {
	for _, view := range []bool{false, true} {
		t.Run(map[bool]string{false: "table", true: "view"}[view], func(t *testing.T) {
			a := newTestApp()
			sc, _ := newGConn(t)
			build := func(name string, asView bool) *explorerNode {
				owner := &explorerNode{data: nodeData{
					Type: NodeTable, DBName: "appdb", Schema: "sales", Name: name, conn: sc,
				}}
				loader := loadTableChildren
				if asView {
					owner.data.Type = NodeView
					loader = loadViewChildren
				}
				children, err := loader(loaderCtx{ctx: t.Context(), sc: sc}, owner)
				if err != nil {
					t.Fatal(err)
				}
				for _, child := range children {
					if child.data.Type == NodeTriggers {
						child.Parent = owner
						return child
					}
				}
				t.Fatal("production loader omitted Triggers")
				return nil
			}
			first := build("First", false)
			second := build("Second", view)
			f1, f2 := nameFilter("audit"), nameFilter("update")
			a.rememberFilter(sc, first.data, f1)
			a.restoreFilters(sc, []*explorerNode{second})
			if second.data.Filter.active() {
				t.Fatal("another owner's production folder inherited the filter")
			}
			a.rememberFilter(sc, second.data, f2)
			reconnected := &db.ServerConn{Opts: sc.Opts}
			first, second = build("First", false), build("Second", view)
			a.restoreFilters(reconnected, []*explorerNode{first, second})
			if first.data.Filter != f1 || second.data.Filter != f2 {
				t.Fatal("independent owner filters did not survive reconnect")
			}
			a.rememberFilter(sc, first.data, nil)
			first, second = build("First", false), build("Second", view)
			a.restoreFilters(sc, []*explorerNode{first, second})
			if first.data.Filter.active() || second.data.Filter != f2 {
				t.Fatal("clearing one owner's filter changed another owner's filter")
			}
		})
	}
}

// restoredFilter is the filter a freshly loaded folder d comes back with.
func restoredFilter(a *App, sc *db.ServerConn, d nodeData) *nodeFilter {
	fresh := &explorerNode{data: d}
	a.restoreFilters(sc, []*explorerNode{fresh})
	return fresh.data.Filter
}

// Renaming a database takes its folders' remembered filters to the new name;
// dropping it forgets them, so a later database of that name opens unfiltered.
func TestDatabaseRenameAndDropFollowTheFilters(t *testing.T) {
	a := newTestApp()
	sc, inst := newGConn(t, detachAccessResponse())
	node := opTestNode(sc, NodeDatabase, "", "appdb", "")
	folder := func(dbName string) nodeData { return nodeData{Type: NodeTables, DBName: dbName} }
	triggers := func(dbName string) nodeData {
		return nodeData{Type: NodeTriggers, DBName: dbName, Schema: "sales", Name: "Orders"}
	}
	f, onTable, other, stale := nameFilter("cust"), nameFilter("audit"), nameFilter("ord"), nameFilter("old")
	// The server's collation is case-insensitive, so this is appdb.
	a.rememberFilter(sc, folder("AppDB"), f)
	a.rememberFilter(sc, triggers("appdb"), onTable)
	a.rememberFilter(sc, folder("otherdb"), other)
	// Left by a database dropped outside gossms: the renamed one is not it.
	a.rememberFilter(sc, nodeData{Type: NodeViews, DBName: "store"}, stale)
	elsewhere := &db.ServerConn{Opts: config.Connection{Server: "server-two"}}
	a.rememberFilter(elsewhere, folder("appdb"), other)

	a.renameObject(node)
	answerPrompt(t, a, "store")
	answerConfirm(t, a, false)
	drainUntil(t, a, func() bool { return !a.progressDialog().Running() }, "the database rename")
	if got := strings.Join(inst.Statements(), "\n"); !strings.Contains(got, "MODIFY NAME = [store]") {
		t.Fatalf("the database was not renamed: %s", got)
	}
	for _, c := range []struct {
		what string
		sc   *db.ServerConn
		d    nodeData
		want *nodeFilter
	}{
		{"the old name", sc, folder("AppDB"), nil},
		{"the new name", sc, folder("store"), f},
		{"a table's triggers under the new name", sc, triggers("store"), onTable},
		{"the new name's earlier owner", sc, nodeData{Type: NodeViews, DBName: "store"}, nil},
		{"another database", sc, folder("otherdb"), other},
		{"another server", elsewhere, folder("appdb"), other},
	} {
		if got := restoredFilter(a, c.sc, c.d); got != c.want {
			t.Errorf("after the rename, %s: filter %v, want %v", c.what, got, c.want)
		}
	}

	dropped := opTestNode(sc, NodeDatabase, "", "store", "").data
	dropped.DBName = "store"
	a.runDeletes(sc, []nodeData{dropped}, []*objectOp{objectOpFor(NodeDatabase)}, false, func() {
		if restoredFilter(a, sc, folder("store")) != nil {
			t.Error("the folder reload ran before the filters were forgotten")
		}
	})
	drainUntil(t, a, func() bool { return !a.progressDialog().Running() }, "the database drop")
	if restoredFilter(a, sc, folder("store")) != nil || restoredFilter(a, sc, triggers("store")) != nil {
		t.Error("a dropped database's filters are still remembered")
	}
	if restoredFilter(a, sc, folder("otherdb")) != other {
		t.Error("the drop forgot another database's filter")
	}
}

// A rename the server refused leaves the filters where they are.
func TestFailedRenameKeepsTheFilters(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t, fakeResponse{match: "sp_rename", err: errors.New("refused")})
	triggers := nodeData{Type: NodeTriggers, DBName: "appdb", Schema: "sales", Name: "Orders"}
	f := nameFilter("audit")
	a.rememberFilter(sc, triggers, f)
	a.runRename(sc, opTestNode(sc, NodeTable, "sales", "Orders", ""), objectOpFor(NodeTable), "Orders", "Invoices")
	drainUntil(t, a, func() bool { return !a.progressDialog().Running() }, "the failed rename")
	if !strings.Contains(a.statusText, "Rename failed") {
		t.Fatalf("status = %q, want the rename to fail", a.statusText)
	}
	if restoredFilter(a, sc, triggers) != f {
		t.Error("a failed rename lost the filter")
	}
}

// A table's or view's Triggers folder keeps its filter through Rename and Move
// to Schema, and loses it with the object.
func TestTableRenameMoveAndDropFollowTheTriggersFilter(t *testing.T) {
	for _, typ := range []NodeType{NodeTable, NodeView} {
		t.Run(objectOpFor(typ).noun, func(t *testing.T) {
			a := newTestApp()
			sc, _ := opTestConn(t)
			op := objectOpFor(typ)
			triggers := func(schema, name string) nodeData {
				return nodeData{Type: NodeTriggers, DBName: "appdb", Schema: schema, Name: name}
			}
			tables := nodeData{Type: NodeTables, DBName: "appdb"}
			f, other, onFolder := nameFilter("audit"), nameFilter("log"), nameFilter("ord")
			a.rememberFilter(sc, triggers("sales", "Orders"), f)
			a.rememberFilter(sc, triggers("dbo", "Orders"), other)
			a.rememberFilter(sc, tables, onFolder)
			check := func(after string, at nodeData, want *nodeFilter, gone nodeData) {
				t.Helper()
				if got := restoredFilter(a, sc, at); got != want {
					t.Errorf("after the %s, %s.%s: filter %v, want %v", after, at.Schema, at.Name, got, want)
				}
				if got := restoredFilter(a, sc, gone); got != nil {
					t.Errorf("after the %s, %s.%s still has filter %v", after, gone.Schema, gone.Name, got)
				}
				if restoredFilter(a, sc, triggers("dbo", "Orders")) != other || restoredFilter(a, sc, tables) != onFolder {
					t.Errorf("the %s touched another folder's filter", after)
				}
			}
			wait := func(what string) {
				t.Helper()
				drainUntil(t, a, func() bool { return !a.progressDialog().Running() }, what)
			}

			a.runRename(sc, opTestNode(sc, typ, "sales", "Orders", ""), op, "Orders", "Invoices")
			wait("the rename")
			check("rename", triggers("sales", "Invoices"), f, triggers("sales", "Orders"))

			a.confirmMoveToSchema(sc, opTestNode(sc, typ, "sales", "Invoices", ""), op, "archive")
			answerConfirm(t, a, false)
			wait("the move")
			check("move", triggers("archive", "Invoices"), f, triggers("sales", "Invoices"))

			a.runDeletes(sc, []nodeData{opTestNode(sc, typ, "archive", "Invoices", "").data}, []*objectOp{op}, false, func() {})
			wait("the drop")
			check("drop", triggers("archive", "Invoices"), nil, triggers("sales", "Orders"))
		})
	}
}

// Only what a stopped batch dropped is forgotten: the object whose drop failed
// is still there, filter included.
func TestPartialDeleteForgetsOnlyTheDroppedFilters(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t, fakeResponse{match: "DROP TABLE [sales].[Beta]", err: errors.New("refused")})
	op := objectOpFor(NodeTable)
	alpha, beta := opTestNode(sc, NodeTable, "sales", "Alpha", "").data, opTestNode(sc, NodeTable, "sales", "Beta", "").data
	triggers := func(n nodeData) nodeData {
		return nodeData{Type: NodeTriggers, DBName: n.DBName, Schema: n.Schema, Name: n.Name}
	}
	f := nameFilter("audit")
	a.rememberFilter(sc, triggers(alpha), f)
	a.rememberFilter(sc, triggers(beta), f)
	a.runDeletes(sc, []nodeData{alpha, beta}, []*objectOp{op, op}, false, func() {})
	drainUntil(t, a, func() bool { return !a.progressDialog().Running() }, "the partial delete")
	if restoredFilter(a, sc, triggers(alpha)) != nil {
		t.Error("the dropped table's filter is still remembered")
	}
	if restoredFilter(a, sc, triggers(beta)) != f {
		t.Error("the table still there lost its filter")
	}
}

// A resource pool's Workload Groups filter ends with the pool; an external
// pool of the same name is another object.
func TestResourcePoolDropForgetsItsGroupsFilter(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t, rgConfig(true), rgStatus(false))
	groups := func(pool string) nodeData { return nodeData{Type: NodeWorkloadGroups, RGPool: pool} }
	f, other := nameFilter("rpt"), nameFilter("etl")
	a.rememberFilter(sc, groups("Reports"), f)
	a.rememberFilter(sc, groups("loads"), other)
	drop := func(typ NodeType) {
		t.Helper()
		// reports: the server's collation is case-insensitive.
		pool := nodeData{Type: typ, Name: "reports", conn: sc}
		a.runDeletes(sc, []nodeData{pool}, []*objectOp{objectOpFor(typ)}, false, func() {})
		drainUntil(t, a, func() bool { return !a.progressDialog().Running() }, "the pool drop")
	}
	drop(NodeExternalResourcePool)
	if restoredFilter(a, sc, groups("Reports")) != f {
		t.Error("dropping an external pool forgot a resource pool's filter")
	}
	drop(NodeResourcePool)
	if restoredFilter(a, sc, groups("Reports")) != nil {
		t.Error("a dropped pool's filter is still remembered")
	}
	if restoredFilter(a, sc, groups("loads")) != other {
		t.Error("the drop forgot another pool's filter")
	}
}

// Removing a pool in Resource Governor Properties forgets its Workload Groups
// filter as Delete does: once the plan committed, RECONFIGURE failing or not,
// and never for a rolled-back plan or a script.
func TestResourceGovernorPropertiesPoolRemovalForgetsItsFilter(t *testing.T) {
	refused := errors.New("refused")
	for _, tc := range []struct {
		name     string
		failOn   string
		external bool
		script   bool
		forgets  bool
	}{
		{name: "applied", forgets: true},
		{name: "reconfigure failed", failOn: "ALTER RESOURCE GOVERNOR RECONFIGURE", forgets: true},
		{name: "rolled back", failOn: "DROP RESOURCE POOL"},
		{name: "scripted", script: true},
		{name: "external pool", external: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			responses := rgReads(rgConfig(true))
			if tc.failOn != "" {
				responses = append([]fakeResponse{{match: tc.failOn, err: refused}}, responses...)
			}
			if tc.external {
				// An external pool with the resource pool's name.
				responses = append([]fakeResponse{{match: rgExternalList, cols: 6, rows: [][]driver.Value{
					{int64(2), "default", int64(100), int64(20), int64(0), int64(1)},
					{int64(256), "reports", int64(100), int64(20), int64(0), int64(2)},
				}}}, responses...)
			}
			sc, inst := newGConn(t, responses...)
			page, name := pageRGPools(sc, &rgModel{}, ""), "reports"
			if tc.external {
				page = pageRGExternalPools(sc, &rgModel{}, "")
			}
			groups := func(pool string) nodeData { return nodeData{Type: NodeWorkloadGroups, RGPool: pool} }
			f, other := nameFilter("rpt"), nameFilter("etl")
			a.rememberFilter(sc, groups(name), f)
			a.rememberFilter(sc, groups("default"), other)

			form, apply := loadPageG(t, page, inst)
			selectGridRow(t, plainGrid(t, form), 0, name)
			clickButton(t, form, "Remove")
			ctx := t.Context()
			if tc.script {
				ctx, _ = gosmo.WithScript(ctx)
			}
			if err := runRGApplyIn(ctx, a, sc, apply); (err != nil) != (tc.failOn != "") {
				t.Fatalf("apply: %v", err)
			}
			if got := restoredFilter(a, sc, groups(name)); (got == nil) != tc.forgets {
				t.Errorf("filter %v after the apply, want forgotten = %v", got, tc.forgets)
			}
			if restoredFilter(a, sc, groups("default")) != other {
				t.Error("another pool's filter was forgotten")
			}
		})
	}
}

// A detached database's filters go with it, as a dropped one's do; a detach the
// server refused leaves them.
func TestDetachForgetsTheDatabaseFilters(t *testing.T) {
	for _, refused := range []bool{false, true} {
		t.Run(map[bool]string{false: "detached", true: "refused"}[refused], func(t *testing.T) {
			a := newTestApp()
			responses := []fakeResponse{detachAccessResponse()}
			if refused {
				responses = append(responses, fakeResponse{match: "sp_detach_db", err: errors.New("refused")})
			}
			sc, inst := newGConn(t, responses...)
			folder := func(dbName string) nodeData { return nodeData{Type: NodeTables, DBName: dbName} }
			f, other := nameFilter("cust"), nameFilter("ord")
			a.rememberFilter(sc, folder("AppDB"), f)
			a.rememberFilter(sc, folder("otherdb"), other)

			d := a.detachDatabaseDialog()
			d.dbName, d.sc, d.ctx = "AppDB", sc, t.Context()
			d.forms, d.applyFns = make([]*propsheet.Form, 1), make([]propApply, 1)
			d.prefetch = detachTestPrefetch()
			d.buildPages(d.prefetch)
			d.runApply(false)
			drainUntil(t, a, func() bool { return !d.Applying() }, "the detach")
			if got := strings.Join(inst.Statements(), "\n"); !strings.Contains(got, "sp_detach_db") {
				t.Fatalf("no detach was sent: %s", got)
			}
			if got := restoredFilter(a, sc, folder("AppDB")); (got == nil) == refused {
				t.Errorf("filter %v after the detach, refused = %v", got, refused)
			}
			if restoredFilter(a, sc, folder("otherdb")) != other {
				t.Error("another database's filter was forgotten")
			}
		})
	}
}

// folderRows filters on the nodeData a row returns, and a rejected object must
// go from the grid and from objs alike: objs is indexed by grid row, so one
// left behind points every later row's Delete at the wrong object.
func TestFolderRowsKeepsRowsAndObjectsInStep(t *testing.T) {
	names := []string{"Orders", "Customer", "CustomerArchive"}
	row := func(name string) ([]string, nodeData) { return []string{name}, nodeData{Name: name} }
	for _, tt := range []struct {
		filter *nodeFilter
		want   string
	}{
		{nil, "Orders,Customer,CustomerArchive"},
		{nameFilter("cust"), "Customer,CustomerArchive"},
	} {
		objs := []nodeData{{Name: "note"}}
		rows := folderRows(tt.filter, names, &objs, row)
		var cells, kept []string
		for _, r := range rows {
			cells = append(cells, r[0])
		}
		for _, o := range objs[1:] {
			kept = append(kept, o.Name)
		}
		if got := strings.Join(cells, ","); got != tt.want {
			t.Errorf("rows = %s, want %s", got, tt.want)
		}
		if got := strings.Join(kept, ","); got != tt.want {
			t.Errorf("objs = %s, want %s", got, tt.want)
		}
	}
}
