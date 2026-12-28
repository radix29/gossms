package tui

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/scripting"
)

// searchObjectsMatch is in the read SearchObjects issues and no other.
const searchObjectsMatch = "AS table_kind"

// searchResp answers one database's search with rows of schema, name,
// type_desc, type, table kind, the parent's schema, name and type_desc, and
// the column.
func searchResp(database string, rows ...[]driver.Value) fakeResponse {
	return fakeResponse{match: searchObjectsMatch, db: database, cols: 9, rows: rows}
}

func searchProc(name string) []driver.Value {
	return []driver.Value{"dbo", name, "SQL_STORED_PROCEDURE", "P", int64(0), nil, nil, nil, ""}
}

func accessResp(rows ...[]driver.Value) fakeResponse {
	return fakeResponse{match: "HAS_DBACCESS(name)", cols: 2, rows: rows}
}

func newSearchApp(t *testing.T, responses ...fakeResponse) (*App, *db.ServerConn, *gFake) {
	t.Helper()
	a, _ := newStatusTestApp(t, 120, 40)
	a.detailBrowser = nil // it would read the selected server's details
	sc, inst := newGConn(t, responses...)
	sc.Opts.Server = "srv"
	addTestConnOf(a, sc)
	return a, sc, inst
}

func typeSearch(d *ObjectSearchDialog, text string) {
	for _, r := range text {
		d.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
	}
}

func searchKey(d *ObjectSearchDialog, k tcell.Key) { d.HandleKey(tcell.NewEventKey(k, "", 0)) }

// searchTree fills n's folders all the way down, the fixed ones from their
// real loaders and an object folder from objects, so a walk needs no server.
func searchTree(t *testing.T, a *App, sc *db.ServerConn, n *explorerNode, objects map[NodeType][]*explorerNode) {
	t.Helper()
	l := loaderCtx{ctx: t.Context(), sc: sc}
	var children []*explorerNode
	switch listed, ok := objects[n.data.Type]; {
	case ok:
		for _, o := range listed {
			c := &explorerNode{label: o.label, data: o.data}
			c.data.conn = sc
			children = append(children, c)
		}
	case n.data.Type == NodeDatabase:
		children = databaseChildren(l, n, true)
	default:
		switch n.data.Type {
		case NodeServer, NodeProgrammability, NodeTypes, NodeTable, NodeView, NodeDatabaseSnapshot:
			var err error
			if children, err = childLoaders[n.data.Type](l, n); err != nil {
				t.Fatal(err)
			}
		}
	}
	a.explorer.SetChildren(n, children)
	for _, c := range children {
		searchTree(t, a, sc, c, objects)
	}
}

func objNode(t NodeType, schema, name string) *explorerNode {
	return &explorerNode{label: schema + "." + name, data: nodeData{Type: t, Schema: schema, Name: name, DBName: "app"}}
}

// searchObjectFolders is one object per folder a result can be in, each
// beside a near miss, so a match on the name alone picks the wrong one.
func searchObjectFolders() map[NodeType][]*explorerNode {
	database := func(t NodeType, name string) *explorerNode {
		return &explorerNode{label: name, data: nodeData{Type: t, Name: name, DBName: name}}
	}
	folder := func(t NodeType) *explorerNode {
		return &explorerNode{label: nodeTypeName(t), data: nodeData{Type: t, DBName: "app"}}
	}
	pair := func(t NodeType, name string) []*explorerNode {
		return []*explorerNode{objNode(t, "S", strings.ToLower(name)), objNode(t, "s", name), objNode(t, "S", name)}
	}
	return map[NodeType][]*explorerNode{
		NodeDatabases:         {folder(NodeSystemDatabases), folder(NodeDatabaseSnapshots), database(NodeDatabase, "app")},
		NodeSystemDatabases:   {database(NodeDatabase, "msdb")},
		NodeDatabaseSnapshots: {database(NodeDatabaseSnapshot, "snap")},
		NodeTables: append([]*explorerNode{folder(NodeSystemTables), folder(NodeFileTables),
			folder(NodeExternalTables), folder(NodeGraphTables)}, pair(NodeTable, "Orders")...),
		NodeSystemTables:          pair(NodeTable, "SysT"),
		NodeFileTables:            pair(NodeTable, "FileT"),
		NodeExternalTables:        pair(NodeTable, "ExtT"),
		NodeGraphTables:           pair(NodeTable, "GraphT"),
		NodeViews:                 pair(NodeView, "V"),
		NodeStoredProcedures:      pair(NodeStoredProcedure, "Proc"),
		NodeFunctions:             pair(NodeFunction, "Fn"),
		NodeSequences:             pair(NodeSequence, "Seq"),
		NodeSynonyms:              pair(NodeSynonym, "Syn"),
		NodeUserDefinedDataTypes:  pair(NodeUserDefinedDataType, "Alias"),
		NodeUserDefinedTableTypes: pair(NodeUserDefinedTableType, "TT"),
		NodeUserDefinedTypes:      pair(NodeUserDefinedType, "Clr"),
		NodeRules:                 pair(NodeRule, "Rule"),
		NodeDefaults:              pair(NodeDefault, "Def"),
		NodeTriggers:              pair(NodeTrigger, "Trg"),
		NodeColumns:               pair(NodeColumn, "Col"),
		NodeViewColumns:           pair(NodeViewColumn, "Col"),
	}
}

// Every kind of result has a node, and Go To selects that node and no other,
// flat and grouped by schema.
func TestGoToObjectReachesEveryKind(t *testing.T) {
	type m = gosmo.ObjectMatch
	trigger := func(kind gosmo.TableKind, parent, parentType, typ string) m {
		return m{Name: "Trg", Type: typ, TableKind: kind, ParentSchema: "S", ParentName: parent, ParentTypeDesc: parentType}
	}
	cases := []struct {
		match    m
		database string
		home     databaseHome
		path     string // the folders and objects above the node, from the database
	}{
		{match: m{Name: "Orders", Type: "U", TableKind: gosmo.TableKindUser}, path: "Tables"},
		{match: m{Name: "SysT", Type: "U", TableKind: gosmo.TableKindSystem}, path: "Tables > System Tables"},
		{match: m{Name: "FileT", Type: "U", TableKind: gosmo.TableKindFileTable}, path: "Tables > FileTables"},
		{match: m{Name: "ExtT", Type: "U", TableKind: gosmo.TableKindExternal}, path: "Tables > External Tables"},
		{match: m{Name: "GraphT", Type: "U", TableKind: gosmo.TableKindGraph}, path: "Tables > Graph Tables"},
		{match: m{Name: "V", Type: "V"}, path: "Views"},
		{match: m{Name: "Proc", Type: "P"}, path: "Programmability > Stored Procedures"},
		{match: m{Name: "Proc", Type: "PC"}, path: "Programmability > Stored Procedures"},
		{match: m{Name: "Proc", Type: "X"}, path: "Programmability > Stored Procedures"},
		{match: m{Name: "Fn", Type: "FN"}, path: "Programmability > Functions"},
		{match: m{Name: "Fn", Type: "IF"}, path: "Programmability > Functions"},
		{match: m{Name: "Fn", Type: "TF"}, path: "Programmability > Functions"},
		{match: m{Name: "Fn", Type: "FS"}, path: "Programmability > Functions"},
		{match: m{Name: "Fn", Type: "FT"}, path: "Programmability > Functions"},
		{match: m{Name: "Seq", Type: "SO"}, path: "Programmability > Sequences"},
		{match: m{Name: "Syn", Type: "SN"}, path: "Programmability > Synonyms"},
		{match: m{Name: "Rule", Type: "R"}, path: "Programmability > Rules"},
		{match: m{Name: "Def", Type: "D"}, path: "Programmability > Defaults"},
		{match: m{Name: "Alias", TypeDesc: gosmo.TypeDescAliasType}, path: "Programmability > Types > User-Defined Data Types"},
		{match: m{Name: "TT", TypeDesc: gosmo.TypeDescTableType}, path: "Programmability > Types > User-Defined Table Types"},
		{match: m{Name: "Clr", TypeDesc: gosmo.TypeDescCLRType}, path: "Programmability > Types > User-Defined Types"},
		{match: trigger(gosmo.TableKindUser, "Orders", "USER_TABLE", "TR"), path: "Tables > S.Orders > Triggers"},
		{match: trigger(gosmo.TableKindGraph, "GraphT", "USER_TABLE", "TA"), path: "Tables > Graph Tables > S.GraphT > Triggers"},
		{match: trigger(gosmo.TableKindAll, "V", "VIEW", "TR"), path: "Views > S.V > Triggers"},
		{match: m{Name: "Orders", Type: "U", TableKind: gosmo.TableKindUser, Column: "Col"}, path: "Tables > S.Orders > Columns"},
		{match: m{Name: "V", Type: "V", Column: "Col"}, path: "Views > S.V > Columns"},
		{match: m{Name: "Proc", Type: "P"}, database: "msdb", home: homeSystem, path: "Programmability > Stored Procedures"},
		{match: m{Name: "Proc", Type: "P"}, database: "snap", home: homeSnapshot, path: "Programmability > Stored Procedures"},
	}
	for _, grouped := range []bool{false, true} {
		a, _ := newStatusTestApp(t, 120, 40)
		a.detailBrowser = nil // selections would each start a fetch
		a.groupBySchema = grouped
		sc, inst := newGConn(t)
		addTestConnOf(a, sc)
		searchTree(t, a, sc, a.explorer.tree.Roots()[0], searchObjectFolders())
		for _, tc := range cases {
			match := tc.match
			match.Schema = "S"
			h := objectHit{ObjectMatch: &match, database: tc.database, home: tc.home}
			databasePath := "Databases > app"
			switch tc.home {
			case homeSystem:
				databasePath = "Databases > System Databases > msdb"
			case homeSnapshot:
				databasePath = "Databases > Database Snapshots > snap"
			default:
				h.database = "app"
			}
			a.goToObject(sc, h)
			n := a.explorer.Selected()
			name := match.Name
			if match.Column != "" {
				name = match.Column
			}
			if n == nil || n.data.Name != name || n.data.Schema != "S" {
				t.Errorf("grouped %v: %+v selected %+v; status %q", grouped, match, n, a.statusText)
				continue
			}
			var above []string
			for p := n.Parent; p.Parent != nil; p = p.Parent {
				if p.data.Type != NodeSchemaGroup {
					above = append([]string{p.label}, above...)
				}
			}
			if got, want := strings.Join(above, " > "), databasePath+" > "+tc.path; got != want {
				t.Errorf("grouped %v: %+v is under %q, want %q", grouped, match, got, want)
			}
			if a.panels.Focused() {
				t.Error("Go To left the keyboard on the panels")
			}
		}
		if reads := inst.Reads("FROM   sys."); slices.ContainsFunc(reads, func(q string) bool {
			return !strings.Contains(q, "sys.dm_os_sys_info") // the connection's own
		}) {
			t.Errorf("a loaded tree was read again: %q", reads)
		}
	}
}

func synonymsResp(names ...string) fakeResponse {
	r := fakeResponse{match: "FROM   sys.synonyms", cols: 4}
	for i, n := range names {
		r.rows = append(r.rows, []driver.Value{n, "dbo", int64(i + 1), "dbo.x"})
	}
	return r
}

// goToSynonym walks to dbo.name in a tree whose Synonyms folder is loaded
// with "Old" alone, and returns that folder.
func goToSynonym(t *testing.T, filter *nodeFilter, name string, responses ...fakeResponse) (*App, *explorerNode, *gFake) {
	t.Helper()
	a, _ := newStatusTestApp(t, 120, 40)
	a.detailBrowser = nil
	sc, inst := newGConn(t, append([]fakeResponse{dbByNameResp("app", 5)}, responses...)...)
	addTestConnOf(a, sc)
	objects := searchObjectFolders()
	objects[NodeSynonyms] = []*explorerNode{objNode(NodeSynonym, "dbo", "Old")}
	root := a.explorer.tree.Roots()[0]
	searchTree(t, a, sc, root, objects)
	// Not the first Synonyms folder, which is msdb's.
	var app *explorerNode
	for _, n := range root.Children[0].Children {
		if n.data.Type == NodeDatabase {
			app = n
		}
	}
	folder := findDescendantByType(app, NodeSynonyms)
	folder.data.Filter = filter
	a.goToObject(sc, objectHit{ObjectMatch: &gosmo.ObjectMatch{Schema: "dbo", Name: name, Type: "SN"}, database: "app"})
	return a, folder, inst
}

func selectedNodeName(a *App) string {
	if n := a.explorer.Selected(); n != nil {
		return n.data.Name
	}
	return ""
}

// An object created after its folder was read is found by reading the folder
// again, once.
func TestGoToObjectRereadsAStaleFolder(t *testing.T) {
	a, _, _ := goToSynonym(t, nil, "New", synonymsResp("New", "Old"))
	drainUntil(t, a, func() bool { return selectedNodeName(a) == "New" }, "the new synonym")

	a, _, inst := goToSynonym(t, nil, "Gone", synonymsResp("Old"))
	drainUntil(t, a, func() bool { return strings.Contains(a.statusText, "is not listed under") }, "the miss")
	if n := len(inst.Reads("FROM   sys.synonyms")); n != 1 {
		t.Errorf("the folder was read %d times, want 1", n)
	}
}

// A filter that hides the object is offered for removal: Yes clears it and
// goes there, No leaves it.
func TestGoToObjectOffersToClearAFilter(t *testing.T) {
	for _, yes := range []bool{true, false} {
		filter := &nodeFilter{criteria: []filterCriterion{{prop: filterProps(NodeSynonyms)[0], op: opContains, value: "Old"}}}
		a, folder, _ := goToSynonym(t, filter, "New", synonymsResp("New", "Old"))
		confirm := a.confirmDialog()
		drainUntil(t, a, confirm.Visible, "the question")
		if msg := confirm.Message(); !strings.Contains(msg, "dbo.New") || !strings.Contains(msg, "Synonyms") {
			t.Errorf("question = %q", msg)
		}
		if !yes {
			confirm.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", 0))
		}
		confirm.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
		if yes {
			drainUntil(t, a, func() bool { return selectedNodeName(a) == "New" }, "the hidden synonym")
		}
		if folder.data.Filter.active() == yes {
			t.Errorf("answer yes=%v left the filter active: %v", yes, folder.data.Filter.active())
		}
	}
}

// Typing searches once it pauses; the arrows pick from the field and Enter
// goes there.
func TestObjectSearchByNameTypePickGo(t *testing.T) {
	a, _, inst := newSearchApp(t, dbByNameResp("app", 5),
		searchResp("app", searchProc("p1"), searchProc("p2")))
	d := a.objectSearchDialog()
	d.show(a.connections[0], "app")
	typeSearch(d, "p")
	drainUntil(t, a, func() bool { return len(d.hits) == 2 }, "the results")
	if n := len(inst.Reads(searchObjectsMatch)); n != 1 {
		t.Errorf("%d searches, want 1", n)
	}
	if d.status != "2 matches." || d.statusErr {
		t.Errorf("status = %q, error %v", d.status, d.statusErr)
	}
	searchKey(d, tcell.KeyDown)
	if h, _ := d.selected(); h.ObjectMatch == nil || h.Name != "p2" || !d.fText.Focused() {
		t.Fatalf("Down in the field selected %+v, field focused %v", h.ObjectMatch, d.fText.Focused())
	}
	searchKey(d, tcell.KeyEnter)
	if d.Visible() || !strings.Contains(a.statusText, "dbo.p2") {
		t.Errorf("Enter: visible %v, status %q", d.Visible(), a.statusText)
	}
}

// A definition is searched on Enter, never while typing, and a second Enter
// does not start it over.
func TestObjectSearchDefinitionOnlyOnEnter(t *testing.T) {
	gate := make(chan struct{})
	slow := searchResp("app", searchProc("p1"))
	slow.block = gate
	a, _, inst := newSearchApp(t, dbByNameResp("app", 5), slow)
	d := a.objectSearchDialog()
	d.show(a.connections[0], "app")
	d.ddScope.SetSelected(2)
	typeSearch(d, "needle")
	if !d.run.Idle() || !strings.Contains(d.status, "Press Enter") {
		t.Fatalf("typing started a definition search: status %q", d.status)
	}
	searchKey(d, tcell.KeyEnter)
	drainUntil(t, a, func() bool { return len(inst.Reads(searchObjectsMatch)) == 1 }, "the search to start")
	searchKey(d, tcell.KeyEnter)
	close(gate)
	drainUntil(t, a, func() bool { return len(d.hits) == 1 }, "the result")
	if reads := inst.Reads(searchObjectsMatch); len(reads) != 1 || !strings.Contains(reads[0], "sys.sql_modules") {
		t.Errorf("reads = %q", reads)
	}
}

// A newer search replaces the one running, whose late result is dropped; so
// does closing the dialog.
func TestObjectSearchSupersedesAndCancels(t *testing.T) {
	gate := make(chan struct{})
	defer close(gate)
	first := searchResp("app", searchProc("stale"))
	first.arg, first.block = "a", gate
	second := searchResp("app", searchProc("fresh"))
	second.arg = "ab"
	a, _, inst := newSearchApp(t, dbByNameResp("app", 5), first, second)
	d := a.objectSearchDialog()
	d.show(a.connections[0], "app")
	typeSearch(d, "a")
	searchKey(d, tcell.KeyEnter)
	drainUntil(t, a, func() bool { return len(inst.Reads(searchObjectsMatch)) == 1 }, "the first search")
	ctx, ok := inst.ReadContext(searchObjectsMatch)
	typeSearch(d, "b")
	if !ok || ctx.Err() == nil {
		t.Error("the replaced search was not cancelled")
	}
	drainUntil(t, a, func() bool { return len(d.hits) == 1 }, "the second search")
	if d.hits[0].Name != "fresh" {
		t.Errorf("shown %q", d.hits[0].Name)
	}

	d.fText.SetValue("a")
	d.start(d.request(), 0)
	searchKey(d, tcell.KeyEscape)
	if d.Visible() || !d.run.Idle() {
		t.Error("Escape left the search running")
	}
}

// All databases: offline ones, snapshots and those the login cannot open are
// not tried, and one that fails does not lose the others' results.
func TestObjectSearchAllDatabases(t *testing.T) {
	row := func(name string, id int64, state string, source int64) []driver.Value {
		r := slices.Clone(dbByNameResp(name, id).rows[0])
		r[2], r[9] = state, source
		return r
	}
	broken := fakeResponse{match: searchObjectsMatch, db: "broken", err: errors.New("boom")}
	a, sc, inst := newSearchApp(t,
		// First: its statement reads sys.databases too.
		accessResp([]driver.Value{int64(5), true}, []driver.Value{int64(6), true},
			[]driver.Value{int64(7), false}, []driver.Value{int64(4), true}),
		fakeResponse{match: "FROM sys.databases", cols: 11, rows: [][]driver.Value{
			row("app", 5, "ONLINE", 0), row("broken", 6, "ONLINE", 0), row("denied", 7, "ONLINE", 0),
			row("msdb", 4, "ONLINE", 0), row("off", 8, "OFFLINE", 0), row("snap", 9, "ONLINE", 5),
		}},
		searchResp("app", searchProc("p_app")), broken, searchResp("msdb", searchProc("p_msdb")))
	d := a.objectSearchDialog()
	d.show(sc, "")
	typeSearch(d, "p")
	drainUntil(t, a, func() bool { return d.hasShown }, "the results")
	var got []string
	for _, h := range d.hits {
		got = append(got, fmt.Sprintf("%s:%s:%d", h.database, h.Name, h.home))
	}
	if want := []string{"app:p_app:0", "msdb:p_msdb:1"}; !slices.Equal(got, want) {
		t.Errorf("hits = %q, want %q", got, want)
	}
	const want = "2 matches in 2 databases. 1 not accessible to this login. Failed (see Status History): broken."
	if d.status != want || !d.statusErr {
		t.Errorf("status = %q, error %v; want %q", d.status, d.statusErr, want)
	}
	if n := len(inst.Reads(searchObjectsMatch)); n != 3 {
		t.Errorf("%d databases searched, want 3", n)
	}
}

func TestObjectSearchCapsADatabasesResults(t *testing.T) {
	rows := make([][]driver.Value, objectSearchLimit+1)
	for i := range rows {
		rows[i] = searchProc(fmt.Sprintf("p%d", i))
	}
	a, _, inst := newSearchApp(t, dbByNameResp("app", 5), searchResp("app", rows...))
	d := a.objectSearchDialog()
	d.show(a.connections[0], "app")
	typeSearch(d, "p")
	drainUntil(t, a, func() bool { return d.hasShown }, "the results")
	if len(d.hits) != objectSearchLimit || !strings.Contains(d.status, "only the first 500") {
		t.Errorf("%d hits, status %q", len(d.hits), d.status)
	}
	if args := inst.LastReadArgs(searchObjectsMatch); !slices.Contains(args, any(int64(objectSearchLimit+1))) {
		t.Errorf("args = %v, want the cap plus one", args)
	}
}

// Reopened on the same database the dialog still lists the last results; on
// another it starts empty.
func TestObjectSearchKeepsResultsForTheSameDatabase(t *testing.T) {
	a, sc, _ := newSearchApp(t, dbByNameResp("app", 5), searchResp("app", searchProc("p1")))
	d := a.objectSearchDialog()
	d.show(sc, "app")
	typeSearch(d, "p")
	drainUntil(t, a, func() bool { return d.hasShown }, "the results")
	d.close()
	d.show(sc, "app")
	if len(d.hits) != 1 || d.fText.Value() != "p" || !d.run.Idle() {
		t.Errorf("reopened with %d hits, text %q", len(d.hits), d.fText.Value())
	}
	d.close()
	d.show(sc, "")
	if len(d.hits) != 0 || d.fText.Value() != "" || !slices.Equal(d.ddWhere.Items(), []string{allDatabasesLabel}) {
		t.Errorf("another scope kept %d hits, text %q, where %q", len(d.hits), d.fText.Value(), d.ddWhere.Items())
	}
}

// Script and Top 1000 say why they cannot act, and stay open.
func TestObjectSearchRefusesWhatAnObjectCannotDo(t *testing.T) {
	a, sc, _ := newSearchApp(t)
	d := a.objectSearchDialog()
	d.show(sc, "app")
	for _, tc := range []struct {
		match gosmo.ObjectMatch
		act   func()
		want  string
	}{
		{gosmo.ObjectMatch{Schema: "dbo", Name: "p", Type: "P"}, d.selectTop, "needs a table or a view"},
		{gosmo.ObjectMatch{Schema: "dbo", Name: "t", Type: "U", TableKind: gosmo.TableKindSystem},
			func() { d.script(scripting.Create) }, "cannot be scripted as CREATE"},
		{gosmo.ObjectMatch{Schema: "dbo", Name: "r", Type: "R"}, func() { d.script(scripting.Alter) }, "cannot be scripted as ALTER"},
		{gosmo.ObjectMatch{Schema: "dbo", Name: "v", Type: "V"}, d.properties, "a view has no Properties"},
	} {
		d.finish(d.request(), objectSearchResult{hits: []objectHit{{ObjectMatch: &tc.match, database: "app"}}}, nil)
		tc.act()
		if !d.Visible() || !strings.Contains(d.status, tc.want) {
			t.Errorf("%s: visible %v, status %q, want %q", tc.match.Name, d.Visible(), d.status, tc.want)
		}
	}
}

func TestSearchObjectsMenuItem(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	a.detailBrowser = nil
	if item := findMenuBarItem(t, a.buildMenus(), "View", "Search Objects..."); item.Enabled() {
		t.Error("enabled with no connection")
	}
	sc, _ := newGConn(t)
	addTestConnOf(a, sc)
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlP, "", tcell.ModCtrl))
	if d, ok := builtDialog[*ObjectSearchDialog](a); !ok || !d.Visible() || d.sc != sc {
		t.Error("Ctrl+P did not open Search Objects on the connection")
	}
}

// Properties opens for every kind whose node has the dialog, and for no other.
func TestObjectSearchProperties(t *testing.T) {
	for _, tc := range []struct {
		match gosmo.ObjectMatch
		title string
	}{
		{gosmo.ObjectMatch{Type: "U", TableKind: gosmo.TableKindUser, Column: "c"}, "Table Properties"},
		{gosmo.ObjectMatch{Type: "SO"}, "Sequence Properties"},
		{gosmo.ObjectMatch{TypeDesc: gosmo.TypeDescTableType}, "Table Type Properties"},
		{gosmo.ObjectMatch{Type: "P"}, ""},
		{gosmo.ObjectMatch{Type: "FN"}, ""},
		{gosmo.ObjectMatch{Type: "SN"}, ""},
		{gosmo.ObjectMatch{Type: "TR", ParentName: "t"}, ""},
	} {
		a, sc, inst := newSearchApp(t)
		inst.Rescript([]fakeResponse{{match: "", err: errors.New("not read here")}})
		tc.match.Schema, tc.match.Name = "dbo", "x"
		d := a.objectSearchDialog()
		d.show(sc, "app")
		d.finish(d.request(), objectSearchResult{hits: []objectHit{{ObjectMatch: &tc.match, database: "app"}}}, nil)
		d.act(searchProperties)
		if tc.title == "" {
			if !d.Visible() || !strings.Contains(d.status, "has no Properties dialog") {
				t.Errorf("%+v: visible %v, status %q", tc.match, d.Visible(), d.status)
			}
			continue
		}
		p := a.propDialog()
		if d.Visible() || !p.Visible() || !strings.Contains(p.Title(), tc.title) {
			t.Errorf("%+v: search visible %v, Properties visible %v, title %q", tc.match, d.Visible(), p.Visible(), p.Title())
		}
		drainUntil(t, a, func() bool { return len(p.pageRuns) == 0 }, "the page's load")
	}
}

// Enter on a definition search's result opens the module at the text found,
// past the same text in the lines the script adds above it.
func TestObjectSearchOpensDefinitionAtTheMatch(t *testing.T) {
	a, _, inst := newSearchApp(t)
	inst.Rescript([]fakeResponse{dbByNameResp("app", 5), searchResp("app", searchProc("p1")),
		{match: "FROM   sys.procedures p", db: "app", cols: 5, rows: [][]driver.Value{
			{"-- p1\nCREATE PROCEDURE dbo.p1 AS\n\tSET NOCOUNT on;\n\tSELECT 1 /* set nocount on */", true, true, false, int64(9)}}},
		{match: "", cols: 1}})
	d := a.objectSearchDialog()
	d.show(a.connections[0], "app")
	if d.Buttons[0] != "Go To" {
		t.Errorf("buttons %q", d.Buttons)
	}
	d.ddScope.SetSelected(2)
	d.ddScope.OnChange(2)
	if d.Buttons[0] != "Open Definition" || slices.Contains(d.Buttons, "Script CREATE") {
		t.Errorf("a definition search's buttons %q", d.Buttons)
	}
	d.fText.SetValue("SET ")
	searchKey(d, tcell.KeyEnter)
	drainUntil(t, a, func() bool { return len(d.hits) == 1 }, "the result")
	searchKey(d, tcell.KeyEnter)
	drainUntil(t, a, func() bool { return a.activeQueryPanel() != nil }, "the definition")
	ed := a.activeQueryPanel().editor
	if d.Visible() || ed.SelectionText() != "SET " || !strings.Contains(ed.Text(), "SET QUOTED_IDENTIFIER") {
		t.Fatalf("visible %v, selected %q in\n%s", d.Visible(), ed.SelectionText(), ed.Text())
	}
	line := strings.Split(ed.Text(), "\n")[ed.SelectionTopRow()]
	if !strings.Contains(line, "NOCOUNT on;") {
		t.Errorf("opened at %q", line)
	}
	a.findNextInEditor(1)
	if line := strings.Split(ed.Text(), "\n")[ed.SelectionTopRow()]; !strings.Contains(line, "SELECT 1") {
		t.Errorf("F3 went to %q", line)
	}
	if got := a.selectDefinitionMatch(ed, "QUOTED_IDENTIFIER"); !strings.Contains(got, "not in the definition") || ed.HasSelection() {
		t.Errorf("a match above the definition: %q, selected %q", got, ed.SelectionText())
	}
}
