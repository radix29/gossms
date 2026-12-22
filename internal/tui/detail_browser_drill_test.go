package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func TestViewColumnsDrillRetriesFailedExplorerRefresh(t *testing.T) {
	columns := typedColumnResp()
	columns.match, columns.arg = "OBJECT_ID(@p1)", "["+idxSchema+"].[vOrders]"
	responses := []fakeResponse{dbByNameResp(idxDatabase, 5), columns}
	sc, inst := newGConn(t, responses...)
	a := newTestApp()
	a.connections = append(a.connections, sc)
	root := a.explorer.AddRoot("test", sc)
	root.Expanded = true
	owner := &explorerNode{label: idxSchema + ".vOrders", Expanded: true, data: nodeData{
		Type: NodeView, DBName: idxDatabase, Schema: idxSchema, Name: "vOrders", conn: sc,
	}}
	folder := &explorerNode{label: "Columns", Expanded: true, data: nodeData{
		Type: NodeViewColumns, DBName: idxDatabase, Schema: idxSchema, Name: "vOrders", conn: sc,
	}}
	a.explorer.SetChildren(root, []*explorerNode{owner})
	a.explorer.SetChildren(owner, []*explorerNode{folder})
	a.explorer.SetChildren(folder, a.fetchChildren(t.Context(), folder))
	a.explorer.tree.Select(folder)
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	t.Cleanup(browser.Close)
	browser.SetBounds(0, 0, 110, 35)
	browser.SetActive(true)
	failed := columns
	failed.err = errors.New("tree column read temporarily unavailable")
	inst.Rescript([]fakeResponse{dbByNameResp(idxDatabase, 5), failed})
	a.explorer.RefreshSelected()
	drainUntil(t, a, func() bool {
		return folder.Loaded && len(folder.Children) == 1 && folder.Children[0].data.Type == NodeError
	}, "failed Explorer column refresh")
	inst.Rescript(responses)
	browser.ShowNodeDetails(a, folder)
	drainUntil(t, a, browser.run.Idle, "recovered column Details")
	if len(browser.base.rows) != 2 {
		t.Fatal("Details did not recover its visible columns")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	drainUntil(t, a, func() bool {
		selected := a.explorer.Selected()
		return selected != nil && selected.data.Type == NodeViewColumn && browser.run.Idle()
	}, "retry and open the visible column")
	if selected := a.explorer.Selected(); selected.Parent != folder || selected.data.Name != "PlacedAt" {
		t.Fatal("Enter did not retry the failed tree and select the visible column")
	}
}

func TestReviewEmbeddedRefreshCancelsLazyDrill(t *testing.T) {
	procs := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(procs)
	for _, refresh := range []bool{false, true} {
		t.Run(fmt.Sprint(refresh), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sc, _ := newGConn(t, tablePaneResponses()...)
				a := newTestApp()
				addTestConnOf(a, sc)
				root := a.explorer.tree.Roots()[0]
				root.Expanded = true
				owner := tablePaneNode(nodeData{conn: sc})
				a.explorer.SetChildren(root, []*explorerNode{owner})
				browser := a.newDetailBrowser()
				a.detailBrowser = browser
				defer browser.Close()
				a.panels.SetActiveIndex(a.panels.AddPanel(browser))
				a.panels.SetBounds(0, 0, 100, 35)
				a.menuBar = controls.NewMenuBar()
				a.focusPanels()
				a.explorer.tree.Select(owner)
				drainUntil(t, a, func() bool {
					return browser.run.Idle() && browser.objectPane.child.run.Idle()
				}, "Table Details")
				pane := browser.objectPane
				browser.FocusEntry(true)
				a.handleEvent(tcell.NewEventKey(tcell.KeyEnter, "", 0))
				if a.explorer.drill == nil || a.explorer.drill.source != pane.child {
					t.Fatal("embedded Enter did not create a child-sourced lazy drill")
				}
				// Deliver buffered F5 before the tree worker's next scheduler turn.
				if refresh {
					a.handleEvent(tcell.NewEventKey(tcell.KeyF5, "", 0))
					if a.explorer.drill != nil {
						t.Error("F5 retained the child's obsolete drill")
					}
				}
				synctest.Wait()
				a.drainPending()
				synctest.Wait()
				a.drainPending()
				if refresh {
					if a.explorer.Selected() != owner || browser.currentNode != owner || browser.objectPane != pane {
						t.Fatal("queued pre-F5 drill replaced refreshed Table Details")
					}
				} else if a.explorer.Selected() == owner || browser.currentNode.data.Type != NodeColumn {
					t.Fatal("no-refresh control did not navigate to the column")
				}
			})
		})
	}
}

func TestReviewMaintenanceCancelsOnlyInvalidatedDrill(t *testing.T) {
	for _, related := range []bool{false, true} {
		t.Run(fmt.Sprint(related), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				treeGate, writeGate := make(chan struct{}), make(chan struct{})
				defer func() {
					for _, gate := range []chan struct{}{treeGate, writeGate} {
						select {
						case <-gate:
						default:
							close(gate)
						}
					}
				}()
				responses := tablePaneResponses()
				for i := range responses {
					if responses[i].match == "FROM   sys.indexes i" {
						responses[i].rows[0][6] = true
					}
					if responses[i].match == detailsIndexesRead {
						responses[i].rows[0][3] = true
					}
				}
				responses = append([]fakeResponse{{
					match: "sys.dm_db_index_physical_stats", db: idxDatabase, cols: 6,
					rows: [][]driver.Value{{"PK_Orders", int64(1), float64(40), int64(100), int64(10), float64(80)}},
				}}, responses...)
				sc, inst := newGConn(t, responses...)
				inst.OnFunc(func(q gosmotest.Query) bool { return strings.HasPrefix(q.Text, "ALTER INDEX") },
					func(gosmotest.Query) gosmotest.Result { <-writeGate; return gosmotest.Result{} })
				a := newTestApp()
				addTestConnOf(a, sc)
				root := a.explorer.tree.Roots()[0]
				root.Expanded = true
				owner := tablePaneNode(nodeData{conn: sc})
				owner.Expanded = true
				a.explorer.SetChildren(root, []*explorerNode{owner})
				folderData := owner.data
				folderData.Type = NodeIndexes
				folder := &explorerNode{label: "Indexes", data: folderData}
				a.explorer.SetChildren(owner, []*explorerNode{folder})
				browser := a.newDetailBrowser()
				a.detailBrowser = browser
				defer browser.Close()
				browser.SetBounds(0, 0, 100, 35)
				browser.ShowNodeDetails(a, owner)
				drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Columns")
				selectTablePaneFolder(browser, slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == NodeIndexes }))
				child := browser.objectPane.child
				drainUntil(t, a, func() bool { return child.run.Idle() }, "Indexes")
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				dialog := &PropDialog{app: a, ctx: ctx, cancel: cancel}
				object := idxTable
				if !related {
					object = "Other"
					other := idxTableResp()
					other.arg, other.rows[0][2] = object, object
					responses = append([]fakeResponse{other}, responses...)
					inst.Rescript(responses)
				}
				name := "PK_Orders"
				form, _ := loadPageG(t, pageIndexFragmentation(dialog, sc, idxDatabase, idxSchema, object, &name), inst)
				blocked := append([]fakeResponse(nil), responses...)
				for i := range blocked {
					if blocked[i].match == "FROM   sys.indexes i" {
						blocked[i].block = treeGate
					}
				}
				inst.Rescript(blocked)
				a.explorer.tree.Expand(folder)
				synctest.Wait()
				clickButton(t, form, "Rebuild")
				synctest.Wait()
				if statements := inst.StatementsIn(idxDatabase); len(statements) != 1 || !strings.Contains(statements[0], " REBUILD") {
					t.Fatalf("real maintenance button did not attempt REBUILD: %v", statements)
				}
				dialog.onClose()
				if !a.enterDetailRow(child, 0) || a.explorer.drill == nil || a.explorer.drill.parent != folder {
					t.Fatal("real Indexes load did not own the pending drill")
				}
				inst.Rescript(tablePaneResponses())
				close(writeGate)
				synctest.Wait()
				a.drainPending()
				drainUntil(t, a, func() bool { return browser.run.Idle() && child.run.Idle() }, "post-write Details")
				if folder.detailsStale != related {
					t.Fatal("maintenance did not set the expected stale-tree marker")
				}
				if related && (child.currentNode.data.Type != NodeIndexes || len(child.rowObjs) != 1 || !child.rowObjs[0].IsEnabled) {
					t.Fatal("maintenance did not refresh the displayed index")
				}
				close(treeGate)
				synctest.Wait()
				a.drainPending()
				drainUntil(t, a, func() bool { return browser.run.Idle() }, "delayed tree delivery")
				selected := a.explorer.Selected()
				if related && selected != nil && selected.data.Type == NodeIndex && !selected.data.IsEnabled {
					t.Fatal("obsolete tree drill selected disabled index after fresh Details landed")
				}
				if !related && (selected == nil || selected.data.Type != NodeIndex || selected.data.IsEnabled) {
					t.Fatal("unrelated maintenance canceled an otherwise valid drill")
				}
			})
		})
	}
}

func TestQueryStoreReportNamesUseEmphasisWithoutFolderPrefixes(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	pane := NewDetailBrowser("Details")
	pane.currentNode = &explorerNode{data: nodeData{Type: NodeQueryStore}}
	pane.SetBounds(0, 0, 140, 20)
	rows := [][]string{{"State", "OFF"}}
	for _, report := range queryStoreReports {
		rows = append(rows, []string{report.Title, report.Description})
	}
	pane.showRows([]string{"Report", "Description"}, rows, nil)
	pane.grid.SetSelectedCell(0, 0)
	p := theme.MCRetro
	p.GridFolderPrefix = ">>"
	theme.SetPalette(p)
	screen := tuikittest.NewMockScreen(t, 140, 20)
	for range 2 {
		pane.Draw(screen)
		b := pane.grid.Bounds()
		for i := range queryStoreReports {
			x, y := b.X+1, b.Y+3+i
			text, style, _ := screen.Get(x, y)
			if text != rows[i+1][0][:1] || style.GetForeground() != p.GridEmphasisText {
				t.Fatalf("report name lost emphasis or gained a folder prefix: %q, %v", text, style)
			}
			_, description, _ := screen.Get(b.X+pane.grid.ColumnWidth(0)+1, y)
			if description.GetForeground() != tcell.NewRGBColor(204, 204, 204) {
				t.Fatal("report-name emphasis changed its description")
			}
		}
		pane.reload = pane.currentNode
		pane.showRows([]string{"Report", "Description"}, rows, nil)
	}
	pane.grid.SetSort(controls.GridSort{Column: "Report"})
	pane.Draw(screen)
	b := pane.grid.Bounds()
	for i := range rows {
		if _, report := queryStoreReportByTitle(pane.grid.Row(i)[0]); report {
			_, style, _ := screen.Get(b.X+1, b.Y+2+i)
			if style.GetForeground() != p.GridEmphasisText {
				t.Fatal("sorting discarded report emphasis")
			}
		}
	}
}

func TestReviewDelayedDrillDoesNotStealQueryTab(t *testing.T) {
	sc, inst := newGConnFabric(t, true)
	inst.OnFunc(func(gosmotest.Query) bool { return true }, func(gosmotest.Query) gosmotest.Result {
		return gosmotest.Result{Err: errors.New("metadata unavailable")}
	})
	a := newTestApp()
	addTestConnOf(a, sc)
	root := a.explorer.tree.Roots()[0]
	root.Expanded = true
	folder := &explorerNode{label: "Statistics", data: nodeData{
		Type: NodeStatistics, DBName: idxDatabase, Schema: idxSchema, Name: idxTable, conn: sc,
	}}
	folder.Expanded = true
	a.explorer.SetChildren(root, []*explorerNode{folder})
	a.explorer.tree.Load = func(*explorerNode) {}
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	defer browser.Close()
	detailsIndex := a.panels.AddPanel(browser)
	a.panels.SetActiveIndex(detailsIndex)
	a.explorer.DrillInto(folder, func(n *explorerNode) bool { return n.data.Name == "ST_Test" })
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	leaf := &explorerNode{label: "ST_Test", data: nodeData{
		Type: NodeStatistic, DBName: idxDatabase, Schema: idxSchema, TableName: idxTable, Name: "ST_Test", conn: sc,
	}}
	a.explorer.SetChildren(folder, []*explorerNode{leaf})
	if a.explorer.Selected() != leaf || a.panels.ActivePanel() != qp {
		t.Fatal("delayed statistic navigation stole a later explicit Query tab selection")
	}
	drainUntil(t, a, func() bool { return browser.run.Idle() }, "statistic details")
	a.explorer.tree.Select(folder)
	a.explorer.tree.Select(leaf)
	if a.panels.ActivePanel() != browser {
		t.Fatal("direct Explorer statistic selection no longer activates Details")
	}
	drainUntil(t, a, func() bool { return browser.run.Idle() }, "direct statistic details")
}

func TestReviewDelayedReportDoesNotStealQueryTab(t *testing.T) {
	for _, switched := range []bool{false, true} {
		t.Run(fmt.Sprintf("switched=%v", switched), func(t *testing.T) {
			objects := []nodeData{{Type: NodeQueryStoreReport, DBName: "appdb", Name: "Regressed Queries"}}
			a, pane, folder := drillTree(t, objects, false)
			sc, _ := newGConn(t, qsOptionsResponse("OFF", "OFF"))
			folder.data.Type, folder.data.DBName, folder.data.conn = NodeQueryStore, "appdb", sc
			folder.Expanded = true
			a.explorer.tree.Load = func(*explorerNode) {}
			a.panels.SetBounds(0, 0, 120, 40)
			a.panels.SetActiveIndex(a.panels.AddPanel(pane))
			a.focusPanels()
			if !pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0)) || a.explorer.drill == nil {
				t.Fatal("report Enter did not create a pending drill")
			}
			qp := NewQueryPanel(a, "Keep editing")
			if switched {
				a.panels.SetActiveIndex(a.panels.AddPanel(qp))
			}
			children := drillChildren(objects)
			a.explorer.SetChildren(folder, children)
			if a.explorer.Selected() != children[0] {
				t.Fatal("delayed drill did not select its report")
			}
			if qs, ok := a.panels.ActivePanel().(*QueryStorePanel); ok {
				drainUntil(t, a, func() bool { return !qs.busy }, "opened report")
			}
			if switched {
				if a.panels.ActivePanel() != qp || a.panels.Count() != 2 {
					t.Fatal("delayed report activation stole the later Query tab")
				}
			} else if _, ok := a.panels.ActivePanel().(*QueryStorePanel); !ok {
				t.Fatal("without a tab switch the requested report must still open")
			}
		})
	}
}

func TestDetailsQueryStoreReportsNavigateToTheirExistingTreeLeaves(t *testing.T) {
	var objects []nodeData
	for _, title := range queryStoreReportTitles {
		objects = append(objects, nodeData{Type: NodeQueryStoreReport, DBName: "appdb", Name: title})
	}
	var rows [][]string
	for i, title := range queryStoreReportTitles {
		rows = append(rows, []string{title, queryStoreReports[i].Description})
	}
	for _, loaded := range []bool{true, false} {
		for _, gesture := range []string{"Enter", "double-click"} {
			t.Run(fmt.Sprintf("%s/loaded=%v", gesture, loaded), func(t *testing.T) {
				a, pane, folder := drillTree(t, objects, loaded)
				sc, _ := newGConn(t, qsOptionsResponse("OFF", "OFF"))
				folder.data.Type, folder.data.DBName, folder.data.conn = NodeQueryStore, "appdb", sc
				folder.Expanded = true
				children := folder.Children
				if !loaded {
					children = drillChildren(objects)
				}
				for i, child := range children {
					child.label = queryStoreReportTitles[i]
				}
				a.panels.SetBounds(0, 0, 120, 40)
				a.panels.AddPanel(pane)
				pane.showRows([]string{"Report", "Description"}, rows, nil)
				for i, title := range queryStoreReportTitles {
					a.panels.SetActiveIndex(0)
					a.focusPanels()
					pane.grid.SetSelectedCell(i, 0)
					if gesture == "Enter" {
						if !pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone)) {
							t.Fatal("report Enter was not handled")
						}
					} else {
						pane.grid.OnRowDoubleClick(i)
					}
					if !loaded && i == 0 {
						if a.panels.Count() != 1 {
							t.Fatal("the report opened before its child node loaded")
						}
						a.explorer.SetChildren(folder, children)
					}
					if a.explorer.Selected() != children[i] {
						t.Fatalf("%s on %q did not select its report leaf", gesture, title)
					}
					p, ok := a.panels.ActivePanel().(*QueryStorePanel)
					if !ok {
						t.Fatalf("%s on %q left the reduced Details view active", gesture, title)
					}
					if a.panels.Count() != 2 || p.report().Title != title ||
						p.conn != sc || p.dbName != "appdb" || !a.panels.Focused() {
						t.Fatal("report activation lost its view, connection, database, focus or existing panel")
					}
					drainUntil(t, a, func() bool { return !p.busy }, "the activated Query Store report")
				}
			})
		}
	}
}

func TestDetailsQueryStoreActivationIsCancelledWhenSelectionMovesBeforeLoad(t *testing.T) {
	objects := []nodeData{{Type: NodeQueryStoreReport, DBName: "appdb", Name: "Regressed Queries"}}
	a, pane, folder := drillTree(t, objects, false)
	folder.data.Type = NodeQueryStore
	folder.Expanded = true
	pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if a.explorer.drill == nil {
		t.Fatal("report activation did not wait for the child load")
	}
	root := a.explorer.tree.Roots()[0]
	a.explorer.tree.Select(root)
	a.explorer.SetChildren(folder, drillChildren(objects))
	if a.explorer.Selected() != root || a.panels.Count() != 0 {
		t.Fatal("an abandoned report activation changed selection or opened a panel")
	}
}

func TestDetailsDoesNotActivateAChildTheTreeCannotSelect(t *testing.T) {
	objects := []nodeData{{Type: NodeQueryStoreReport, DBName: "appdb", Name: "Regressed Queries"}}
	a, pane, folder := drillTree(t, objects, true)
	sc, _ := newGConn(t, qsOptionsResponse("OFF", "OFF"))
	folder.data.Type, folder.data.conn = NodeQueryStore, sc
	root := a.explorer.tree.Roots()[0]
	root.Expanded = false
	a.explorer.rebuild()
	pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if a.panels.Count() != 0 {
		t.Fatal("a hidden, unselected child opened a report")
	}
}

func TestDetailsLogFilesOpenAndReuseLogViewer(t *testing.T) {
	for _, family := range []struct {
		folder, leaf NodeType
		logType      gosmo.ErrorLogType
	}{
		{NodeSQLServerLogs, NodeSQLServerLog, gosmo.ErrorLogSQLServer},
		{NodeAgentErrorLogs, NodeAgentErrorLog, gosmo.ErrorLogAgent},
	} {
		for _, gesture := range []string{"Enter", "double-click"} {
			t.Run(nodeTypeName(family.leaf)+"/"+gesture, func(t *testing.T) {
				objects := []nodeData{
					{Type: family.leaf, Name: "Archive #1", LogType: family.logType, LogNumber: 1},
					{Type: family.leaf, Name: "Archive #2", LogType: family.logType, LogNumber: 2},
				}
				a, pane, folder := drillTree(t, objects, true)
				sc, _ := newGLogConn(t, fakeResponse{match: "xp_readerrorlog", cols: 3})
				folder.data.Type, folder.data.conn = family.folder, sc
				a.panels.AddPanel(pane)
				for i := range objects {
					a.panels.SetActiveIndex(0)
					pane.grid.SetSelectedCell(i, 0)
					if gesture == "Enter" {
						pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
					} else {
						pane.grid.OnRowDoubleClick(i)
					}
					lv, ok := a.panels.ActivePanel().(*LogViewer)
					if !ok {
						t.Fatal("log activation left file properties active instead of Log Viewer")
					}
					if a.panels.Count() != 2 || lv.conn != sc || len(lv.sel) != 1 ||
						lv.sel[0] != (logFileRef{Type: family.logType, Num: i + 1}) {
						t.Fatal("log activation lost the file, family, connection or existing viewer")
					}
					drainUntil(t, a, func() bool { return !lv.busy }, "the activated log file")
				}
			})
		}
	}
}

func TestDetailsProfilerActivationUsesTheGatedLaunchAction(t *testing.T) {
	for _, allowed := range []bool{true, false} {
		t.Run(fmt.Sprintf("allowed=%v", allowed), func(t *testing.T) {
			objects := []nodeData{{Type: NodeXEventProfilerSession, Name: "Standard"}}
			a, pane, folder := drillTree(t, objects, true)
			running := xeSessionByName("zz_trace")
			for i := range running {
				running[i].arg = "gossms_QuickSessionStandard"
			}
			running[0].rows[0][1], running[0].rows[0][3] = "gossms_QuickSessionStandard", true
			responses := running
			if !allowed {
				responses = capabilityResponses(true, nil,
					[]string{"ALTER ANY EVENT SESSION", "CREATE ANY EVENT SESSION", "ALTER ANY EVENT SESSION ENABLE"}, nil, nil)
			}
			sc, inst := newGConn(t, responses...)
			if !allowed {
				sc.ProbeCapabilities(sc.Server.Context())
			}
			folder.data.Type, folder.data.conn = NodeXEventProfiler, sc
			a.panels.AddPanel(pane)
			v := NewXEventViewer(a, sc, "gossms_QuickSessionStandard", "", true)
			a.panels.AddPanel(v)
			a.panels.SetActiveIndex(0)
			if !pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone)) {
				t.Fatal("Profiler template Enter was not handled")
			}
			if allowed {
				drainUntil(t, a, func() bool { return !a.progressDialog().Running() }, "the Profiler launch")
				if a.panels.ActivePanel() != v || !v.profiler || a.panels.Count() != 2 {
					t.Fatal("Profiler activation did not reuse and promote the existing live viewer")
				}
			} else if a.panels.ActivePanel() != pane || v.profiler || a.statusText != xeProfilerNeedsRight {
				t.Fatal("Details bypassed the Profiler launch permission gate")
			}
			if len(inst.Statements()) != 0 {
				t.Fatal("a denied or already-running Profiler launch wrote to the server")
			}
		})
	}
}

func TestDetailsUnnamedNotesActivateOnlyTheirMatchingPeerPrompt(t *testing.T) {
	a := newTestApp()
	sc := addTestConn(a, "ubusql1")
	root := a.explorer.Selected()
	root.Expanded = true
	plain := &explorerNode{label: "A status note", data: nodeData{Type: NodeError}}
	peer := agView{unreachable: "UBUSQL2", unregistered: true}.followNote(loaderCtx{sc: sc})
	a.explorer.SetChildren(root, []*explorerNode{plain, peer})
	pane := a.newDetailBrowser()
	pane.SetBounds(0, 0, 80, 20)
	pane.currentNode = root
	pane.showRows([]string{"Name"}, [][]string{{plain.label}, {peer.label}}, []nodeData{plain.data, peer.data})
	pane.grid.SetSelectedCell(1, 0)
	if !pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone)) ||
		a.explorer.Selected() != peer {
		t.Fatal("a nameless note activated its same-key sibling instead")
	}
	d := a.connectDialog()
	if !d.Visible() || !d.forPeer || d.fServer.Value() != "UBUSQL2" {
		t.Fatal("the matching peer note did not open its normal connection prompt")
	}
}

func TestDetailsImportantPropertiesUseLiveEmphasisForLabelsAndValues(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	pane := NewDetailBrowser("test")
	pane.SetBounds(0, 0, 100, 20)
	pane.currentNode = &explorerNode{data: nodeData{Type: NodeDatabase}}
	rows := [][]string{
		{"Name", "demo"}, {"State", "ONLINE"}, {"Size (MB)", "100 MB"},
		{"Size", "1 KB"}, {"Size on disk", "2 MB"}, {"Description", "Name"},
	}
	pane.showRows([]string{"Property", "Value"}, rows, nil)
	pane.grid.SetSelectedCell(1, 0)
	custom := theme.Default
	custom.GridEmphasisText = tcell.NewRGBColor(150, 255, 100)
	unset := theme.MCRetro
	unset.GridEmphasisText = tcell.ColorDefault
	s := tuikittest.NewMockScreen(t, 100, 20)
	for _, tc := range []struct {
		p    theme.Palette
		want tcell.Color
	}{
		{theme.Default, theme.Default.Text}, {theme.Light, theme.Light.Text},
		{theme.MC, theme.MC.Text}, {theme.MCRetro, tcell.NewRGBColor(255, 180, 64)},
		{theme.Classic, theme.Classic.GridEmphasisText},
		{custom, custom.GridEmphasisText}, {unset, unset.GridText},
	} {
		p, want := tc.p, tc.want
		theme.SetPalette(p)
		pane.Draw(s)
		b := pane.grid.Bounds()
		xs := []int{b.X + 1, b.X + pane.grid.ColumnWidth(0) + 1}
		for _, row := range []int{0, 2, 3, 4} {
			for _, x := range xs {
				_, style, _ := s.Get(x, b.Y+2+row)
				if style.GetForeground() != want {
					t.Errorf("property %q at %d has foreground %v, want %v", rows[row][0], x, style.GetForeground(), want)
				}
			}
		}
		_, ordinary, _ := s.Get(xs[1], b.Y+3)
		_, description, _ := s.Get(xs[1], b.Y+7)
		itemText := theme.StyleGridItem().GetForeground()
		if ordinary.GetForeground() != itemText || description.GetForeground() != itemText {
			t.Fatal("ordinary properties or a value named Name received emphasis")
		}
		pane.reload = pane.currentNode
		pane.showRows([]string{"Property", "Value"}, rows, nil)
	}
	pane.showRows([]string{"Name", "Type"}, [][]string{{"Name", "Size"}, {"other", "table"}}, nil)
	pane.grid.SetSelectedCell(1, 0)
	theme.SetPalette(theme.MCRetro)
	pane.Draw(s)
	b := pane.grid.Bounds()
	_, style, _ := s.Get(b.X+1, b.Y+2)
	if style.GetForeground() != tcell.NewRGBColor(204, 204, 204) {
		t.Fatal("an ordinary object list received property emphasis")
	}
}

func TestDetailsFixedFolderPrefixFollowsPaletteWithoutChangingData(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	pane := NewDetailBrowser("test")
	pane.SetBounds(0, 0, 100, 20)
	rows := [][]string{
		{"Tables", detailFolderValue},
		{"Views", detailFolderValue},
		{"Stored Procedures", detailFolderValue},
		{"Security", detailFolderValue},
		{"Collation", "Folder"},
		{"Name", "Tables"},
	}
	pane.showRows([]string{"Property", "Value"}, rows, nil)
	s := tuikittest.NewMockScreen(t, 100, 20)
	custom := theme.Default
	custom.GridFolderPrefix = ">>"
	custom.GridItemText = tcell.NewRGBColor(180, 190, 200)
	customMC := theme.MC
	customMC.GridFolderPrefix = "/"
	retroWithoutPrefix := theme.MCRetro
	retroWithoutPrefix.GridFolderPrefix = ""
	for _, c := range []struct {
		p      theme.Palette
		prefix string
	}{
		{theme.MCRetro, "/"},
		{custom, ">>"},
		{customMC, "/"},
		{retroWithoutPrefix, ""},
		{theme.Default, ""},
		{theme.Light, ""},
		{theme.MC, ""},
		{theme.Classic, ""},
		{theme.MCRetro, "/"},
	} {
		theme.SetPalette(c.p)
		pane.Draw(s)
		b := pane.grid.Bounds()
		for i, row := range rows {
			prefix := ""
			if i < 4 {
				prefix = c.prefix
			}
			var line strings.Builder
			for x := b.X + 1; x < b.Right(); x++ {
				text, _, _ := s.Get(x, b.Y+2+i)
				line.WriteString(text)
			}
			if got, want := line.String(), prefix+row[0]; !strings.HasPrefix(got, want) {
				t.Errorf("row %d = %q, want prefix %q", i, got, want)
			}
			if got := pane.grid.Row(i)[0]; got != row[0] {
				t.Errorf("raw row = %q, want %q", got, row[0])
			}
			want := theme.StyleGridRow().GetForeground()
			if i == 4 {
				want = theme.StyleGridItem().GetForeground()
			} else if i == 5 {
				want = theme.StyleGridEmphasis().GetForeground()
			}
			for col, x := range []int{b.X + 1, b.X + pane.grid.ColumnWidth(0) + 1} {
				if i == 0 && col == 0 {
					continue // The cursor keeps its selection style.
				}
				if _, style, _ := s.Get(x, b.Y+2+i); style.GetForeground() != want {
					t.Errorf("row %d col %d foreground = %v, want %v", i, col, style.GetForeground(), want)
				}
			}
		}
		pane.grid.SetSelectedCell(0, 0)
		if got := pane.grid.SelectedCellsText(); got != "Tables" {
			t.Errorf("copy = %q, want raw Tables", got)
		}
	}
}

func TestDetailsLiveWidePrefixResizesWithoutChangingRawCells(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	p := theme.Default
	theme.SetPalette(p)
	pane := NewDetailBrowser("Details")
	pane.SetBounds(0, 0, 80, 20)
	pane.showRows(propertyValueColumns, [][]string{{"Tables", detailFolderValue}, {"Name", "demo"}}, nil)
	screen := tuikittest.NewMockScreen(t, 80, 20)
	pane.Draw(screen)
	before := pane.grid.ColumnWidth(0)
	p.GridFolderPrefix = "界界界"
	theme.SetPalette(p)
	pane.Draw(screen)
	if width := pane.grid.ColumnWidth(0); width <= before || width < core.DisplayWidth(p.GridFolderPrefix+"Tables")+2 {
		t.Fatalf("live wide prefix was not included in column width: %d", width)
	}
	b := pane.grid.Bounds()
	if text, _, _ := screen.Get(b.X+1+core.DisplayWidth(p.GridFolderPrefix), b.Y+2); text != "T" {
		t.Fatal("wide prefix displaced or clipped the folder name")
	}
	pane.grid.SetSelectedCell(0, 0)
	if pane.grid.Row(0)[0] != "Tables" || pane.grid.SelectedCellsText() != "Tables" {
		t.Fatal("the display-only prefix leaked into raw row or copy text")
	}
}

func TestDetailsFolderPrefixKeepsSortedAndReloadedObjectIdentity(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro)
	pane := NewDetailBrowser("test")
	pane.SetBounds(0, 0, 100, 20)
	pane.currentNode = &explorerNode{data: nodeData{Type: NodeDatabase}}
	rows := [][]string{{"Tables"}, {"Views"}, {"aaa"}, {"dbo"}, {"Tables"}}
	objs := []nodeData{
		{Type: NodeTables}, {Type: NodeViews}, {Type: NodeTable, Name: "aaa"},
		{Type: NodeSchemaGroup, Schema: "dbo"}, {Type: NodeUser, Name: "Tables"},
	}
	pane.showRows([]string{"Name"}, rows, objs)
	pane.grid.SetSort(controls.GridSort{Column: "Name"})
	pane.grid.SetSelectedCell(2, 0)
	s := tuikittest.NewMockScreen(t, 100, 20)
	for pass := range 2 {
		pane.Draw(s)
		for i, want := range []string{"aaa", "dbo", "/Tables", "Tables", "/Views"} {
			b := pane.grid.Bounds()
			var line strings.Builder
			for x := b.X + 1; x < b.Right(); x++ {
				text, _, _ := s.Get(x, b.Y+2+i)
				line.WriteString(text)
			}
			if got := line.String(); !strings.HasPrefix(got, want) {
				t.Errorf("pass %d row %d = %q, want %q", pass, i, got, want)
			}
		}
		row := pane.grid.SelectedRow()
		object, ok := pane.rowObject(row)
		if row != 2 || !ok || object.Type != NodeTables ||
			pane.grid.SelectedCellsText() != "Tables" {
			t.Fatal("prefix changed the cursor, copied name or sorted object identity")
		}
		pane.reload = pane.currentNode
		pane.showRows([]string{"Name"}, rows, objs)
	}
}

// SSMS 2012's Details list draws each object's Object Explorer icon before
// its name: wherever the palette sets ShowGridItemIcons (Classic), in the Object
// Explorer icon style, and never in the cell data. A palette switch reaches
// rows on screen.
func TestDetailsItemIconsFollowShowGridItemIcons(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro) // its "/" folder prefix gives way to the folder icon
	a := newTestApp()
	pane := a.newDetailBrowser()
	pane.SetBounds(0, 0, 100, 20)
	pane.currentNode = &explorerNode{data: nodeData{Type: NodeDatabase}}
	rows := [][]string{{"Views"}, {"v1"}, {"t1"}}
	objs := []nodeData{{Type: NodeViews}, {Type: NodeView, Name: "v1"}, {Type: NodeTable, Name: "t1"}}
	pane.showRows([]string{"Name"}, rows, objs)
	s := tuikittest.NewMockScreen(t, 100, 20)
	line := func(i int) string {
		b := pane.grid.Bounds()
		var l strings.Builder
		for x := b.X + 1; x < b.Right(); x++ {
			text, _, _ := s.Get(x, b.Y+2+i)
			l.WriteString(text)
		}
		return l.String()
	}
	sym := func(d nodeData) string { return string(nodeIcon(d, config.IconStyleSymbols, false)) + " " }
	retroIcons := theme.MCRetro
	retroIcons.ShowGridItemIcons = true
	for _, c := range []struct {
		name  string
		setup func()
		want  []string
	}{
		{"Classic", func() { theme.SetPalette(theme.Classic); a.cfg.IconStyle = config.IconStyleSymbols },
			[]string{sym(objs[0]) + "Views", sym(objs[1]) + "v1", sym(objs[2]) + "t1"}},
		{"MCRetro", func() { theme.SetPalette(theme.MCRetro) }, []string{"/Views", "v1", "t1"}},
		{"palette with item icons", func() { theme.SetPalette(retroIcons) },
			[]string{sym(objs[0]) + "Views", sym(objs[1]) + "v1", sym(objs[2]) + "t1"}},
		{"icon style None", func() { a.cfg.IconStyle = config.IconStyleNone }, []string{"/Views", "v1", "t1"}},
	} {
		c.setup()
		pane.Draw(s)
		for i, want := range c.want {
			if got := line(i); !strings.HasPrefix(got, want) {
				t.Errorf("%s: row %d = %q, want prefix %q", c.name, i, got, want)
			}
		}
		pane.grid.SetSelectedCell(1, 0)
		if pane.grid.Row(1)[0] != "v1" || pane.grid.SelectedCellsText() != "v1" {
			t.Errorf("%s: the icon leaked into the raw row or copy text", c.name)
		}
	}

	// Emoji icons are two cells wide: the Name column grows to fit them.
	theme.SetPalette(theme.Classic)
	a.cfg.IconStyle = config.IconStyleEmoji
	pane.Draw(s)
	prefix := string(nodeIcon(objs[1], config.IconStyleEmoji, false)) + " "
	if w := pane.grid.ColumnWidth(0); w < core.DisplayWidth(prefix+"Views") {
		t.Errorf("Name column %d wide, narrower than an emoji-prefixed name", w)
	}
	if got := line(1); !strings.Contains(got, "v1") {
		t.Errorf("emoji row = %q, lost its name", got)
	}

	// Rows standing for no object (a Property/Value list) get no icon.
	a.cfg.IconStyle = config.IconStyleSymbols
	pane.showRows(propertyValueColumns, [][]string{{"Name", "demo"}, {"Collation", "Latin1"}}, nil)
	pane.Draw(s)
	if got := line(0); !strings.HasPrefix(got, "Name") {
		t.Errorf("property row = %q, want no icon", got)
	}
}

// A double-click in Object Explorer Details navigates into the row's object,
// as SSMS's does: the tree selects the child the row stands for. The pane's
// labels are its own (the Tables folder writes "dbo.Alpha" where a loader may
// not), so the row object's key is what finds the child, the label only where
// a view has no row objects.

// drillTree is a connected server with one Tables folder holding objs as its
// children, shown in a Details pane listing the same objects under labels the
// tree doesn't use. loaded false leaves the folder's children unloaded, as
// before its first expand.
func drillTree(t *testing.T, objs []nodeData, loaded bool) (*App, *DetailBrowser, *explorerNode) {
	t.Helper()
	a := newTestApp()
	a.panels.SetBounds(0, 0, 80, 21)
	sc := addTestConn(a, "srv")
	root := a.explorer.tree.Roots()[0]
	folder := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, conn: sc}}
	a.explorer.SetChildren(root, []*explorerNode{folder})
	root.Expanded = true
	if loaded {
		a.explorer.SetChildren(folder, drillChildren(objs))
	}
	pane := a.newDetailBrowser()
	pane.SetBounds(0, 0, 80, 20)
	pane.currentNode = folder
	rows := make([][]string, len(objs))
	for i, o := range objs {
		rows[i] = []string{"pane label " + o.Name}
	}
	pane.showRows([]string{"Name"}, rows, objs)
	return a, pane, folder
}

func drillChildren(objs []nodeData) []*explorerNode {
	var children []*explorerNode
	for _, o := range objs {
		children = append(children, &explorerNode{label: o.Schema + "." + o.Name, data: o})
	}
	return children
}

func drillObjs() []nodeData {
	return []nodeData{
		{Type: NodeTable, Schema: "dbo", Name: "Alpha"},
		{Type: NodeTable, Schema: "sales", Name: "Beta"},
		{Type: NodeTable, Schema: "sales", Name: "Gamma"},
	}
}

// doubleClickRow is the grid's double-click on row, after its first press
// selected the row.
func doubleClickRow(pane *DetailBrowser, row int) {
	pane.grid.SetSelectedCell(row, 0)
	pane.grid.OnRowDoubleClick(row)
}

func TestDetailsDoubleClickSelectsTheRowsChild(t *testing.T) {
	a, pane, folder := drillTree(t, drillObjs(), true)
	doubleClickRow(pane, 1)
	got := a.explorer.Selected()
	if got == nil || got.data.Name != "Beta" {
		t.Fatalf("selected %v, want the Beta table", got)
	}
	if !folder.Expanded {
		t.Error("the folder stayed collapsed over the selected child")
	}
	if pane.grid.OverlayActive() {
		t.Error("a row that navigated also opened Show Value")
	}
	if a.panels.Count() != 0 {
		t.Error("an ordinary table acquired a default viewer action")
	}
}

func TestDetailsSameNamedFolderAndSchemaNavigateByIdentity(t *testing.T) {
	for _, c := range []struct {
		parent NodeType
		child  NodeType
	}{
		{NodeTables, NodeSystemTables},
		{NodeTables, NodeFileTables},
		{NodeTables, NodeGraphTables},
		{NodeViews, NodeSystemViews},
		{NodeStoredProcedures, NodeSystemProcedures},
	} {
		t.Run(nodeTypeName(c.child), func(t *testing.T) {
			a, pane, folder := drillTree(t, nil, true)
			folder.data.Type = c.parent
			folder.data.DBName = "appdb"
			a.groupBySchema = true
			label := nodeTypeName(c.child)
			fixed := &explorerNode{label: label, data: nodeData{Type: c.child, DBName: "appdb"}}
			objectType := NodeTable
			switch c.parent {
			case NodeViews:
				objectType = NodeView
			case NodeStoredProcedures:
				objectType = NodeStoredProcedure
			}
			object := &explorerNode{label: label + ".Example", data: nodeData{
				Type: objectType, DBName: "appdb", Schema: label, Name: "Example",
			}}
			a.explorer.SetChildren(folder, []*explorerNode{fixed, object})
			group := folder.Children[1]
			pane.showRows(groupedFolderColumns, [][]string{{label, ""}, {label, "1"}},
				[]nodeData{fixed.data, group.data})
			for _, desc := range []bool{false, true} {
				pane.grid.SetSort(controls.GridSort{Column: "Objects", Descending: desc})
				for row := range len(pane.rowObjs) {
					data, ok := pane.rowObject(row)
					if !ok {
						t.Fatal("displayed row lost its source identity")
					}
					want := fixed
					if data.Type == NodeSchemaGroup {
						want = group
					}
					if !a.enterDetailRow(pane, row) || a.explorer.Selected() != want {
						t.Fatalf("Enter on type %v selected %v, want %v", data.Type, a.explorer.Selected(), want)
					}
					doubleClickRow(pane, row)
					if a.explorer.Selected() != want {
						t.Fatalf("double-click on type %v selected the same-named sibling", data.Type)
					}
				}
			}
		})
	}
}

func TestDetailsDoubleClickWaitsForTheFoldersLoad(t *testing.T) {
	a, pane, folder := drillTree(t, drillObjs(), false)
	// Expanded with nothing loaded: its load is in flight, so the drill must
	// wait for it, not start another (which a test App can't run).
	folder.Expanded = true
	doubleClickRow(pane, 2)
	if a.explorer.drill == nil {
		t.Fatal("no drill pending on an unloaded folder")
	}
	a.explorer.SetChildren(folder, drillChildren(drillObjs()))
	if got := a.explorer.Selected(); got == nil || got.data.Name != "Gamma" {
		t.Fatalf("selected %v once the load landed, want the Gamma table", got)
	}
	if a.explorer.drill != nil {
		t.Error("the drill outlived its load")
	}
}

func TestASelectionBeforeTheLoadCancelsTheDrill(t *testing.T) {
	a, pane, folder := drillTree(t, drillObjs(), false)
	folder.Expanded = true
	doubleClickRow(pane, 2)
	root := a.explorer.tree.Roots()[0]
	a.explorer.view.SelectID(root.ID()) // the user moved on
	a.explorer.SetChildren(folder, drillChildren(drillObjs()))
	if got := a.explorer.Selected(); got != root {
		t.Errorf("selected %v, want the server the user picked", got)
	}
}

func TestCollapseCancelsPendingDetailsDrill(t *testing.T) {
	for _, action := range []string{"none", "mouse", "keyboard", "collapse then expand"} {
		t.Run(action, func(t *testing.T) {
			a, pane, folder := drillTree(t, drillObjs(), false)
			oe := a.explorer
			oe.SetBounds(0, 0, 40, 12)
			oe.rebuild()
			oe.tree.Select(folder)
			var deliver func()
			oe.tree.Load = func(n *explorerNode) {
				if n != folder {
					t.Fatal("loaded an unrelated folder")
				}
				deliver = func() { oe.SetChildren(n, drillChildren(drillObjs())) }
			}
			doubleClickRow(pane, 2)
			if deliver == nil || oe.drill == nil || !folder.Expanded {
				t.Fatal("Details activation did not start its lazy navigation")
			}
			switch action {
			case "mouse":
				x, y, ok := oe.SelectionAnchor()
				if !ok || oe.NodeAt(x, y) != folder {
					t.Fatal("folder expander is not the selected pointer target")
				}
				oe.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				oe.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			case "keyboard", "collapse then expand":
				oe.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", 0))
			}
			if action != "none" && folder.Expanded {
				t.Fatal("collapse input did not collapse the folder")
			}
			if action == "collapse then expand" {
				oe.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", 0))
			}
			deliver()
			if action == "none" {
				if oe.Selected() == nil || oe.Selected().data.Name != "Gamma" {
					t.Fatal("uninterrupted navigation did not select its target")
				}
			} else {
				if oe.Selected() != folder {
					t.Error("late load replaced the explicitly collapsed selection")
				}
				if folder.Expanded != (action == "collapse then expand") {
					t.Error("late navigation changed the user's expansion choice")
				}
			}
			if oe.drill != nil || !folder.Loaded || a.panels.Count() != 0 {
				t.Fatal("drill survived, cached children were lost, or an unwanted viewer opened")
			}
		})
	}
}

func TestDetailsDoubleClickOpensTheChildsSchemaGroup(t *testing.T) {
	a, pane, folder := drillTree(t, drillObjs(), false)
	a.groupBySchema = true
	a.explorer.SetChildren(folder, drillChildren(drillObjs()))
	doubleClickRow(pane, 1)
	got := a.explorer.Selected()
	if got == nil || got.data.Name != "Beta" {
		t.Fatalf("selected %v, want the Beta table", got)
	}
	if g := got.Parent; g.data.Type != NodeSchemaGroup || !g.Expanded {
		t.Errorf("the table's parent is %v (expanded %v), want its expanded schema group", g.label, g.Expanded)
	}
}

func TestADetailsRowStandingForNoChildShowsItsValue(t *testing.T) {
	a, pane, _ := drillTree(t, drillObjs(), true)
	pane.showRows([]string{"Property", "Value"}, [][]string{{"Name", "Tables"}}, nil)
	before := a.explorer.Selected()
	doubleClickRow(pane, 0)
	if a.explorer.Selected() != before {
		t.Error("a Property/Value row moved the tree selection")
	}
	if !pane.grid.OverlayActive() {
		t.Error("a Property/Value row's double-click did not show its value")
	}
}

// The server's and a database's views are Property/Value records whose leading
// rows are the node's folders: those navigate (matching a label the tree
// decorated with a state), the properties under them don't.
func TestARecordsFolderRowNavigatesAndItsPropertiesDont(t *testing.T) {
	a := newTestApp()
	addTestConn(a, "srv")
	root := a.explorer.tree.Roots()[0]
	agent := &explorerNode{label: agentRootLabel + " (Stopped)", data: nodeData{Type: NodeAgentJobs}}
	security := &explorerNode{label: "Security", data: nodeData{Type: NodeSecurity}}
	a.explorer.SetChildren(root, []*explorerNode{security, agent})
	pane := a.newDetailBrowser()
	pane.SetBounds(0, 0, 80, 20)
	pane.currentNode = root
	pane.showRows([]string{"Property", "Value"}, [][]string{
		{"Security", detailFolderValue},
		{agentRootLabel, detailFolderValue},
		{"Security", "a property that happens to share a folder's name"},
	}, nil)

	doubleClickRow(pane, 1)
	if got := a.explorer.Selected(); got != agent {
		t.Fatalf("selected %v, want the (Stopped) Agent node", got)
	}
	a.explorer.view.SelectID(root.ID())
	doubleClickRow(pane, 2)
	if got := a.explorer.Selected(); got != root {
		t.Errorf("a property row navigated to %v", got)
	}
}

func TestChildFolderRowsListsFoldersNotNotes(t *testing.T) {
	server := childFolderRows(t.Context(), nil, &explorerNode{data: nodeData{Type: NodeServer}})
	if len(server) == 0 || server[0][0] != "Databases" || server[0][1] != detailFolderValue {
		t.Errorf("server folders = %v, want Databases first, as folder rows", server)
	}
	offline := &explorerNode{data: nodeData{Type: NodeDatabase, DBName: "d", IsOffline: true}}
	if rows := childFolderRows(t.Context(), nil, offline); len(rows) != 0 {
		t.Errorf("an offline database listed %v, want no folders (its note is not one)", rows)
	}
}

func TestDetailsEnterOpensSelectedFolderWithoutChangingSingleClick(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	for name, p := range map[string]theme.Palette{
		"Dark": theme.Default, "Light": theme.Light, "MC": theme.MC, "Retro": theme.MCRetro, "Classic": theme.Classic, "Norton": theme.Norton,
	} {
		t.Run(name, func(t *testing.T) {
			theme.SetPalette(p)
			st := newSelectionTree(t)
			a := st.a
			a.detailBrowser = a.newDetailBrowser()
			pane := a.detailBrowser
			pane.SetBounds(0, 0, 80, 20)
			pane.cache[st.security] = &detailResult{
				cols: []string{"Property", "Value"},
				rows: [][]string{{"Name", "Security"}, {"Logins", detailFolderValue}},
			}
			pane.cache[st.logins] = &detailResult{cols: []string{"Name"}, rows: [][]string{{"Alice"}}}
			a.explorer.tree.Select(st.security)
			pane.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
			pane.HandleMouse(tcell.NewEventMouse(1, 4, tcell.Button1, tcell.ModNone))
			pane.HandleMouse(tcell.NewEventMouse(1, 4, tcell.ButtonNone, tcell.ModNone))
			if a.explorer.Selected() != st.security || pane.grid.OnActivateCell != nil {
				t.Fatal("single click navigated or Details became editable")
			}
			if !pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone)) {
				t.Fatal("folder Enter was not handled")
			}
			if a.explorer.Selected() != st.logins || pane.currentNode != st.logins || pane.grid.OverlayActive() {
				t.Fatal("Enter did not synchronize the folder's tree and Details view")
			}
		})
	}
}

func TestDetailsEnterWaitsForChildLoad(t *testing.T) {
	a, pane, folder := drillTree(t, drillObjs(), false)
	folder.Expanded = true
	pane.grid.SetSelectedCell(2, 0)
	pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if a.explorer.drill == nil {
		t.Fatal("Enter did not wait for the unloaded child list")
	}
	a.explorer.SetChildren(folder, drillChildren(drillObjs()))
	if got := a.explorer.Selected(); got == nil || got.data.Name != "Gamma" {
		t.Fatalf("selected %v after the load, want Gamma", got)
	}
}

func TestDetailsEnterLeavesPropertiesAndOverlaysAlone(t *testing.T) {
	a, pane, _ := drillTree(t, drillObjs(), true)
	before := a.explorer.Selected()
	pane.showRows([]string{"Property", "Value"}, [][]string{{"Name", "Tables"}}, nil)
	if pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone)) ||
		a.explorer.Selected() != before || pane.grid.OverlayActive() {
		t.Fatal("property Enter navigated or opened Show Value")
	}
	pane.showRows([]string{"Name"}, [][]string{{"pane label Alpha"}}, drillObjs()[:1])
	for _, mods := range []tcell.ModMask{tcell.ModCtrl, tcell.ModShift, tcell.ModAlt} {
		pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", mods))
		if a.explorer.Selected() != before {
			t.Fatal("modified Enter navigated")
		}
	}
	pane.grid.ShowValue()
	pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if a.explorer.Selected() != before {
		t.Fatal("overlay Enter fell through to folder navigation")
	}
	pane.grid.SetData([]string{"Name"}, nil)
	pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if a.explorer.Selected() != before {
		t.Fatal("empty-grid Enter navigated")
	}
}

func TestDetailsEnterRejectsUninstalledOrNonliveRows(t *testing.T) {
	for _, state := range []string{"error", "panic", "refresh", "disconnected", "closed", "leaf", "foreign"} {
		t.Run(state, func(t *testing.T) {
			a, pane, folder := drillTree(t, drillObjs(), false)
			folder.Expanded = true
			switch state {
			case "error":
				pane.applyResult(&detailResult{err: errors.New("failure")})
			case "panic":
				latestAt(&pane.run.latest, 7)
				pane.run.pending[folder] = 7
				pane.panicRepair(folder, 7)()
			case "refresh":
				pane.showRows([]string{"Property", "Value"}, [][]string{{"Name", "Tables"}}, nil)
				pane.clearRows()
			case "disconnected":
				resolveConn(folder).Close()
				pane.ShowNodeDetails(a, folder)
			case "closed":
				resolveConn(folder).Close()
			case "leaf":
				folder.data.Type = NodeLogin
			case "foreign":
				other := *folder
				pane.currentNode = &other
			}
			pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
			if a.explorer.drill != nil || pane.grid.OverlayActive() {
				t.Fatal("ineligible row queued child navigation or opened a popup")
			}
		})
	}
}

func TestDetailsDoubleClickRejectsUninstalledOrNonliveRows(t *testing.T) {
	for _, state := range []string{"refresh", "closed", "leaf", "foreign", "retired"} {
		t.Run(state, func(t *testing.T) {
			a, pane, folder := drillTree(t, drillObjs(), false)
			folder.Expanded = true
			switch state {
			case "refresh":
				pane.resetForNewNode()
			case "closed":
				resolveConn(folder).Close()
			case "leaf":
				folder.data.Type = NodeLogin
			case "foreign":
				other := *folder
				pane.currentNode = &other
			case "retired":
				a.explorer.tree.DropChildren(folder.Parent)
			}
			before := a.explorer.Selected()
			doubleClickRow(pane, 0)
			if a.explorer.drill != nil || a.explorer.Selected() != before {
				t.Fatal("ineligible double-click queued navigation or changed the tree selection")
			}
		})
	}
}

func TestDetailsLeafDoubleClickShowsValueInsteadOfDrilling(t *testing.T) {
	a, pane, node := drillTree(t, nil, true)
	node.data.Type = NodeQueryStoreReport
	pane.showRows([]string{"Query ID", "Query"}, [][]string{{"7", "SELECT 1"}}, nil)
	calls := 0
	pane.grid.OnShowValue = func(col int, column, value string) bool {
		calls++
		if col != 1 || column != "Query" || value != "SELECT 1" {
			t.Fatalf("Show Value received (%d,%q,%q)", col, column, value)
		}
		return true
	}
	pane.grid.SetSelectedCell(0, 1)
	before := a.explorer.Selected()
	pane.grid.OnRowDoubleClick(0)
	if calls != 1 || a.explorer.drill != nil || a.explorer.Selected() != before {
		t.Fatal("a leaf report row swallowed Show Value or tried child navigation")
	}
}

func TestDetailsParentFocusWithholdsObjectAndClipboardTargets(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	p := theme.Default
	p.GridShowParentRow = true
	theme.SetPalette(p)
	st := newSelectionTree(t)
	a := st.a
	pane := a.newDetailBrowser()
	pane.SetBounds(0, 0, 80, 20)
	pane.SetActive(true)
	pane.currentNode = st.logins
	pane.showRows([]string{"Name"}, [][]string{{"Alice"}}, []nodeData{st.alice.data})
	pane.grid.SetSelectedCell(0, 0)
	if len(pane.selectedRowObjects()) != 1 || pane.FocusedClipboardTarget() != nil {
		t.Fatal("the data row lost its object target or exposed a cursor-only clipboard target")
	}
	pane.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModNone))
	if len(pane.selectedRowObjects()) != 0 || len(a.detailMenuItems(pane)) != 0 ||
		pane.FocusedClipboardTarget() != nil || pane.grid.SelectedCellsText() != "" {
		t.Fatal("parent focus still exposes the remembered row to object or clipboard actions")
	}
	pane.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	if got := pane.selectedRowObjects(); len(got) != 1 || got[0].key() != st.alice.data.key() ||
		pane.FocusedClipboardTarget() != nil || pane.grid.SelectedCellsText() != "Alice" {
		t.Fatal("Down did not restore the first data row while preserving cursor-only clipboard policy")
	}
}

func parentRouterTree(t *testing.T) *selectionTree {
	t.Helper()
	st := newSelectionTree(t)
	// Exercise a plain leaf; Login now owns a tabbed Details pane.
	st.alice.data.Type = NodeCredential
	a := st.a
	a.setScreen(tuikittest.NewScreen(100, 30))
	a.menuBar = controls.NewMenuBar()
	a.toolbar = controls.NewToolbar()
	a.menuBar.SetToolbar(a.toolbar)
	a.explorerSplit = newVerticalSplitter()
	a.explorerSplit.SetBounds(0, 1, 100, 28)
	a.detailBrowser = a.newDetailBrowser()
	pane := a.detailBrowser
	for _, n := range []*explorerNode{st.root, st.security, st.logins, st.alice} {
		pane.cache[n] = &detailResult{cols: []string{"Property", "Value"}, rows: [][]string{{"Name", n.label}}}
	}
	a.panels.AddPanel(pane)
	r := a.explorerSplit.SecondRect()
	a.panels.SetBounds(r.X, r.Y, r.W, r.H)
	a.explorer.tree.Select(st.alice)
	return st
}

func TestDetailsParentPairIsInterruptedByActiveTabClick(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro)
	st := parentRouterTree(t)
	a := st.a
	a.focusPanels()
	b := a.detailBrowser.grid.Bounds()
	at := time.Unix(1700000000, 0)
	click := func(x, y int) {
		ev := tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone)
		ev.SetEventTime(at)
		a.handleMouse(ev)
		a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
		at = at.Add(time.Millisecond)
	}
	click(b.X+1, b.Y+1)
	click(b.X+2, a.explorerSplit.SecondRect().Y)
	click(b.X+1, b.Y+1)
	if a.explorer.Selected() != st.alice {
		t.Fatal("active-tab interruption completed the old parent pair")
	}
	click(b.X+1, b.Y+1)
	if a.explorer.Selected() != st.logins {
		t.Fatal("consecutive fresh parent clicks did not navigate")
	}
}

func TestDetailsInertParentClickPreservesExplorerFocus(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro)
	st := parentRouterTree(t)
	a := st.a
	a.explorer.tree.Select(st.root)
	a.focusExplorer()
	pane := a.detailBrowser
	b := pane.grid.Bounds()
	pane.Draw(a.screen)
	_, before, _ := a.screen.Get(b.X+1, b.Y-1)
	status, run := a.statusText, pane.run.node
	a.testClickAt(b.X+1, b.Y+1)
	pane.Draw(a.screen)
	_, after, _ := a.screen.Get(b.X+1, b.Y-1)
	if a.panels.Focused() || pane.grid.Focused() || before != after ||
		a.explorer.Selected() != st.root || pane.currentNode != st.root ||
		a.statusText != status || pane.run.node != run {
		t.Fatal("inert root click changed focus, title, selection, status or fetch")
	}
}

func TestDetailsResortKeepsEnterOnParent(t *testing.T) {
	for _, move := range []bool{false, true} {
		t.Run(fmt.Sprint(move), func(t *testing.T) {
			saved := *theme.Active()
			t.Cleanup(func() { theme.SetPalette(saved) })
			theme.SetPalette(theme.MCRetro)
			st := parentRouterTree(t)
			a, pane := st.a, st.a.detailBrowser
			a.explorer.tree.Select(st.logins)
			rows := [][]string{{"Alice", "1"}, {"Bob", "2"}, {"Carol", "3"}}
			objs := []nodeData{st.alice.data, st.bob.data, st.carol.data}
			pane.showRows([]string{"Name", "Rank"}, rows, objs)
			pane.grid.SetSort(controls.GridSort{Column: "Rank"})
			pane.grid.SetSelectedCell(0, 1)
			pane.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModNone))
			if move {
				rows[0][1] = "4"
			}
			pane.grid.SetSort(pane.grid.Sort())
			if pane.grid.SelectedRow() != -1 {
				t.Error("backfill resort dropped parent focus")
			}
			pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
			if a.explorer.Selected() != st.security || pane.currentNode != st.security || a.explorer.drill != nil {
				t.Fatal("Enter after resort opened a child instead of its parent")
			}
		})
	}
}

func TestDetailsParentPairIsInterruptedBySecondaryPressOutside(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro)
	st := parentRouterTree(t)
	a := st.a
	a.focusPanels()
	b := a.detailBrowser.grid.Bounds()
	at := time.Unix(1700000000, 0)
	click := func(x, y int, button tcell.ButtonMask) {
		ev := tcell.NewEventMouse(x, y, button, tcell.ModNone)
		ev.SetEventTime(at)
		a.handleMouse(ev)
		a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
		at = at.Add(time.Millisecond)
	}
	click(b.X+1, b.Y+1, tcell.Button1)
	click(99, 29, tcell.Button2)
	click(b.X+1, b.Y+1, tcell.Button1)
	if a.explorer.Selected() != st.alice {
		t.Fatal("outside secondary press completed the old parent pair")
	}
	click(b.X+1, b.Y+1, tcell.Button1)
	if a.explorer.Selected() != st.logins {
		t.Fatal("fresh primary pair failed after secondary interruption")
	}
}

func TestDetailsParentRowSelectsParentAndStopsAtServer(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	for name, p := range map[string]theme.Palette{
		"Dark": theme.Default, "Light": theme.Light, "MC": theme.MC, "Retro": theme.MCRetro, "Classic": theme.Classic, "Norton": theme.Norton,
	} {
		t.Run(name, func(t *testing.T) {
			theme.SetPalette(p)
			st := newSelectionTree(t)
			st.alice.data.Type = NodeCredential
			a := st.a
			a.detailBrowser = a.newDetailBrowser()
			pane := a.detailBrowser
			pane.SetBounds(0, 0, 80, 20)
			for _, n := range []*explorerNode{st.alice, st.logins, st.security, st.root} {
				pane.cache[n] = &detailResult{
					cols: []string{"Property", "Value"},
					rows: [][]string{{"Name", n.label}},
				}
			}
			pane.cache[st.logins].cols = []string{"Name"}
			pane.cache[st.logins].rows = [][]string{{"Alice"}}
			a.explorer.tree.Select(st.alice)
			click := func(button tcell.ButtonMask) {
				pane.HandleMouse(tcell.NewEventMouse(1, 2, button, tcell.ModNone))
			}
			doubleClick := func() {
				for range 2 {
					click(tcell.Button1)
					click(tcell.ButtonNone)
				}
			}
			click(tcell.Button1)
			click(tcell.Button1)
			click(tcell.ButtonNone)
			if a.explorer.Selected() != st.alice || pane.currentNode != st.alice {
				t.Fatal("single or held first click navigated")
			}
			click(tcell.Button1)
			click(tcell.Button1)
			click(tcell.ButtonNone)
			want := st.alice
			if name == "Retro" || name == "Norton" {
				want = st.logins
			}
			if a.explorer.Selected() != want || pane.currentNode != want {
				t.Fatalf("tree/details = %v/%v, want %v", a.explorer.Selected(), pane.currentNode, want)
			}
			if name != "Retro" && name != "Norton" {
				return
			}
			// This is now a one-column view; the next double-click goes up once.
			doubleClick()
			if a.explorer.Selected() != st.security || pane.currentNode != st.security {
				t.Fatal("single-column view did not navigate to its parent")
			}
			doubleClick()
			beforeStatus, beforeRun := a.statusText, pane.run.node
			doubleClick()
			if a.explorer.Selected() != st.root || pane.currentNode != st.root ||
				a.statusText != beforeStatus || pane.run.node != beforeRun {
				t.Fatal("server-root click changed selection, details, status or fetch")
			}
			if len(pane.base.rows) != 1 || pane.grid.Row(0)[0] != "Name" {
				t.Fatal("navigation row entered the data source")
			}
		})
	}
}

func TestDetailsParentRowRejectsClosedAndRetiredNodes(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro)
	st := newSelectionTree(t)
	a := st.a
	pane := a.newDetailBrowser()
	pane.SetBounds(0, 0, 80, 20)
	pane.currentNode = st.alice
	pane.showRows([]string{"Property", "Value"}, [][]string{{"Name", "Alice"}}, nil)
	if a.detailParent(pane) != st.logins {
		t.Fatal("live child has no parent action")
	}
	st.sc.Close()
	before, status := a.explorer.Selected(), a.statusText
	for range 2 {
		pane.HandleMouse(tcell.NewEventMouse(1, 2, tcell.Button1, tcell.ModNone))
		pane.HandleMouse(tcell.NewEventMouse(1, 2, tcell.ButtonNone, tcell.ModNone))
	}
	if a.explorer.Selected() != before || a.statusText != status || pane.currentNode != st.alice {
		t.Fatal("closed connection navigated")
	}
	other := newSelectionTree(t)
	pane.currentNode = other.alice
	if a.detailParent(pane) != nil {
		t.Fatal("foreign tree node with colliding IDs accepted")
	}
	other.a.explorer.tree.DropChildren(other.logins)
	if other.a.detailParent(pane) != nil {
		t.Fatal("retired current node accepted")
	}
}

func TestDetailsParentRowLoadsUncachedParentWhilePressHeld(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro)
	a := newTestApp()
	sc, _ := newGConn(t)
	addTestConnOf(a, sc)
	root := a.explorer.Selected()
	root.Expanded = true
	security := &explorerNode{label: "Security", data: nodeData{Type: NodeSecurity, conn: sc}}
	logins := &explorerNode{label: "Logins", data: nodeData{Type: NodeLogins, conn: sc}}
	a.explorer.SetChildren(root, []*explorerNode{security})
	security.Expanded = true
	a.explorer.SetChildren(security, []*explorerNode{logins})
	a.detailBrowser = a.newDetailBrowser()
	pane := a.detailBrowser
	pane.SetBounds(0, 0, 80, 20)
	pane.cache[logins] = &detailResult{cols: []string{"Name"}, rows: [][]string{{"Alice"}}}
	a.explorer.tree.Select(logins)
	pane.HandleMouse(tcell.NewEventMouse(1, 2, tcell.Button1, tcell.ModNone))
	pane.HandleMouse(tcell.NewEventMouse(1, 2, tcell.ButtonNone, tcell.ModNone))
	if pane.currentNode != logins || a.explorer.Selected() != logins {
		t.Fatal("single click started the parent loader")
	}
	pane.HandleMouse(tcell.NewEventMouse(1, 2, tcell.Button1, tcell.ModNone))
	drainUntil(t, a, func() bool { return pane.cache[security] != nil }, "uncached parent details")
	if pane.currentNode != security || a.explorer.Selected() != security || pane.grid.Row(0)[0] != "Logins" {
		t.Fatal("normal parent loader did not synchronize Details and tree")
	}
	pane.HandleMouse(tcell.NewEventMouse(1, 2, tcell.Button1, tcell.ModNone))
	if a.explorer.Selected() != security {
		t.Fatal("parent load ending while held navigated another level")
	}
	pane.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, tcell.ModNone))
}

func TestDetailsEmptyParentEnterReturnsWithoutUp(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	custom := theme.Default
	custom.GridShowParentRow = true
	for name, p := range map[string]theme.Palette{
		"Dark": theme.Default, "Light": theme.Light, "MC": theme.MC,
		"Retro": theme.MCRetro, "Classic": theme.Classic, "Norton": theme.Norton, "Custom": custom,
	} {
		t.Run(name, func(t *testing.T) {
			theme.SetPalette(p)
			st := newSelectionTree(t)
			a := st.a
			a.detailBrowser = a.newDetailBrowser()
			pane := a.detailBrowser
			pane.SetBounds(0, 0, 80, 20)
			pane.cache[st.logins] = &detailResult{cols: []string{"Name"}}
			pane.cache[st.security] = &detailResult{cols: []string{"Name"}, rows: [][]string{{"Logins"}}}
			a.explorer.tree.Select(st.logins)
			if handled := pane.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone)); handled != p.GridShowParentRow {
				t.Fatal("empty-grid Enter did not follow the parent-row setting")
			}
			want := st.logins
			if p.GridShowParentRow {
				want = st.security
				if pane.grid.SelectedRow() != 0 || pane.grid.Row(0)[0] != "Logins" {
					t.Fatal("populated parent view did not select its first data row")
				}
			}
			if a.explorer.Selected() != want || pane.currentNode != want {
				t.Fatal("empty-grid Enter did not synchronize Details and Explorer")
			}
		})
	}
}

func TestDetailsParentKeyboardFollowsSettingAndStopsAtServer(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	custom := theme.Light
	custom.GridShowParentRow = true
	for name, p := range map[string]theme.Palette{
		"Dark": theme.Default, "Light": theme.Light, "MC": theme.MC,
		"Retro": theme.MCRetro, "Classic": theme.Classic, "Norton": theme.Norton, "Custom": custom,
	} {
		t.Run(name, func(t *testing.T) {
			theme.SetPalette(p)
			st := newSelectionTree(t)
			st.alice.data.Type = NodeCredential
			a := st.a
			a.detailBrowser = a.newDetailBrowser()
			pane := a.detailBrowser
			pane.SetBounds(0, 0, 80, 20)
			for _, n := range []*explorerNode{st.alice, st.logins, st.security, st.root} {
				pane.cache[n] = &detailResult{
					cols: []string{"Name"}, rows: [][]string{{n.label}},
				}
			}
			a.explorer.tree.Select(st.alice)
			key := func(k tcell.Key) bool {
				return pane.HandleKey(tcell.NewEventKey(k, "", tcell.ModNone))
			}
			if key(tcell.KeyUp) != p.GridShowParentRow {
				t.Fatal("keyboard parent gate differs from the rendered-row setting")
			}
			key(tcell.KeyEnter)
			if !p.GridShowParentRow {
				if a.explorer.Selected() != st.alice || pane.currentNode != st.alice {
					t.Fatal("separator mode gained parent navigation")
				}
				return
			}
			if a.explorer.Selected() != st.logins || pane.currentNode != st.logins {
				t.Fatal("keyboard parent did not synchronize Details and Object Explorer")
			}
			for _, want := range []*explorerNode{st.security, st.root} {
				key(tcell.KeyUp)
				key(tcell.KeyEnter)
				if a.explorer.Selected() != want || pane.currentNode != want {
					t.Fatal("keyboard parent navigated to the wrong tree node")
				}
			}
			key(tcell.KeyUp)
			status, run := a.statusText, pane.run.node
			if !key(tcell.KeyEnter) || a.explorer.Selected() != st.root ||
				pane.currentNode != st.root || a.statusText != status || pane.run.node != run {
				t.Fatal("server-root Enter changed selection, status or fetch")
			}
			if pane.grid.SelectedRowCount() != 0 || len(pane.base.rows) != 1 {
				t.Fatal("keyboard parent entered the data selection or row source")
			}
		})
	}
}

func TestEmbeddedDetailsDoubleClickUsesRealFolders(t *testing.T) {
	for _, typ := range []NodeType{NodeColumns, NodeKeys, NodeIndexes, NodeStatistics} {
		for _, loaded := range []bool{false, true} {
			t.Run(nodeDisplayType(nodeData{Type: typ})+map[bool]string{false: "/lazy", true: "/loaded"}[loaded], func(t *testing.T) {
				a, _, tables := drillTree(t, drillObjs()[:1], true)
				a.explorer.tree.Load = func(*explorerNode) {}
				tables.Expanded = true
				owner := tables.Children[0]
				data := owner.data
				data.Type = typ
				folder := &explorerNode{label: "Folder", data: data}
				leafType := map[NodeType]NodeType{
					NodeColumns: NodeColumn, NodeKeys: NodeKey,
					NodeIndexes: NodeIndex, NodeStatistics: NodeStatistic,
				}[typ]
				object := nodeData{Type: leafType, Schema: data.Schema, TableName: data.Name, Name: "Selected"}
				leaf := &explorerNode{label: "Selected", data: object}
				if loaded {
					a.explorer.SetChildren(owner, []*explorerNode{folder})
					a.explorer.SetChildren(folder, []*explorerNode{leaf})
				}
				child := a.newDetailBrowser()
				child.setEmbedded(true)
				child.currentNode = &explorerNode{label: "Folder", Parent: owner, data: data}
				child.showRows([]string{"Name"}, [][]string{{"Selected"}}, []nodeData{object})
				doubleClickRow(child, 0)
				if !loaded {
					if a.explorer.drill == nil || a.explorer.drill.parent != owner {
						t.Fatal("lazy navigation did not wait on the actual Table")
					}
					a.explorer.SetChildren(owner, []*explorerNode{folder})
					if a.explorer.drill == nil || a.explorer.drill.parent != folder {
						t.Fatal("second lazy navigation did not wait on the actual folder")
					}
					a.explorer.SetChildren(folder, []*explorerNode{leaf})
				}
				if a.explorer.Selected() != leaf || leaf.Parent != folder || folder.Parent != owner {
					t.Fatal("embedded double-click did not select the real tree object")
				}
				replacement := &explorerNode{label: "Folder", data: data}
				replacementLeaf := &explorerNode{label: "Selected", data: object}
				a.explorer.SetChildren(owner, []*explorerNode{replacement})
				a.explorer.SetChildren(replacement, []*explorerNode{replacementLeaf})
				doubleClickRow(child, 0)
				if a.explorer.Selected() != replacementLeaf {
					t.Fatal("embedded double-click retained a retired folder after reload")
				}
			})
		}
	}
}
