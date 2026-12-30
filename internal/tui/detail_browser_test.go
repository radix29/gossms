package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"testing"

	"github.com/gdamore/tcell/v3"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
)

func TestConstraintsDetailsShowSelectedColumns(t *testing.T) {
	sc, inst := newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(),
		fakeResponse{match: "FROM   sys.check_constraints cc", db: idxDatabase, cols: 6, rows: [][]driver.Value{
			{"CK_Amount", "([Amount]>(0))", false, "Amount", false, true},
			{"CK_Table", "([Start]<=[End])", true, "", true, false},
			{"CK_Hidden", "", false, "Code", false, false},
		}})
	node := &explorerNode{data: nodeData{
		Type: NodeChecks, DBName: idxDatabase, Schema: idxSchema, Name: idxTable, conn: sc,
	}}
	var objects []nodeData
	headers, rows, err := fetchNodeDetails(t.Context(), sc, node, &objects)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"CK_Amount", "True", "Amount", "([Amount]>(0))", "True"},
		{"CK_Table", "False", "", "([Start]<=[End])", "False"},
		{"CK_Hidden", "True", "Code", "", "False"},
	}
	if !slices.Equal(headers, []string{"Name", "Enabled", "Column", "Definition", "Not for Replication"}) ||
		!slices.EqualFunc(rows, want, slices.Equal) || len(objects) != len(want) {
		t.Fatalf("constraints = %v, %v, %v", headers, rows, objects)
	}
	for i, o := range objects {
		if o.Type != NodeCheck || o.Name != want[i][0] || o.DBName != idxDatabase ||
			o.Schema != idxSchema || o.TableName != idxTable {
			t.Errorf("constraint identity was lost: %+v", o)
		}
	}
	node.data.Filter = nameFilter("Amount")
	objects = nil
	_, rows, err = fetchNodeDetails(t.Context(), sc, node, &objects)
	if err != nil || len(rows) != 1 || !slices.Equal(rows[0], want[0]) ||
		len(objects) != 1 || objects[0].Name != "CK_Amount" {
		t.Fatalf("filtered constraints = %v, %v, %v", rows, objects, err)
	}
	if len(inst.Reads("FROM   sys.check_constraints cc")) != 2 {
		t.Fatal("constraints must use one collection read per fetch")
	}
}

const detailsIndexesRead = "SELECT i.name, i.type_desc, i.is_unique"
const detailsKeysRead = "AS keys_by_kind"

func detailsIndexResponse(rows ...[]driver.Value) fakeResponse {
	return fakeResponse{match: detailsIndexesRead, db: idxDatabase, cols: 8, rows: rows}
}

func detailsKeyResponse(rows ...[]driver.Value) fakeResponse {
	return fakeResponse{match: detailsKeysRead, db: idxDatabase, cols: 6, rows: rows}
}

func TestIndexesDetailsShowSelectedColumns(t *testing.T) {
	for _, onView := range []bool{false, true} {
		t.Run(fmt.Sprintf("view=%v", onView), func(t *testing.T) {
			sc, inst := newGConn(t, detailsIndexResponse(
				[]driver.Value{"IX_First", "NONCLUSTERED", false, false, false, "", `[{"v":"ID"}]`, nil},
				[]driver.Value{"IX_Selected", "NONCLUSTERED", true, true, true, "([Amount]>(0))", `[{"v":"TenantID"},{"v":"Code"}]`, `[{"v":"Title"},{"v":"Amount"}]`},
				[]driver.Value{"IX_Columnstore", "CLUSTERED COLUMNSTORE", false, false, false, "", nil, `[{"v":"OrderDate"}]`},
				[]driver.Value{"IX_Hidden", "NONCLUSTERED", false, false, false, nil, `[{"v":"ID"}]`, nil},
			))
			name := idxTable
			if onView {
				name = idxView
			}
			node := &explorerNode{data: nodeData{
				Type: NodeIndexes, DBName: idxDatabase, Schema: idxSchema, Name: name, OnView: onView, conn: sc,
			}}
			var objects []nodeData
			headers, rows, err := fetchNodeDetails(t.Context(), sc, node, &objects)
			if err != nil {
				t.Fatal(err)
			}
			want := [][]string{
				{"IX_First", "Nonclustered", "False", "True", "ID", "", ""},
				{"IX_Selected", "Nonclustered", "True", "False", "TenantID, Code", "Title, Amount", "([Amount]>(0))"},
				{"IX_Columnstore", "Clustered columnstore", "False", "True", "", "OrderDate", ""},
				{"IX_Hidden", "Nonclustered", "False", "True", "ID", "", "N/A"},
			}
			if !slices.Equal(headers, []string{"Name", "Type", "Unique", "Enabled", "Key Columns", "Included Columns", "Filter"}) ||
				!slices.EqualFunc(rows, want, slices.Equal) || len(objects) != len(want) {
				t.Fatalf("indexes = %v, %v, %v", headers, rows, objects)
			}
			for i, o := range objects {
				if o.Type != NodeIndex || o.Name != want[i][0] || o.DBName != idxDatabase ||
					o.Schema != idxSchema || o.TableName != name || o.OnView != onView ||
					o.IsEnabled != (i != 1) || o.IsHypothetical != (i == 1) {
					t.Errorf("index identity or state was lost: %+v", o)
				}
			}
			if objects[2].IndexType != gosmo.IndexTypeClusteredColumnStore {
				t.Errorf("columnstore index type was lost: %+v", objects[2])
			}
			node.data.Filter = nameFilter("Selected")
			objects = nil
			_, rows, err = fetchNodeDetails(t.Context(), sc, node, &objects)
			if err != nil || len(rows) != 1 || !slices.Equal(rows[0], want[1]) ||
				len(objects) != 1 || objects[0].Name != "IX_Selected" {
				t.Fatalf("filtered indexes = %v, %v, %v", rows, objects, err)
			}
			if len(inst.Reads(detailsIndexesRead)) != 2 || len(inst.Reads("FROM   sys.tables t")) != 0 ||
				len(inst.Reads("FROM   sys.views v")) != 0 {
				t.Fatal("index details must use one read per load without an owner lookup")
			}
		})
	}
}

func TestTriggersDetailsShowSelectedColumns(t *testing.T) {
	for _, name := range []string{idxTable, idxView} {
		t.Run(name, func(t *testing.T) {
			sc, inst := newGConn(t, dbByNameResp(idxDatabase, 5),
				fakeResponse{match: "FROM   sys.triggers tr", db: idxDatabase, cols: 5, rows: [][]driver.Value{
					{"TR_First", name, idxSchema, false, nil},
					{"TR_Selected", name, idxSchema, true, `[{"v":"UPDATE"},{"v":"DELETE"}]`},
				}})
			node := &explorerNode{data: nodeData{
				Type: NodeTriggers, DBName: idxDatabase, Schema: idxSchema, Name: name, conn: sc,
			}}
			var objects []nodeData
			headers, rows, err := fetchNodeDetails(t.Context(), sc, node, &objects)
			if err != nil {
				t.Fatal(err)
			}
			want := [][]string{{"TR_First", "True", ""}, {"TR_Selected", "False", "UPDATE, DELETE"}}
			if !slices.Equal(headers, []string{"Name", "Enabled", "Events"}) ||
				!slices.EqualFunc(rows, want, slices.Equal) || len(objects) != len(want) {
				t.Fatalf("triggers = %v, %v, %v", headers, rows, objects)
			}
			for i, o := range objects {
				if o.Type != NodeTrigger || o.Name != want[i][0] || o.DBName != idxDatabase ||
					o.Schema != idxSchema || o.TableName != name || o.IsEnabled != (i == 0) {
					t.Errorf("trigger identity or state was lost: %+v", o)
				}
			}
			if args, ok := inst.ReadArgs("tr.parent_id = OBJECT_ID(@p1)"); !ok || len(args) != 1 ||
				args[0] != gosmo.QualifiedName(idxSchema, name) {
				t.Fatalf("triggers read the wrong owning table/view: %v", args)
			}
			node.data.Filter = nameFilter("Selected")
			objects = nil
			_, rows, err = fetchNodeDetails(t.Context(), sc, node, &objects)
			if err != nil || len(rows) != 1 || !slices.Equal(rows[0], want[1]) ||
				len(objects) != 1 || objects[0].Name != "TR_Selected" {
				t.Fatalf("filtered triggers = %v, %v, %v", rows, objects, err)
			}
			if len(inst.Reads("FROM   sys.triggers tr")) != 2 {
				t.Fatal("triggers must use one collection read per fetch")
			}
		})
	}
}

func TestTableFolderDetailsDoNotHideCatalogErrors(t *testing.T) {
	refused := errors.New("object metadata access refused")
	for _, tc := range []struct {
		folder NodeType
		match  string
	}{
		{NodeChecks, "FROM   sys.check_constraints cc"},
		{NodeIndexes, "FROM   sys.indexes i"},
		{NodeIndexes, "ic.key_ordinal"},
		{NodeTriggers, "FROM   sys.triggers tr"},
	} {
		t.Run(tc.match, func(t *testing.T) {
			sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(),
				fakeResponse{match: tc.match, db: idxDatabase, err: refused}, idxListResp("IX_First", 1, plainIndex()))
			node := &explorerNode{data: nodeData{
				Type: tc.folder, DBName: idxDatabase, Schema: idxSchema, Name: idxTable, conn: sc,
			}}
			var objects []nodeData
			_, _, err := fetchNodeDetails(t.Context(), sc, node, &objects)
			if !errors.Is(err, refused) {
				t.Fatalf("error = %v, want the actual catalog failure", err)
			}
		})
	}
}

func TestSecurityFolderDetailsShowAvailableMetadata(t *testing.T) {
	date := formatSQLDate(principalEpoch)
	dbRoles := principalsResponse(databaseRoleResponses()[2])
	dbRoles.match = "WHERE  dp.type IN ('R')"
	users := databaseUsersResponse()
	users.rows[2][8] = "reporting_login"
	for _, tc := range []struct {
		name      string
		folder    NodeType
		leaf      NodeType
		target    string
		responses []fakeResponse
		headers   []string
		row       []string
		system    bool
		schema    string
		read      string
	}{
		{"server roles", NodeServerRoles, NodeServerRole, "sysadmin", serverRoleResponses(),
			[]string{"Name", "Type", "Owner", "Members", "Created", "Modified"},
			[]string{"sysadmin", "Fixed", "sa", "0", date, date}, true, "", "FROM sys.server_principals r"},
		{"server user role", NodeServerRoles, NodeServerRole, principalSrvRole, serverRoleResponses(),
			[]string{"Name", "Type", "Owner", "Members", "Created", "Modified"},
			[]string{principalSrvRole, "User-defined", "sa", "1", date, date}, false, "", "FROM sys.server_principals r"},
		{"database roles", NodeDatabaseRoles, NodeDatabaseRole, "public", []fakeResponse{dbRoles},
			[]string{"Name", "Type", "Owner", "Members", "Created", "Modified"},
			[]string{"public", "Public", "dbo", "N/A", date, date}, true, "", "WHERE  dp.type IN ('R')"},
		{"database user role", NodeDatabaseRoles, NodeDatabaseRole, principalRole, []fakeResponse{dbRoles},
			[]string{"Name", "Type", "Owner", "Members", "Created", "Modified"},
			[]string{principalRole, "User-defined", "dbo", "1", date, date}, false, "", "WHERE  dp.type IN ('R')"},
		{"users", NodeUsers, NodeUser, "reporting", []fakeResponse{users},
			[]string{"Name", "Type", "Authentication", "Login", "Default Schema", "Created", "Modified"},
			[]string{"reporting", "SQL_USER", "INSTANCE", "reporting_login", "dbo", date, date}, false, "", usersListRead},
		{"schemas", NodeSchemas, NodeSchema, "dbo", databaseSchemaResponses(),
			[]string{"Name", "Owner", "System"}, []string{"dbo", "dbo", "False"}, true, "dbo", "FROM   sys.schemas s"},
		{"application roles", NodeApplicationRoles, NodeApplicationRole, principalAppRoleOwner, []fakeResponse{databaseApplicationRolesResponse()},
			[]string{"Name", "Default Schema", "Created", "Modified"},
			[]string{principalAppRoleOwner, "dbo", date, date}, false, "", "WHERE  type = 'A'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			responses := append([]fakeResponse{dbByNameResp(idxDatabase, 5)}, tc.responses...)
			sc, inst := newGConn(t, responses...)
			dbName := idxDatabase
			if tc.folder == NodeServerRoles {
				dbName = ""
			}
			node := &explorerNode{data: nodeData{Type: tc.folder, DBName: dbName, conn: sc}}
			var objects []nodeData
			headers, rows, err := fetchNodeDetails(t.Context(), sc, node, &objects)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(headers, tc.headers) || len(rows) != len(objects) {
				t.Fatalf("headers = %v, rows = %d, objects = %d", headers, len(rows), len(objects))
			}
			selected := slices.IndexFunc(objects, func(o nodeData) bool { return o.Name == tc.target })
			if selected < 0 || !slices.Equal(rows[selected], tc.row) {
				t.Fatalf("details = %v, want %v", rows, tc.row)
			}
			o := objects[selected]
			if o.Type != tc.leaf || o.DBName != dbName || o.Schema != tc.schema || o.IsSystem != tc.system {
				t.Errorf("selected object lost its identity or built-in flag: %+v", o)
			}
			node.data.Filter = nameFilter(tc.target)
			objects = nil
			_, rows, err = fetchNodeDetails(t.Context(), sc, node, &objects)
			if err != nil || len(rows) != 1 || !slices.Equal(rows[0], tc.row) ||
				len(objects) != 1 || objects[0].Name != tc.target {
				t.Fatalf("filtered details = %v, %v, %v", rows, objects, err)
			}
			if reads := inst.Reads(tc.read); len(reads) != 2 {
				t.Fatalf("listing made extra per-object reads: %v", reads)
			}
		})
	}
}

func TestSecurityFolderDetailsDoNotHideCatalogErrors(t *testing.T) {
	refused := errors.New("principal metadata access refused")
	for _, tc := range []struct {
		folder NodeType
		match  string
	}{
		{NodeServerRoles, "FROM sys.server_principals r"},
		{NodeDatabaseRoles, "WHERE  dp.type IN ('R')"},
		{NodeUsers, usersListRead},
		{NodeSchemas, "FROM   sys.schemas s"},
		{NodeApplicationRoles, "WHERE  type = 'A'"},
	} {
		t.Run(nodeKinds[tc.folder].name, func(t *testing.T) {
			sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5), fakeResponse{match: tc.match, err: refused})
			node := &explorerNode{data: nodeData{Type: tc.folder, DBName: idxDatabase, conn: sc}}
			var objects []nodeData
			_, _, err := fetchNodeDetails(t.Context(), sc, node, &objects)
			if !errors.Is(err, refused) {
				t.Fatalf("error = %v, want the actual catalog failure", err)
			}
		})
	}
}

func TestDetailsKeepObjectsWithHiddenRelatedMetadata(t *testing.T) {
	role := fakeResponse{match: "FROM   sys.database_principals r", cols: 5,
		rows: [][]driver.Value{{"readers", int64(20), false, nil, nil}}}
	principals := principalsResponse(role)
	principals.match = "WHERE  dp.type IN ('R')"
	for _, tc := range []struct {
		name      string
		folder    NodeType
		responses []fakeResponse
		want      []string
	}{
		{"role owner", NodeDatabaseRoles, []fakeResponse{principals, role},
			[]string{"readers", "User-defined", "", "0", formatSQLDate(principalEpoch), formatSQLDate(principalEpoch)}},
		{"schema owner", NodeSchemas, []fakeResponse{{
			match: "FROM   sys.schemas s", cols: 3,
			rows: [][]driver.Value{{"sales", int64(5), nil}},
		}}, []string{"sales", "", "False"}},
		{"foreign key reference", NodeKeys, []fakeResponse{
			detailsKeyResponse([]driver.Value{"FK_parent", string(gosmo.KeyKindForeignKey), true, `[{"v":"parent_id"}]`, nil, nil}),
			idxTableResp(), {match: "FROM   sys.indexes i", cols: 39},
			{match: "FROM   sys.foreign_keys fk", cols: 10, rows: [][]driver.Value{
				{"FK_parent", true, true, false, "NO_ACTION", "NO_ACTION", nil, nil, `[{"v":"parent_id"}]`, nil},
			}},
		}, []string{"FK_parent", "Foreign Key", "False", "parent_id", "N/A"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, inst := newGConn(t, append([]fakeResponse{dbByNameResp(idxDatabase, 5)}, tc.responses...)...)
			node := &explorerNode{data: nodeData{
				Type: tc.folder, DBName: idxDatabase, Schema: idxSchema, Name: idxTable, conn: sc,
			}}
			var objects []nodeData
			headers, rows, err := fetchNodeDetails(t.Context(), sc, node, &objects)
			if err != nil || len(rows) != 1 || !slices.Equal(rows[0], tc.want) || len(objects) != 1 {
				t.Fatalf("details lost visible object: %v, %v, %v", rows, objects, err)
			}
			children, err := childLoaders[tc.folder](loaderCtx{ctx: t.Context(), sc: sc}, node)
			if err != nil || len(children) != 1 || children[0].data.key() != objects[0].key() {
				t.Fatalf("tree and details disagree: %v, %v, %v", children, objects, err)
			}
			a, pane, folder := drillTree(t, objects, false)
			folder.data = node.data
			a.explorer.SetChildren(folder, children)
			pane.showRows(headers, rows, objects)
			doubleClickRow(pane, 0)
			if a.explorer.Selected() != children[0] {
				t.Fatal("double-click did not reach the visible object")
			}
			if len(inst.Reads("DBCC")) != 0 {
				t.Fatal("metadata visibility handling added a DBCC read")
			}
		})
	}
}

func TestKeysDetailsShowKindEnabledColumnsAndReference(t *testing.T) {
	sc, _ := newGConn(t, detailsKeyResponse(
		[]driver.Value{"PK_Orders", string(gosmo.KeyKindPrimaryKey), false, `[{"v":"TenantID"},{"v":"OrderID"}]`, nil, nil},
		[]driver.Value{"UQ_Orders_Code", string(gosmo.KeyKindUnique), true, `[{"v":"Code"}]`, nil, nil},
		[]driver.Value{"FK_Orders_Customers", string(gosmo.KeyKindForeignKey), false, `[{"v":"TenantID"},{"v":"CustomerID"}]`, "crm", "Customers"},
		[]driver.Value{"FK_Orders_Parent", string(gosmo.KeyKindForeignKey), true, `[{"v":"ParentID"}]`, idxSchema, idxTable},
	))
	node := &explorerNode{data: nodeData{
		Type: NodeKeys, DBName: idxDatabase, Schema: idxSchema, Name: idxTable, conn: sc,
	}}
	var objects []nodeData
	headers, rows, err := fetchNodeDetails(t.Context(), sc, node, &objects)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(headers, []string{"Name", "Type", "Enabled", "Columns", "Referenced Table"}) {
		t.Fatalf("headers = %v", headers)
	}
	want := [][]string{
		{"PK_Orders", "Primary Key", "True", "TenantID, OrderID", ""},
		{"UQ_Orders_Code", "Unique", "False", "Code", ""},
		{"FK_Orders_Customers", "Foreign Key", "True", "TenantID, CustomerID", "crm.Customers"},
		{"FK_Orders_Parent", "Foreign Key", "False", "ParentID", "sales.Orders"},
	}
	if !slices.EqualFunc(rows, want, slices.Equal) || len(objects) != len(want) {
		t.Fatalf("details = %v with %d objects, want %v", rows, len(objects), want)
	}
	for i, o := range objects {
		wantType := NodeKey
		if i >= 2 {
			wantType = NodeForeignKey
		}
		if o.Name != want[i][0] || o.Type != wantType || o.TableName != idxTable ||
			o.Schema != idxSchema || o.DBName != idxDatabase || o.IsPrimaryKey != (i == 0) {
			t.Errorf("row %d lost its key identity: %+v", i, o)
		}
	}
	node.data.Filter = nameFilter("Customers")
	objects = nil
	_, rows, err = fetchNodeDetails(t.Context(), sc, node, &objects)
	if err != nil || len(rows) != 1 || !slices.Equal(rows[0], want[2]) ||
		len(objects) != 1 || objects[0].Name != "FK_Orders_Customers" {
		t.Fatalf("filtered keys = %v, %v, %v", rows, objects, err)
	}
}

func TestKeysDetailsDoNotHideCatalogErrors(t *testing.T) {
	refused := errors.New("key metadata access refused")
	sc, _ := newGConn(t, fakeResponse{match: detailsKeysRead, db: idxDatabase, err: refused})
	node := &explorerNode{data: nodeData{
		Type: NodeKeys, DBName: idxDatabase, Schema: idxSchema, Name: idxTable, conn: sc,
	}}
	var objects []nodeData
	if _, _, err := fetchNodeDetails(t.Context(), sc, node, &objects); !errors.Is(err, refused) {
		t.Fatalf("error = %v, want the actual catalog failure", err)
	}
}

// newConnectedNode builds a standalone explorerNode of an unhandled type
// (falls to fetchNodeDetails' fallback, which never touches sc.Server)
// wired to a fake, "open" connection — safe to exercise ShowNodeDetails'
// cache/dispatch logic without a real gosmo.Server or network access.
func newConnectedNode(label string) (*explorerNode, *dbconn.ServerConn) {
	sc := &dbconn.ServerConn{}
	return &explorerNode{label: label, data: nodeData{Type: NodeColumn, Name: label, conn: sc}}, sc
}

func TestShowNodeDetailsUsesCache(t *testing.T) {
	a := newTestApp()
	node, _ := newConnectedNode("cached-node")

	db := NewDetailBrowser("test")
	db.cache[node] = &detailResult{
		cols: []string{"Property", "Value"},
		rows: [][]string{{"Name", "cached-node"}, {"Type", "Column"}},
	}

	db.ShowNodeDetails(a, node)

	if got := db.grid.Row(0); got[1] != "cached-node" {
		t.Fatalf("grid row 0 = %v, want cached data to be shown synchronously", got)
	}
	// A cache hit must not disturb the "Loading..." status a real fetch
	// would set — it never runs fetchNodeDetails at all.
	if db.grid.Status() == "Loading..." {
		t.Error("status = Loading..., want the cached result applied instead of a fresh fetch")
	}
}

// RefreshCurrent must refetch the node the panel is displaying, not
// whatever the explorer has selected — pin it by pointing the panel at one
// node while a second, unrelated node stays cached and untouched.
func TestRefreshCurrentRefetchesThePanelsOwnNode(t *testing.T) {
	a := newTestApp()
	shown, _ := newConnectedNode("shown-node")
	other, _ := newConnectedNode("other-node")

	db := NewDetailBrowser("test")
	db.cache[shown] = &detailResult{cols: []string{"Property", "Value"}, rows: [][]string{{"Name", "stale"}}}
	db.cache[other] = &detailResult{cols: []string{"Property", "Value"}, rows: [][]string{{"Name", "other"}}}
	db.ShowNodeDetails(a, shown)

	db.RefreshCurrent(a)

	if _, ok := db.cache[shown]; ok {
		t.Error("cache still has an entry for the displayed node after RefreshCurrent")
	}
	if _, ok := db.cache[other]; !ok {
		t.Error("RefreshCurrent dropped the cache entry for a node it isn't showing")
	}
	if db.grid.Status() != "Loading..." {
		t.Errorf("status = %q, want Loading... after RefreshCurrent", db.grid.Status())
	}
}

// RefreshCurrent with nothing displayed must be a no-op, not a fetch for a
// nil node — the panel is in that state right after PurgeConn empties it.
func TestRefreshCurrentWithNoNodeIsANoOp(t *testing.T) {
	a := newTestApp()
	db := NewDetailBrowser("test")

	db.RefreshCurrent(a)

	if db.grid.Status() == "Loading..." {
		t.Error("RefreshCurrent started a fetch with no node displayed")
	}
}

func TestInvalidateRefetchesCurrentlyDisplayedNode(t *testing.T) {
	a := newTestApp()
	node, _ := newConnectedNode("current-node")

	db := NewDetailBrowser("test")
	db.cache[node] = &detailResult{cols: []string{"Property", "Value"}, rows: [][]string{{"Name", "stale"}}}
	db.ShowNodeDetails(a, node) // cache hit, sets db.currentNode = node

	db.Invalidate(a, node)

	if _, ok := db.cache[node]; ok {
		t.Error("cache still has an entry for node after Invalidate")
	}
	if db.grid.Status() != "Loading..." {
		t.Errorf("status = %q, want Loading... (Invalidate should refetch the currently-displayed node)", db.grid.Status())
	}
}

func TestInvalidateOfNonCurrentNodeOnlyDropsCache(t *testing.T) {
	a := newTestApp()
	nodeA, _ := newConnectedNode("node-a")
	nodeB, _ := newConnectedNode("node-b")

	db := NewDetailBrowser("test")
	db.cache[nodeA] = &detailResult{cols: []string{"Property", "Value"}, rows: [][]string{{"Name", "a"}}}
	db.cache[nodeB] = &detailResult{cols: []string{"Property", "Value"}, rows: [][]string{{"Name", "b"}}}
	db.ShowNodeDetails(a, nodeB) // nodeB is now current, shown from cache

	db.Invalidate(a, nodeA) // not the displayed node

	if _, ok := db.cache[nodeA]; ok {
		t.Error("cache still has an entry for nodeA after Invalidate")
	}
	// nodeB's cache and on-screen data must be untouched — Invalidate only
	// forces a refetch for the node currently on screen.
	if _, ok := db.cache[nodeB]; !ok {
		t.Error("Invalidate(nodeA) incorrectly dropped nodeB's cache entry")
	}
	if got := db.grid.Row(0); got[1] != "b" {
		t.Errorf("grid row 0 = %v, want nodeB's cached data still shown", got)
	}
}

func TestInvalidateNilReceiverIsSafe(t *testing.T) {
	var db *DetailBrowser
	a := newTestApp()
	node, _ := newConnectedNode("n")
	db.Invalidate(a, node) // must not panic
}

// TestFetchNodeDetailsFallsBackToChildList checks the "if not explicitly
// defined, just list the child objects" fallback: a folder node type with
// no purpose-built case in fetchNodeDetails (Server Objects, here) shows its
// children's labels instead of the leaf-style Property/Value grid that made
// no sense for a folder.
func TestFetchNodeDetailsFallsBackToChildList(t *testing.T) {
	sc := &dbconn.ServerConn{}
	node := &explorerNode{label: "Server Objects", data: nodeData{Type: NodeServerObjects, conn: sc}}

	var objs []nodeData
	cols, rows, err := fetchNodeDetails(context.Background(), sc, node, &objs)
	if err != nil {
		t.Fatalf("fetchNodeDetails: %v", err)
	}
	if len(cols) != 1 || cols[0] != "Name" {
		t.Fatalf("cols = %v, want [Name]", cols)
	}
	var gotLinkedServers bool
	for _, r := range rows {
		if len(r) == 1 && r[0] == "Linked Servers" {
			gotLinkedServers = true
		}
	}
	if !gotLinkedServers {
		t.Errorf("rows = %v, want a \"Linked Servers\" row (Server Objects' only child now)", rows)
	}
}

// TestFetchNodeDetailsLeafKeepsPropertyValue checks a genuine leaf type
// (no children) still gets the original Property/Value grid, not the
// child-list fallback — mirrors newConnectedNode's own "never touches
// sc.Server" comment above, since a leaf must not call into childLoaders
// at all.
func TestFetchNodeDetailsLeafKeepsPropertyValue(t *testing.T) {
	sc := &dbconn.ServerConn{}
	node := &explorerNode{label: "my_col", data: nodeData{Type: NodeColumn, conn: sc}}

	var objs []nodeData
	cols, _, err := fetchNodeDetails(context.Background(), sc, node, &objs)
	if err != nil {
		t.Fatalf("fetchNodeDetails: %v", err)
	}
	if len(cols) != 2 || cols[0] != "Property" || cols[1] != "Value" {
		t.Fatalf("cols = %v, want [Property Value]", cols)
	}
}

// The fallback grid names the leaf's own type — it said "Object" for most of
// them — and leaves out the Database and Schema rows a server-scoped object
// can never fill. Schema keeps its compact four-field metadata placeholder.
func TestFetchNodeDetailsLeafRows(t *testing.T) {
	sc := &dbconn.ServerConn{}
	for _, tc := range []struct {
		node *explorerNode
		want [][]string
	}{
		{&explorerNode{label: "##MS_DatabaseConnector##", data: nodeData{Type: NodeServerRole}},
			[][]string{{"Name", "##MS_DatabaseConnector##"}, {"Type", "Server Role"}}},
		{&explorerNode{label: "IX_a", data: nodeData{Type: NodeIndex, DBName: "appdb", Schema: "dbo"}},
			[][]string{{"Name", "IX_a"}, {"Type", "Index"}, {"Database", "appdb"}, {"Schema", "dbo"}}},
		{&explorerNode{label: "app", data: nodeData{Type: NodeSchema, DBName: "appdb"}},
			[][]string{{"Name", "app"}, {"Schema ID", unavailableValue}, {"Owner", unavailableValue}, {"Is System", unavailableValue}}},
		{&explorerNode{label: "PK_t", data: nodeData{Type: NodeKey, DBName: "appdb", Schema: "dbo", IsPrimaryKey: true}},
			[][]string{{"Name", "PK_t"}, {"Type", "Primary Key"}, {"Database", "appdb"}, {"Schema", "dbo"}}},
		{&explorerNode{label: "UQ_t", data: nodeData{Type: NodeKey, DBName: "appdb", Schema: "dbo"}},
			[][]string{{"Name", "UQ_t"}, {"Type", "Unique Key"}, {"Database", "appdb"}, {"Schema", "dbo"}}},
	} {
		tc.node.data.conn = sc
		_, rows, err := fetchNodeDetails(context.Background(), sc, tc.node, new([]nodeData))
		if err != nil {
			t.Fatalf("%s: fetchNodeDetails: %v", tc.node.label, err)
		}
		if !slices.EqualFunc(rows, tc.want, slices.Equal) {
			t.Errorf("%s: rows = %q, want %q", tc.node.label, rows, tc.want)
		}
	}
}

func TestShowNodeDetailsNotConnected(t *testing.T) {
	a := newTestApp()
	sc := &dbconn.ServerConn{}
	sc.Close() // marks it closed, so isConnected reports false
	node := &explorerNode{label: "n", data: nodeData{Type: NodeColumn, conn: sc}}

	db := NewDetailBrowser("test")
	db.ShowNodeDetails(a, node)

	if got := db.grid.Row(0); got[1] != "Not connected" {
		t.Errorf("grid row 0 = %v, want a Not connected status row", got)
	}
}

// TestRefreshButtonFiresOnceOnPress checks the title bar's refresh button
// runs OnRefresh on a fresh Button1 press and not again on the held-button
// motion events tcell resends before the release — the mouseDragging latch.
func TestRefreshButtonFiresOnceOnPress(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 80, 20)
	fired := 0
	db.OnRefresh = func() { fired++ }

	x, y := db.refreshButton().X, db.refreshButton().Y
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	if fired != 1 {
		t.Fatalf("OnRefresh fired %d times on press+hold, want 1", fired)
	}

	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	if fired != 2 {
		t.Fatalf("OnRefresh fired %d times after release + fresh press, want 2", fired)
	}
}

// TestRefreshKeyRefreshesPlainDetails: F5 over a server, database or folder
// listing re-reads it, as the footer's "5Refresh" promises and as the object
// and principal panes already do; unclaimed, App fell back to executing a
// query ("No active query panel") and a pinned chart readout outlived it. An
// open Show Value viewer keeps the key.
func TestRefreshKeyRefreshesPlainDetails(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 80, 20)
	fired := 0
	db.OnRefresh = func() { fired++ }
	db.grid.SetData([]string{"Property", "Value"}, [][]string{{"Name", "a"}, {"Type", "b"}})

	if !db.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0)) || fired != 1 {
		t.Fatalf("F5 handled/refreshed %d times, want claimed and 1", fired)
	}
	db.grid.ShowValue()
	if !db.grid.OverlayActive() {
		t.Fatal("Show Value did not open")
	}
	db.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	if fired != 1 {
		t.Fatal("F5 refreshed under an open Show Value viewer")
	}
}

// TestRefreshButtonMissDelegatesToGrid checks a press below the title bar
// still reaches the data grid.
func TestRefreshButtonMissDelegatesToGrid(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 80, 20)
	db.OnRefresh = func() { t.Error("OnRefresh fired for a press outside the button") }
	db.grid.SetData([]string{"Property", "Value"}, [][]string{{"Name", "a"}, {"Type", "b"}})

	db.HandleMouse(tcell.NewEventMouse(2, db.refreshButton().Y+4, tcell.Button1, 0))
	if db.grid.SelectedRow() != 1 {
		t.Errorf("grid selected row = %d, want 1 (press should reach the grid)", db.grid.SelectedRow())
	}
}

// TestDetailBrowserShowValueReadsTheStatementByQueryID. The Detail Browser's
// grid holds only [][]string, shared with every other node type, so the
// flattened cell is all it has — and opening that cell in a query panel ships
// a batch whose FROM clause is inside a line comment. The row's query id is
// the handle back to the real statement.
func TestDetailBrowserShowValueReadsTheStatementByQueryID(t *testing.T) {
	const stored = "SELECT 1 -- pick one\nFROM dbo.t"

	a := newTestApp()
	sc, inst := newGConn(t, fakeResponse{
		match: "WHERE  q.query_id = @p1", cols: 2,
		rows: [][]driver.Value{{stored, "dbo.q"}},
	})
	db := a.newDetailBrowser()

	node := &explorerNode{
		label: "Top Resource Consuming Queries",
		data: nodeData{Type: NodeQueryStoreReport, Name: "Top Resource Consuming Queries",
			DBName: "appdb", conn: sc},
	}
	flat := queryStoreOneLine(stored)
	db.cache[node] = &detailResult{
		cols: []string{qsQueryIDColumn, "Object", qsQueryColumn},
		rows: [][]string{{"7", "dbo.p", "SELECT 9"}, {"12", "dbo.q", flat}},
	}
	db.ShowNodeDetails(a, node)

	// The *second* row: a hook that ignored the cursor and read row 0 would
	// pass with the selection left at the top.
	queryCol := db.grid.ColumnIndex(qsQueryColumn)
	db.grid.SetSelectedCell(1, queryCol)

	before := a.panels.Count()
	if !db.showQueryStoreValue(a, queryCol, qsQueryColumn, flat) {
		t.Fatal("the hook declined the Query column of a Query Store report")
	}
	drainUntil(t, a, func() bool { return a.panels.Count() > before }, "the statement panel to open")

	qp, ok := a.panels.PanelAt(a.panels.Count() - 1).(*QueryPanel)
	if !ok {
		t.Fatalf("the new panel is %T, want a query panel", a.panels.PanelAt(a.panels.Count()-1))
	}
	if got := qp.editor.Text(); got != stored {
		t.Errorf("the panel holds %q, want the stored statement %q", got, stored)
	}
	// It asked about query 12, not query 7 — a hook that read row 0 gets the
	// same answer out of this fake, so the bound id is the only witness.
	args, ok := inst.ReadArgs("WHERE  q.query_id = @p1")
	if !ok || len(args) != 1 {
		t.Fatalf("the text read bound %v, want one parameter", args)
	}
	if got, _ := args[0].(int64); got != 12 {
		t.Errorf("the text read asked about query %v, want 12 — the selected row", args[0])
	}
}

// TestDetailBrowserShowValueLeavesOtherGridsAlone: every other node type's
// grid has no query id to read by, and its cells are the only text there is.
func TestDetailBrowserShowValueLeavesOtherGridsAlone(t *testing.T) {
	a := newTestApp()
	db := a.newDetailBrowser()
	node, _ := newConnectedNode("a-column")
	db.cache[node] = &detailResult{
		cols: []string{qsQueryIDColumn, qsQueryColumn},
		rows: [][]string{{"12", "SELECT 1"}},
	}
	db.ShowNodeDetails(a, node)
	db.grid.SetSelectedCell(0, 1)

	before := a.panels.Count()
	// Claimed by showSQLCellValue's own path — which opens the cell, because
	// on a grid that is not a Query Store report the cell is the whole value.
	db.showQueryStoreValue(a, 1, qsQueryColumn, "SELECT 1")
	if a.panels.Count() != before+1 {
		t.Fatalf("panel count %d, want %d", a.panels.Count(), before+1)
	}
	if qp, ok := a.panels.PanelAt(a.panels.Count() - 1).(*QueryPanel); ok {
		if got := qp.editor.Text(); got != "SELECT 1" {
			t.Errorf("the panel holds %q, want the cell", got)
		}
	}
}

func TestUsableDiskVolumesDropsNonsenseAndDuplicates(t *testing.T) {
	// The first two rows are what an Azure Managed Instance actually reports
	// (t-qmi-01, 2026-09-09): one mount point, twice, each claiming more free
	// space than the volume holds.
	vols := []gosmo.DiskVolumeInfo{
		{MountPoint: `C:\`, TotalMB: 192, AvailableMB: 65344, SamplePath: `C:\ManagedDisks\a.mdf`},
		{MountPoint: `C:\`, TotalMB: 192, AvailableMB: 98112, SamplePath: `C:\SFApplications\tempdb.mdf`},
		{MountPoint: `D:\`, TotalMB: 0, AvailableMB: 0},
		{MountPoint: `E:\`, TotalMB: 4096, AvailableMB: 1024},
		{MountPoint: `E:\`, TotalMB: 4096, AvailableMB: 2048},
		{MountPoint: "", VolumeName: "", TotalMB: 100, AvailableMB: 10, SamplePath: "/var/opt/mssql/a.mdf"},
		{MountPoint: "", VolumeName: "", TotalMB: 100, AvailableMB: 10, SamplePath: "/var/opt/mssql/b.mdf"},
	}
	got := usableDiskVolumes(vols)

	want := []string{`E:\`, "", ""}
	if len(got) != len(want) {
		t.Fatalf("usableDiskVolumes returned %d rows, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].MountPoint != w {
			t.Errorf("row %d mount point = %q, want %q", i, got[i].MountPoint, w)
		}
	}
	// The unnamed volume can't be deduped — the sample path is per file, not
	// per volume — so both of its rows survive deliberately.
	if got[1].SamplePath == got[2].SamplePath {
		t.Errorf("unnamed volumes collapsed into one row: %+v", got)
	}
	if got[0].AvailableMB != 1024 {
		t.Errorf("kept the wrong duplicate for E:\\: available = %v, want 1024", got[0].AvailableMB)
	}
}

// The "Not connected" branch is the one path onto the screen that goes
// through neither applyResult nor postPartial nor showEmpty, so it used to
// leave the previous node's row→object mapping, chart strip and pinned
// tooltip in place under a one-row status grid. The visible half is a stale
// composition bar; the sharp half is detailMenuItems, which reads rowObjs and
// currentNode together and so offered Delete on the *previous* node's first
// object, resolved against the new node's connection.
func TestShowNodeDetailsNotConnectedDropsThePreviousNode(t *testing.T) {
	a := newTestApp()
	live := &dbconn.ServerConn{}
	shown := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, conn: live}}

	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.currentNode = shown
	db.applyResult(&detailResult{
		cols:   []string{"Name", "Type"},
		rows:   [][]string{{"dbo.orders", "Table"}},
		objs:   []nodeData{{Type: NodeTable, Name: "orders", Schema: "dbo", conn: live}},
		charts: stripCharts(),
	})
	// Pin a readout on the strip, as a click on a bar does.
	strip := db.chartsRect()
	if strip.IsZero() {
		t.Fatal("no chart strip to pin a tooltip on")
	}
	db.tooltip = db.pinChartTooltip(strip.X+1, strip.Bottom()-1)
	if db.tooltip == nil {
		t.Fatal("pinChartTooltip returned nil; the test cannot show the pin surviving")
	}
	if len(db.rowObjs) == 0 || len(db.charts) == 0 {
		t.Fatalf("setup left rowObjs=%d charts=%d, want both non-empty", len(db.rowObjs), len(db.charts))
	}

	dead := &dbconn.ServerConn{}
	dead.Close() // marks it closed, so isConnected reports false
	next := &explorerNode{label: "Views", data: nodeData{Type: NodeViews, conn: dead}}
	db.ShowNodeDetails(a, next)

	if got := db.grid.Row(0); got[1] != "Not connected" {
		t.Fatalf("grid row 0 = %v, want a Not connected status row", got)
	}
	if db.rowObjs != nil {
		t.Errorf("rowObjs = %v after a disconnected node, want nil — it still describes %q's rows",
			db.rowObjs, shown.label)
	}
	if db.charts != nil {
		t.Errorf("charts = %d panels after a disconnected node, want none — the previous node's "+
			"composition bars stay drawn under the status grid", len(db.charts))
	}
	if db.tooltip != nil {
		t.Errorf("tooltip = %+v after a disconnected node, want nil", db.tooltip)
	}
	if items := a.detailMenuItems(db); items != nil {
		t.Errorf("detailMenuItems = %d items on a Not connected pane, want none — that is Delete "+
			"offered on the previous node's object", len(items))
	}
}

// The loading branch is the "Not connected" branch's twin. A node that isn't
// cached used to get only a "Loading..." status, so until its fetch landed — up
// to childFetchTimeout — the previous node's rows, objects, charts and tooltip
// stayed live, and detailMenuItems paired those objects with the *new* node's
// connection: Delete dropped server A's objects on server B.
func TestShowNodeDetailsLoadingDropsThePreviousNode(t *testing.T) {
	a := newTestApp()
	serverA := &dbconn.ServerConn{}
	shown := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, conn: serverA}}

	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.currentNode = shown
	db.applyResult(&detailResult{
		cols:   []string{"Name", "Type"},
		rows:   [][]string{{"dbo.orders", "Table"}},
		objs:   []nodeData{{Type: NodeTable, Name: "orders", Schema: "dbo"}},
		charts: stripCharts(),
	})
	strip := db.chartsRect()
	if strip.IsZero() {
		t.Fatal("no chart strip to pin a tooltip on")
	}
	db.tooltip = db.pinChartTooltip(strip.X+1, strip.Bottom()-1)
	if db.tooltip == nil {
		t.Fatal("pinChartTooltip returned nil; the test cannot show the pin surviving")
	}
	if items := a.detailMenuItems(db); len(items) == 0 {
		t.Fatal("setup offers no Delete on the shown node; the test cannot show it surviving")
	}

	// A node on another, live server, with no cache entry: the loading branch.
	next, _ := newConnectedNode("orders")
	db.ShowNodeDetails(a, next)

	if got := db.grid.Status(); got != "Loading..." {
		t.Fatalf("status = %q, want Loading... — the test is not exercising the loading branch", got)
	}
	if got := db.grid.Row(0); got != nil {
		t.Errorf("grid row 0 = %v while loading another node, want none — it is %q's", got, shown.label)
	}
	if db.rowObjs != nil {
		t.Errorf("rowObjs = %v while loading another node, want nil", db.rowObjs)
	}
	if db.charts != nil {
		t.Errorf("charts = %d panels while loading another node, want none", len(db.charts))
	}
	if db.tooltip != nil {
		t.Errorf("tooltip = %+v while loading another node, want nil", db.tooltip)
	}
	if items := a.detailMenuItems(db); items != nil {
		t.Errorf("detailMenuItems = %d items while loading, want none — that is Delete of %q's "+
			"object on the new node's server", len(items), shown.label)
	}
}

// A Refresh reloads the node on screen through the same loading branch. Its
// rows are still that node's, so they stay up rather than flashing empty, but
// their objects go: nothing says which of them the reload will find gone.
func TestRefreshKeepsRowsButDropsTheirObjects(t *testing.T) {
	a := newTestApp()
	node, _ := newConnectedNode("orders")

	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.currentNode = node
	db.applyResult(&detailResult{
		cols: []string{"Name", "Type"},
		rows: [][]string{{"dbo.orders", "Table"}},
		objs: []nodeData{{Type: NodeTable, Name: "orders", Schema: "dbo"}},
	})
	db.RefreshCurrent(a)

	if got := db.grid.Status(); got != "Loading..." {
		t.Fatalf("status = %q, want Loading...", got)
	}
	if got := db.grid.Row(0); got == nil {
		t.Error("grid row 0 gone during a Refresh, want the node's row kept")
	}
	if items := a.detailMenuItems(db); items != nil {
		t.Errorf("detailMenuItems = %d items during a Refresh, want none", len(items))
	}
}

// The defence behind both resets: row objects installed for one node are
// never offered for Delete while another is current, whatever path left them.
func TestDetailMenuRefusesObjectsOfAnotherNode(t *testing.T) {
	a := newTestApp()
	serverA := &dbconn.ServerConn{}
	shown := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, conn: serverA}}

	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.currentNode = shown
	db.applyResult(&detailResult{
		cols: []string{"Name", "Type"},
		rows: [][]string{{"dbo.orders", "Table"}},
		objs: []nodeData{{Type: NodeTable, Name: "orders", Schema: "dbo"}},
	})
	if items := a.detailMenuItems(db); len(items) == 0 {
		t.Fatal("setup offers no Delete on the shown node")
	}

	// A path that swaps currentNode without resetting — the shape of both bugs
	// above.
	db.currentNode, _ = newConnectedNode("orders")
	if items := a.detailMenuItems(db); items != nil {
		t.Errorf("detailMenuItems = %d items with another node current, want none", len(items))
	}
}

// TestDetailLoadersCoverage pins the detailLoaders table against the rest of
// the dispatch: no entry for a type only fetch handles, and none for a placeholder
// type (NodeLoading/NodeError have no details). Shared folder entries also serve
// synchronous schema/group projections through fetchNodeDetails.
// fetch's own cases are read out of its switch rather than listed, so a type
// moved between the two is checked without anyone remembering this test.
func TestDetailLoadersCoverage(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "detail_browser_runs.go", nil, 0)
	if err != nil {
		t.Fatalf("parsing detail_browser_runs.go: %v", err)
	}
	var progressive []string
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "fetch" || fn.Recv == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if cc, ok := n.(*ast.CaseClause); ok {
				for _, e := range cc.List {
					if id, ok := e.(*ast.Ident); ok {
						progressive = append(progressive, id.Name)
					}
				}
			}
			return true
		})
	}
	if len(progressive) == 0 {
		t.Fatal("found no case in DetailBrowser.fetch's switch — has it moved?")
	}
	names := nodeTypeNames(t)
	for nt := range detailLoaders {
		if nt < 0 || nt >= nodeTypeCount {
			t.Errorf("detailLoaders has an entry for NodeType %d, outside the const block", nt)
			continue
		}
		if slices.Contains(progressive, names[nt]) && listingProviderFor(nt) == nil {
			t.Errorf("%s is in detailLoaders, but DetailBrowser.fetch handles it itself — the entry never runs", names[nt])
		}
		if nodeKinds[nt].class == kindPlaceholder {
			t.Errorf("%s is a placeholder type with a detailLoaders entry", names[nt])
		}
	}
}
