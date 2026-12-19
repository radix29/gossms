package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

func TestQueryInsightsFolderOnlyOnFabricDW(t *testing.T) {
	for _, tc := range []struct {
		name    string
		edition gosmo.EngineEdition
		fabric  bool
	}{
		{"sql-server-standard", gosmo.EngineStandard, false},
		{"sql-server-enterprise", gosmo.EngineEnterprise, false},
		{"sql-server-express", gosmo.EngineExpress, false},
		{"azure-sql-database", gosmo.EngineAzureSQLDatabase, false},
		{"synapse-dedicated", gosmo.EngineAzureSynapse, false},
		{"managed-instance", gosmo.EngineAzureManagedInst, false},
		{"sql-edge", gosmo.EngineAzureSQLEdge, false},
		{"fabric-sql-database", gosmo.EngineFabricSQLDatabase, false},
		{"fabric-dw", gosmo.EngineAzureSynapseSrvls, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, _ := newGConnOnAzure(t, int(tc.edition), capabilityResponses(true, nil, nil, nil, nil)...)
			children := loadFamily(t, sc, NodeDatabase)
			insights, store, programmability := -1, -1, -1
			for i, child := range children {
				switch child.data.Type {
				case NodeQueryInsights:
					insights = i
				case NodeQueryStore:
					store = i
				case NodeProgrammability:
					programmability = i
				}
			}
			if (insights >= 0) != tc.fabric || (store >= 0) == tc.fabric {
				t.Fatalf("unexpected query-history folders: %v", labelsOfNodes(children))
			}
			if tc.fabric && insights != programmability+1 || !tc.fabric && store != programmability+1 {
				t.Fatalf("query-history folder moved: %v", labelsOfNodes(children))
			}
		})
	}
}

func TestQueryInsightsTreeAndDetailsShareCatalogViews(t *testing.T) {
	created := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	response := fakeResponse{
		match: "FROM   sys.all_views o", db: "appdb", cols: 6,
		rows: [][]driver.Value{
			{int64(1), "queryinsights", "exec_requests_history", created, created, false},
			{int64(2), "queryinsights", "future_view]", created, created, false},
		},
	}
	sc, inst := newGConnFabric(t, true, qsDatabaseResponse(), response)
	node := &explorerNode{data: nodeData{Type: NodeQueryInsights, DBName: "appdb", conn: sc}}
	children, err := childLoaders[NodeQueryInsights](loaderCtx{ctx: t.Context(), sc: sc}, node)
	if err != nil {
		t.Fatal(err)
	}
	if got := labelsOfNodes(children); !slices.Equal(got, []string{"exec_requests_history", "future_view]"}) {
		t.Fatalf("Query Insights children = %v", got)
	}
	var objects []nodeData
	headers, rows, err := fetchNodeDetails(t.Context(), sc, node, &objects)
	if err != nil || !slices.Equal(headers, []string{"Name"}) || len(rows) != len(children) ||
		len(objects) != len(children) {
		t.Fatalf("Details = %v %v, %v, %v", headers, rows, objects, err)
	}
	for i, child := range children {
		if child.data.Type != NodeQueryInsightsView || child.data.Schema != "queryinsights" ||
			child.data.DBName != "appdb" || child.data.conn != sc || !child.data.IsSystem ||
			!child.data.CreateDate.Equal(created) || objects[i] != child.data || rows[i][0] != child.label {
			t.Fatalf("view identity differs between tree and Details: %+v / %+v", child.data, objects[i])
		}
	}
	for _, read := range inst.Reads("FROM   sys.all_views o") {
		if !strings.Contains(read, "COLLATE DATABASE_DEFAULT = @p1") || strings.Contains(read, "is_ms_shipped") {
			t.Fatalf("schema view read excludes shipped views: %s", read)
		}
	}
	if reads := inst.Reads("SELECT TOP"); len(reads) != 0 {
		t.Fatalf("browsing implicitly executed previews: %v", reads)
	}

	response.rows = nil
	inst.Rescript([]fakeResponse{qsDatabaseResponse(), response})
	children, err = childLoaders[NodeQueryInsights](loaderCtx{ctx: t.Context(), sc: sc}, node)
	if err != nil || len(children) != 0 {
		t.Fatalf("empty visible schema = %v, %v", children, err)
	}
	denied := errors.New("Query Insights is not visible to this login")
	response.err = denied
	inst.Rescript([]fakeResponse{qsDatabaseResponse(), response})
	if _, err := childLoaders[NodeQueryInsights](loaderCtx{ctx: t.Context(), sc: sc}, node); !errors.Is(err, denied) {
		t.Fatalf("listing error was swallowed: %v", err)
	}
}

func TestQueryInsightsDatabaseLookupFailureStopsListing(t *testing.T) {
	denied := errors.New("database lookup denied")
	response := qsDatabaseResponse()
	response.err = denied
	sc, inst := newGConnFabric(t, true, response)
	node := &explorerNode{data: nodeData{Type: NodeQueryInsights, DBName: "appdb", conn: sc}}
	children, err := childLoaders[NodeQueryInsights](loaderCtx{ctx: t.Context(), sc: sc}, node)
	if !errors.Is(err, denied) || len(children) != 0 {
		t.Fatalf("failed database lookup = %v, %v", children, err)
	}
	if reads := inst.Reads("FROM   sys.all_views o"); len(reads) != 0 {
		t.Fatalf("queried schema after failed database lookup: %v", reads)
	}
}

func TestQueryInsightsDisconnectedPreviewIsInert(t *testing.T) {
	for _, closed := range []bool{false, true} {
		name := "missing-connection"
		if closed {
			name = "closed-connection"
		}
		t.Run(name, func(t *testing.T) {
			a, _ := newStatusTestApp(t, 120, 30)
			a.wake.SetScreen(nil)
			node := &explorerNode{data: nodeData{
				Type: NodeQueryInsightsView, DBName: "appdb",
				Schema: "queryinsights", Name: "exec_requests_history",
			}}
			if closed {
				sc, _ := newGConnFabric(t, true)
				sc.Opts = config.Connection{Server: "warehouse", AuthMethod: config.AuthMethod(-1)}
				node.data.conn = sc
				sc.Close()
			}
			before, queryCount := a.panels.Count(), a.queryPanelCnt
			if a.openQueryInsightsView(node) {
				t.Fatal("handled a disconnected preview")
			}
			item := findMenuItem(a.contextMenuItemsForNode(node), "Select Top 100 Rows")
			if item == nil || item.Enabled == nil || item.Enabled() {
				t.Fatal("disconnected preview is missing or enabled")
			}
			item.Action()
			if a.panels.Count() != before || a.queryPanelCnt != queryCount {
				t.Fatal("disconnected activation opened a query panel")
			}
		})
	}
}

func TestQueryInsightsPreviewSQL(t *testing.T) {
	for _, tc := range []struct {
		name, want string
	}{
		{"exec_requests_history", "FROM queryinsights.exec_requests_history\nSELECT TOP (100) *\nWHERE total_elapsed_time_ms > 0 OR status IN (N'Failed', N'Canceled')\nORDER BY submit_time DESC;"},
		{"exec_sessions_history", "FROM queryinsights.exec_sessions_history\nSELECT TOP (100) *\nWHERE total_query_elapsed_time_ms > 0 OR status IN (N'Failed', N'Killed')\nORDER BY session_start_time DESC;"},
		{"long_running_queries", "FROM queryinsights.long_running_queries\nSELECT TOP (100) *\nWHERE median_total_elapsed_time_ms > 0 OR last_run_total_elapsed_time_ms > 0\nORDER BY median_total_elapsed_time_ms DESC;"},
		{"frequently_run_queries", "FROM queryinsights.frequently_run_queries\nSELECT TOP (100) *\nWHERE max_run_total_elapsed_time_ms > 0 OR number_of_runs > number_of_successful_runs\nORDER BY number_of_runs DESC;"},
		{"sql_pool_insights", "FROM queryinsights.sql_pool_insights\nSELECT TOP (100)\n    timestamp, sql_pool_name,\n    vnodes_used, max_vnodes_available,\n    CAST(100.0 * vnodes_used / NULLIF(max_vnodes_available, 0) AS decimal(5,1)) AS vnodes_utilization_pct,\n    is_pool_under_pressure\nWHERE timestamp >= DATEADD(day, -1, SYSUTCDATETIME())\nAND vnodes_used > 0\nORDER BY timestamp DESC;"},
		{"external_api_call_stats", "FROM queryinsights.external_api_call_stats api\n      JOIN queryinsights.exec_requests_history q ON api.distributed_statement_id = q.distributed_statement_id\nSELECT  TOP (100) \n        q.distributed_statement_id, function_name, function_type, execution_mode,\n        batch_call_count, row_call_count,\n        data_received_bytes, data_sent_bytes,\n        external_service_wait_time_ms,\n        rows_service_error, rows_text_too_long, rows_throttled,\n        rows_content_filtered, rows_failed\nWHERE api.external_service_wait_time_ms > 5000\nAND   q.is_using_external_api = 1;"},
		{"active_long_running_queries", "SELECT TOP (100) *\nFROM [queryinsights].[active_long_running_queries];"},
		{"future_view", "SELECT TOP (100) *\nFROM [queryinsights].[future_view];"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := queryInsightsPreviewSQL(nodeData{Schema: "queryinsights", Name: tc.name})
			if got != tc.want {
				t.Fatalf("preview = %s\nwant = %s", got, tc.want)
			}
		})
	}
	if got := queryInsightsPreviewSQL(nodeData{Schema: "schema]", Name: "view]"}); got !=
		"SELECT TOP (100) *\nFROM [schema]]].[view]]];" {
		t.Fatalf("preview identifiers are not quoted: %s", got)
	}
}

func TestQueryInsightsDragDropsQualifiedViewIntoEditor(t *testing.T) {
	for _, tc := range []struct {
		name, want string
	}{
		{"exec_requests_history", "[queryinsights].[exec_requests_history]"},
		{"future]view", "[queryinsights].[future]]view]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newDragTestApp(t, 0)
			qp := NewQueryPanel(a, "Query")
			defer qp.Close()
			a.panels.SetActiveIndex(a.panels.AddPanel(qp))
			a.layoutAll()
			node := &explorerNode{data: nodeData{
				Type: NodeQueryInsightsView, Schema: "queryinsights", Name: tc.name,
			}}
			if !isDraggableNode(node.data.Type) {
				t.Fatal("Query Insights view is not draggable")
			}
			editor := qp.editor.Bounds()
			a.dropExplorerNode(node, editor.X+1, editor.Y)
			if got := qp.editor.Text(); got != tc.want {
				t.Fatalf("dropped view = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestQueryInsightsPreviewActivationKeepsOwningTarget(t *testing.T) {
	for _, path := range []string{"menu", "tree", "details-enter", "details-double-click"} {
		t.Run(path, func(t *testing.T) {
			sc, _ := newGConnFabric(t, true)
			sc.Opts = config.Connection{Server: "warehouse", AuthMethod: config.AuthMethod(-1)}
			data := nodeData{
				Type: NodeQueryInsightsView, Schema: "queryinsights",
				Name: "exec_requests_history", DBName: "owning_db", conn: sc, IsSystem: true,
			}
			a, pane, folder := drillTree(t, []nodeData{data}, true)
			folder.data.Type = NodeQueryInsights
			folder.data.DBName, folder.data.conn = data.DBName, sc
			addTestConnOf(a, sc)
			addTestConn(a, "unrelated-selection")
			child := folder.Children[0]
			a.panels.SetActiveIndex(a.panels.AddPanel(pane))
			a.focusPanels()
			before := a.panels.Count()
			switch path {
			case "menu":
				items := a.contextMenuItemsForNode(child)
				for _, label := range []string{"Delete...", "Rename...", "Move to Schema...", "Script as", "Select Top 1000 Rows"} {
					if findMenuItem(items, label) != nil {
						t.Fatalf("read-only Query Insights view offers %q", label)
					}
				}
				item := findMenuItem(items, "Select Top 100 Rows")
				if item == nil || (item.Enabled != nil && !item.Enabled()) {
					t.Fatal("Select Top 100 Rows is missing or disabled")
				}
				item.Action()
			case "tree":
				if !a.explorer.handleActivate(child.ID()) {
					t.Fatal("tree did not handle Query Insights activation")
				}
			case "details-enter":
				if !pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0)) {
					t.Fatal("Details did not handle Enter")
				}
			case "details-double-click":
				doubleClickRow(pane, 0)
			}
			qp, ok := a.panels.ActivePanel().(*QueryPanel)
			if !ok || a.panels.Count() != before+1 || !a.panels.Focused() {
				t.Fatal("preview did not create and focus one query panel")
			}
			if qp.editor.Text() != queryInsightsPreviewSQL(data) || qp.connectingTo != "warehouse" ||
				qp.connectingDB != "owning_db" {
				t.Fatalf("preview lost owning SQL/target: %q, %q/%q",
					qp.editor.Text(), qp.connectingTo, qp.connectingDB)
			}
			drainUntil(t, a, func() bool { return qp.connectingTo == "" }, "rejected test connection")
			qp.Close()
		})
	}
}

func TestQueryInsightsSortedDetailsKeepsExactViewIdentity(t *testing.T) {
	for _, descending := range []bool{false, true} {
		t.Run(map[bool]string{false: "ascending", true: "descending"}[descending], func(t *testing.T) {
			sc, _ := newGConnFabric(t, true)
			sc.Opts = config.Connection{Server: "warehouse", AuthMethod: config.AuthMethod(-1)}
			objects := []nodeData{
				{Type: NodeQueryInsightsView, Schema: "queryinsights", Name: "long_running_queries", DBName: "owning_db", conn: sc},
				{Type: NodeQueryInsightsView, Schema: "queryinsights", Name: "active_long_running_queries", DBName: "owning_db", conn: sc},
				{Type: NodeQueryInsightsView, Schema: "queryinsights", Name: "future]view", DBName: "owning_db", conn: sc},
			}
			a, pane, folder := drillTree(t, objects, true)
			folder.data.Type, folder.data.DBName, folder.data.conn = NodeQueryInsights, "owning_db", sc
			addTestConnOf(a, sc)
			addTestConn(a, "different-server")
			a.panels.SetActiveIndex(a.panels.AddPanel(pane))
			a.focusPanels()
			pane.grid.SetSort(controls.GridSort{Column: "Name", Descending: descending})
			pane.grid.SetCursorCell(1, 0)
			want, ok := pane.rowObject(1)
			if !ok || want.Name != "future]view" {
				t.Fatal("test did not sort the escaped future view into the selected row")
			}
			before := a.panels.Count()
			pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			qp, ok := a.panels.ActivePanel().(*QueryPanel)
			if !ok || a.panels.Count() != before+1 ||
				qp.editor.Text() != "SELECT TOP (100) *\nFROM [queryinsights].[future]]view];" ||
				qp.connectingDB != want.DBName || qp.connectingTo != "warehouse" {
				t.Fatal("sorted Details activated the wrong view or target")
			}
			drainUntil(t, a, func() bool { return qp.connectingTo == "" }, "sorted preview dial")
			qp.Close()
		})
	}
}

func TestQueryInsightsPreviewUsesQueryResultGrid(t *testing.T) {
	a, screen := newStatusTestApp(t, 180, 35)
	a.wake.SetScreen(nil)
	a.cfg.MaxCellLength = 80
	sql := queryInsightsPreviewSQL(nodeData{Schema: "queryinsights", Name: "exec_requests_history"})
	qp, inst := hostedSessionPanelOn(t, a, true, 0, fakeResponse{
		match: sql, cols: 2, colNames: []string{"command", "total_elapsed_time_ms"},
		rows: [][]driver.Value{{"SELECT query_insights_grid_marker", int64(42)}},
	})
	defer qp.Close()
	qp.editor.SetText(sql)
	a.panels.SetActiveIndex(a.panels.Count() - 1)
	a.focusPanels()
	qp.Execute()
	drainUntil(t, a, func() bool { return !qp.executing }, "Query Insights preview result")
	a.layoutAll()
	a.draw()
	if qp.result == nil || qp.result.HasErrors() || len(inst.Reads(sql)) != 1 {
		t.Fatalf("preview failed through the ordinary query executor: %+v", qp.result)
	}

	var display strings.Builder
	for y := range 35 {
		display.WriteString(screen.Row(y))
		display.WriteByte('\n')
	}
	if !strings.Contains(display.String(), "query_insights_grid_marker") {
		t.Fatalf("preview row is absent from the result grid:\n%s", display.String())
	}
	if core.DisplayWidth(screen.Row(34)) != 180 {
		t.Fatal("query result rendering damaged the footer")
	}
}

func TestQueryInsightsPreviewShowsSelectPermissionFailure(t *testing.T) {
	a, screen := newStatusTestApp(t, 180, 35)
	a.wake.SetScreen(nil)
	a.cfg.MaxCellLength = 80
	sql := queryInsightsPreviewSQL(nodeData{Schema: "queryinsights", Name: "future_view"})
	const denied = "Query Insights preview permission denied"
	qp, _ := hostedSessionPanelOn(t, a, true, 0, fakeResponse{
		match: sql, err: errors.New(denied),
	})
	defer qp.Close()
	qp.editor.SetText(sql)
	a.panels.SetActiveIndex(a.panels.Count() - 1)
	a.focusPanels()
	qp.Execute()
	drainUntil(t, a, func() bool { return !qp.executing }, "rejected Query Insights SELECT")
	a.layoutAll()
	a.draw()
	if qp.result == nil || !qp.result.HasErrors() || qp.editor.Text() != sql {
		t.Fatal("SELECT denial did not preserve the editable query and error result")
	}
	var display strings.Builder
	for y := range 35 {
		display.WriteString(screen.Row(y))
		display.WriteByte('\n')
	}
	if !strings.Contains(display.String(), denied) {
		t.Fatal("SELECT denial is not visible in the ordinary query messages")
	}
}

func TestQueryInsightsDetailsRefreshActivatesNewlyVisibleView(t *testing.T) {
	created := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	sc, _ := newGConnFabric(t, true, qsDatabaseResponse(), fakeResponse{
		match: "FROM   sys.all_views o", db: "appdb", cols: 6,
		rows: [][]driver.Value{{int64(2), "queryinsights", "future_insights", created, created, false}},
	})
	sc.Opts = config.Connection{Server: "warehouse", AuthMethod: config.AuthMethod(-1)}
	old := nodeData{
		Type: NodeQueryInsightsView, Schema: "queryinsights",
		Name: "exec_requests_history", DBName: "appdb", conn: sc,
	}
	a, pane, folder := drillTree(t, []nodeData{old}, true)
	folder.data.Type, folder.data.DBName, folder.data.conn = NodeQueryInsights, old.DBName, sc
	folder.Expanded = true
	addTestConnOf(a, sc)
	a.detailBrowser = pane
	defer pane.Close()
	a.panels.SetActiveIndex(a.panels.AddPanel(pane))
	a.focusPanels()
	pane.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return pane.run.Idle() }, "refreshed Query Insights listing")
	if len(pane.rowObjs) != 1 || pane.rowObjs[0].Name != "future_insights" {
		t.Fatal("Details did not install the refreshed catalog identity")
	}
	before := a.panels.Count()
	if !pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0)) {
		t.Fatal("Details rejected the newly visible view")
	}
	if a.explorer.drill == nil && a.panels.Count() == before {
		t.Fatal("refreshed Details searched stale tree children and opened nothing")
	}
	drainUntil(t, a, func() bool { return a.panels.Count() == before+1 }, "new view preview")
	qp, ok := a.panels.ActivePanel().(*QueryPanel)
	if !ok || qp.editor.Text() != "SELECT TOP (100) *\nFROM [queryinsights].[future_insights];" ||
		qp.connectingDB != "appdb" {
		t.Fatal("refreshed view activation lost its SQL or owning database")
	}
	drainUntil(t, a, func() bool { return qp.connectingTo == "" && pane.run.Idle() }, "refreshed preview dial")
	qp.Close()
}

func TestQueryInsightsLazyActivationHonorsNewerUserIntent(t *testing.T) {
	for _, outcome := range []string{
		"activate", "switch-tab", "focus-explorer", "move-selection",
		"move-detail-selection", "resort-details", "reactivate-details", "disconnect",
		"dialog", "dialog-before-sync", "context-menu", "show-value",
	} {
		t.Run(outcome, func(t *testing.T) {
			sc, _ := newGConnFabric(t, true)
			sc.Opts = config.Connection{Server: "warehouse", AuthMethod: config.AuthMethod(-1)}
			data := nodeData{
				Type: NodeQueryInsightsView, Schema: "queryinsights",
				Name: "exec_requests_history", DBName: "owning_db", conn: sc,
			}
			objects := []nodeData{data}
			if outcome == "move-detail-selection" || outcome == "resort-details" || outcome == "reactivate-details" {
				other := data
				other.Name = "exec_sessions_history"
				objects = append(objects, other)
			}
			a, pane, folder := drillTree(t, objects, false)
			folder.data.Type, folder.data.DBName, folder.data.conn = NodeQueryInsights, data.DBName, sc
			folder.Expanded = true
			a.explorer.tree.Load = func(*explorerNode) {}
			addTestConnOf(a, sc)
			a.panels.SetActiveIndex(a.panels.AddPanel(pane))
			a.focusPanels()
			if !pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0)) || a.explorer.drill == nil {
				t.Fatal("Details activation did not wait for the lazy child listing")
			}
			if a.panels.Count() != 1 {
				t.Fatal("preview opened before its tree child arrived")
			}
			target := data
			switch outcome {
			case "switch-tab":
				other := NewQueryPanel(a, "Keep editing")
				defer other.Close()
				a.panels.SetActiveIndex(a.panels.AddPanel(other))
			case "focus-explorer":
				a.cycleFocus(false)
				if a.panels.Focused() {
					t.Fatal("test did not move keyboard focus to Object Explorer")
				}
			case "move-selection":
				a.explorer.tree.Select(a.explorer.tree.Roots()[0])
			case "move-detail-selection", "reactivate-details":
				if !pane.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0)) || pane.grid.SelectedRow() != 1 {
					t.Fatal("test did not move to the other Details row")
				}
				if outcome == "reactivate-details" {
					if !pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0)) || a.explorer.drill == nil {
						t.Fatal("Details did not replace the pending activation")
					}
					target = objects[1]
				}
			case "resort-details":
				revision := pane.rowRevision
				pane.grid.SetSort(controls.GridSort{Column: "Name", Descending: true})
				object, ok := pane.rowObject(0)
				if pane.rowRevision == revision || !ok || object.Name != "exec_sessions_history" {
					t.Fatal("test did not reorder the installed Details rows")
				}
			case "disconnect":
				sc.Close()
			case "dialog", "dialog-before-sync":
				a.modals.Register(a.connectDialog())
				a.connectDialog().Show()
				if outcome == "dialog" {
					a.modals.Sync()
				}
				if !a.connectDialog().Visible() {
					t.Fatal("test did not open a modal dialog")
				}
			case "context-menu":
				a.contextMenu.Show(3, 3, []controls.MenuItem{{Label: "Keep menu open"}})
			case "show-value":
				pane.grid.ShowValue()
				if !pane.OverlayActive() {
					t.Fatal("test did not open Show Value")
				}
			}
			before, active, focus := a.panels.Count(), a.panels.ActivePanel(), a.panels.Focused()
			a.explorer.SetChildren(folder, drillChildren(objects))
			if outcome != "activate" && outcome != "reactivate-details" {
				if qp, ok := a.panels.ActivePanel().(*QueryPanel); ok && qp != active {
					drainUntil(t, a, func() bool { return qp.connectingTo == "" }, "unexpected preview dial")
					qp.Close()
				}
				if a.panels.Count() != before || a.panels.ActivePanel() != active || a.panels.Focused() != focus {
					t.Fatal("late child listing executed a superseded preview or stole focus")
				}
				return
			}
			qp, ok := a.panels.ActivePanel().(*QueryPanel)
			if !ok || a.panels.Count() != before+1 ||
				qp.editor.Text() != queryInsightsPreviewSQL(target) || qp.connectingDB != target.DBName {
				t.Fatal("lazy activation lost its SQL or owning target")
			}
			drainUntil(t, a, func() bool { return qp.connectingTo == "" }, "rejected lazy preview dial")
			qp.Close()
		})
	}
}
