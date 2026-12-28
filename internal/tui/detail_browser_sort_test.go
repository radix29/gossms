package tui

import (
	"cmp"
	"database/sql/driver"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/gdamore/tcell/v3"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func TestDetailsItemForegroundUsesTypedIdentityAcrossThemesAndSorting(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	pane := NewDetailBrowser("Details")
	pane.SetBounds(0, 0, 100, 20)
	pane.currentNode = &explorerNode{data: nodeData{Type: NodeDatabase}}
	rows := [][]string{
		{"Tables", detailFolderValue}, {"Tables", detailFolderValue}, {"dbo", "Schema"},
		{"Views", detailFolderValue}, {"Server", "Server"}, {"Size", "Object"},
	}
	objs := []nodeData{
		{Type: NodeTables}, {Type: NodeTable, Name: "Tables", IsSystem: true},
		{Type: NodeSchemaGroup, Schema: "dbo"}, {Type: NodeViews}, {},
		{Type: NodeTable, Name: "Size"},
	}
	pane.showRows([]string{"Name", "Type"}, rows, objs)
	custom := theme.MCRetro
	custom.GridItemText = tcell.NewRGBColor(180, 190, 200)
	custom.GridFolderPrefix = ""
	s := tuikittest.NewMockScreen(t, 100, 20)
	for _, tc := range []struct {
		p            theme.Palette
		item, folder tcell.Color
	}{
		{theme.MCRetro, tcell.NewRGBColor(204, 204, 204), tcell.NewRGBColor(255, 255, 255)},
		{theme.Light, theme.Light.Text, theme.Light.Text},
		{theme.MC, theme.MC.Text, theme.MC.Text},
		{theme.Default, theme.Default.Text, theme.Default.Text},
		{theme.Classic, theme.Classic.Text, theme.Classic.Text},
		{custom, custom.GridItemText, tcell.NewRGBColor(255, 255, 255)},
		{theme.MCRetro, tcell.NewRGBColor(204, 204, 204), tcell.NewRGBColor(255, 255, 255)},
	} {
		theme.SetPalette(tc.p)
		for pass := range 3 {
			pane.grid.SetSelectedCell(0, 0)
			pane.Draw(s)
			b := pane.grid.Bounds()
			for i := range len(pane.rowObjs) {
				obj, ok := pane.rowObject(i)
				if !ok {
					t.Fatal("displayed row lost its source object")
				}
				want := tc.item
				if obj.Type == NodeTables || obj.Type == NodeViews {
					want = tc.folder
				}
				for col, x := range []int{b.X + 1, b.X + pane.grid.ColumnWidth(0) + 1} {
					if i == 0 && col == 0 {
						continue
					}
					if _, style, _ := s.Get(x, b.Y+2+i); style.GetForeground() != want {
						t.Errorf("pass %d type %v col %d foreground = %v, want %v", pass, obj.Type, col, style.GetForeground(), want)
					}
				}
			}
			switch pass {
			case 0:
				pane.grid.SetSort(controls.GridSort{Column: "Name"})
			case 1:
				pane.reload = pane.currentNode
				pane.showRows([]string{"Name", "Type"}, rows, objs)
			}
		}
	}
}

func TestReviewGroupedFamilyRefreshIsolation(t *testing.T) {
	responses := []fakeResponse{dbByNameResp(idxDatabase, 5),
		{match: "FROM   sys.views o", cols: 6, rows: [][]driver.Value{
			{int64(1), "sales", "vOrders", treeFamilyCreated, treeFamilyCreated, false},
		}},
		{match: "FROM   sys.procedures o", cols: 5, rows: [][]driver.Value{
			{int64(2), "sales", "pOrders", treeFamilyCreated, treeFamilyCreated},
			{int64(3), "other", "pOther", treeFamilyCreated, treeFamilyCreated},
		}},
	}
	sc, inst := newGConn(t, responses...)
	peer, _ := newGConn(t, responses...)
	a := newTestApp()
	a.groupBySchema = true
	var viewFolder, procFolder, peerFolder *explorerNode
	for _, conn := range []*dbconn.ServerConn{sc, peer} {
		root := a.explorer.AddRoot("server", conn)
		root.Expanded = true
		views := &explorerNode{label: "Views", data: nodeData{Type: NodeViews, DBName: idxDatabase, conn: conn}}
		procs := &explorerNode{label: "Stored Procedures", data: nodeData{Type: NodeStoredProcedures, DBName: idxDatabase, conn: conn}}
		views.Expanded, procs.Expanded = true, true
		a.explorer.SetChildren(root, []*explorerNode{views, procs})
		a.explorer.SetChildren(views, []*explorerNode{{label: "sales.vOrders", data: nodeData{
			Type: NodeView, DBName: idxDatabase, Schema: "sales", Name: "vOrders",
		}}})
		a.explorer.SetChildren(procs, []*explorerNode{
			{label: "sales.pOrders", data: nodeData{Type: NodeStoredProcedure, DBName: idxDatabase, Schema: "sales", Name: "pOrders"}},
			{label: "other.pOther", data: nodeData{Type: NodeStoredProcedure, DBName: idxDatabase, Schema: "other", Name: "pOther"}},
		})
		if conn == sc {
			viewFolder, procFolder = views, procs
		} else {
			peerFolder = procs
		}
	}
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 35)
	selectGroup := func(folder *explorerNode, schema string) *explorerNode {
		t.Helper()
		index := slices.IndexFunc(folder.Children, func(n *explorerNode) bool { return n.data.Schema == schema })
		if index < 0 {
			t.Fatalf("no %s schema group in %s", schema, folder.label)
		}
		group := folder.Children[index]
		a.explorer.tree.Select(group)
		drainUntil(t, a, func() bool { return browser.run.Idle() }, "group Details")
		if browser.currentNode != group || len(browser.base.rows) != 1 {
			t.Fatal("group transition did not load the expected collection")
		}
		return group
	}
	peerGroup := selectGroup(peerFolder, "sales")
	procSales := selectGroup(procFolder, "sales")
	procOther := selectGroup(procFolder, "other")
	savedPeer, savedSales, savedOther := browser.cache[peerGroup], browser.cache[procSales], browser.cache[procOther]
	selectGroup(viewFolder, "sales")
	before := len(inst.Reads("FROM   sys.procedures o"))
	browser.OnRefresh()
	drainUntil(t, a, func() bool { return browser.run.Idle() }, "Views group Refresh")
	if browser.cache[peerGroup] != savedPeer || browser.cache[procSales] != savedSales || browser.cache[procOther] != savedOther {
		t.Fatal("Views refresh evicted an unrelated grouped family, schema or connection")
	}
	selectGroup(procFolder, "sales")
	if len(inst.Reads("FROM   sys.procedures o")) != before {
		t.Fatal("returning to unrelated group reread healthy metadata")
	}
}

// sortTestPane shows a Tables-folder-shaped list on a fresh pane: rows in the
// loader's order, each with its row object.
func sortTestPane(t *testing.T) (*DetailBrowser, [][]string) {
	t.Helper()
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.currentNode = &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, conn: &dbconn.ServerConn{}}}
	rows := [][]string{
		{"dbo.beta", "1,200", "9 MB"},
		{"dbo.Alpha", "35", "120 MB"},
		{"dbo.gamma", "…", "N/A"},
		{"dbo.delta", "1,000,000", "2 MB"},
	}
	objs := make([]nodeData, len(rows))
	for i, r := range rows {
		objs[i] = nodeData{Type: NodeTable, Schema: "dbo", Name: r[0][4:]}
	}
	db.applyResult(&detailResult{cols: []string{"Name", "Row Count", "Data (MB)"}, rows: rows, objs: objs})
	return db, rows
}

func gridColumn(db *DetailBrowser, col int) []string {
	var out []string
	for i := range len(db.base.rows) {
		out = append(out, db.grid.Row(i)[col])
	}
	return out
}

// clickHeader presses and releases on column col's header cell.
func clickHeader(db *DetailBrowser, col int) {
	x := db.grid.Bounds().X + 1
	for i := range col {
		x += db.grid.ColumnWidth(i)
	}
	y := db.grid.Bounds().Y
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
}

// A header click sorts by the column's value (numbers numerically, despite the
// separators and units), a second click reverses it, and a cell with no value
// yet stays last both ways. The row objects move with their rows, since Delete
// reads them by grid row.
func TestDetailBrowserHeaderClickSortsRowsAndObjects(t *testing.T) {
	db, _ := sortTestPane(t)

	clickHeader(db, 1)
	if got, want := gridColumn(db, 0), []string{"dbo.Alpha", "dbo.beta", "dbo.delta", "dbo.gamma"}; !slices.Equal(got, want) {
		t.Fatalf("Row Count ascending = %v, want %v", got, want)
	}
	if col, desc := db.grid.SortIndicator(); col != 1 || desc {
		t.Errorf("indicator = (%d, %v), want (1, false)", col, desc)
	}
	clickHeader(db, 1)
	if got, want := gridColumn(db, 0), []string{"dbo.delta", "dbo.beta", "dbo.Alpha", "dbo.gamma"}; !slices.Equal(got, want) {
		t.Fatalf("Row Count descending = %v, want %v", got, want)
	}
	for i := range len(db.rowObjs) {
		o, ok := db.rowObject(i)
		if !ok {
			t.Fatal("displayed row lost its source object")
		}
		if "dbo."+o.Name != db.grid.Row(i)[0] {
			t.Errorf("row %d shows %q but its object is %q", i, db.grid.Row(i)[0], o.Name)
		}
	}

	clickHeader(db, 2)
	if got, want := gridColumn(db, 0), []string{"dbo.delta", "dbo.beta", "dbo.Alpha", "dbo.gamma"}; !slices.Equal(got, want) {
		t.Errorf("Data (MB) ascending = %v, want %v", got, want)
	}
	clickHeader(db, 0)
	if got, want := gridColumn(db, 0), []string{"dbo.Alpha", "dbo.beta", "dbo.delta", "dbo.gamma"}; !slices.Equal(got, want) {
		t.Errorf("Name ascending = %v, want %v (case-insensitive)", got, want)
	}
}

// The cursor stays on the object it was on, not on its old index.
func TestDetailBrowserSortKeepsTheCursorOnItsRow(t *testing.T) {
	db, _ := sortTestPane(t)
	db.grid.SetSelectedCell(3, 0) // dbo.delta
	clickHeader(db, 0)
	r, _ := db.grid.SelectedCell()
	if got := db.grid.Row(r)[0]; got != "dbo.delta" {
		t.Errorf("cursor on %q after sorting, want dbo.delta", got)
	}
}

func TestDetailBrowserReloadSeparatesSameNamedFolderAndSchema(t *testing.T) {
	db := NewDetailBrowser("Details")
	db.SetBounds(0, 0, 80, 20)
	db.currentNode = &explorerNode{data: nodeData{Type: NodeViews, DBName: "appdb"}}
	folder := nodeData{Type: NodeSystemViews, DBName: "appdb"}
	group := nodeData{Type: NodeSchemaGroup, DBName: "appdb", Schema: "System Views", GroupOf: NodeViews}
	db.showRows(groupedFolderColumns, [][]string{{"System Views", "1"}, {"System Views", ""}},
		[]nodeData{group, folder})
	db.grid.SetSelectedCell(0, 1)
	db.reload = db.currentNode
	db.showRows(groupedFolderColumns, [][]string{{"System Views", ""}, {"System Views", "2"}},
		[]nodeData{folder, group})
	row, col := db.grid.SelectedCell()
	obj, ok := db.rowObject(row)
	if row != 1 || col != 1 || !ok || obj.key() != group.key() {
		t.Fatalf("reload selected (%d,%d), want the schema group at (1,1)", row, col)
	}
}

func TestDetailBrowserNativeViewBorrowsObjectsAndRestoresLatestLoadingCursor(t *testing.T) {
	a := newTestApp()
	node, _ := newConnectedNode("Tables")
	result := func(names ...string) *detailResult {
		r := &detailResult{cols: []string{"Name", "Rank"}}
		for i, name := range names {
			r.rows = append(r.rows, []string{name, strconv.Itoa(i)})
			r.objs = append(r.objs, nodeData{Type: NodeTable, Schema: "dbo", Name: name})
		}
		return r
	}
	pane := NewDetailBrowser("Details")
	defer pane.Close()
	pane.SetBounds(0, 0, 100, 20)
	original := result("Beta", "Alpha", "Gamma")
	pane.cache[node] = original
	pane.ShowNodeDetails(a, node)
	pane.grid.SortByColumn(0)
	if pane.grid.Row(0)[0] != "Alpha" || &pane.rowObjs[0] != &original.objs[0] {
		t.Fatal("native presentation did not sort borrowed source objects")
	}
	pane.grid.SetColumnWidth(0, 30)
	pane.grid.SetSelectedCell(0, 1)
	menu := pane.grid.SortMenuItems()
	pane.RefreshCurrent(a)
	pane.grid.SetSelectedCell(1, 1) // Beta, selected after loading started.
	pane.RefreshCurrent(a)
	menu[1].Action()
	pane.grid.SortByColumn(0)
	if pane.grid.Sort().Descending || len(pane.grid.SortMenuItems()) != 0 || len(pane.selectedRowObjects()) != 0 {
		t.Fatal("retained loading rows remained sortable or actionable")
	}
	pane.applyResult(result("Gamma", "Aardvark", "Beta", "Alpha"))
	row, col := pane.grid.SelectedCell()
	if row != 2 || col != 1 || pane.grid.Row(row)[0] != "Beta" || pane.grid.ColumnWidth(0) != 30 {
		t.Fatalf("reload lost latest logical cursor/width: row=%d col=%d", row, col)
	}
	pane.grid.SortByColumn(0)
	if objects := pane.selectedRowObjects(); len(objects) != 1 || objects[0].Name != "Beta" {
		t.Fatal("native reorder lost the selected SQL object")
	}
}

// Cells a progressive loader fills in place after the sort reach the sorted
// view, and its last stage re-sorts them out of the placeholders' order.
func TestDetailBrowserSortReappliesWhenTheBackfillLands(t *testing.T) {
	db, rows := sortTestPane(t)
	clickHeader(db, 1)
	rows[2][1] = "5" // dbo.gamma's count lands
	if r := slices.IndexFunc(db.base.rows, func(r []string) bool { return r[0] == "dbo.gamma" }); db.base.rows[r][1] != "5" {
		t.Fatal("an in-place cell write did not reach the pane's rows")
	}
	db.grid.SetSort(db.grid.Sort())
	if got, want := gridColumn(db, 0), []string{"dbo.gamma", "dbo.Alpha", "dbo.beta", "dbo.delta"}; !slices.Equal(got, want) {
		t.Errorf("after the backfill = %v, want %v", got, want)
	}
}

func TestReviewProgressiveResortDiscardsHeldGridPress(t *testing.T) {
	a := newTestApp()
	db, rows := sortTestPane(t)
	defer db.Close()
	clickHeader(db, 1)
	_, seq := db.run.begin(t.Context(), db.currentNode)
	r := db.grid.Bounds()
	db.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.Button1, 0))
	rows[2][1] = "5"
	db.cacheOnlyObjects(a, db.currentNode, seq, db.base.cols, rows, db.base.objs, nil)
	a.drainPending()
	db.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y, tcell.Button1, 0))
	if db.grid.Sort().Column != "Row Count" {
		t.Fatal("held motion became a header click after progressive resort")
	}
	db.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y, tcell.ButtonNone, 0))
	clickHeader(db, 0)
	if db.grid.Sort().Column != "Name" {
		t.Fatal("fresh header click stopped sorting after release")
	}
}

// A Property/Value view is a record whose field order is the loader's; showing
// a node never sorted shows its loader's order, while a Refresh of the sorted
// one keeps it.
func TestDetailBrowserSortScope(t *testing.T) {
	db, _ := sortTestPane(t)
	clickHeader(db, 1)

	db.applyResult(&detailResult{cols: []string{"Name", "Row Count", "Data (MB)"},
		rows: [][]string{{"dbo.b", "2", ""}, {"dbo.a", "1", ""}}})
	if got := gridColumn(db, 0); !slices.Equal(got, []string{"dbo.a", "dbo.b"}) {
		t.Errorf("a refreshed result of the same node = %v, want it still sorted", got)
	}

	db.applyResult(&detailResult{cols: []string{"Property", "Value"},
		rows: [][]string{{"Name", "x"}, {"Collation", "y"}}})
	clickHeader(db, 0)
	if got := gridColumn(db, 0); !slices.Equal(got, []string{"Name", "Collation"}) {
		t.Errorf("Property/Value rows = %v after a header click, want the loader's order", got)
	}
	if col, _ := db.grid.SortIndicator(); col != -1 {
		t.Errorf("a Property/Value view shows a sort indicator on column %d", col)
	}

	dead := &dbconn.ServerConn{}
	dead.Close() // not connected, so showing the node starts no fetch
	db.ShowNodeDetails(newTestApp(), &explorerNode{label: "Views", data: nodeData{Type: NodeViews, conn: dead}})
	if db.grid.Sort() != (controls.GridSort{}) {
		t.Errorf("sort = %+v after showing another node, want none", db.grid.Sort())
	}
}

// Each node keeps its own sort: reselecting a sorted node served from the cache
// shows it sorted again, a node never sorted keeps its loader's order, the node
// a folder reload puts in its place inherits it, and the entries go with their
// connection.
func TestDetailBrowserReselectKeepsTheNodesSort(t *testing.T) {
	a := newTestApp()
	sc := &dbconn.ServerConn{}
	cols := []string{"Name", "Row Count"}
	tables := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, conn: sc}}
	views := &explorerNode{label: "Views", data: nodeData{Type: NodeViews, conn: sc}}

	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.cache[tables] = &detailResult{cols: cols, rows: [][]string{{"dbo.a", "1"}, {"dbo.b", "2"}}}
	db.cache[views] = &detailResult{cols: cols, rows: [][]string{{"dbo.v2", "2"}, {"dbo.v1", "1"}}}

	db.ShowNodeDetails(a, tables)
	clickHeader(db, 1)
	clickHeader(db, 1) // Row Count descending
	if got := gridColumn(db, 0); !slices.Equal(got, []string{"dbo.b", "dbo.a"}) {
		t.Fatalf("Tables sorted = %v, want [dbo.b dbo.a]", got)
	}

	db.ShowNodeDetails(a, views)
	if got := gridColumn(db, 0); !slices.Equal(got, []string{"dbo.v2", "dbo.v1"}) {
		t.Errorf("Views = %v, want its loader's order — Tables' sort leaked onto it", got)
	}
	if col, _ := db.grid.SortIndicator(); col != -1 {
		t.Errorf("Views shows a sort indicator on column %d", col)
	}

	db.ShowNodeDetails(a, tables)
	if got := gridColumn(db, 0); !slices.Equal(got, []string{"dbo.b", "dbo.a"}) {
		t.Errorf("Tables reselected = %v, want it still sorted [dbo.b dbo.a]", got)
	}
	if col, desc := db.grid.SortIndicator(); col != 1 || !desc {
		t.Errorf("Tables reselected: indicator (%d, %v), want (1, true)", col, desc)
	}

	// A folder reload retires the node and puts a new one in its place: the
	// replacement stands for the same folder, so it is shown sorted.
	db.Forget([]*explorerNode{tables})
	reloaded := &explorerNode{label: "Tables", data: tables.data}
	db.cache[reloaded] = &detailResult{cols: cols, rows: [][]string{{"dbo.a", "1"}, {"dbo.c", "3"}, {"dbo.b", "2"}}}
	db.ShowNodeDetails(a, reloaded)
	if got := gridColumn(db, 0); !slices.Equal(got, []string{"dbo.c", "dbo.b", "dbo.a"}) {
		t.Errorf("Tables after a folder reload = %v, want it still sorted [dbo.c dbo.b dbo.a]", got)
	}
	// The same folder on another connection is another folder.
	other := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, conn: &dbconn.ServerConn{}}}
	db.cache[other] = &detailResult{cols: cols, rows: [][]string{{"dbo.a", "1"}, {"dbo.b", "2"}}}
	db.ShowNodeDetails(a, other)
	if col, _ := db.grid.SortIndicator(); col != -1 {
		t.Errorf("Tables on another connection shows a sort indicator on column %d", col)
	}

	db.PurgeConn(sc)
	if len(db.sorts) != 0 {
		t.Errorf("PurgeConn left %d sorts of the closed connection's nodes", len(db.sorts))
	}
}

// A Refresh of the node on screen keeps the cursor on the object it was on,
// wherever the reload puts that object's row (a row added above it, a sorted
// column's figures changed), and on its column. It went back to row 0 of the
// loader's order: the refetch's rows went in through SetData.
func TestDetailBrowserRefreshKeepsTheCursorOnItsRow(t *testing.T) {
	a := newTestApp()
	node, _ := newConnectedNode("Tables")
	cols := []string{"Name", "Row Count"}
	result := func(names ...string) *detailResult {
		r := &detailResult{cols: cols}
		for i, n := range names {
			r.rows = append(r.rows, []string{n, strconv.Itoa(len(names) - i)})
			r.objs = append(r.objs, nodeData{Type: NodeTable, Schema: "dbo", Name: n})
		}
		return r
	}
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.cache[node] = result("a", "b", "c")
	db.ShowNodeDetails(a, node)

	for _, tc := range []struct {
		name   string
		landed *detailResult
		want   int
	}{
		{"row added above", result("new", "a", "b", "c"), 2},
		// b dropped: the cursor stays on its index (2, clamped).
		{"row gone", result("a", "c"), 1},
	} {
		db.grid.SetSelectedCell(slices.Index(gridColumn(db, 0), "b"), 1)
		db.RefreshCurrent(a)
		db.applyResult(tc.landed) // what the refetch's postFinalResult runs
		if row, col := db.grid.SelectedCell(); row != tc.want || col != 1 {
			t.Errorf("%s: cursor = (%d,%d), want (%d,1)", tc.name, row, col, tc.want)
		}
	}

	// Sorted by Row Count ascending, the cursor on c; the reload reverses the
	// counts, so c's row moves from the top to the bottom.
	db.applyResult(result("a", "b", "c"))
	clickHeader(db, 1)
	db.grid.SetSelectedCell(0, 1) // c, count 1
	db.RefreshCurrent(a)
	reversed := result("a", "b", "c")
	for i, r := range reversed.rows {
		r[1] = strconv.Itoa(i + 1)
	}
	db.applyResult(reversed)
	if row, _ := db.grid.SelectedCell(); db.grid.Row(row)[0] != "c" {
		t.Errorf("cursor on %q after the sorted reload, want c", db.grid.Row(row)[0])
	}

	// Another node's rows start at the top.
	other, _ := newConnectedNode("Views")
	db.cache[other] = result("x", "y", "z")
	db.grid.SetSelectedCell(2, 1)
	db.ShowNodeDetails(a, other)
	if row, _ := db.grid.SelectedCell(); row != 0 {
		t.Errorf("cursor row = %d on another node, want 0", row)
	}
}

func TestDetailBrowserRefreshKeepsViewWhileParentFocused(t *testing.T) {
	a := newTestApp()
	saved := *theme.Active()
	theme.SetPalette(theme.MCRetro)
	t.Cleanup(func() { theme.SetPalette(saved) })
	node, _ := newConnectedNode("Tables")
	cols := []string{"Name", "Row Count"}
	result := func(value string) *detailResult {
		r := &detailResult{cols: cols}
		for i := range 30 {
			r.rows = append(r.rows, []string{strconv.Itoa(i), value})
		}
		return r
	}
	db := NewDetailBrowser("test")
	db.grid.OnParentClick = func() {}
	db.SetBounds(0, 0, 100, 10)
	db.cache[node] = result("before")
	db.ShowNodeDetails(a, node)
	db.grid.SetColumnWidth(0, 27)
	db.grid.SetColumnWidth(1, 19)
	db.grid.SetSelectedCell(15, 1)
	scroll := db.grid.ScrollRow()
	if scroll == 0 {
		t.Fatal("fixture did not scroll")
	}
	db.HandleMouse(tcell.NewEventMouse(1, 2, tcell.Button1, tcell.ModNone))
	db.HandleMouse(tcell.NewEventMouse(1, 2, tcell.ButtonNone, tcell.ModNone))
	if db.grid.SelectedRow() != -1 {
		t.Fatal("fixture did not focus parent chrome")
	}
	db.RefreshCurrent(a)
	db.applyResult(result("after"))
	if db.grid.SelectedRow() != -1 {
		t.Error("reload dropped parent chrome focus")
	}
	if r, c := db.grid.CursorCell(); r != 15 || c != 1 {
		t.Errorf("reload lost remembered cursor: %d/%d, want 15/1", r, c)
	}
	if got := db.grid.ScrollRow(); got != scroll {
		t.Errorf("reload scroll=%d, want %d", got, scroll)
	}
	if a, b := db.grid.ColumnWidth(0), db.grid.ColumnWidth(1); a != 27 || b != 19 {
		t.Errorf("reload widths=%d/%d, want 27/19", a, b)
	}
}

func TestDetailBrowserEmptyRefreshKeepsColumnWidths(t *testing.T) {
	for _, initiallyEmpty := range []bool{false, true} {
		for _, refreshes := range []int{1, 2} {
			t.Run(fmt.Sprintf("initiallyEmpty=%t/refreshes=%d", initiallyEmpty, refreshes), func(t *testing.T) {
				a := newTestApp()
				node, _ := newConnectedNode("Tables")
				result := func(names ...string) *detailResult {
					r := &detailResult{cols: []string{"Name", "Row Count"}}
					for _, name := range names {
						r.rows = append(r.rows, []string{name, "1"})
					}
					return r
				}
				db := NewDetailBrowser("test")
				defer db.Close()
				db.SetBounds(0, 0, 100, 30)
				db.cache[node] = result()
				if !initiallyEmpty {
					db.cache[node] = result("before")
				}
				db.ShowNodeDetails(a, node)
				db.grid.SetColumnWidth(0, 37)
				db.grid.SetColumnWidth(1, 19)
				if !initiallyEmpty {
					db.RefreshCurrent(a)
					db.applyResult(result())
				}
				for range refreshes {
					db.RefreshCurrent(a)
				}
				db.applyResult(result("after"))
				if got := db.grid.ColumnWidthOverrides(); !slices.Equal(got, []int{37, 19}) {
					t.Errorf("repopulated widths=%v, want [37 19]", got)
				}
				if row, _ := db.grid.CursorCell(); row != 0 || db.grid.Row(row)[0] != "after" {
					t.Errorf("repopulated cursor row=%d, want first new row", row)
				}
			})
		}
	}
}

func TestCompareVersionText(t *testing.T) {
	ordered := []string{"1.0", "1.0-1", "1.0.1", "1.5", "1.5dev", "1.10", "1.13", "3.4.2", "3.10",
		"99999999999999999999.1", "100000000000000000000.0", "unpackaged"}
	for i, a := range ordered {
		for j, b := range ordered {
			if got, want := compareVersionText(a, b), cmp.Compare(i, j); got != want {
				t.Errorf("compareVersionText(%q, %q) = %d, want %d", a, b, got, want)
			}
		}
	}
	for _, p := range [][2]string{{"1.01", "1.1"}, {"1.0-RC1", "1.0-rc1"}, {" 1.0 ", "1.0"}} {
		if got := compareVersionText(p[0], p[1]); got != 0 {
			t.Errorf("compareVersionText(%q, %q) = %d, want 0", p[0], p[1], got)
		}
	}
}

// Cryptographic Providers' Version sorts as versions, not text or decimals,
// both ways and across a Refresh, and draws left-aligned even when it reads as
// a number; the same header on another list keeps the defaults.
func TestDetailBrowserVersionColumnSortsAsVersions(t *testing.T) {
	for _, tc := range []struct {
		name     string
		node     NodeType
		versions []string
		asc      []string
		left     bool
	}{
		{"four parts", NodeCryptographicProviders, []string{"1.10.0.0", "2.1.0.0", "", "1.5.0.0"},
			[]string{"1.5.0.0", "1.10.0.0", "2.1.0.0", ""}, true},
		{"two parts", NodeCryptographicProviders, []string{"1.13", "2.1", "", "1.5"},
			[]string{"1.5", "1.13", "2.1", ""}, true},
		{"another list", NodeTables, []string{"1.13", "2.1", "", "1.5"},
			[]string{"1.13", "1.5", "2.1", ""}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := NewDetailBrowser("test")
			db.SetBounds(0, 0, 100, 30)
			db.currentNode = &explorerNode{data: nodeData{Type: tc.node, conn: &dbconn.ServerConn{}}}
			show := func() {
				var rows [][]string
				for i, v := range tc.versions {
					rows = append(rows, []string{"n" + strconv.Itoa(i), "Enabled", v, "p.dll"})
				}
				db.applyResult(&detailResult{cols: []string{"Name", "State", "Version", "DLL path"}, rows: rows})
			}
			show()
			clickHeader(db, 2)
			if got := gridColumn(db, 2); !slices.Equal(got, tc.asc) {
				t.Fatalf("ascending = %q, want %q", got, tc.asc)
			}
			s := tuikittest.NewMockScreen(t, 100, 30)
			db.Draw(s)
			b := db.grid.Bounds()
			x := b.X + db.grid.ColumnWidth(0) + db.grid.ColumnWidth(1) + 1
			cell, _, _ := s.Get(x, b.Y+2)
			if left := cell == tc.asc[0][:1]; left != tc.left {
				t.Errorf("first cell of the Version column = %q, want left-aligned %v", cell, tc.left)
			}
			db.reload = db.currentNode
			show()
			if got := gridColumn(db, 2); !slices.Equal(got, tc.asc) {
				t.Errorf("after a Refresh = %q, want %q", got, tc.asc)
			}
			clickHeader(db, 2)
			desc := slices.Clone(tc.asc[:3])
			slices.Reverse(desc)
			if got, want := gridColumn(db, 2), append(desc, ""); !slices.Equal(got, want) {
				t.Errorf("descending = %q, want %q", got, want)
			}
		})
	}
}
