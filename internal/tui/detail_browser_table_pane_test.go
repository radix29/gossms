package tui

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

func tablePaneResponses() []fakeResponse {
	responses := tablePropertiesResponses()
	columns := ftTableColumnsResp(ftCol{"ID", "int", false}, ftCol{"Title", "nvarchar", true})
	columns.db = idxDatabase
	opts := plainIndex()
	opts.primaryKey, opts.unique = true, true
	for i := range responses {
		if responses[i].match == "FROM   sys.indexes i" {
			responses[i] = idxListResp("PK_Orders", 1, opts)
		}
	}
	return append(responses, columns,
		idxColumnsResp([]driver.Value{int64(1), "ID", false, false}),
		fakeResponse{match: "FROM   sys.check_constraints cc", db: idxDatabase, cols: 6,
			rows: [][]driver.Value{{"CK_Title", "([Title] IS NOT NULL)", false, "Title", false, false}}},
		fabricStatisticResponse(false, false))
}

func tablePaneNode(scConn nodeData) *explorerNode {
	scConn.Type, scConn.DBName, scConn.Schema, scConn.Name = NodeTable, idxDatabase, idxSchema, idxTable
	return &explorerNode{label: idxSchema + "." + idxTable, data: scConn}
}

func tablePaneValue(rows [][]string, label string) string {
	for _, r := range rows {
		if r[0] == label {
			return r[1]
		}
	}
	return ""
}

func selectTablePaneFolder(db *DetailBrowser, row int) {
	for db.grid.SelectedRow() < row {
		db.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
	}

	for db.grid.SelectedRow() > row {
		db.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", 0))
	}
}

func TestObjectDetailsTimedOutSummaryRetriesOnReselect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, _ := newGConn(t, tablePaneResponses()...)
		a := newTestApp()
		browser := a.newDetailBrowser()
		defer browser.Close()
		node := tablePaneNode(nodeData{conn: sc})
		config := objectDetailConfigs[NodeTable]
		defer func() { objectDetailConfigs[NodeTable] = config }()
		calls := 0
		objectDetailConfigs[NodeTable] = objectDetailConfig{
			summary: func(ctx context.Context, _ *dbconn.ServerConn, _ *explorerNode) [][]string {
				calls++
				if calls == 1 {
					<-ctx.Done()
					return [][]string{{"Rows", "n/a"}}
				}
				return [][]string{{"Rows", "365"}}
			},
		}
		browser.ShowNodeDetails(a, node)
		time.Sleep(childFetchTimeout + time.Second)
		synctest.Wait()
		a.drainPending()
		if !browser.run.Idle() || len(browser.run.pending) != 0 {
			t.Fatal("timed-out summary left a pending fetch")
		}
		if browser.cache[node] != nil {
			t.Fatal("timed-out summary was cached")
		}
		if len(browser.base.rows) == 0 || browser.grid.Status() == "Loading..." {
			t.Fatal("timeout discarded usable folders or left loading latched")
		}
		browser.ShowNodeDetails(a, nil)
		browser.ShowNodeDetails(a, node)
		synctest.Wait()
		a.drainPending()
		if calls != 2 || tablePaneValue(browser.objectPane.properties, "Rows") != "365" {
			t.Fatal("reselect did not retry the summary")
		}
	})
}
func TestObjectDetailsChildSortSurvivesOwnerReplacementAndPurge(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	other, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	show := func(conn *dbconn.ServerConn) *DetailBrowser {
		browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: conn}))
		drainUntil(t, a, func() bool {
			return browser.run.Idle() && browser.objectPane.child.run.Idle() &&
				len(browser.objectPane.child.base.rows) == 2
		}, "Columns on replacement owner")
		return browser.objectPane.child
	}
	want := detailSort{col: "Name", desc: true}
	show(sc).setSort(want)
	if child := show(other); child.sort != (detailSort{}) {
		t.Fatal("child sort leaked to another connection")
	} else {
		child.setSort(detailSort{col: "Name"})
	}
	if child := show(sc); child.sort != want {
		t.Fatal("child sort lost on owner replacement")
	}
	browser.ShowNodeDetails(a, nil)
	if child := show(sc); child.sort != want {
		t.Fatal("child sort lost on reselect")
	}
	browser.PurgeConn(sc)
	if child := show(other); child.sort != (detailSort{col: "Name"}) {
		t.Fatal("purging one connection removed another connection's sort")
	}
	if child := show(sc); child.sort != (detailSort{}) {
		t.Fatal("purged connection retained child sort")
	}
}

func TestObjectDetailsEnterUsesMainNavigationForSelectorAndChild(t *testing.T) {
	for _, childFocused := range []bool{false, true} {
		t.Run(map[bool]string{false: "selector", true: "child"}[childFocused], func(t *testing.T) {
			sc, _ := newGConn(t, tablePaneResponses()...)
			a := newTestApp()
			addTestConnOf(a, sc)
			owner := tablePaneNode(nodeData{conn: sc})
			root := a.explorer.tree.Roots()[0]
			root.Expanded = true
			a.explorer.SetChildren(root, []*explorerNode{owner})
			data := owner.data
			data.Type = NodeColumns
			folder := &explorerNode{label: "Columns", data: data}
			a.explorer.SetChildren(owner, []*explorerNode{folder})
			leaf := &explorerNode{label: "ID", data: nodeData{
				Type: NodeColumn, DBName: idxDatabase, Schema: idxSchema, TableName: idxTable, Name: "ID",
			}}
			a.explorer.SetChildren(folder, []*explorerNode{leaf})
			browser := a.newDetailBrowser()
			a.detailBrowser = browser
			defer browser.Close()
			browser.SetBounds(0, 0, 100, 35)
			browser.SetActive(true)
			browser.ShowNodeDetails(a, owner)
			drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Table details")
			want := folder
			if childFocused {
				browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
				want = leaf
			}
			if !browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0)) || a.explorer.Selected() != want {
				t.Fatal("Enter did not use the existing real-tree navigation")
			}
		})
	}
}

func TestObjectDetailsEmbeddedChildNeverShowsParentRow(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 35)
	browser.SetActive(true)
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "embedded Columns")
	child := browser.objectPane.child
	browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	custom := theme.Default
	custom.GridShowParentRow = true
	custom.GridHeaderJunctionRune = '+'
	for name, palette := range map[string]theme.Palette{
		"default": theme.Default, "retro": theme.MCRetro, "custom": custom,
	} {
		t.Run(name, func(t *testing.T) {
			theme.SetPalette(palette)
			b := child.grid.Bounds()
			screen := core.NewBuffer(100, 35)
			browser.Draw(screen)
			vertical, junction := "|", "┼"
			switch name {
			case "retro":
				vertical, junction = "│", "┼"
			case "custom":
				junction = "+"
			}
			for x := b.X; x < b.Right(); x++ {
				want := "─"
				if header, _, _ := screen.Get(x, b.Y); header == vertical && junction != "" {
					want = junction
				}
				if got, _, _ := screen.Get(x, b.Y+1); got != want {
					t.Errorf("embedded Columns header line at (%d,%d) = %q, want %q", x, b.Y+1, got, want)
				}
			}
			if child.grid.ParentRowAt(b.X+1, b.Y+1) {
				t.Fatal("embedded child exposed a parent row")
			}
			browser.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", 0))
			if child.grid.SelectedRow() != 0 {
				t.Fatal("Up moved the embedded cursor into a parent row")
			}
			b = browser.grid.Bounds()
			if browser.grid.ParentRowAt(b.X+1, b.Y+1) != palette.GridShowParentRow {
				t.Fatal("embedded override changed the owner's parent row")
			}
			browser.RefreshCurrent(a)
			drainUntil(t, a, func() bool {
				return browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "refreshed embedded Columns")
			b = child.grid.Bounds()
			if child.grid.ParentRowAt(b.X+1, b.Y+1) {
				t.Fatal("refresh restored the embedded parent row")
			}
		})
	}
}

func TestObjectDetailsChildParentPairInterruptedBeforePanelDispatch(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro)
	for _, interruption := range []string{"tab", "clipboard"} {
		t.Run(interruption, func(t *testing.T) {
			st := parentRouterTree(t)
			a := st.a
			screen := a.screen
			a.setScreen(nil)
			sc, _ := newGConn(t, tablePaneResponses()...)
			a.connections = append(a.connections, sc)
			root := st.root
			root.Expanded = true
			owner := tablePaneNode(nodeData{conn: sc})
			a.explorer.SetChildren(root, []*explorerNode{owner})
			a.explorer.tree.Select(owner)
			browser := a.detailBrowser
			drainUntil(t, a, func() bool {
				return browser.objectPane != nil && browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "embedded parent row")
			a.setScreen(screen)
			a.focusPanels()
			child := browser.objectPane.child
			calls := 0
			child.grid.OnParentClick = func() { calls++ }
			b := child.grid.Bounds()
			at := time.Unix(1700000000, 0)
			click := func(x, y int) {
				ev := tcell.NewEventMouse(x, y, tcell.Button1, 0)
				ev.SetEventTime(at)
				a.handleMouse(ev)
				a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
				at = at.Add(time.Millisecond)
			}
			click(b.X+1, b.Y+1)
			if interruption == "tab" {
				click(browser.grid.Bounds().X+2, a.explorerSplit.SecondRect().Y)
			} else {
				a.handleKey(tcell.NewEventKey(tcell.KeyCtrlC, "", 0))
			}
			click(b.X+1, b.Y+1)
			if calls != 0 {
				t.Fatal("interrupted parent pair navigated")
			}
			click(b.X+1, b.Y+1)
			if calls != 1 {
				t.Fatalf("fresh parent pair invoked %d callbacks, want 1", calls)
			}
		})
	}
}

func TestTableDetailsReusesChildViewsAndKeepsOwner(t *testing.T) {
	sc, inst := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	db := a.newDetailBrowser()
	defer db.Close()
	node := tablePaneNode(nodeData{conn: sc})
	db.SetBounds(0, 0, 100, 35)
	db.SetActive(true)
	db.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return db.objectPane != nil && db.objectPane.child.currentNode != nil &&
			len(db.objectPane.child.base.rows) == 2 && tablePaneValue(db.objectPane.properties, "Columns") == "2"
	}, "initial Table details")
	p := db.objectPane
	for _, row := range db.base.rows {
		if core.DisplayWidth(theme.Active().GridFolderPrefix+row[0]) > db.grid.ColumnWidth(0) {
			t.Fatal("compact selector clipped a folder label")
		}
	}
	if p.child.currentNode.data.Type != NodeColumns {
		t.Fatal("initial child is not Columns")
	}
	if got := tablePaneValue(p.properties, "Rows (approx.)"); got != "19" {
		t.Fatalf("row count = %q", got)
	}
	reads := len(inst.Reads("SELECT SUM(p.rows)"))
	for _, typ := range []NodeType{NodeColumns, NodeKeys, NodeChecks, NodeTriggers, NodeIndexes, NodeStatistics} {
		row := slices.IndexFunc(db.rowObjs, func(n nodeData) bool { return n.Type == typ })
		if row < 0 {
			t.Fatalf("missing native Table folder %v", typ)
		}
		selectTablePaneFolder(db, row)
		drainUntil(t, a, func() bool {
			return p.child.currentNode != nil && p.child.currentNode.data.Type == typ &&
				p.child.run.Idle() && p.child.grid.Status() != "Loading..."
		}, "selected child details")
		var objs []nodeData
		cols, rows, err := fetchNodeDetails(t.Context(), sc, p.child.currentNode.snapshot(), &objs)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cols, p.child.base.cols) || !slices.EqualFunc(rows, p.child.base.rows, slices.Equal) {
			t.Fatalf("embedded view differs from standalone %v: %v / %v", typ, p.child.base, rows)
		}
		if db.currentNode != node || p.child.currentNode.Parent != node {
			t.Fatal("selecting a child changed the owning Table")
		}
	}
	if len(inst.Reads("SELECT SUM(p.rows)")) != reads {
		t.Fatal("switching child folders reloaded the Table summary")
	}
	before := inst.QueryCount()
	token := p.child.run.token
	selectTablePaneFolder(db, 0)
	a.drainPending()
	if inst.QueryCount() != before || p.child.run.token != token || !p.child.run.Idle() {
		t.Fatal("reselecting Columns did not use the existing Details cache")
	}
	buf := core.NewBuffer(100, 35)
	db.Draw(buf)
	top := p.split.FirstRect()
	if !strings.Contains(buf.Row(top.Y), "Name:") {
		t.Fatalf("property bag missing: %q", buf.Row(top.Y))
	}
}

func TestTableDetailsRefreshBothRegionsAndPreservesSelection(t *testing.T) {
	sc, inst := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	db := a.newDetailBrowser()
	defer db.Close()
	node := tablePaneNode(nodeData{conn: sc})
	db.SetBounds(0, 0, 100, 35)
	db.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return db.objectPane != nil && db.objectPane.child.currentNode != nil &&
			len(db.objectPane.child.base.rows) == 2 && db.run.Idle()
	}, "initial Table details")
	p := db.objectPane
	p.child.grid.SetSelectedRow(1)
	summaryReads := len(inst.Reads("SELECT SUM(p.rows)"))
	columnReads := len(inst.Reads("FROM   sys.all_columns c"))
	db.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	drainUntil(t, a, func() bool { return db.run.Idle() && p.child.run.Idle() }, "refreshed Table details")
	if len(inst.Reads("SELECT SUM(p.rows)")) != summaryReads+1 ||
		len(inst.Reads("FROM   sys.all_columns c")) != columnReads+1 {
		t.Fatal("Refresh did not reread the summary and active Columns view exactly once")
	}
	if p != db.objectPane || p.child.grid.SelectedRow() != 1 {
		t.Fatal("Refresh lost the pane or selected column")
	}
	keys := slices.IndexFunc(db.rowObjs, func(n nodeData) bool { return n.Type == NodeKeys })
	selectTablePaneFolder(db, keys)
	drainUntil(t, a, func() bool { return p.child.currentNode.data.Type == NodeKeys && p.child.run.Idle() }, "Keys details")
	x, y := db.refreshRect.X, db.refreshRect.Y
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	drainUntil(t, a, func() bool { return db.run.Idle() && p.child.run.Idle() }, "refreshed Keys details")
	if p.child.currentNode.data.Type != NodeKeys || db.grid.SelectedRow() != keys {
		t.Fatal("Refresh reset the selected child folder to Columns")
	}
	if len(inst.Reads("SELECT SUM(p.rows)")) != summaryReads+2 {
		t.Fatal("held Refresh press triggered more than one refresh")
	}
	columnReads = len(inst.Reads("FROM   sys.all_columns c"))
	selectTablePaneFolder(db, 0)
	drainUntil(t, a, func() bool {
		return p.child.currentNode.data.Type == NodeColumns && p.child.run.Idle()
	}, "Columns after a Table refresh")
	if len(inst.Reads("FROM   sys.all_columns c")) != columnReads+1 {
		t.Fatal("Table Refresh left stale inactive child data cached")
	}
}

func TestTableDetailsFabricHealthAndUnavailableFallback(t *testing.T) {
	for _, available := range []bool{true, false} {
		t.Run(strings.ToLower(map[bool]string{true: "available", false: "unavailable"}[available]), func(t *testing.T) {
			health := fakeResponse{match: "EXEC sys.sp_get_table_health_metrics", db: idxDatabase,
				cols: 3, colNames: []string{"PhysicalRowCount", "FileCount", "PotentialAnomalyDescription"},
				rows: [][]driver.Value{{int64(25), int64(3), "None"}}}
			if !available {
				health.err = errors.New("procedure is unavailable on this endpoint")
			}
			responses := append([]fakeResponse{
				{match: "EXEC [appdb].sys.sp_get_table_health_metrics", err: errors.New("3-part names are not supported")},
				health,
			}, tablePaneResponses()...)
			sc, inst := newGConnFabric(t, true, responses...)
			rows := tableSummaryRows(t.Context(), sc, tablePaneNode(nodeData{conn: sc}))
			if available {
				if tablePaneValue(rows, "Physical rows") != "25" || tablePaneValue(rows, "Files") != "3" {
					t.Fatalf("health summary = %v", rows)
				}
				if len(inst.Reads("SELECT SUM(p.rows)")) != 0 {
					t.Fatal("successful health read also issued native storage queries")
				}
			} else if tablePaneValue(rows, "Rows") != unavailableValue ||
				!strings.Contains(tablePaneValue(rows, "Health status"), "procedure is unavailable") {
				t.Fatalf("health failure was hidden: %v", rows)
			}
			if len(inst.Reads("SELECT SUM(p.rows)")) != 0 || len(inst.Reads("AS reserved_kb")) != 0 {
				t.Fatal("Fabric health used SQL Server-only metrics")
			}
			reads := inst.Reads("sp_get_table_health_metrics")
			if len(reads) != 1 || !strings.HasPrefix(reads[0], "EXEC sys.sp_get_table_health_metrics") {
				t.Fatalf("unscoped health query: %v", reads)
			}
		})
	}
}

func TestFabricHealthUsesSelectedWarehouseWithoutChangingPool(t *testing.T) {
	warehouses := []string{idxDatabase, "warehouse]other"}
	sc, inst := newGConnFabric(t, true,
		fakeResponse{match: "EXEC sys.sp_get_table_health_metrics", db: warehouses[0],
			cols: 1, colNames: []string{"PhysicalRowCount"}, rows: [][]driver.Value{{int64(365)}}},
		fakeResponse{match: "EXEC sys.sp_get_table_health_metrics", db: warehouses[1],
			cols: 1, colNames: []string{"PhysicalRowCount"}, rows: [][]driver.Value{{int64(912)}}},
	)
	pool := sc.Server.DB()
	pool.SetMaxOpenConns(1)
	var home string
	if err := pool.QueryRowContext(t.Context(), "SELECT DB_NAME()").Scan(&home); err != nil {
		t.Fatal(err)
	}
	for i, warehouse := range warehouses {
		node := tablePaneNode(nodeData{conn: sc})
		node.data.DBName = warehouse
		rows := tableSummaryRows(t.Context(), sc, node)
		if got := tablePaneValue(rows, "Physical rows"); got != []string{"365", "912"}[i] {
			t.Fatalf("health read wrong Warehouse %s: %v", warehouse, rows)
		}
		var after string
		if err := pool.QueryRowContext(t.Context(), "SELECT DB_NAME()").Scan(&after); err != nil || after != home {
			t.Fatalf("health changed pooled context: %q -> %q, %v", home, after, err)
		}
	}
	for _, q := range inst.Reads("sp_get_table_health_metrics") {
		if q != "EXEC sys.sp_get_table_health_metrics @table_name = @p1" {
			t.Fatalf("unsupported procedure qualification: %s", q)
		}
	}
}

func TestFabricHealthReadRetriesOnlyTransientFailures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		err      error
		failures int
		attempts int
		want     string
	}{
		{"broken connection recovers", driver.ErrBadConn, 1, 2, "365"},
		{"broken connection persists", driver.ErrBadConn, 2, 2, ""},
		{"permission denied", errors.New("permission denied"), 1, 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, inst := newGConnFabric(t, true)
			attempts := 0
			inst.OnFunc(func(q gosmotest.Query) bool {
				return strings.HasPrefix(q.Text, "EXEC sys.sp_get_table_health_metrics")
			}, func(q gosmotest.Query) gosmotest.Result {
				attempts++
				if q.Database != idxDatabase {
					t.Errorf("retry lost Warehouse scope: %s", q.Database)
				}
				if attempts <= tc.failures {
					return gosmotest.Result{Err: tc.err, DropConn: tc.err == driver.ErrBadConn}
				}
				return gResponder(fakeResponse{cols: 1, colNames: []string{"PhysicalRowCount"},
					rows: [][]driver.Value{{int64(365)}}})(q)
			})
			rows := tableSummaryRows(t.Context(), sc, tablePaneNode(nodeData{conn: sc}))
			if attempts != tc.attempts || tablePaneValue(rows, "Physical rows") != tc.want {
				t.Fatalf("attempts=%d, summary=%v", attempts, rows)
			}
			if tc.want == "" && tablePaneValue(rows, "Health status") == "" {
				t.Fatal("final read failure was hidden")
			}
		})
	}
}

type healthCompletionConnector struct {
	drv      driver.Driver
	conn     driver.Conn
	attempts int
	failures int
	err      error
	useErr   error
}

func (c *healthCompletionConnector) Driver() driver.Driver { return c.drv }

func (c *healthCompletionConnector) Connect(context.Context) (driver.Conn, error) {
	return &healthCompletionConn{Conn: c.conn, connector: c}, nil
}

type healthCompletionConn struct {
	driver.Conn
	connector *healthCompletionConnector
}

// The underlying connection stays leased from the fake's pool for this test.
func (c *healthCompletionConn) Close() error { return nil }

func (c *healthCompletionConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
	if err == nil && strings.HasPrefix(query, "EXEC sys.sp_get_table_health_metrics") {
		c.connector.attempts++
		if c.connector.attempts <= c.connector.failures {
			return &healthCompletionRows{Rows: rows, err: c.connector.err}, nil
		}
	}
	return rows, err
}

func (c *healthCompletionConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if c.connector.useErr != nil && strings.HasPrefix(query, "USE ") {
		return nil, c.connector.useErr
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

type healthCompletionRows struct {
	driver.Rows
	err error
}

func (r *healthCompletionRows) Close() error {
	if err := r.Rows.Close(); err != nil {
		return err
	}
	return r.err
}

func TestFabricHealthCompletionFailuresAreReportedAndRetried(t *testing.T) {
	for _, tc := range []struct {
		name     string
		err      error
		failures int
		attempts int
		want     string
		empty    bool
	}{
		{"transient recovers", driver.ErrBadConn, 1, 2, "365", false},
		{"transient persists", driver.ErrBadConn, 2, 2, "", false},
		{"non-transient completion failure", errors.New("health response completion failed"), 1, 1, "", false},
		{"empty response completion failure", errors.New("health response completion failed"), 1, 1, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := [][]driver.Value{{int64(365)}}
			if tc.empty {
				values = nil
			}
			base, _ := newGConnFabric(t, true, fakeResponse{match: "EXEC sys.sp_get_table_health_metrics",
				cols: 1, colNames: []string{"PhysicalRowCount"}, rows: values})
			lease, err := base.Server.DB().Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Close()
			connector := &healthCompletionConnector{drv: base.Server.DB().Driver(), failures: tc.failures, err: tc.err}
			if err := lease.Raw(func(conn any) error { connector.conn = conn.(driver.Conn); return nil }); err != nil {
				t.Fatal(err)
			}
			pool := sql.OpenDB(connector)
			pool.SetMaxOpenConns(1)
			server, err := gosmo.NewServer(t.Context(), pool)
			if err != nil {
				pool.Close()
				t.Fatal(err)
			}
			defer server.Close()
			sc := &dbconn.ServerConn{Server: server}
			node := tablePaneNode(nodeData{conn: sc})
			node.data.DBName = server.InitialDatabase()
			rows := tableSummaryRows(t.Context(), sc, node)
			if connector.attempts != tc.attempts || tablePaneValue(rows, "Physical rows") != tc.want {
				t.Fatalf("completion failure ignored: attempts=%d, summary=%v", connector.attempts, rows)
			}
			if tc.want == "" && (tablePaneValue(rows, "Rows") != unavailableValue ||
				tablePaneValue(rows, "Health status") == "") {
				t.Fatal("partial metrics were presented as successful health data")
			}
			if tc.empty && !strings.Contains(tablePaneValue(rows, "Health status"), tc.err.Error()) {
				t.Fatal("empty-stream completion failure was replaced by a no-row warning")
			}
		})
	}
}

func TestFabricHealthCancellationStopsRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConnFabric(t, true)
		attempts := 0
		inst.OnFunc(func(q gosmotest.Query) bool {
			return strings.HasPrefix(q.Text, "EXEC sys.sp_get_table_health_metrics")
		}, func(gosmotest.Query) gosmotest.Result {
			attempts++
			return gosmotest.Result{Err: driver.ErrBadConn, DropConn: true}
		})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := tableHealthRows(ctx, sc, tablePaneNode(nodeData{conn: sc}).data)
			done <- err
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		if err := <-done; !errors.Is(err, context.Canceled) || attempts != 1 {
			t.Fatalf("cancellation did not stop retry: attempts=%d, error=%v", attempts, err)
		}
	})
}

func TestFabricHealthSizeIsAlwaysMB(t *testing.T) {
	for _, tc := range []struct {
		bytes driver.Value
		want  string
	}{
		{int64(8661), "0.0 MB"},
		{[]byte("1048576"), "1.0 MB"},
		{int64(1258291), "1.2 MB"},
		{int64(2147483647), "2048.0 MB"},
		{int64(0), "0.0 MB"},
		{nil, unavailableValue},
		{int64(-1), unavailableValue},
	} {
		sc, _ := newGConnFabric(t, true, fakeResponse{
			match: "EXEC sys.sp_get_table_health_metrics", cols: 1, colNames: []string{"FileSizeInBytes"},
			rows: [][]driver.Value{{tc.bytes}},
		})
		rows := tableSummaryRows(t.Context(), sc, tablePaneNode(nodeData{conn: sc}))
		if tablePaneValue(rows, "Size (MB)") != tc.want || tablePaneValue(rows, "File size (bytes)") != "" {
			t.Fatalf("size %v rendered as %v", tc.bytes, rows)
		}
	}
}

func TestFabricHealthDoesNotRunAfterContextCancellation(t *testing.T) {
	sc, inst := newGConnFabric(t, true)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rows := tableSummaryRows(ctx, sc, tablePaneNode(nodeData{conn: sc}))
	if tablePaneValue(rows, "Rows") != unavailableValue ||
		!strings.Contains(tablePaneValue(rows, "Health status"), "context canceled") {
		t.Fatalf("context error hidden: %v", rows)
	}
	if len(inst.Reads("sp_get_table_health_metrics")) != 0 {
		t.Fatal("health procedure ran after cancellation")
	}
}

func TestTableDetailsCloseRejectsQueuedResults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, _ := newGConn(t, tablePaneResponses()...)
		a := newTestApp()
		db := a.newDetailBrowser()
		db.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
		synctest.Wait()
		db.Close()
		a.drainPending()
		if db.objectPane.child.currentNode != nil || len(db.cache) != 0 {
			t.Fatal("queued completion applied after Close")
		}
	})
}

func TestObjectDetailsAppTabReturnsToExplorer(t *testing.T) {
	for _, tc := range []struct {
		name   string
		view   bool
		fabric bool
	}{
		{name: "Table"},
		{name: "View", view: true},
		{name: "single-folder View", view: true, fabric: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			responses := tablePaneResponses()
			if tc.view {
				qualified := "[" + idxSchema + "].[vOrders]"
				columns := typedColumnResp()
				columns.match, columns.arg = "OBJECT_ID(@p1)", qualified
				responses = []fakeResponse{
					dbByNameResp(idxDatabase, 5),
					moduleDefinitionResponse(qualified, "CREATE VIEW sales.vOrders AS SELECT 1 AS ID;"),
					columns,
				}
			}
			sc, _ := newGConnFabric(t, tc.fabric, responses...)
			st := parentRouterTree(t)
			a, screen := st.a, st.a.screen
			a.setScreen(nil)
			a.connections = append(a.connections, sc)
			node := tablePaneNode(nodeData{conn: sc})
			if tc.view {
				node.data.Type, node.data.Name = NodeView, "vOrders"
			}
			a.explorer.SetChildren(st.root, []*explorerNode{node})
			a.explorer.tree.Select(node)
			browser := a.detailBrowser
			defer browser.Close()
			drainUntil(t, a, func() bool {
				return browser.objectPane != nil && browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "Table/View Details")
			a.setScreen(screen)
			p := browser.objectPane
			if p.selectorHidden != tc.fabric {
				t.Fatal("unexpected selector visibility")
			}
			key := func(k tcell.Key) { a.handleKey(tcell.NewEventKey(k, "", tcell.ModNone)) }
			firstStop := func() {
				t.Helper()
				if a.focus != focusOnPanels || p.child.grid.Focused() ||
					browser.grid.Focused() != !p.selectorHidden ||
					(p.definition != nil && p.definition.Focused() != p.selectorHidden) {
					t.Fatal("Tab did not focus the first visible Details control")
				}
			}
			for _, hidden := range []bool{false, true} {
				if hidden {
					a.hideExplorer()
				} else {
					a.focusExplorer()
					key(tcell.KeyTab)
				}
				firstStop()
				if tc.view && !p.selectorHidden {
					key(tcell.KeyTab)
					if !p.definition.Focused() || browser.grid.Focused() || p.child.grid.Focused() {
						t.Fatal("Tab skipped the View definition")
					}
				}
				key(tcell.KeyTab)
				if !p.child.grid.Focused() || browser.grid.Focused() ||
					(p.definition != nil && p.definition.Focused()) {
					t.Fatal("Tab did not focus embedded Columns exclusively")
				}
				a.handleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
				if !p.child.OverlayActive() {
					t.Fatal("embedded Columns menu did not open")
				}
				key(tcell.KeyTab)
				if a.focus != focusOnPanels || !p.child.OverlayActive() || !p.child.grid.Focused() {
					t.Fatal("Tab escaped an open embedded menu")
				}
				key(tcell.KeyEscape)
				if p.child.OverlayActive() {
					t.Fatal("Escape did not close the embedded menu")
				}
				key(tcell.KeyTab)
				if hidden {
					if !a.explorerHidden() {
						t.Fatal("Tab revealed the hidden Explorer")
					}
				} else {
					if a.focus != focusOnExplorer || browser.active ||
						browser.grid.Focused() || p.child.grid.Focused() ||
						(p.definition != nil && p.definition.Focused()) {
						t.Fatal("last Details Tab did not return exclusive focus to Explorer")
					}
					key(tcell.KeyTab)
				}
				firstStop()
			}
			a.focusExplorer()
			for range 2 {
				key(tcell.KeyBacktab)
				if a.focus != focusOnPanels || !p.child.grid.Focused() {
					t.Fatal("Shift+Tab from Explorer did not enter the last Details control")
				}
				if tc.view && !p.selectorHidden {
					key(tcell.KeyBacktab)
					if !p.definition.Focused() || p.child.grid.Focused() {
						t.Fatal("Shift+Tab skipped the View definition")
					}
				}
				key(tcell.KeyBacktab)
				firstStop()
				key(tcell.KeyBacktab)
				if a.focus != focusOnExplorer || browser.active ||
					browser.grid.Focused() || p.child.grid.Focused() ||
					(p.definition != nil && p.definition.Focused()) {
					t.Fatal("Shift+Tab did not return from the first Details control to Explorer")
				}
			}
		})
	}
}

func TestTableDetailsKeyboardFocusAndSmallLayouts(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	db := a.newDetailBrowser()
	defer db.Close()
	db.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool { return db.objectPane != nil && db.run.Idle() && db.objectPane.child.run.Idle() }, "initial Table details")
	db.SetActive(true)
	db.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if !db.objectPane.child.active || db.grid.Focused() {
		t.Fatal("Tab did not move exclusive focus to the child grid")
	}
	for _, size := range [][2]int{{100, 35}, {30, 10}, {8, 3}, {0, 0}} {
		db.SetBounds(0, 0, size[0], size[1])
		db.Draw(core.NewBuffer(max(size[0], 1), max(size[1], 1)))
		if db.objectPane.child.grid.Bounds().H < 0 {
			t.Fatal("negative child grid bounds")
		}
	}
	sequence := &explorerNode{label: "Sequence", data: nodeData{Type: NodeSequence, DBName: idxDatabase, conn: sc}}
	db.ShowNodeDetails(a, sequence)
	if db.objectPane != nil {
		t.Fatal("composite layout leaked into an unconfigured object type")
	}
	drainUntil(t, a, func() bool { return db.run.Idle() }, "unconfigured object details")
}

func TestObjectDetailsCursorMovementDuringRepeatedRefresh(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "Table details")
	child := browser.objectPane.child
	child.grid.SetSelectedRow(1)
	browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	browser.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", 0))
	want := child.grid.Row(child.grid.SelectedRow())[0]
	browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	drainUntil(t, a, func() bool { return browser.run.Idle() && child.run.Idle() }, "moved refresh")
	if child.grid.Row(child.grid.SelectedRow())[0] != want || child.grid.SelectedRow() != 0 {
		t.Fatal("repeated Refresh overrode cursor movement during loading")
	}
}

func TestObjectDetailsSummaryPanicClearsPartialState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, _ := newGConn(t, tablePaneResponses()...)
		a := newTestApp()
		browser := a.newDetailBrowser()
		defer browser.Close()
		config := objectDetailConfigs[NodeTable]
		defer func() { objectDetailConfigs[NodeTable] = config }()
		release := make(chan struct{})
		objectDetailConfigs[NodeTable] = objectDetailConfig{
			summary: func(context.Context, *dbconn.ServerConn, *explorerNode) [][]string {
				<-release
				panic("summary failed")
			},
		}
		node := tablePaneNode(nodeData{conn: sc})
		browser.ShowNodeDetails(a, node)
		synctest.Wait()
		a.drainPending()
		synctest.Wait()
		a.drainPending()
		if len(browser.base.rows) == 0 || browser.objectPane.child.currentNode == nil {
			t.Fatal("partial folders were not installed before panic")
		}
		close(release)
		synctest.Wait()
		a.drainPending()
		if len(browser.base.rows) != 0 || len(browser.rowObjs) != 0 || browser.reload.node != nil ||
			browser.objectPane.child.currentNode != nil || !browser.objectPane.child.run.Idle() {
			t.Fatal("summary panic retained actionable partial state")
		}
		if tablePaneValue(browser.objectPane.properties, "Status") != errDetailFetchPanicked.Error() {
			t.Fatal("summary panic retained stale owner properties")
		}
		browser.sortByColumn(0)
		if browser.grid.Row(0)[0] != errDetailFetchPanicked.Error() {
			t.Fatal("sorting resurrected failed partial rows")
		}
	})
}

func TestObjectDetailsFailedRefreshClearsPendingCursor(t *testing.T) {
	responses := tablePaneResponses()
	sc, inst := newGConn(t, responses...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "Table details")
	child := browser.objectPane.child
	child.grid.SetSelectedRow(1)
	inst.Rescript(append([]fakeResponse{{
		match: "FROM   sys.all_columns c", db: idxDatabase, err: errors.New("metadata denied"),
	}}, responses...))
	browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && child.run.Idle()
	}, "denied Columns refresh")
	if child.reload.node != nil || len(child.rowObjs) != 0 {
		t.Fatal("failed refresh retained cursor or object identities")
	}
	inst.Rescript(responses)
	browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && child.run.Idle() && len(child.base.rows) == 2
	}, "recovered Columns refresh")
	if child.grid.SelectedRow() != 0 || len(child.rowObjs) != len(child.base.rows) {
		t.Fatal("recovery restored a stale cursor or mismatched objects")
	}
}

func TestObjectDetailsRepeatedRefreshKeepsBothCursors(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "Table details")
	browser.setSort(detailSort{col: "Name", desc: true})
	columns := slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == NodeColumns })
	selectTablePaneFolder(browser, columns)
	child := browser.objectPane.child
	child.setSort(detailSort{col: "Name", desc: true})
	child.grid.SetSelectedRow(1)
	want := child.grid.Row(1)[0]
	browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && child.run.Idle()
	}, "repeated Refresh")
	if child.currentNode.data.Type != NodeColumns || browser.grid.SelectedRow() != columns {
		t.Fatal("repeated Refresh changed the selected folder")
	}
	if child.grid.Row(child.grid.SelectedRow())[0] != want ||
		child.sort != (detailSort{col: "Name", desc: true}) {
		t.Fatal("repeated Refresh lost the selected child or sort")
	}
}

func TestObjectDetailsFolderChangeCancelsLazyDrill(t *testing.T) {
	for _, ownerLoaded := range []bool{false, true} {
		t.Run(map[bool]string{false: "owner-stage", true: "folder-stage"}[ownerLoaded], func(t *testing.T) {
			sc, _ := newGConn(t, tablePaneResponses()...)
			a := newTestApp()
			addTestConnOf(a, sc)
			a.explorer.tree.Load = func(*explorerNode) {}
			owner := tablePaneNode(nodeData{conn: sc})
			owner.Expanded = true
			a.explorer.SetChildren(a.explorer.tree.Roots()[0], []*explorerNode{owner})
			data := owner.data
			data.Type = NodeColumns
			folder := &explorerNode{label: "Columns", data: data}
			folder.Expanded = true
			if ownerLoaded {
				a.explorer.SetChildren(owner, []*explorerNode{folder})
			}
			browser := a.newDetailBrowser()
			a.detailBrowser = browser
			defer browser.Close()
			browser.ShowNodeDetails(a, owner)
			drainUntil(t, a, func() bool {
				return browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "Table details")
			p := browser.objectPane
			leaf := &explorerNode{label: "ID", data: p.child.rowObjs[0]}
			selected := a.explorer.Selected()
			doubleClickRow(p.child, 0)
			if a.explorer.drill == nil {
				t.Fatal("lazy drill did not start")
			}
			keys := slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == NodeKeys })
			selectTablePaneFolder(browser, keys)
			if a.explorer.drill != nil {
				t.Fatal("folder change retained abandoned drill")
			}
			if !ownerLoaded {
				a.explorer.SetChildren(owner, []*explorerNode{folder})
			}
			a.explorer.SetChildren(folder, []*explorerNode{leaf})
			if a.explorer.Selected() != selected || browser.objectPane != p || p.child.currentNode.data.Type != NodeKeys {
				t.Fatal("abandoned drill replaced the current selection")
			}
		})
	}
}

func TestObjectDetailsTitleDragDoesNotActivateRefresh(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 35)
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "Table details")
	refreshes := 0
	browser.OnRefresh = func() { refreshes++ }
	r := browser.refreshRect
	browser.HandleMouse(tcell.NewEventMouse(2, r.Y, tcell.Button1, 0))
	browser.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.Button1, 0))
	if refreshes != 0 {
		t.Fatal("held title drag activated Refresh")
	}
	browser.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.ButtonNone, 0))
	browser.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.Button1, 0))
	browser.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.ButtonNone, 0))
	if refreshes != 1 {
		t.Fatal("fresh Refresh click was not handled exactly once")
	}
}

func TestTableDetailsMouseSelectionAndDragOwnership(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	db := a.newDetailBrowser()
	defer db.Close()
	db.SetBounds(0, 0, 100, 35)
	db.SetActive(true)
	db.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool { return db.run.Idle() && db.objectPane.child.run.Idle() }, "initial Table details")
	p := db.objectPane
	r := db.grid.Bounds()
	ratio := p.split.Ratio()
	db.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+3, tcell.Button1, 0))
	if p.child.currentNode.data.Type != NodeKeys {
		t.Fatal("clicking Keys did not select its existing detail view")
	}
	bottom := p.split.SecondRect()
	db.HandleMouse(tcell.NewEventMouse(bottom.X+2, bottom.Y+2, tcell.Button1, 0))
	if p.child.currentNode.data.Type != db.rowObjs[db.grid.SelectedRow()].Type ||
		p.childFocused || p.split.Ratio() != ratio {
		t.Fatal("selector drag crossing the divider changed its gesture owner")
	}
	db.HandleMouse(tcell.NewEventMouse(bottom.X+2, bottom.Y+2, tcell.ButtonNone, 0))
	y := p.split.SplitPos()
	db.HandleMouse(tcell.NewEventMouse(30, y, tcell.Button1, 0))
	db.HandleMouse(tcell.NewEventMouse(30, y+3, tcell.Button1, 0))
	db.HandleMouse(tcell.NewEventMouse(30, y+3, tcell.ButtonNone, 0))
	if p.split.Ratio() == ratio {
		t.Fatal("divider did not resize")
	}
	drainUntil(t, a, func() bool { return p.child.run.Idle() }, "Keys details")
	bottom = p.split.SecondRect()
	db.HandleMouse(tcell.NewEventMouse(bottom.X+2, bottom.Y+1, tcell.Button1, 0))
	db.HandleMouse(tcell.NewEventMouse(bottom.X+2, bottom.Y+1, tcell.ButtonNone, 0))
	if !p.childFocused || db.grid.Focused() || !p.child.grid.Focused() {
		t.Fatal("child grid mouse focus was not exclusive")
	}
}

func TestTableDetailsSummaryFailureDoesNotHideChild(t *testing.T) {
	responses := tablePaneResponses()
	for i := range responses {
		if responses[i].match == "SELECT SUM(p.rows)" {
			responses[i].err = errors.New("row count unavailable")
		}
	}
	sc, _ := newGConn(t, responses...)
	a := newTestApp()
	db := a.newDetailBrowser()
	defer db.Close()
	db.SetBounds(0, 0, 100, 35)
	db.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool {
		return db.run.Idle() && db.objectPane.child.run.Idle() && len(db.objectPane.child.base.rows) == 2
	}, "Table details with partial metrics")
	if tablePaneValue(db.objectPane.properties, "Rows (approx.)") != unavailableValue ||
		tablePaneValue(db.objectPane.properties, "Data (MB)") == unavailableValue {
		t.Fatalf("partial metrics were lost: %v", db.objectPane.properties)
	}
}

func TestTableDetailsSupersededOwnerAndQueuedChild(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc1, _ := newGConn(t, tablePaneResponses()...)
		responses := tablePaneResponses()
		for i := range responses {
			if responses[i].match == "SELECT SUM(p.rows)" {
				responses[i].rows = [][]driver.Value{{int64(123)}}
			}
		}
		sc2, _ := newGConn(t, responses...)
		a := newTestApp()
		db := a.newDetailBrowser()
		defer db.Close()
		db.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc1}))
		synctest.Wait()
		node2 := tablePaneNode(nodeData{conn: sc2})
		db.ShowNodeDetails(a, node2)
		drainUntil(t, a, func() bool {
			return db.run.Idle() && db.objectPane.child.run.Idle() &&
				len(db.objectPane.child.base.rows) == 2
		}, "replacement owner's details")
		p := db.objectPane
		if tablePaneValue(p.properties, "Rows (approx.)") != "123" ||
			resolveConn(p.child.currentNode) != sc2 || p.child.currentNode.Parent != node2 {
			t.Fatal("queued first owner's data crossed connection boundaries")
		}
		p.child.RefreshCurrent(a)
		synctest.Wait()
		db.Close()
		a.drainPending()
		if len(p.child.cache) != 0 {
			t.Fatal("queued child completion was cached after Close")
		}
	})
}

func TestTableDetailsChildOverlayRendersLast(t *testing.T) {
	sc, inst := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	db := a.newDetailBrowser()
	defer db.Close()
	db.SetBounds(0, 0, 100, 20)
	db.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool {
		return db.run.Idle() && db.objectPane.child.run.Idle() && len(db.objectPane.child.base.rows) == 2
	}, "Table details")
	child := db.objectPane.child
	child.grid.ShowValue()
	if !db.OverlayActive() {
		t.Fatal("child Show Value popup is not exposed to the host")
	}
	buf := core.NewBuffer(100, 20)
	db.Draw(buf)
	before := make([]string, 20)
	for y := range before {
		before[y] = buf.Row(y)
	}
	child.grid.DrawOverlay(buf)
	for y := range before {
		if buf.Row(y) != before[y] {
			t.Fatal("property bag overpainted the child overlay")
		}
	}
	reads := inst.QueryCount()
	ownerToken, childToken := db.run.token, child.run.token
	ownerIdle, childIdle := db.run.Idle(), child.run.Idle()
	db.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	if inst.QueryCount() != reads || db.run.token != ownerToken || child.run.token != childToken ||
		db.run.Idle() != ownerIdle || child.run.Idle() != childIdle {
		t.Fatal("F5 bypassed the child popup and refreshed the owner")
	}
}

func TestTableDetailsDeleteRefreshesUnloadedSource(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "partial"}[partial], func(t *testing.T) {
			responses := tablePaneResponses()
			for i := range responses {
				if responses[i].match == "FROM   sys.check_constraints cc" {
					responses[i].rows = [][]driver.Value{
						{"CK_A_Deleted", "", false, "Title", false, false},
						{"CK_B_Keep", "", false, "Title", false, false},
					}
				}
			}
			sc, inst := newGConn(t, responses...)
			a := newTestApp()
			addTestConnOf(a, sc)
			owner := tablePaneNode(nodeData{conn: sc})
			a.explorer.SetChildren(a.explorer.tree.Roots()[0], []*explorerNode{owner})
			db := a.newDetailBrowser()
			a.detailBrowser = db
			defer db.Close()
			db.SetBounds(0, 0, 100, 35)
			db.ShowNodeDetails(a, owner)
			drainUntil(t, a, func() bool { return db.run.Idle() && db.objectPane.child.run.Idle() }, "Table details")
			row := slices.IndexFunc(db.rowObjs, func(n nodeData) bool { return n.Type == NodeChecks })
			selectTablePaneFolder(db, row)
			child := db.objectPane.child
			drainUntil(t, a, func() bool { return child.run.Idle() && len(child.base.rows) == 2 }, "Constraints")
			child.setSort(detailSort{col: "Name"})
			last := 0
			if partial {
				last = 1
			}
			selectPaneRows(child, 0, last)
			for i := range responses {
				if responses[i].match == "FROM   sys.check_constraints cc" {
					responses[i].rows = responses[i].rows[1:]
				}
			}
			if partial {
				responses = append([]fakeResponse{{match: "DROP CONSTRAINT [CK_B_Keep]",
					err: errors.New("second drop refused")}}, responses...)
			}
			inst.Rescript(responses)
			_, enabled, _, run := paneDeleteItem(t, a, child)
			if !enabled {
				t.Fatal("constraint Delete was not enabled")
			}
			run()
			answerConfirm(t, a, false)
			waitAndDrain(t, a)
			drainUntil(t, a, func() bool {
				return child.run.Idle() && len(child.base.rows) == 1 && child.base.rows[0][0] == "CK_B_Keep"
			}, "embedded source after delete")
			if owner.Loaded || child.sort.col != "Name" {
				t.Fatal("delete forced tree expansion or discarded child sorting")
			}
			if !strings.Contains(strings.Join(inst.StatementsIn(idxDatabase), "\n"), "DROP CONSTRAINT [CK_A_Deleted]") {
				t.Fatal("selected constraint drop did not reach the server")
			}
		})
	}
}

func TestStandaloneColumnDeleteInvalidatesTableSummary(t *testing.T) {
	testColumnDeleteInvalidatesTableSummary(t, false)
}

func TestTreeColumnDeleteInvalidatesTableSummary(t *testing.T) {
	testColumnDeleteInvalidatesTableSummary(t, true)
}

func testColumnDeleteInvalidatesTableSummary(t *testing.T, fromTree bool) {
	responses := tablePaneResponses()
	sc, inst := newGConn(t, responses...)
	a := newTestApp()
	addTestConnOf(a, sc)
	owner := tablePaneNode(nodeData{conn: sc})
	a.explorer.SetChildren(a.explorer.tree.Roots()[0], []*explorerNode{owner})
	db := a.newDetailBrowser()
	a.detailBrowser = db
	defer db.Close()
	db.SetBounds(0, 0, 100, 35)
	db.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool { return db.run.Idle() && db.objectPane.child.run.Idle() }, "Table details")
	if tablePaneValue(db.objectPane.properties, "Columns") != "2" {
		t.Fatal("initial summary does not report both columns")
	}
	data := owner.data
	data.Type = NodeColumns
	folder := &explorerNode{label: "Columns", data: data}
	a.explorer.SetChildren(owner, []*explorerNode{folder})
	owner.Loaded = true
	db.ShowNodeDetails(a, folder)
	drainUntil(t, a, func() bool { return db.run.Idle() && len(db.base.rows) == 2 }, "standalone Columns")
	selectPaneRows(db, 1, 1)
	for i := range responses {
		if responses[i].match == "FROM   sys.all_columns c" {
			responses[i].rows = responses[i].rows[:1]
		} else if responses[i].match == "SELECT COUNT(*) FROM [appdb].sys.columns" {
			responses[i].rows[0][0] = int64(1)
		}
	}
	inst.Rescript(responses)
	if fromTree {
		column := &explorerNode{label: "Title", data: db.rowObjs[1]}
		a.explorer.SetChildren(folder, []*explorerNode{column})
		db.ShowNodeDetails(a, nil)
		a.deleteObject(column)
	} else {
		_, enabled, _, run := paneDeleteItem(t, a, db)
		if !enabled {
			t.Fatal("column Delete was not enabled")
		}
		run()
	}
	answerConfirm(t, a, false)
	waitAndDrain(t, a)
	if !fromTree {
		drainUntil(t, a, func() bool { return db.run.Idle() && len(db.base.rows) == 1 }, "source after column delete")
	}
	db.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool { return db.run.Idle() && db.objectPane.child.run.Idle() }, "returned Table details")
	if tablePaneValue(db.objectPane.properties, "Columns") != "1" || len(db.objectPane.child.base.rows) != 1 {
		t.Fatal("returning to Table reused its pre-delete summary")
	}
}

func TestDetailsLayoutChangeRetainsHeldMouseOwnership(t *testing.T) {
	for _, leaving := range []bool{false, true} {
		t.Run(map[bool]string{false: "enter", true: "leave"}[leaving], func(t *testing.T) {
			a := newTestApp()
			db := a.newDetailBrowser()
			defer db.Close()
			db.SetBounds(0, 0, 100, 35)
			db.SetActive(true)
			grid := db.grid
			if leaving {
				db.prepareObjectPane(a, tablePaneNode(nodeData{}))
				grid = db.objectPane.child.grid
			}
			grid.SetData([]string{"Name"}, [][]string{{"object"}})
			changed := false
			grid.OnRowDoubleClick = func(int) {
				changed = true
				if leaving {
					db.prepareObjectPane(nil, nil)
				} else {
					db.prepareObjectPane(a, tablePaneNode(nodeData{}))
				}
			}
			refreshes := 0
			db.OnRefresh = func() { refreshes++ }
			r := grid.Bounds()
			press := func(x, y int) { db.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0)) }
			release := func(x, y int) { db.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0)) }
			press(r.X+1, r.Y+2)
			release(r.X+1, r.Y+2)
			press(r.X+1, r.Y+2)
			if !changed {
				t.Fatal("real grid double-click did not replace the layout")
			}
			button := db.refreshRect
			press(button.X, button.Y)
			if refreshes != 0 {
				t.Fatal("held double-click motion was mistaken for a Refresh press")
			}
			release(button.X, button.Y)
			press(button.X, button.Y)
			release(button.X, button.Y)
			if refreshes != 1 {
				t.Fatal("fresh Refresh click was not handled exactly once")
			}
			if leaving && !db.grid.Focused() {
				t.Fatal("leaving the child-focused layout did not restore owner grid focus")
			}
		})
	}
}

func TestEmbeddedDetailsHonorsRememberedFolderFilters(t *testing.T) {
	responses := tablePaneResponses()
	for i := range responses {
		if responses[i].match == "FROM   sys.triggers tr" {
			responses[i].cols = 5
			responses[i].rows = [][]driver.Value{
				{"TR_First", idxTable, idxSchema, false, nil},
				{"TR_Selected", idxTable, idxSchema, true, `[{"v":"UPDATE"}]`},
			}
		}
	}
	sc, _ := newGConn(t, responses...)
	a := newTestApp()
	addTestConnOf(a, sc)
	owner := tablePaneNode(nodeData{conn: sc})
	a.explorer.SetChildren(a.explorer.tree.Roots()[0], []*explorerNode{owner})
	db := a.newDetailBrowser()
	a.detailBrowser = db
	defer db.Close()
	db.SetBounds(0, 0, 100, 35)
	db.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool { return db.run.Idle() && db.objectPane.child.run.Idle() }, "Table details")
	data := owner.data
	data.Type = NodeTriggers
	folder := &explorerNode{label: "Triggers", data: data}
	a.explorer.SetChildren(owner, []*explorerNode{folder})
	standalone := a.newDetailBrowser()
	defer standalone.Close()
	for _, value := range []string{"First", "Selected", ""} {
		var filter *nodeFilter
		if value != "" {
			filter = nameFilter(value)
		}
		a.applyNodeFilter(folder, filter)
		drainUntil(t, a, func() bool { return db.run.Idle() && db.objectPane.child.run.Idle() }, "filter refresh")
		row := slices.IndexFunc(db.rowObjs, func(n nodeData) bool { return n.Type == NodeTriggers })
		selectTablePaneFolder(db, row)
		drainUntil(t, a, func() bool { return db.objectPane.child.run.Idle() }, "filtered embedded Triggers")
		standalone.Invalidate(a, folder)
		standalone.ShowNodeDetails(a, folder)
		drainUntil(t, a, func() bool { return standalone.run.Idle() }, "filtered standalone Triggers")
		want := 1
		if value == "" {
			want = 2
		}
		if tablePaneValue(db.objectPane.properties, "Columns") != "2" ||
			len(db.objectPane.child.base.rows) != want ||
			!slices.EqualFunc(db.objectPane.child.base.rows, standalone.base.rows, slices.Equal) {
			t.Fatalf("filter %q: embedded and standalone rows differ: %v / %v",
				value, db.objectPane.child.base.rows, standalone.base.rows)
		}
	}
}

func TestIndexMaintenanceRefreshesInactiveTableStorage(t *testing.T) {
	for _, button := range []string{"Rebuild", "Reorganize"} {
		t.Run(button, func(t *testing.T) {
			responses := append([]fakeResponse{
				{match: "sys.dm_db_index_physical_stats", db: idxDatabase, cols: 6,
					rows: [][]driver.Value{{"PK_Orders", int64(1), float64(40), int64(100), int64(10), float64(80)}}},
			}, tablePaneResponses()...)
			sc, inst := newGConn(t, responses...)
			other, _ := newGConn(t, tablePaneResponses()...)
			a := newTestApp()
			addTestConnOf(a, sc)
			db := a.newDetailBrowser()
			a.detailBrowser = db
			defer db.Close()
			db.SetBounds(0, 0, 100, 35)
			owner := tablePaneNode(nodeData{conn: sc})
			db.ShowNodeDetails(a, owner)
			drainUntil(t, a, func() bool { return db.run.Idle() && db.objectPane.child.run.Idle() }, "Table details")
			before := tablePaneValue(db.objectPane.properties, "Reserved (MB)")
			reads := len(inst.Reads("AS reserved_kb"))
			db.ShowNodeDetails(a, nil)
			var unaffected []*explorerNode
			for _, data := range []nodeData{
				{conn: other},
				{conn: sc, Schema: "other"},
				{conn: sc, DBName: "otherdb"},
			} {
				n := tablePaneNode(nodeData{conn: data.conn})
				if data.Schema != "" {
					n.data.Schema = data.Schema
				}
				if data.DBName != "" {
					n.data.DBName = data.DBName
				}
				db.cache[n] = &detailResult{}
				unaffected = append(unaffected, n)
			}
			d := &PropDialog{app: a, ctx: t.Context()}
			name := "PK_Orders"
			form, _ := loadPageG(t, pageIndexFragmentation(d, sc, idxDatabase, idxSchema, idxTable, &name), inst)
			for i := range responses {
				if responses[i].match == "AS reserved_kb" {
					responses[i].rows[0][0] = int64(160 * 1024)
				}
			}
			inst.Rescript(responses)
			clickButton(t, form, button)
			waitAndDrain(t, a)
			for _, n := range unaffected {
				if _, cached := db.cache[n]; !cached {
					t.Fatal("maintenance invalidated another connection/database/schema's Table")
				}
			}
			db.ShowNodeDetails(a, owner)
			drainUntil(t, a, func() bool { return db.run.Idle() && db.objectPane.child.run.Idle() }, "Table after maintenance")
			after := tablePaneValue(db.objectPane.properties, "Reserved (MB)")
			if before == "" || after == before || len(inst.Reads("AS reserved_kb")) <= reads {
				t.Fatalf("maintenance reused pre-write storage: %q -> %q", before, after)
			}
		})
	}
}

func TestTablePropertyLabelsUseBodyBackground(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	for _, palette := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro} {
		theme.SetPalette(palette)
		a := newTestApp()
		db := a.newDetailBrowser()
		db.SetBounds(0, 0, 100, 35)
		db.prepareObjectPane(a, tablePaneNode(nodeData{}))
		db.objectPane.setProperties([][]string{{"Name", "pvt"}, {"Schema", "dbo"}})
		screen := core.NewBuffer(100, 35)
		core.FillRect(screen, core.Rect{W: 100, H: 35}, ' ', tcell.StyleDefault.Background(tcell.NewRGBColor(128, 0, 128)))
		db.Draw(screen)
		r := db.objectPane.propsRect
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X - 1; x < r.X+r.W; x++ {
				_, style, _ := screen.Get(x, y)
				if style != theme.StyleGridRow() {
					t.Fatalf("property cell (%d,%d) must share the body style", x, y)
				}
			}
		}
		db.Close()
	}
}

func TestObjectDetailsLoadedNarrowPanelDoesNotDrawOutside(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Table details")
	for _, width := range []int{0, 1, 2} {
		browser.SetBounds(5, 5, width, 20)
		screen := core.NewBuffer(50, 30)
		sentinel := tcell.StyleDefault.Background(tcell.NewRGBColor(128, 0, 128))
		core.FillRect(screen, core.Rect{W: 50, H: 30}, '#', sentinel)
		browser.Draw(screen)
		for y := 0; y < 30; y++ {
			for x := 0; x < 50; x++ {
				if browser.rect.Contains(x, y) {
					continue
				}
				text, style, _ := screen.Get(x, y)
				if text != "#" || style != sentinel {
					t.Fatalf("width %d drew outside panel at (%d,%d)", width, x, y)
				}
			}
		}
	}
}

func TestViewDetailsNarrowPanelDoesNotDrawOutside(t *testing.T) {
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	node := tablePaneNode(nodeData{})
	node.data.Type = NodeView
	browser.currentNode = node
	browser.prepareObjectPane(a, node)
	browser.objectPane.setProperties([][]string{{"Definition", "CREATE VIEW dbo.v AS SELECT 1;\nSELECT 2;"}})
	for _, width := range []int{0, 1, 2, 3, 5, 10} {
		browser.SetBounds(5, 5, width, 20)
		screen := core.NewBuffer(50, 30)
		sentinel := tcell.StyleDefault.Background(tcell.NewRGBColor(128, 0, 128))
		core.FillRect(screen, core.Rect{W: 50, H: 30}, '#', sentinel)
		browser.Draw(screen)
		for y := range 30 {
			for x := range 50 {
				if browser.rect.Contains(x, y) {
					continue
				}
				text, style, _ := screen.Get(x, y)
				if text != "#" || style != sentinel {
					t.Fatalf("width %d drew outside panel at (%d,%d)", width, x, y)
				}
			}
		}
	}
}

func TestWordWrapUpdatesExistingViewDefinition(t *testing.T) {
	a := newTestApp()
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	defer browser.Close()
	node := tablePaneNode(nodeData{})
	node.data.Type = NodeView
	browser.prepareObjectPane(a, node)
	definition := browser.objectPane.definition
	const body = "CREATE VIEW dbo.v AS SELECT 1 AS ID;"
	browser.objectPane.setProperties([][]string{{"Definition", body}})
	for range 2 {
		a.toggleWordWrap()
		if definition.WrapMode() != a.wordWrap || browser.objectPane.definition != definition ||
			definition.Text() != body {
			t.Fatal("Word Wrap did not update existing View editor without changing SQL")
		}
	}
}

func TestObjectDetailsCollapsedBodyStillDrawsChildOverlay(t *testing.T) {
	for _, menu := range []bool{false, true} {
		t.Run(map[bool]string{false: "value", true: "menu"}[menu], func(t *testing.T) {
			sc, _ := newGConn(t, tablePaneResponses()...)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.SetBounds(0, 0, 100, 20)
			browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
			drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Table details")
			child := browser.objectPane.child
			if menu {
				child.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
			} else {
				child.grid.ShowValue()
			}
			if !browser.OverlayActive() {
				t.Fatal("child overlay did not open")
			}
			browser.SetBounds(0, 0, 100, 1)
			screen := core.NewBuffer(100, 20)
			browser.Draw(screen)
			before := make([]string, 20)
			for y := range before {
				before[y] = screen.Row(y)
			}
			child.grid.DrawOverlay(screen)
			for y := range before {
				if before[y] != screen.Row(y) {
					t.Fatal("collapsed body hid the input-owning child overlay")
				}
			}
		})
	}
}

func TestObjectDetailsEmptyBodyDoesNotDrawOutsidePanel(t *testing.T) {
	for _, height := range []int{0, 1} {
		a := newTestApp()
		browser := a.newDetailBrowser()
		browser.SetBounds(5, 5, 30, height)
		browser.prepareObjectPane(a, tablePaneNode(nodeData{}))
		screen := core.NewBuffer(50, 15)
		sentinel := tcell.StyleDefault.Background(tcell.NewRGBColor(128, 0, 128))
		core.FillRect(screen, core.Rect{W: 50, H: 15}, '#', sentinel)
		browser.Draw(screen)
		for y := 0; y < 15; y++ {
			for x := 0; x < 50; x++ {
				if browser.rect.Contains(x, y) {
					continue
				}
				text, style, _ := screen.Get(x, y)
				if text != "#" || style != sentinel {
					t.Fatalf("height %d drew outside panel at (%d,%d)", height, x, y)
				}
			}
		}
		browser.Close()
	}
}

func TestTableDeleteBatchesRefreshAndPreservesUnrelatedCache(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "partial"}[partial], func(t *testing.T) {
			testTableDeleteBatchesRefresh(t, partial)
		})
	}
}

func testTableDeleteBatchesRefresh(t *testing.T, partial bool) {
	responses := tablePaneResponses()
	sc, inst := newGConn(t, responses...)
	a := newTestApp()
	addTestConnOf(a, sc)
	db := a.newDetailBrowser()
	a.detailBrowser = db
	defer db.Close()
	db.SetBounds(0, 0, 100, 35)
	owner := tablePaneNode(nodeData{conn: sc})
	db.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool { return db.run.Idle() && db.objectPane.child.run.Idle() }, "Table details")
	selectTablePaneFolder(db, slices.IndexFunc(db.rowObjs, func(n nodeData) bool { return n.Type == NodeTriggers }))
	child := db.objectPane.child
	drainUntil(t, a, func() bool { return child.run.Idle() }, "Triggers cache")
	triggers := child.currentNode
	selectTablePaneFolder(db, slices.IndexFunc(db.rowObjs, func(n nodeData) bool { return n.Type == NodeColumns }))
	drainUntil(t, a, func() bool { return child.run.Idle() }, "Columns")
	selectPaneRows(child, 1, 1)
	if partial {
		selectPaneRows(child, 0, 1)
	}
	columnsBefore := len(inst.Reads("FROM   sys.all_columns c"))
	summaryBefore := len(inst.Reads("SELECT SUM(p.rows)"))
	for i := range responses {
		if responses[i].match == "FROM   sys.all_columns c" {
			if partial {
				responses[i].rows = responses[i].rows[1:]
			} else {
				responses[i].rows = responses[i].rows[:1]
			}
		} else if responses[i].match == "SELECT COUNT(*) FROM [appdb].sys.columns" {
			responses[i].rows[0][0] = int64(1)
		}
	}
	if partial {
		responses = append([]fakeResponse{{match: "DROP COLUMN [Title]", err: errors.New("second drop refused")}}, responses...)
	}
	inst.Rescript(responses)
	_, _, _, run := paneDeleteItem(t, a, child)
	run()
	answerConfirm(t, a, false)
	waitAndDrain(t, a)
	drainUntil(t, a, func() bool { return db.run.Idle() && child.run.Idle() }, "post-delete refresh")
	if child.cache[triggers] == nil {
		t.Fatal("column deletion evicted unrelated Triggers")
	}
	if len(inst.Reads("FROM   sys.all_columns c")) != columnsBefore+1 ||
		len(inst.Reads("SELECT SUM(p.rows)")) != summaryBefore+1 || len(child.base.rows) != 1 {
		t.Fatal("write invalidation did not refresh source and summary exactly once")
	}
	triggersBefore := len(inst.Reads("FROM   sys.triggers tr"))
	token := child.run.token
	row := slices.IndexFunc(db.rowObjs, func(n nodeData) bool { return n.Type == NodeTriggers })
	r := db.grid.Bounds()
	db.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2+row, tcell.Button1, 0))
	db.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2+row, tcell.ButtonNone, 0))
	if len(inst.Reads("FROM   sys.triggers tr")) != triggersBefore || child.run.token != token || !child.run.Idle() {
		t.Fatal("returning to unaffected Triggers did not reuse its cache")
	}
}

func TestTableSummaryInvalidationKeepsChildCaches(t *testing.T) {
	sc, inst := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	db := a.newDetailBrowser()
	a.detailBrowser = db
	defer db.Close()
	db.SetBounds(0, 0, 100, 35)
	owner := tablePaneNode(nodeData{conn: sc})
	db.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool { return db.run.Idle() && db.objectPane.child.run.Idle() }, "Table details")
	child := db.objectPane.child
	current := child.currentNode
	cached := child.cache[current]
	reads := len(inst.Reads("FROM   sys.all_columns c"))
	a.staleObjectSummary(sc, nodeData{DBName: idxDatabase, Schema: idxSchema, TableName: idxTable})
	drainUntil(t, a, func() bool { return db.run.Idle() && child.run.Idle() }, "summary refresh")
	if child.cache[current] != cached || len(inst.Reads("FROM   sys.all_columns c")) != reads {
		t.Fatal("summary-only invalidation reloaded an unaffected child")
	}
}

func TestAzureTableSummaryCountsColumnsInSelectedDatabase(t *testing.T) {
	for _, available := range []bool{true, false} {
		t.Run(map[bool]string{true: "available", false: "denied"}[available], func(t *testing.T) {
			responses := tablePaneResponses()
			for i := range responses {
				if responses[i].match == "SELECT COUNT(*) FROM [appdb].sys.columns" {
					responses[i].err = errors.New("cross-database references are not supported")
				}
				if !available && responses[i].match == "FROM   sys.all_columns c" {
					responses[i].err = errors.New("column metadata denied")
				}
			}
			sc, inst := newGConnOnAzure(t, 5, responses...)
			rows := tableSummaryRows(t.Context(), sc, tablePaneNode(nodeData{conn: sc}))
			want := unavailableValue
			if available {
				want = "2"
			}
			if tablePaneValue(rows, "Columns") != want {
				t.Fatalf("Azure column count = %q, want %q", tablePaneValue(rows, "Columns"), want)
			}
			if len(inst.Reads("SELECT COUNT(*) FROM [appdb].sys.columns")) != 0 {
				t.Fatal("Azure summary read columns through the server pool")
			}
			if tablePaneValue(rows, "Rows (approx.)") != "19" || tablePaneValue(rows, "Data (MB)") == unavailableValue {
				t.Fatal("column count changed the other summary metrics")
			}
		})
	}
}

func TestTableSummaryCountsColumnsWithoutReloadingTheirMetadata(t *testing.T) {
	sc, inst := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	addTestConnOf(a, sc)
	db := a.newDetailBrowser()
	a.detailBrowser = db
	defer db.Close()
	db.SetBounds(0, 0, 100, 35)
	owner := tablePaneNode(nodeData{conn: sc})
	db.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool { return db.run.Idle() && db.objectPane.child.run.Idle() }, "Table details")
	if len(inst.Reads("FROM   sys.all_columns c")) != 1 {
		t.Fatal("summary duplicated the full column metadata read")
	}
	if len(inst.Reads("SELECT COUNT(*) FROM [appdb].sys.columns")) != 1 ||
		tablePaneValue(db.objectPane.properties, "Columns") != "2" {
		t.Fatal("summary did not use the lightweight unfiltered column count")
	}
}

func TestViewDetailsSingleFolderUsesFullWidthDefinition(t *testing.T) {
	const body = "CREATE VIEW sales.vOrders AS SELECT 1 AS ID;"
	columns := typedColumnResp()
	columns.match, columns.arg = "OBJECT_ID(@p1)", "["+idxSchema+"].[vOrders]"
	sc, inst := newGConnFabric(t, true, dbByNameResp(idxDatabase, 5),
		moduleDefinitionResponse("["+idxSchema+"].[vOrders]", body), columns)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(5, 5, 100, 35)
	node := tablePaneNode(nodeData{conn: sc})
	node.data.Type, node.data.Name = NodeView, "vOrders"
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "single-folder View")
	pane := browser.objectPane
	if len(browser.rowObjs) != 1 || browser.rowObjs[0].Type != NodeViewColumns {
		t.Fatal("fixture must expose only the Columns folder")
	}
	if browser.grid.Bounds().W != 0 || pane.definition.Bounds() != pane.split.FirstRect() ||
		pane.definition.Text() != body || len(pane.child.base.rows) != 2 {
		t.Fatal("single-folder View did not hide selector and give definition the full top")
	}
	for _, width := range []int{1, 2, 100} {
		browser.SetBounds(5, 5, width, 35)
		screen := core.NewBuffer(110, 45)
		sentinel := tcell.StyleDefault.Background(tcell.NewRGBColor(128, 0, 128))
		core.FillRect(screen, core.Rect{W: 110, H: 45}, '#', sentinel)
		browser.Draw(screen)
		for y := range 45 {
			for x := range 110 {
				if browser.rect.Contains(x, y) {
					continue
				}
				text, style, _ := screen.Get(x, y)
				if text != "#" || style != sentinel {
					t.Fatalf("hidden selector width %d drew outside panel at (%d,%d)", width, x, y)
				}
			}
		}
	}
	browser.SetActive(true)
	if !pane.definition.Focused() || browser.FocusedClipboardTarget() != pane.definition {
		t.Fatal("hidden selector retained keyboard focus")
	}
	for _, key := range []tcell.Key{tcell.KeyTab, tcell.KeyBacktab} {
		wasChild := pane.childFocused
		browser.HandleKey(tcell.NewEventKey(key, "", 0))
		if pane.childFocused == wasChild || pane.definitionFocused == pane.childFocused {
			t.Fatal("Tab cycle included hidden selector")
		}
	}
	if browser.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0)) {
		t.Fatal("Shift+Tab from the first visible control did not hand off to Explorer")
	}
	browser.focusTabEntry(true)
	if !pane.child.grid.Focused() || browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0)) {
		t.Fatal("Tab from the last visible control did not hand off to Explorer")
	}
	b := pane.definition.Bounds()
	browser.HandleMouse(tcell.NewEventMouse(b.X, b.Y, tcell.Button1, 0))
	browser.HandleMouse(tcell.NewEventMouse(b.X, b.Y, tcell.ButtonNone, 0))
	if !pane.definition.Focused() {
		t.Fatal("full-width editor left edge still routed to selector")
	}
	child := pane.child
	before := len(inst.Reads("sys.all_columns"))
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return browser.run.Idle() && child.run.Idle() }, "single-folder refresh")
	if pane.child != child || len(inst.Reads("sys.all_columns")) != before+1 || browser.grid.Bounds().W != 0 {
		t.Fatal("hidden selector changed the existing child or refresh behavior")
	}
	col := browser.rowObjs[0]
	trigger := col
	trigger.Type = NodeTriggers
	browser.showRows([]string{"Name"}, [][]string{{"Columns"}, {"Triggers"}}, []nodeData{col, trigger})
	if browser.grid.Bounds().W != 14 || pane.definition.Bounds().W >= pane.split.FirstRect().W {
		t.Fatal("selector did not return when another folder became available")
	}
	pane.gesture.Arm(tcell.NewEventMouse(6, 7, tcell.Button1, 0), objectSelector)
	browser.showRows([]string{"Name"}, [][]string{{"Columns"}}, []nodeData{col})
	if !browser.discardMouseGesture || browser.grid.Bounds().W != 0 {
		t.Fatal("disappearing selector handed a held mouse gesture to the editor")
	}
	browser.HandleMouse(tcell.NewEventMouse(6, 7, tcell.ButtonNone, 0))
	if _, held := pane.gesture.Owner(); held || browser.discardMouseGesture {
		t.Fatal("release did not clear the disappearing selector gesture")
	}
}

func TestTableDetailsKeepsSingleFolderSelector(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 35)
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "Table details")
	browser.showRows([]string{"Name"}, [][]string{{"Columns"}}, []nodeData{browser.rowObjs[0]})
	if browser.grid.Bounds().W != 14 || browser.objectPane.propsRect.W >= browser.objectPane.split.FirstRect().W {
		t.Fatal("single-folder option hid the Table selector")
	}
}

func TestViewDetailsShowsDefinitionAndReturnedColumns(t *testing.T) {
	const body = "CREATE VIEW sales.vOrders AS\n    SELECT PlacedAt, ContactPhone FROM sales.Orders;"
	columns := typedColumnResp()
	columns.match, columns.arg = "OBJECT_ID(@p1)", "["+idxSchema+"].[vOrders]"
	sc, inst := newGConn(t, dbByNameResp(idxDatabase, 5),
		moduleDefinitionResponse("["+idxSchema+"].[vOrders]", " \r\n\t"+body+"\r\n\t "),
		idxViewResp(), idxListResp("CIX_vOrders", 1, indexFixture{typeDesc: "CLUSTERED", unique: true}),
		idxColumnsResp([]driver.Value{int64(1), "PlacedAt", false, false}),
		fabricStatisticResponse(false, false),
		fakeResponse{match: "tr.parent_id = OBJECT_ID(@p1)", db: idxDatabase, cols: 5,
			rows: [][]driver.Value{{"trg_view", "vOrders", idxSchema, false, jsonNames("INSERT")}}},
		columns,
	)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 35)
	node := tablePaneNode(nodeData{conn: sc})
	node.data.Type, node.data.Name = NodeView, "vOrders"
	browser.ShowNodeDetails(a, node)
	if browser.objectPane == nil {
		t.Fatal("View Details did not create an embedded child")
	}
	pane := browser.objectPane
	if pane.definition == nil || !pane.definition.ReadOnly() ||
		pane.definition.Bounds().W <= browser.grid.Bounds().W {
		t.Fatal("View Details did not reserve a wide read-only definition editor")
	}
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && pane.child.run.Idle()
	}, "View returned columns")
	if pane.child.currentNode == nil || pane.child.currentNode.data.Type != NodeViewColumns ||
		!slices.Equal(pane.child.base.cols, []string{"Name", "Data Type", "Nullability", "Collation"}) ||
		len(pane.child.base.rows) != 2 || pane.child.base.rows[0][0] != "PlacedAt" {
		t.Fatal("View Details did not reuse its returned-columns grid")
	}
	if pane.child.rowObjs[0].Type != NodeViewColumn || pane.child.grid.OnParentClick != nil {
		t.Fatal("embedded View columns gained table actions or parent navigation")
	}
	if pane.definition.Text() != body {
		t.Fatalf("definition = %q, want %q", pane.definition.Text(), body)
	}
	browser.SetActive(true)
	browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if !pane.definition.Focused() || browser.FocusedClipboardTarget() != pane.definition {
		t.Fatal("Tab did not route focus and clipboard to the definition editor")
	}
	pane.definition.SelectAll()
	browser.HandleKey(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	if pane.definition.Text() != body || pane.definition.SelectedText() != body {
		t.Fatal("definition editor allowed edits or lost its copy selection")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if !pane.child.grid.Focused() {
		t.Fatal("Tab did not move from definition to returned columns")
	}
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && pane.child.run.Idle()
	}, "refreshed View columns")
	if pane.definition.Text() != body || len(inst.Reads("sys.all_columns")) != 2 ||
		len(inst.Reads("OBJECT_DEFINITION")) != 2 {
		t.Fatal("View refresh lost its definition or duplicated metadata reads")
	}
	child := pane.child
	for _, typ := range []NodeType{NodeViewColumns, NodeTriggers, NodeIndexes, NodeStatistics} {
		row := slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == typ })
		if row < 0 {
			t.Fatalf("View is missing folder %v", typ)
		}
		b := browser.grid.Bounds()
		browser.HandleMouse(tcell.NewEventMouse(b.X+1, b.Y+row+2, tcell.Button1, 0))
		browser.HandleMouse(tcell.NewEventMouse(b.X+1, b.Y+row+2, tcell.ButtonNone, 0))
		drainUntil(t, a, func() bool {
			return child.currentNode.data.Type == typ && child.run.Idle()
		}, "selected View folder")
		var objects []nodeData
		cols, rows, err := fetchNodeDetails(t.Context(), sc, child.currentNode.snapshot(), &objects)
		if err != nil || len(rows) == 0 || !slices.Equal(cols, child.base.cols) ||
			!slices.EqualFunc(rows, child.base.rows, slices.Equal) {
			t.Fatalf("embedded View folder %v differs from standalone Details: %v", typ, err)
		}
		if pane.child != child || child.grid.OnParentClick != nil || pane.definition.Text() != body {
			t.Fatal("View folder selection replaced the shared grid, added parent chrome or changed its definition")
		}
	}
}

func TestAzureViewDefinitionUsesSelectedDatabase(t *testing.T) {
	var responses []fakeResponse
	var columnResponses []fakeResponse
	bodies := map[string]string{
		idxDatabase: "CREATE VIEW sales.vOrders AS SELECT 1 AS ID;",
		"otherdb":   "CREATE VIEW sales.vOrders AS SELECT 2 AS ID;",
	}
	for _, database := range []string{idxDatabase, "otherdb"} {
		definition := moduleDefinitionResponse("["+idxSchema+"].[vOrders]", bodies[database])
		definition.db = database
		columns := typedColumnResp()
		columns.match, columns.arg, columns.db = "OBJECT_ID(@p1)", "["+idxSchema+"].[vOrders]", database
		responses = append(responses, dbByNameResp(database, 5), definition)
		columnResponses = append(columnResponses, columns)
	}
	// Specific definition rules precede the broader OBJECT_ID column rules.
	responses = append(responses, columnResponses...)
	sc, _ := newGConnOnAzure(t, 5, responses...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	for _, database := range []string{idxDatabase, "otherdb"} {
		node := tablePaneNode(nodeData{conn: sc})
		node.data.Type, node.data.Name, node.data.DBName = NodeView, "vOrders", database
		browser.ShowNodeDetails(a, node)
		drainUntil(t, a, func() bool {
			return browser.run.Idle() && browser.objectPane.child.run.Idle()
		}, "database-scoped View definition")
		if browser.objectPane.definition.Text() != bodies[database] ||
			len(browser.objectPane.child.base.rows) != 2 {
			t.Fatalf("View definition or columns came from the wrong database: %s", database)
		}
	}
}

func TestViewDefinitionAppClipboardAndUnchangedRefresh(t *testing.T) {
	const body = "CREATE VIEW sales.vOrders AS SELECT 1 AS ID;"
	columns := typedColumnResp()
	columns.match, columns.arg = "OBJECT_ID(@p1)", "["+idxSchema+"].[vOrders]"
	sc, inst := newGConn(t, dbByNameResp(idxDatabase, 5),
		moduleDefinitionResponse("["+idxSchema+"].[vOrders]", body), columns)
	st := parentRouterTree(t)
	a, screen := st.a, st.a.screen
	a.setScreen(nil)
	a.connections = append(a.connections, sc)
	st.root.Expanded = true
	node := tablePaneNode(nodeData{conn: sc})
	node.data.Type, node.data.Name, node.label = NodeView, "vOrders", idxSchema+".vOrders"
	a.explorer.SetChildren(st.root, []*explorerNode{node})
	a.explorer.tree.Select(node)
	browser := a.detailBrowser
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "production View panel")
	a.setScreen(screen)
	a.focusPanels()
	definition := browser.objectPane.definition
	b := definition.Bounds()
	a.handleMouse(tcell.NewEventMouse(b.X+4, b.Y, tcell.Button1, 0))
	a.handleMouse(tcell.NewEventMouse(b.X+4, b.Y, tcell.ButtonNone, 0))
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlA, "", 0))
	if a.activeClipboardTarget() != definition || definition.SelectedText() != body {
		t.Fatal("App mouse and Select All did not reach the definition editor")
	}
	copied := ""
	dispatcher := a.clip()
	dispatcher.Go = func(_ string, fn func()) { fn() }
	dispatcher.Post = func(fn func()) { fn() }
	dispatcher.NativeWrite = func(text string) bool { copied = text; return true }
	dispatcher.NativeRead = func() (string, bool) { return "replacement", true }
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlC, "", 0))
	if copied != body {
		t.Fatal("App Copy did not copy the definition")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlX, "", 0))
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlV, "", 0))
	if definition.Text() != body || definition.SelectedText() != body {
		t.Fatal("App Cut or Paste modified the read-only definition")
	}
	a.setScreen(nil)
	definitionReads := len(inst.Reads("OBJECT_DEFINITION"))
	columnReads := len(inst.Reads("sys.all_columns"))
	a.handleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "unchanged definition refresh")
	a.setScreen(screen)
	if len(inst.Reads("OBJECT_DEFINITION")) != definitionReads+1 ||
		len(inst.Reads("sys.all_columns")) != columnReads+1 {
		t.Fatal("App F5 did not refresh exactly one definition and active child")
	}
	if definition.SelectedText() != body || a.activeClipboardTarget() != definition {
		t.Fatal("unchanged-SQL F5 lost the copy selection or editor focus")
	}
}

func TestViewDefinitionUnchangedRefreshPreservesEditorState(t *testing.T) {
	for _, tc := range []struct {
		name, newline, indent string
	}{
		{name: "CRLF", newline: "\r\n", indent: "    "},
		{name: "tabs", newline: "\n", indent: "\t"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := "CREATE VIEW sales.vOrders AS" + tc.newline +
				strings.Repeat(tc.indent+"SELECT '"+strings.Repeat("x", 100)+"' AS ID;"+tc.newline, 40)
			columns := typedColumnResp()
			qualified := "[" + idxSchema + "].[vOrders]"
			columns.match, columns.arg = "OBJECT_ID(@p1)", qualified
			responses := []fakeResponse{
				dbByNameResp(idxDatabase, 5), moduleDefinitionResponse(qualified, body), columns,
			}
			sc, inst := newGConn(t, responses...)
			st := parentRouterTree(t)
			a, screen := st.a, st.a.screen
			a.setScreen(nil)
			a.wordWrap = false
			a.connections = append(a.connections, sc)
			node := tablePaneNode(nodeData{conn: sc})
			node.data.Type, node.data.Name = NodeView, "vOrders"
			a.explorer.SetChildren(st.root, []*explorerNode{node})
			a.explorer.tree.Select(node)
			browser := a.detailBrowser
			defer browser.Close()
			idle := func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }
			drainUntil(t, a, idle, "initial View definition")
			definition := browser.objectPane.definition
			text := definition.Text()
			if text == strings.TrimSpace(body) {
				t.Fatal("fixture did not exercise editor normalization")
			}
			a.focusPanels()
			browser.objectPane.definitionFocused = true
			browser.objectPane.focus()
			gate := make(chan struct{})
			released := false
			defer func() {
				if !released {
					close(gate)
				}
			}()
			responses[1].block = gate
			inst.Rescript(responses)
			reads := len(inst.Reads("OBJECT_DEFINITION"))
			a.handleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
			drainUntil(t, a, func() bool {
				return len(inst.Reads("OBJECT_DEFINITION")) == reads+1
			}, "blocked definition refresh")
			a.setScreen(screen)
			definition.SelectRange(30, 40, 31, 50)
			selected := definition.SelectedText()
			row, col := definition.CursorPos()
			scrollRow, scrollCol := definition.ScrollPos()
			if selected == "" || row != 31 || col != 50 || scrollRow == 0 {
				t.Fatal("fixture did not establish a selection, moved caret and scrolled viewport")
			}
			a.setScreen(nil)
			close(gate)
			released = true
			drainUntil(t, a, idle, "unchanged definition refresh")
			gotRow, gotCol := definition.CursorPos()
			gotScrollRow, gotScrollCol := definition.ScrollPos()
			if definition.Text() != text || definition.SelectedText() != selected ||
				gotRow != row || gotCol != col || gotScrollRow != scrollRow || gotScrollCol != scrollCol ||
				!definition.Focused() || browser.objectPane.definition != definition {
				t.Fatal("unchanged F5 reset the definition selection, caret, viewport or focus")
			}
			const changed = "CREATE VIEW sales.vOrders AS SELECT 2 AS ID;"
			responses[1] = moduleDefinitionResponse(qualified, changed)
			inst.Rescript(responses)
			a.handleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
			drainUntil(t, a, idle, "changed definition refresh")
			if definition.Text() != changed || definition.HasSelection() {
				t.Fatal("changed F5 did not replace the definition and clear the stale selection")
			}
		})
	}
}

func TestViewDetailsPanicClearsDefinition(t *testing.T) {
	const body = "CREATE VIEW sales.vOrders AS SELECT 1 AS ID;"
	for _, loaded := range []bool{false, true} {
		t.Run(map[bool]string{false: "initial", true: "refresh"}[loaded], func(t *testing.T) {
			previous := objectDetailConfigs[NodeView]
			defer func() { objectDetailConfigs[NodeView] = previous }()
			fail := !loaded
			config := previous
			config.summary = func(context.Context, *dbconn.ServerConn, *explorerNode) [][]string {
				if fail {
					panic("definition failed")
				}
				return [][]string{{"Definition", body}}
			}
			objectDetailConfigs[NodeView] = config
			columns := typedColumnResp()
			columns.match, columns.arg = "OBJECT_ID(@p1)", "["+idxSchema+"].[vOrders]"
			sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5), columns)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			node := tablePaneNode(nodeData{conn: sc})
			node.data.Type, node.data.Name = NodeView, "vOrders"
			browser.ShowNodeDetails(a, node)
			pane := browser.objectPane
			drainUntil(t, a, func() bool { return browser.run.Idle() && pane.child.run.Idle() }, "initial definition")
			if loaded {
				if pane.definition.Text() != body {
					t.Fatal("initial definition did not load")
				}
				browser.SetActive(true)
				pane.definitionFocused = true
				pane.focus()
				pane.definition.SelectAll()
				fail = true
				browser.RefreshCurrent(a)
				drainUntil(t, a, func() bool { return browser.run.Idle() && pane.child.run.Idle() }, "failed definition refresh")
			}
			if pane.definition.Text() != errDetailFetchPanicked.Error() || pane.definition.CanCopy() {
				t.Fatal("terminal failure retained old SQL, selection or loading placeholder")
			}
		})
	}
}

func TestObjectDetailsDisconnectedClearsComposite(t *testing.T) {
	for _, typ := range []NodeType{NodeTable, NodeView} {
		t.Run(nodeDisplayType(nodeData{Type: typ}), func(t *testing.T) {
			sc, _ := newGConn(t)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			node := tablePaneNode(nodeData{conn: sc})
			node.data.Type = typ
			browser.currentNode = node
			browser.prepareObjectPane(a, node)
			pane := browser.objectPane
			pane.setProperties([][]string{{"Definition", "CREATE VIEW dbo.v AS SELECT 1 AS ID;"}})
			if pane.definition != nil {
				pane.definition.SelectAll()
			}
			childNode := &explorerNode{Parent: node, data: node.data}
			pane.child.currentNode = childNode
			pane.child.showRows([]string{"Name"}, [][]string{{"ID"}}, []nodeData{childNode.data})
			sc.Close()
			browser.ShowNodeDetails(a, node)
			if tablePaneValue(pane.properties, "Status") != "Not connected" ||
				pane.child.currentNode != nil || len(pane.child.base.rows) != 0 ||
				len(pane.child.rowObjs) != 0 {
				t.Fatal("disconnected composite retained summary, child data or row identity")
			}
			if pane.definition != nil && (pane.definition.Text() != "Not connected" || pane.definition.CanCopy()) {
				t.Fatal("disconnected View retained SQL or selected text")
			}
		})
	}
}

func TestViewDetailsUnavailableDefinitionKeepsReturnedColumns(t *testing.T) {
	for _, denied := range []bool{false, true} {
		t.Run(map[bool]string{false: "null", true: "denied"}[denied], func(t *testing.T) {
			definition := moduleDefinitionResponse("["+idxSchema+"].[vOrders]", nil)
			if denied {
				definition.err = errors.New("VIEW DEFINITION denied")
			}
			columns := typedColumnResp()
			columns.match, columns.arg = "OBJECT_ID(@p1)", "["+idxSchema+"].[vOrders]"
			sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5), definition, columns)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			node := tablePaneNode(nodeData{conn: sc})
			node.data.Type, node.data.Name = NodeView, "vOrders"
			browser.ShowNodeDetails(a, node)
			drainUntil(t, a, func() bool {
				return browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "View with unavailable definition")
			pane := browser.objectPane
			if !strings.HasPrefix(pane.definition.Text(), "-- Definition unavailable") ||
				len(pane.child.base.rows) != 2 || pane.child.grid.Status() == "Loading..." {
				t.Fatal("unavailable definition hid the returned columns or left loading latched")
			}
		})
	}
}

func TestObjectDetailsFolderFailureClearsComposite(t *testing.T) {
	for _, typ := range []NodeType{NodeTable, NodeView} {
		for _, refresh := range []bool{false, true} {
			t.Run(nodeDisplayType(nodeData{Type: typ})+map[bool]string{false: "/initial", true: "/refresh"}[refresh], func(t *testing.T) {
				previous := objectDetailConfigs[typ]
				defer func() { objectDetailConfigs[typ] = previous }()
				fail := !refresh
				summaryReads := 0
				config := previous
				config.folders = func(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
					if fail {
						return nil, nil, errors.New("folder metadata denied")
					}
					return fetchChildObjectsDetail(ctx, sc, node, objs)
				}
				config.summary = func(context.Context, *dbconn.ServerConn, *explorerNode) [][]string {
					summaryReads++
					return [][]string{{"Definition", "CREATE VIEW sales.vOrders AS SELECT 1 AS ID;"}}
				}
				objectDetailConfigs[typ] = config
				columns := typedColumnResp()
				columns.match, columns.arg = "OBJECT_ID(@p1)", "["+idxSchema+"].[vOrders]"
				sc, _ := newGConn(t, append(tablePaneResponses(), columns)...)
				a := newTestApp()
				browser := a.newDetailBrowser()
				defer browser.Close()
				node := tablePaneNode(nodeData{conn: sc})
				node.data.Type = typ
				if typ == NodeView {
					node.data.Name = "vOrders"
				}
				browser.ShowNodeDetails(a, node)
				pane := browser.objectPane
				drainUntil(t, a, func() bool { return browser.run.Idle() && pane.child.run.Idle() }, "folder load")
				if refresh {
					if len(pane.child.base.rows) == 0 {
						t.Fatal("fixture did not load child metadata before failure")
					}
					if pane.definition != nil {
						pane.definition.SelectAll()
					}
					fail = true
					browser.RefreshCurrent(a)
					drainUntil(t, a, func() bool { return browser.run.Idle() && pane.child.run.Idle() }, "failed folder refresh")
				}
				wantReads := 0
				if refresh {
					wantReads = 1
				}
				if summaryReads != wantReads || tablePaneValue(pane.properties, "Status") != "folder metadata denied" ||
					len(browser.rowObjs) != 0 || pane.child.currentNode != nil || len(pane.child.base.rows) != 0 {
					t.Fatal("folder failure retained actionable metadata or loaded a summary")
				}
				if pane.definition != nil && (pane.definition.Text() != "folder metadata denied" || pane.definition.CanCopy()) {
					t.Fatal("folder failure retained selected SQL")
				}
			})
		}
	}
}

func TestSingleFolderViewRefreshResetsParentCursor(t *testing.T) {
	previous := *theme.Active()
	defer theme.SetPalette(previous)
	theme.SetPalette(theme.MCRetro)
	columns := typedColumnResp()
	columns.match, columns.arg = "OBJECT_ID(@p1)", "["+idxSchema+"].[vOrders]"
	sc, inst := newGConnFabric(t, true, dbByNameResp(idxDatabase, 5),
		moduleDefinitionResponse("["+idxSchema+"].[vOrders]", "CREATE VIEW sales.vOrders AS SELECT 1;"), columns)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 35)
	node := tablePaneNode(nodeData{conn: sc})
	node.data.Type, node.data.Name = NodeView, "vOrders"
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "single-folder View")
	child := browser.objectPane.child
	col := browser.rowObjs[0]
	trigger := col
	trigger.Type = NodeTriggers
	browser.showRows([]string{"Name"}, [][]string{{"Columns"}, {"Triggers"}}, []nodeData{col, trigger})
	before := len(inst.Queries())
	browser.grid.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", 0))
	if browser.grid.SelectedRow() != -1 {
		t.Fatal("fixture did not select parent chrome")
	}
	browser.showRows([]string{"Name"}, [][]string{{"Columns"}}, []nodeData{col})
	if browser.grid.SelectedRow() != 0 || child.currentNode.data.Type != NodeViewColumns ||
		browser.grid.Bounds().W != 0 || len(inst.Queries()) != before {
		t.Fatal("hidden selector retained parent cursor or reloaded the existing child")
	}
}

func TestObjectDetailsOverlayConsumesInputBeforeOtherGrid(t *testing.T) {
	for _, owner := range []bool{true, false} {
		t.Run(map[bool]string{true: "selector", false: "child"}[owner], func(t *testing.T) {
			sc, _ := newGConn(t, tablePaneResponses()...)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.SetBounds(0, 0, 100, 35)
			browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
			drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Table details")
			pane := browser.objectPane
			browser.SetActive(true)
			pane.childFocused = owner
			pane.focus()
			grid := pane.child.grid
			if owner {
				grid = browser.grid
			}
			grid.ShowValue()
			if !grid.OverlayActive() {
				t.Fatal("fixture did not open Show Value")
			}
			browser.Draw(core.NewBuffer(100, 35))
			selected := browser.grid.SelectedRow()
			browser.HandleMouse(tcell.NewEventMouse(2, pane.split.SecondRect().Y+2, tcell.WheelDown, 0))
			if pane.childFocused != owner || browser.grid.SelectedRow() != selected {
				t.Fatal("overlay mouse input reached the other grid")
			}
			browser.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
			if grid.OverlayActive() || pane.childFocused != owner {
				t.Fatal("Escape did not dismiss the overlay exclusively")
			}
		})
	}
}

func TestViewDefinitionContextMenuAndHeldDragKeepEditorFocus(t *testing.T) {
	const body = "CREATE VIEW sales.vOrders AS\nSELECT 1 AS ID;"
	columns := typedColumnResp()
	columns.match, columns.arg = "OBJECT_ID(@p1)", "["+idxSchema+"].[vOrders]"
	sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5),
		moduleDefinitionResponse("["+idxSchema+"].[vOrders]", body), columns)
	st := parentRouterTree(t)
	a, screen := st.a, st.a.screen
	a.setScreen(nil)
	a.connections = append(a.connections, sc)
	st.root.Expanded = true
	node := tablePaneNode(nodeData{conn: sc})
	node.data.Type, node.data.Name = NodeView, "vOrders"
	a.explorer.SetChildren(st.root, []*explorerNode{node})
	a.explorer.tree.Select(node)
	browser := a.detailBrowser
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "View details")
	a.setScreen(screen)
	a.focusPanels()
	pane := browser.objectPane
	pane.definition.SelectAll()
	b := pane.definition.Bounds()
	rightPress(a, b.X+5, b.Y)
	_, enabled := menuState(a)
	if !a.contextMenu.OverlayActive() || !enabled["Copy"] || enabled["Cut"] || enabled["Paste"] ||
		pane.definition.SelectedText() != body || a.activeClipboardTarget() != pane.definition {
		t.Fatal("View right-click lost selection/focus or offered writable clipboard actions")
	}
	a.contextMenu.Hide()
	a.handleMouse(tcell.NewEventMouse(b.X+5, b.Y, tcell.ButtonNone, 0))
	a.handleMouse(tcell.NewEventMouse(b.X+5, b.Y, tcell.Button1, 0))
	bottom := pane.split.SecondRect()
	a.handleMouse(tcell.NewEventMouse(bottom.X+2, bottom.Y+2, tcell.Button1, 0))
	if !pane.definition.Focused() || pane.childFocused || pane.definition.Text() != body {
		t.Fatal("definition drag crossing into child changed focus or SQL")
	}
	a.handleMouse(tcell.NewEventMouse(bottom.X+2, bottom.Y+2, tcell.ButtonNone, 0))
	if _, held := pane.gesture.Owner(); held {
		t.Fatal("editor drag release retained gesture ownership")
	}
}

func TestTableSummaryWheelScrollIsBoundedAndPressStaysInSummary(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 12)
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Table summary")
	pane := browser.objectPane
	b := pane.propsRect
	limit := len(pane.properties) - b.H
	if limit <= 0 {
		t.Fatal("fixture must require summary scrolling")
	}
	for range len(pane.properties) + 2 {
		browser.HandleMouse(tcell.NewEventMouse(b.X, b.Y, tcell.WheelDown, 0))
	}
	if pane.propsScroll != limit {
		t.Fatal("summary scrolled beyond its last visible row")
	}
	for range len(pane.properties) + 2 {
		browser.HandleMouse(tcell.NewEventMouse(b.X, b.Y, tcell.WheelUp, 0))
	}
	if pane.propsScroll != 0 {
		t.Fatal("summary scrolled above its first row")
	}
	selected := browser.grid.SelectedRow()
	browser.HandleMouse(tcell.NewEventMouse(b.X, b.Y, tcell.Button1, 0))
	r := browser.grid.Bounds()
	browser.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y+3, tcell.Button1, 0))
	browser.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y+3, tcell.ButtonNone, 0))
	if browser.grid.SelectedRow() != selected {
		t.Fatal("summary press transferred to folder selector")
	}
}

func TestFabricHealthUnavailableResultsAreNotHealthy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		column string
		rows   [][]driver.Value
		status string
	}{
		{"no rows", "PhysicalRowCount", nil, "returned no row"},
		{"unknown fields", "UnrecognizedMetric", [][]driver.Value{{int64(1)}}, "no summary fields"},
		{"negative size", "FileSizeInBytes", [][]driver.Value{{int64(-1)}}, ""},
		{"invalid size", "FileSizeInBytes", [][]driver.Value{{"not a size"}}, ""},
		{"null size", "FileSizeInBytes", [][]driver.Value{{nil}}, ""},
		{"null health", "PotentialAnomalyDescription", [][]driver.Value{{nil}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, inst := newGConnFabric(t, true, fakeResponse{match: "EXEC sys.sp_get_table_health_metrics",
				cols: 1, colNames: []string{tc.column}, rows: tc.rows})
			rows := tableSummaryRows(t.Context(), sc, tablePaneNode(nodeData{conn: sc}))
			if tc.status != "" {
				if !strings.Contains(tablePaneValue(rows, "Health status"), tc.status) ||
					tablePaneValue(rows, "Rows") != unavailableValue {
					t.Fatal("missing metrics were reported without unavailable/error state")
				}
			} else {
				label := "Size (MB)"
				if tc.column == "PotentialAnomalyDescription" {
					label = "Health"
				}
				if tablePaneValue(rows, label) != unavailableValue {
					t.Fatal("invalid or NULL metric was treated as valid")
				}
			}
			if len(inst.Reads("SELECT SUM(p.rows)")) != 0 || len(inst.Reads("AS reserved_kb")) != 0 {
				t.Fatal("unavailable Warehouse health fell back to native storage")
			}
		})
	}
}

func TestObjectDetailsNestedInvalidationsRefreshOnce(t *testing.T) {
	sc, inst := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 35)
	owner := tablePaneNode(nodeData{conn: sc})
	browser.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Table details")
	child := browser.objectPane.child
	source := child.currentNode
	summaryReads := len(inst.Reads("SELECT SUM(p.rows)"))
	columnReads := len(inst.Reads("FROM   sys.all_columns c"))

	browser.batchInvalidations(a, func() {
		browser.Invalidate(a, owner)
		browser.batchInvalidations(a, func() {
			browser.Invalidate(a, source)
			browser.InvalidateWhere(a, func(n *explorerNode) bool { return n == owner || n == source })
		})
		if !browser.run.Idle() || !child.run.Idle() ||
			len(inst.Reads("SELECT SUM(p.rows)")) != summaryReads ||
			len(inst.Reads("FROM   sys.all_columns c")) != columnReads {
			t.Fatal("inner invalidation batch started a premature refresh")
		}
		browser.Invalidate(a, owner)
	})
	drainUntil(t, a, func() bool { return browser.run.Idle() && child.run.Idle() }, "batched refresh")
	if len(inst.Reads("SELECT SUM(p.rows)")) != summaryReads+1 ||
		len(inst.Reads("FROM   sys.all_columns c")) != columnReads+1 ||
		child.currentNode != source || len(child.rowObjs) != 2 {
		t.Fatal("nested invalidation did not refresh each region exactly once and preserve the child")
	}
}

func TestRetiringObjectDetailsOwnerClearsChildSnapshot(t *testing.T) {
	sc, inst := newGConn(t, tablePaneResponses()...)
	st := newSelectionTree(t)
	a := st.a
	a.connections = append(a.connections, sc)
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 35)
	owner := tablePaneNode(nodeData{conn: sc})
	st.dbs.Expanded = true
	a.explorer.SetChildren(st.dbs, []*explorerNode{owner})
	a.explorer.tree.Select(owner)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Table details")
	child := browser.objectPane.child
	if len(child.rowObjs) != 2 || browser.cache[owner] == nil {
		t.Fatal("fixture did not load the owner and actionable child rows")
	}
	unrelated := &explorerNode{data: nodeData{Type: NodeColumns, DBName: idxDatabase, Schema: idxSchema, Name: "Other", conn: sc}}
	browser.cache[unrelated] = &detailResult{}
	browser.cache[st.dbs] = &detailResult{cols: []string{"Property", "Value"}, rows: [][]string{{"Status", "No tables"}}}
	before := len(inst.Queries())

	a.explorer.SetChildren(st.dbs, nil)
	if !owner.Retired() || child.currentNode != nil || len(child.rowObjs) != 0 ||
		len(child.base.rows) != 0 || browser.cache[owner] != nil || browser.cache[unrelated] == nil {
		t.Fatal("retiring the selected owner retained its embedded objects or evicted unrelated details")
	}
	if a.enterDetailRow(child, 0) || len(inst.Queries()) != before {
		t.Fatal("a retired child snapshot navigated or queried its old owner")
	}
}

func TestViewChildOverlayOwnsClipboardOverDefinition(t *testing.T) {
	const body = "CREATE VIEW sales.vOrders AS SELECT 1 AS ID;"
	columns := typedColumnResp()
	columns.match, columns.arg = "OBJECT_ID(@p1)", "["+idxSchema+"].[vOrders]"
	sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5),
		moduleDefinitionResponse("["+idxSchema+"].[vOrders]", body), columns)
	st := parentRouterTree(t)
	a, screen := st.a, st.a.screen
	a.setScreen(nil)
	a.connections = append(a.connections, sc)
	st.root.Expanded = true
	node := tablePaneNode(nodeData{conn: sc})
	node.data.Type, node.data.Name = NodeView, "vOrders"
	a.explorer.SetChildren(st.root, []*explorerNode{node})
	a.explorer.tree.Select(node)
	browser := a.detailBrowser
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "View details")
	a.setScreen(screen)
	a.focusPanels()
	pane := browser.objectPane
	b := pane.definition.Bounds()
	a.handleMouse(tcell.NewEventMouse(b.X+4, b.Y, tcell.Button1, 0))
	a.handleMouse(tcell.NewEventMouse(b.X+4, b.Y, tcell.ButtonNone, 0))
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlA, "", 0))
	if a.activeClipboardTarget() != pane.definition || pane.definition.SelectedText() != body {
		t.Fatal("fixture did not focus and select the definition")
	}
	grid := pane.child.grid
	want := grid.Row(grid.SelectedRow())[0]
	grid.ShowValue()
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlA, "", 0))
	if !grid.OverlayActive() || a.activeClipboardTarget() != grid {
		t.Fatal("the child overlay did not take clipboard priority over the definition")
	}
	copied := ""
	dispatcher := a.clip()
	dispatcher.Go = func(_ string, fn func()) { fn() }
	dispatcher.Post = func(fn func()) { fn() }
	dispatcher.NativeWrite = func(text string) bool { copied = text; return true }
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlC, "", 0))
	if copied != want || copied == body {
		t.Fatalf("Copy used the background definition instead of the child value: %q, want %q", copied, want)
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	if grid.OverlayActive() || a.activeClipboardTarget() != pane.definition || pane.definition.SelectedText() != body {
		t.Fatal("closing the child overlay did not restore the definition selection")
	}
}

func TestFabricHealthEarlyReadFailuresDoNotReturnMetrics(t *testing.T) {
	for _, tc := range []struct {
		name     string
		match    string
		err      error
		canceled bool
		attempts int
	}{
		{"canceled before acquiring connection", "", context.Canceled, true, 0},
		{"database switch denied", "USE ", errors.New("warehouse USE denied"), false, 0},
		{"health procedure denied", "EXEC sys.sp_get_table_health_metrics", errors.New("health procedure denied"), false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			responses := []fakeResponse{}
			if !tc.canceled && tc.match != "USE " {
				responses = append(responses, fakeResponse{match: tc.match, err: tc.err})
			}
			responses = append(responses, fakeResponse{match: "EXEC sys.sp_get_table_health_metrics",
				cols: 1, colNames: []string{"PhysicalRowCount"}, rows: [][]driver.Value{{int64(365)}}})
			sc, inst := newGConnFabric(t, true, responses...)
			if tc.match == "USE " {
				// gosmotest handles USE internally, before its scripted responses.
				lease, err := sc.Server.DB().Conn(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer lease.Close()
				connector := &healthCompletionConnector{drv: sc.Server.DB().Driver(), useErr: tc.err}
				if err := lease.Raw(func(conn any) error { connector.conn = conn.(driver.Conn); return nil }); err != nil {
					t.Fatal(err)
				}
				pool := sql.OpenDB(connector)
				pool.SetMaxOpenConns(1)
				server, err := gosmo.NewServer(t.Context(), pool)
				if err != nil {
					pool.Close()
					t.Fatal(err)
				}
				defer server.Close()
				sc = &dbconn.ServerConn{Server: server}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.canceled {
				cancel()
			}
			rows, err := tableHealthRows(ctx, sc, nodeData{DBName: idxDatabase, Schema: idxSchema, Name: idxTable})
			if !errors.Is(err, tc.err) || rows != nil ||
				len(inst.Reads("EXEC sys.sp_get_table_health_metrics")) != tc.attempts {
				t.Fatalf("early failure returned metrics or retried: rows=%v, err=%v, attempts=%d",
					rows, err, len(inst.Reads("EXEC sys.sp_get_table_health_metrics")))
			}
		})
	}
}

func TestObjectDetailsConfigurationReusesExistingChildBrowser(t *testing.T) {
	for _, typ := range []NodeType{NodeView, NodeStoredProcedure, NodeFunction, NodeTrigger} {
		t.Run(nodeDisplayType(nodeData{Type: typ}), func(t *testing.T) {
			previous, existed := objectDetailConfigs[typ]
			defer func() {
				if existed {
					objectDetailConfigs[typ] = previous
				} else {
					delete(objectDetailConfigs, typ)
				}
			}()
			config := objectDetailConfig{
				summary: func(_ context.Context, _ *dbconn.ServerConn, n *explorerNode) [][]string {
					return [][]string{{"Object type", nodeDisplayType(n.data)}}
				},
			}
			width := 14
			if typ != NodeView {
				width = 18
				config.selectorWidth, config.topRatio = width, 0.6
				config.folders = func(_ context.Context, _ *dbconn.ServerConn, n *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
					data := n.data
					data.Type = NodeColumns
					*objs = []nodeData{data}
					return []string{"Name"}, [][]string{{"Columns"}}, nil
				}
			}
			objectDetailConfigs[typ] = config
			sc, _ := newGConn(t, tablePaneResponses()...)
			a := newTestApp()
			db := a.newDetailBrowser()
			a.detailBrowser = db
			defer db.Close()
			node := tablePaneNode(nodeData{conn: sc})
			node.data.Type = typ
			db.SetBounds(0, 0, 100, 35)
			db.ShowNodeDetails(a, node)
			drainUntil(t, a, func() bool {
				return db.objectPane != nil && db.run.Idle() && db.objectPane.child.run.Idle() &&
					len(db.objectPane.child.base.rows) == 2
			}, "configured object Details")
			pane := db.objectPane
			if db.grid.Bounds().W != width ||
				tablePaneValue(pane.properties, "Object type") != nodeDisplayType(node.data) {
				t.Fatal("configuration did not supply layout/summary")
			}
			standalone := a.newDetailBrowser()
			defer standalone.Close()
			standalone.ShowNodeDetails(a, pane.child.currentNode)
			drainUntil(t, a, func() bool { return standalone.run.Idle() }, "standalone child")
			if !slices.Equal(pane.child.base.cols, standalone.base.cols) ||
				!slices.EqualFunc(pane.child.base.rows, standalone.base.rows, slices.Equal) {
				t.Fatal("configured object duplicated or changed the shared child Details")
			}
			if typ != NodeView && pane.split.FirstRect().H <= pane.split.SecondRect().H {
				t.Fatal("configured top ratio was not applied")
			}
		})
	}
}

func TestFabricSummaryUsesWarehouseHealthWithoutNativePrerequisites(t *testing.T) {
	for _, lowercase := range []bool{false, true} {
		t.Run(map[bool]string{false: "documented", true: "case-insensitive-bytes"}[lowercase], func(t *testing.T) {
			names := []string{"PotentialAnomalyType", "PotentialAnomalyDescription", "SnapshotVersion",
				"CheckpointVersion", "PhysicalRowCount", "DeletedRowCount", "FileCount", "FileSizeInBytes"}
			values := []driver.Value{int64(0), "None", int64(1), nil, int64(365), int64(0), int64(1), int64(30795)}
			if lowercase {
				for i := range names {
					names[i] = strings.ToLower(names[i])
				}
				values[1], values[4] = []byte("None"), []byte("365")
			}
			sc, inst := newGConnFabric(t, true, fakeResponse{
				match: "EXEC sys.sp_get_table_health_metrics @table_name = @p1", cols: 8,
				colNames: names, rows: [][]driver.Value{values},
			})
			node := &explorerNode{data: nodeData{Type: NodeTable, DBName: sc.Server.InitialDatabase(), Schema: "dbo", Name: "Date"}}
			rows := tableSummaryRows(t.Context(), sc, node)
			for label, want := range map[string]string{
				"Physical rows": "365", "Deleted rows": "0", "Files": "1", "Size (MB)": "0.0 MB",
				"Snapshot version": "1", "Checkpoint version": unavailableValue, "Health": "None",
			} {
				if tablePaneValue(rows, label) != want {
					t.Fatalf("Warehouse health field %s was not displayed: %v", label, rows)
				}
			}
			args, ok := inst.ReadArgs("EXEC sys.sp_get_table_health_metrics")
			if !ok || len(args) != 1 || args[0] != "dbo.Date" {
				t.Fatalf("health procedure used an incompatible table name: %v", args)
			}
			if len(inst.Reads("FROM sys.databases")) != 0 || len(inst.Reads("SELECT SUM(p.rows)")) != 0 ||
				len(inst.Reads("AS reserved_kb")) != 0 {
				t.Fatal("Fabric health waited for native SQL Server metadata/storage")
			}
		})
	}
}
