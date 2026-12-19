package tui

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gdamore/tcell/v3"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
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

func TestReviewSummaryStorageBucketsAndMissingColumns(t *testing.T) {
	responses := tablePaneResponses()
	for i := range responses {
		switch responses[i].match {
		case "SELECT COUNT(*) FROM [appdb].sys.columns":
			responses[i].rows = [][]driver.Value{{int64(0)}}
		case "AS reserved_kb":
			responses[i].rows = [][]driver.Value{{int64(8192), int64(2048), int64(2048), int64(3072), int64(1024), "PRIMARY"}}
		}
	}
	sc, _ := newGConn(t, responses...)
	rows, _ := tableSummaryRows(t.Context(), sc, tablePaneNode(nodeData{conn: sc}))
	for label, want := range map[string]string{
		"Columns": unavailableValue, "Rows (approx.)": "19",
		"Data (MB)": "2 MB", "LOB (MB)": "3 MB", "Index (MB)": "2 MB",
		"Reserved (MB)": "8 MB", "Unused (MB)": "1 MB",
	} {
		if got := tablePaneValue(rows, label); got != want {
			t.Errorf("%s = %q, want %q", label, got, want)
		}
	}
}

func TestReviewWarmOwnerReusesChildResults(t *testing.T) {
	sc, inst := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	owner := tablePaneNode(nodeData{conn: sc})
	show := func(node *explorerNode) {
		browser.ShowNodeDetails(a, node)
		drainUntil(t, a, func() bool {
			return browser.run.Idle() && browser.objectPane.child.run.Idle()
		}, "owner and child")
	}
	show(owner)
	reads := len(inst.Reads("FROM   sys.all_columns c"))
	other := &explorerNode{label: "other", data: nodeData{Type: NodeColumn, Name: "other", conn: sc}}
	browser.ShowNodeDetails(a, other)
	drainUntil(t, a, func() bool { return browser.run.Idle() }, "other object")
	show(owner)
	if got := len(inst.Reads("FROM   sys.all_columns c")); got != reads {
		t.Fatalf("warm revisit reread Columns: %d -> %d", reads, got)
	}
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "refresh")
	if got := len(inst.Reads("FROM   sys.all_columns c")); got != reads+1 {
		t.Fatalf("refresh used stale child result: reads=%d", got)
	}
	browser.Forget([]*explorerNode{owner})
	if browser.currentNode != nil || browser.objectPane != nil {
		t.Fatal("released owner remains a Details target")
	}
	before := inst.QueryCount()
	browser.RefreshCurrent(a)
	if inst.QueryCount() != before {
		t.Fatal("Refresh dispatched a released owner")
	}
}

func TestReviewCompositeRefreshInvalidatesStandaloneAndOwner(t *testing.T) {
	sc, inst := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	addTestConnOf(a, sc)
	root := a.explorer.tree.Roots()[0]
	owner := tablePaneNode(nodeData{conn: sc})
	a.explorer.SetChildren(root, []*explorerNode{owner})
	data := owner.data
	data.Type = NodeColumns
	folder := &explorerNode{label: "Columns", data: data}
	a.explorer.SetChildren(owner, []*explorerNode{folder})
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	defer browser.Close()
	show := func(n *explorerNode) {
		browser.ShowNodeDetails(a, n)
		drainUntil(t, a, func() bool {
			return browser.run.Idle() && (browser.objectPane == nil || browser.objectPane.child.run.Idle())
		}, "Details")
	}
	show(folder)
	show(owner)
	responses := tablePaneResponses()
	for i := range responses {
		switch responses[i].match {
		case "FROM   sys.all_columns c":
			responses[i].rows = responses[i].rows[:1]
		case "SELECT COUNT(*) FROM [appdb].sys.columns":
			responses[i].rows = [][]driver.Value{{int64(1)}}
		}
	}
	inst.Rescript(responses)
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "composite refresh")
	show(folder)
	if len(browser.base.rows) != 1 {
		t.Fatalf("standalone resurrected %d pre-refresh columns", len(browser.base.rows))
	}
	inst.Rescript(tablePaneResponses())
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return browser.run.Idle() }, "standalone refresh")
	show(owner)
	if got := tablePaneValue(browser.objectPane.properties, "Columns"); got != "2" {
		t.Fatalf("child refresh retained stale owner count %q", got)
	}
}

func TestReviewClippedSummaryAndKeyboardScroll(t *testing.T) {
	for _, typ := range []NodeType{NodeTable, NodeSchema} {
		t.Run(map[NodeType]string{NodeTable: "Table", NodeSchema: "Schema"}[typ], func(t *testing.T) {
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.SetBounds(0, 0, 100, 14)
			browser.SetActive(true)
			node := tablePaneNode(nodeData{})
			node.data.Type = typ
			browser.prepareObjectPane(a, node)
			p := browser.objectPane
			p.setProperties([][]string{
				{"Rows (approx.)", "123,456,789"}, {"Data", "2"}, {"LOB", "3"},
				{"Index", "4"}, {"Reserved", "9"}, {"Unused", "0"},
			})
			b := core.NewBuffer(100, 14)
			browser.Draw(b)
			line := b.Row(p.propsRect.Y)
			if !strings.Contains(line, "123,456,789") {
				t.Fatalf("Form did not display the summary value: %q", line)
			}
			valueX := p.propsRect.X + core.DisplayWidth("Rows (approx.)") + 1
			if text, _, _ := b.Get(valueX, p.propsRect.Y); text != "1" {
				t.Fatal("summary values did not follow the widest label with one space")
			}
			if !p.summary.Focused() || browser.grid.Focused() || p.child.active {
				t.Fatal("summary did not receive exclusive initial focus")
			}
			for range len(p.properties) {
				browser.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
			}
			browser.Draw(b)
			visible := false
			for y := p.propsRect.Y; y < p.propsRect.Bottom(); y++ {
				visible = visible || strings.Contains(b.Row(y), "Unused")
			}
			if !visible {
				t.Fatal("last summary row is unreachable without a mouse")
			}
			if row, ok := p.summary.FocusedRow().(*propsheet.StaticRow); !ok || row.Label() != "Unused" {
				t.Fatal("summary did not use standard Form row navigation")
			}
			browser.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
			if row := p.summary.FocusedRow().(*propsheet.StaticRow); row.Label() != "Reserved" {
				t.Fatal("Shift+Tab did not browse the previous Form row")
			}
			for range len(p.properties) - 2 {
				browser.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
			}
			if browser.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0)) || browser.grid.Focused() {
				t.Fatal("Shift+Tab did not leave the first summary row for the outer focus ring")
			}
		})
	}
}

func TestObjectSummaryDefaultTooltip(t *testing.T) {
	for _, typ := range []NodeType{NodeTable, NodeSchema} {
		t.Run(map[NodeType]string{NodeTable: "Table", NodeSchema: "Schema"}[typ], func(t *testing.T) {
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			a.focus = focusOnPanels
			a.panels.SetBounds(0, 0, 60, 14)
			details := a.panels.AddPanel(browser)
			other := a.panels.AddPanel(NewDetailBrowser("Other"))
			node := tablePaneNode(nodeData{})
			node.data.Type = typ
			browser.prepareObjectPane(a, node)
			p := browser.objectPane
			const end = "LAST_TOKEN"
			p.setProperties([][]string{{"Name", strings.Repeat("long value ", 25) + end}})
			screen := core.NewBuffer(120, 45)
			browser.DrawContent(screen)
			if strings.Contains(strings.Join(screen.Rows(), "\n"), end) {
				t.Fatal("fixture needs a clipped summary value")
			}
			hover := func() {
				browser.HandleMouse(tcell.NewEventMouse(p.propsRect.X+5, p.propsRect.Y, tcell.ButtonNone, 0))
			}
			overlay := func() string {
				screen.Fill('~', tcell.StyleDefault)
				browser.DrawOverlay(screen)
				return strings.Join(screen.Rows(), "\n")
			}
			focused := p.summary.Focused()
			hover()
			if !strings.Contains(overlay(), end) || p.summary.Focused() != focused || browser.OverlayActive() {
				t.Fatal("clipped value did not get a passive default Form tooltip")
			}
			for _, focus := range []appFocus{focusOnPanels, focusOnExplorer} {
				if focus == focusOnPanels {
					a.focusPanels()
				} else {
					a.focusExplorer()
				}
				hover()
				if !strings.Contains(overlay(), end) {
					t.Fatalf("visible unfocused summary lost its tooltip with focus on %v", focus)
				}
				bounds := browser.Bounds()
				a.jumpToPanel(other)
				a.panels.HandleMouse(tcell.NewEventMouse(0, 0, tcell.ButtonNone, 0))
				a.jumpToPanel(details)
				browser.DrawContent(screen)
				if browser.Bounds() != bounds {
					t.Fatal("panel switch changed fixture geometry")
				}
				if strings.Contains(overlay(), end) {
					t.Fatalf("panel return resurrected tooltip with focus on %v", focus)
				}
				hover()
				if !strings.Contains(overlay(), end) {
					t.Fatalf("fresh passive hover stopped working with focus on %v", focus)
				}
			}
			lower := p.split.SecondRect()
			browser.HandleMouse(tcell.NewEventMouse(lower.X, lower.Y, tcell.Button1, 0))
			if strings.Contains(overlay(), end) {
				t.Fatal("neighboring press left the summary preview visible")
			}
			browser.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
			hover()
			p.setProperties([][]string{{"Name", "replacement"}})
			if strings.Contains(overlay(), end) {
				t.Fatal("accepted replacement retained the old summary tooltip")
			}
			p.setProperties([][]string{{"Name", strings.Repeat("long value ", 20) + end}})
			browser.SetBounds(0, 0, 100, 40)
			screen.Clear()
			browser.DrawContent(screen)
			if !strings.Contains(strings.Join(screen.Rows(), "\n"), end) {
				t.Fatal("fixture needs the wrapped value fully visible after resize")
			}
			hover()
			if strings.Contains(overlay(), end) {
				t.Fatal("fully visible wrapped value showed a tooltip after resize")
			}
		})
	}
}

func TestObjectSummaryReplacementRetiresHeldScrollbar(t *testing.T) {
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 14)
	browser.SetActive(true)
	node := tablePaneNode(nodeData{})
	browser.currentNode = node
	browser.prepareObjectPane(a, node)
	data := node.data
	data.Type = NodeColumns
	browser.showRows([]string{"Name"}, [][]string{{"Columns"}}, []nodeData{data})
	p := browser.objectPane
	rows := [][]string{{"First", "one"}, {"Second", "two"}, {"Third", "three"},
		{"Fourth", "four"}, {"Fifth", "five"}, {"Last", "six"}}
	p.setProperties(rows)
	screen := core.NewBuffer(100, 14)
	browser.Draw(screen)
	r := p.propsRect
	if r.H >= len(rows) {
		t.Fatal("fixture needs a summary scrollbar")
	}
	browser.HandleMouse(tcell.NewEventMouse(r.Right()-1, r.Y, tcell.Button1, 0))
	old := p.summary
	p.setProperties([][]string{{"Status", "Not connected"}, nil, {"malformed"}})
	browser.Draw(screen)
	if p.summary == old || len(p.summary.Rows()) != 1 || !p.summary.Focused() {
		t.Fatal("replacement did not install a fresh focused Form with valid rows")
	}
	lower := p.child.Bounds()
	browser.HandleMouse(tcell.NewEventMouse(lower.X, lower.Y+1, tcell.Button1, 0))
	if !p.summary.Focused() {
		t.Fatal("replacement transferred the held summary press to the child")
	}
	browser.HandleMouse(tcell.NewEventMouse(lower.X, lower.Y+1, tcell.ButtonNone, 0))
	browser.HandleMouse(tcell.NewEventMouse(lower.X, lower.Y+1, tcell.Button1, 0))
	browser.HandleMouse(tcell.NewEventMouse(lower.X, lower.Y+1, tcell.ButtonNone, 0))
	if p.summary.Focused() || !p.child.active {
		t.Fatal("fresh child press was lost after summary replacement")
	}
	p.setProperties(nil)
	browser.Draw(screen)
	if p.summary.Focused() || !p.child.active {
		t.Fatal("empty summary retained an invisible focus stop")
	}
	p.setProperties(rows)
	browser.Draw(screen)
	if !strings.Contains(screen.Row(r.Y), "First") {
		t.Fatal("reinstalled summary retained its previous scroll position")
	}
}

func TestObjectSummaryBlurRetiresCaptureWithoutResettingRows(t *testing.T) {
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 14)
	node := tablePaneNode(nodeData{})
	browser.currentNode = node
	browser.prepareObjectPane(a, node)
	p := browser.objectPane
	var rows [][]string
	for i := range 12 {
		rows = append(rows, []string{fmt.Sprintf("Row %02d", i), "value"})
	}
	p.setProperties(rows)
	browser.SetActive(true)
	screen := core.NewBuffer(100, 14)
	browser.Draw(screen)
	r := p.summary.Bounds()
	browser.HandleMouse(tcell.NewEventMouse(r.Right()-1, r.Bottom()-1, tcell.Button1, 0))
	before := core.NewBuffer(100, 14)
	p.summary.Draw(before)
	if strings.Contains(before.Row(r.Y), "Row 00") {
		t.Fatal("the test did not scroll the summary")
	}
	focused := p.summary.FocusedRow()
	browser.SetActive(false)
	after := core.NewBuffer(100, 14)
	p.summary.Draw(after)
	if p.summary.FocusedRow() != focused || p.summary.Focused() ||
		strings.Join(before.Rows(), "\n") != strings.Join(after.Rows(), "\n") {
		t.Fatal("blur reset row/scroll state")
	}
	browser.SetActive(true)
	browser.Draw(screen)
	browser.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y+1, tcell.Button1, 0))
	if p.summary.FocusedRow() == focused {
		t.Fatal("reactivation refused the first fresh press without the missing old release")
	}
	browser.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	browser.HandleMouse(tcell.NewEventMouse(r.Right()-1, r.Y, tcell.Button1, 0))
	screen.Clear()
	p.summary.Draw(screen)
	if !strings.Contains(screen.Row(r.Y), "Row 00") {
		t.Fatal("reactivation refused a fresh summary press after release")
	}
}

func TestObjectPanePropertiesHasNoSelectorDivider(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	addTestConnOf(a, sc)
	owner := tablePaneNode(nodeData{conn: sc})
	root := a.explorer.tree.Roots()[0]
	root.Expanded = true
	a.explorer.SetChildren(root, []*explorerNode{owner})
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 20)
	browser.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Table details")
	p := browser.objectPane
	r := p.propsRect
	if browser.grid.Bounds().W != 0 || r != p.split.FirstRect() {
		t.Fatalf("Properties still shares its region with a selector: %v", r)
	}
	if len(browser.base.rows) == 0 {
		t.Fatal("fixture has no accepted folders")
	}
	b := core.NewBuffer(100, 20)
	browser.Draw(b)
	bars := string(core.GridVerticalSeparatorRune()) + "│┼┤"
	if !strings.Contains(b.Row(r.Y), "Name") {
		t.Fatal("fixture did not draw populated Properties")
	}
	for y := r.Y; y < r.Bottom(); y++ {
		for x := r.X; x < r.Right()-1; x++ {
			if got, _, _ := b.Get(x, y); strings.ContainsAny(got, bars) {
				t.Errorf("retired selector/divider at (%d,%d): %q:\n%s", x, y, got, b.Row(y))
			}
		}
	}
}

func TestReviewHiddenChildRejectsRowCommands(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 80, 24)
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Columns")
	p := browser.objectPane
	p.focusGroup.Select(objectChild)
	p.focus()
	browser.SetBounds(0, 0, 80, 3)
	childEnters := 0
	p.child.OnRowEnter = func(int) bool { childEnters++; return true }
	for _, ev := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyDown, "", 0),
		tcell.NewEventKey(tcell.KeyEnter, "", 0),
		tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl),
	} {
		browser.HandleKey(ev)
	}
	if childEnters != 0 || p.child.OverlayActive() || p.focusGroup.Selected() == objectChild {
		t.Fatal("hidden child remains keyboard-actionable")
	}
	browser.grid.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	browser.SetBounds(0, 0, 80, 24)
	tabThroughObjectSummary(t, browser)
	if p.focusGroup.Selected() != objectChild {
		t.Fatal("visible child did not rejoin the focus cycle")
	}
}

func TestReviewChildDataRowHeightBoundary(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 80, 24)
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Columns")
	p := browser.objectPane
	enters := 0
	p.child.OnRowEnter = func(int) bool { enters++; return true }
	hidden, visible := false, false
	for _, total := range []int{8, 7, 6, 5, 4, 3, 2, 8, 24} {
		browser.SetBounds(0, 0, 80, total)
		height := p.child.grid.Bounds().H
		p.focusGroup.Select(objectChild)
		p.focus()
		before := enters
		browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
		if got := enters - before; height > 3 {
			visible = true
			if got != 1 || p.focusGroup.Selected() != objectChild {
				t.Fatalf("visible child H=%d did not accept Enter", height)
			}
		} else {
			hidden = true
			if got != 0 || p.focusGroup.Selected() == objectChild {
				t.Fatalf("invisible child H=%d accepted Enter or retained focus", height)
			}
		}
	}
	if !hidden || !visible {
		t.Fatal("fixture did not cross the visible-data-row boundary")
	}
}

func TestReviewQuitStopsQueuedCompositeDispatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, tablePaneResponses()...)
		a := newTestApp()
		browser := a.newDetailBrowser()
		a.detailBrowser = browser
		browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
		synctest.Wait()
		a.quit()
		before := inst.QueryCount()
		a.drainPending()
		browser.RefreshCurrent(a)
		synctest.Wait()
		a.drainPending()
		if inst.QueryCount() != before || !browser.run.Idle() || !browser.objectPane.child.run.Idle() {
			t.Fatal("Details dispatched reads after shutdown")
		}
	})
}

func TestReviewExpiredChildRetriesOnRevisit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, tablePaneResponses()...)
		a := newTestApp()
		browser := a.newDetailBrowser()
		defer browser.Close()
		owner := tablePaneNode(nodeData{conn: sc})
		browser.ShowNodeDetails(a, owner)
		synctest.Wait()
		a.drainPending()
		synctest.Wait()
		a.drainPending()
		child := browser.objectPane.child
		folder := child.currentNode
		responses := tablePaneResponses()
		for i := range responses {
			if responses[i].match == "FROM   sys.all_columns c" {
				responses[i].err = context.DeadlineExceeded
			}
		}
		inst.Rescript(responses)
		child.RefreshCurrent(a)
		synctest.Wait()
		a.drainPending()
		if child.cache[folder] != nil {
			t.Fatal("local deadline became a warm child cache hit")
		}
		inst.Rescript(tablePaneResponses())
		child.ShowNodeDetails(a, folder)
		synctest.Wait()
		a.drainPending()
		if len(child.base.rows) != 2 || child.grid.Status() == "Loading..." {
			t.Fatal("explicit revisit did not recover Columns")
		}
	})
}

func TestReviewTransientSummaryRetriesOnReselect(t *testing.T) {
	sc, inst := newGConnFabric(t, true, tablePaneResponses()...)
	inst.OnFunc(func(q gosmotest.Query) bool {
		return strings.HasPrefix(q.Text, "EXEC sys.sp_get_table_health_metrics")
	}, func(q gosmotest.Query) gosmotest.Result {
		if len(inst.Reads("EXEC sys.sp_get_table_health_metrics")) <= 2 {
			return gosmotest.Result{Err: driver.ErrBadConn, DropConn: true}
		}
		return gResponder(fakeResponse{cols: 1, colNames: []string{"PhysicalRowCount"},
			rows: [][]driver.Value{{int64(365)}}})(q)
	})
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	owner := tablePaneNode(nodeData{conn: sc})
	browser.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "failed health read")
	if tablePaneValue(browser.objectPane.properties, "Health status") == "" {
		t.Fatal("test did not exercise health failure")
	}
	browser.ShowNodeDetails(a, nil)
	browser.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "recovered health read")
	if got := tablePaneValue(browser.objectPane.properties, "Physical rows"); got != "365" {
		t.Fatalf("revisit retained transient summary failure: %v", browser.objectPane.properties)
	}
}

func TestReviewJoinedSummaryErrorsRetryEveryTransientRead(t *testing.T) {
	for _, tc := range []struct {
		name        string
		columnError int32
		rowError    int32
		retry       bool
	}{
		{"permanent then transient", 229, 1205, true},
		{"transient then permanent", 1205, 229, true},
		{"permanent only", 229, 229, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				responses := tablePaneResponses()
				for i := range responses {
					switch responses[i].match {
					case "SELECT COUNT(*) FROM [appdb].sys.columns":
						responses[i].err = mssql.Error{Number: tc.columnError, Message: "columns unavailable"}
					case "SELECT SUM(p.rows)":
						responses[i].err = mssql.Error{Number: tc.rowError, Message: "count unavailable"}
					}
				}
				sc, inst := newGConn(t, responses...)
				a := newTestApp()
				browser := a.newDetailBrowser()
				defer browser.Close()
				owner := tablePaneNode(nodeData{conn: sc})
				show := func(node *explorerNode) {
					browser.ShowNodeDetails(a, node)
					drainUntil(t, a, func() bool {
						return browser.run.Idle() && browser.objectPane.child.run.Idle()
					}, "summary and Columns")
				}
				show(owner)
				if got := tablePaneValue(browser.objectPane.properties, "Rows (approx.)"); got != unavailableValue {
					t.Fatalf("test did not fail the row count: %q", got)
				}
				if (browser.cache[owner] == nil) != tc.retry {
					t.Errorf("transient=%v, summary cached=%v", tc.retry, browser.cache[owner] != nil)
				}
				before := len(inst.Reads("SELECT SUM(p.rows)"))
				inst.Rescript(tablePaneResponses())
				browser.ShowNodeDetails(a, nil)
				show(owner)
				if after := len(inst.Reads("SELECT SUM(p.rows)")); (after > before) != tc.retry {
					t.Fatalf("revisit retry=%v, row-count reads %d -> %d", tc.retry, before, after)
				}
				if tc.retry && tablePaneValue(browser.objectPane.properties, "Rows (approx.)") != "19" {
					t.Fatal("revisit retained a transient summary failure")
				}
			})
		})
	}
}

func TestReviewRefreshCancelsOnlyPaneOwnedDrill(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	addTestConnOf(a, sc)
	a.explorer.tree.Load = func(*explorerNode) {}
	owner := tablePaneNode(nodeData{conn: sc})
	a.explorer.SetChildren(a.explorer.tree.Roots()[0], []*explorerNode{owner})
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	defer browser.Close()
	browser.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Columns")
	child := browser.objectPane.child
	if !a.enterDetailRow(child, 0) || a.explorer.drill == nil {
		t.Fatal("embedded drill did not start")
	}
	browser.RefreshCurrent(a)
	if a.explorer.drill != nil {
		t.Fatal("F5 left the old drill pending during the row-mapping gap")
	}
	drainUntil(t, a, func() bool { return browser.run.Idle() && child.run.Idle() }, "refresh")
	unrelated := &explorerNode{data: nodeData{Type: NodeTables, conn: sc}}
	a.explorer.DrillInto(unrelated, func(*explorerNode) bool { return false })
	hint := a.explorer.drill
	browser.RefreshCurrent(a)
	if a.explorer.drill != hint {
		t.Fatal("composite refresh canceled an unrelated Explorer drill")
	}
}

func TestReviewEmbeddedFilterUsesLiveConnectionFolder(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	peer, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	addTestConnOf(a, sc)
	owner := tablePaneNode(nodeData{conn: sc})
	a.explorer.SetChildren(a.explorer.tree.Roots()[0], []*explorerNode{owner})
	data := owner.data
	data.Type = NodeTriggers
	folder := &explorerNode{label: "Triggers", data: data}
	a.explorer.SetChildren(owner, []*explorerNode{folder})
	live := nameFilter("Audit")
	folder.data.Filter = live
	a.rememberFilter(peer, data, nameFilter("Validate"))
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 35)
	browser.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Columns")
	selectTablePaneFolder(browser, slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == NodeTriggers }))
	drainUntil(t, a, func() bool { return browser.objectPane.child.run.Idle() }, "Triggers")
	if browser.objectPane.child.currentNode.data.Filter != live {
		t.Fatal("embedded filter came from another connection's remembered preference")
	}
	folder.data.Filter = nil
	browser.objectPane.child.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return browser.objectPane.child.run.Idle() }, "unfiltered Triggers")
	if browser.objectPane.child.currentNode.data.Filter != nil {
		t.Fatal("live nil filter was replaced by a remembered preference")
	}
}

func TestReviewFreshEmbeddedRowDrillsThroughFreshTree(t *testing.T) {
	sc, inst := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	addTestConnOf(a, sc)
	root := a.explorer.tree.Roots()[0]
	root.Expanded = true
	owner := tablePaneNode(nodeData{conn: sc})
	a.explorer.SetChildren(root, []*explorerNode{owner})
	data := owner.data
	data.Type = NodeColumns
	folder := &explorerNode{label: "Columns", data: data}
	a.explorer.SetChildren(owner, []*explorerNode{folder})
	a.explorer.SetChildren(folder, []*explorerNode{{label: "Old", data: nodeData{
		Type: NodeColumn, DBName: idxDatabase, Schema: idxSchema, TableName: idxTable, Name: "Old",
	}}})
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	defer browser.Close()
	browser.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "initial Columns")
	responses := tablePaneResponses()
	for i := range responses {
		if responses[i].match == "FROM   sys.all_columns c" {
			replacement := ftTableColumnsResp(ftCol{"FreshQty", "int", true})
			replacement.db = idxDatabase
			responses[i] = replacement
		}
	}
	inst.Rescript(responses)
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "fresh embedded Columns")
	child := browser.objectPane.child
	if child.grid.Row(0)[0] != "FreshQty" {
		t.Fatal("test did not load fresh embedded data")
	}
	a.enterDetailRow(child, 0)
	drainUntil(t, a, func() bool {
		n := a.explorer.Selected()
		return n != nil && n.data.Name == "FreshQty"
	}, "fresh real column navigation")
	if a.explorer.Selected().Parent != folder {
		t.Fatal("drill replaced the owner or used a different folder")
	}
}

func TestReviewHeldRightButtonDoesNotRetargetChild(t *testing.T) {
	for _, tc := range []struct {
		name  string
		chord tcell.ButtonMask
	}{
		{"motion", 0}, {"down", tcell.WheelDown}, {"up", tcell.WheelUp},
		{"left", tcell.WheelLeft}, {"right", tcell.WheelRight},
		{"primary", tcell.Button1}, {"middle", tcell.Button3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := parentRouterTree(t)
			a := st.a
			screen := a.screen
			a.setScreen(nil)
			sc, _ := newGConn(t, tablePaneResponses()...)
			a.connections = append(a.connections, sc)
			st.root.Expanded = true
			owner := tablePaneNode(nodeData{conn: sc})
			a.explorer.SetChildren(st.root, []*explorerNode{owner})
			a.explorer.tree.Select(owner)
			browser := a.detailBrowser
			drainUntil(t, a, func() bool {
				return browser.objectPane != nil && browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "Table details")
			a.setScreen(screen)
			a.focusPanels()
			p := browser.objectPane
			summary, child := p.propsRect, p.child.grid.Bounds()
			mouse := func(x, y int, buttons tcell.ButtonMask) {
				a.handleEvent(tcell.NewEventMouse(x, y, buttons, 0))
			}
			mouse(summary.X+1, summary.Y, tcell.Button2)
			if tc.chord != 0 {
				mouse(summary.X+1, summary.Y, tcell.Button2|tc.chord)
			}
			mouse(child.X+2, child.Y+2, tcell.Button2)
			if p.focusGroup.Selected() == objectChild || p.child.OverlayActive() {
				t.Fatal("held right-button motion retargeted the child")
			}
			mouse(child.X+2, child.Y+2, tcell.ButtonNone)
			mouse(child.X+2, child.Y+2, tcell.Button2)
			if p.focusGroup.Selected() != objectChild || !p.child.OverlayActive() {
				t.Fatal("fresh right-click stopped opening the child menu")
			}
			mouse(child.X+2, child.Y+2, tcell.ButtonNone)
		})
	}
}

func TestReviewRowReplacementDiscardsHeldGridPress(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 35)
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Columns")
	child := browser.objectPane.child
	r := child.grid.Bounds()
	browser.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.Button1, 0))
	child.postPartialObjects(a, child.run.token, child.base.cols, child.base.rows, child.base.objs)
	a.drainPending()
	browser.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y, tcell.Button1, 0))
	if child.grid.Sort().Column != "" {
		t.Fatal("held motion became a header click after async row replacement")
	}
	browser.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y, tcell.ButtonNone, 0))
	browser.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y, tcell.Button1, 0))
	browser.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y, tcell.ButtonNone, 0))
	if child.grid.Sort().Column != "Name" {
		t.Fatal("fresh header click stopped sorting after release")
	}
}

func selectTablePaneFolder(db *DetailBrowser, row int) {
	for range len(db.objectPane.tabs.Labels) {
		current := db.objectPane.tabs.ActiveIndex()
		if current == row {
			return
		}
		key := tcell.KeyPgDn
		if current > row {
			key = tcell.KeyPgUp
		}
		db.HandleKey(tcell.NewEventKey(key, "", tcell.ModCtrl))
	}
}

func tabThroughObjectSummary(t *testing.T, browser *DetailBrowser) {
	t.Helper()
	p := browser.objectPane
	browser.focusTabEntry(false)
	if p.focusGroup.Selected() != objectSummary {
		t.Fatal("Tab skipped the summary Form")
	}
	for range len(p.summary.Rows()) {
		browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	}
	if p.focusGroup.Selected() != objectChild {
		t.Fatal("Tab did not leave the summary's last row for the child")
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
			summary: func(ctx context.Context, _ *dbconn.ServerConn, _ *explorerNode) ([][]string, error) {
				calls++
				if calls == 1 {
					<-ctx.Done()
					return [][]string{{"Rows", "n/a"}}, ctx.Err()
				}
				return [][]string{{"Rows", "365"}}, nil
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
	want := controls.GridSort{Column: "Name", Descending: true}
	child := show(sc)
	child.grid.SortByColumn(child.grid.ColumnIndex("Name"))
	child.grid.SortByColumn(child.grid.ColumnIndex("Name"))
	if child := show(other); child.grid.Sort() != (controls.GridSort{}) {
		t.Fatal("child sort leaked to another connection")
	} else {
		child.grid.SortByColumn(child.grid.ColumnIndex("Name"))
	}
	if child := show(sc); child.grid.Sort() != want {
		t.Fatal("child sort lost on owner replacement")
	}
	browser.ShowNodeDetails(a, nil)
	if child := show(sc); child.grid.Sort() != want {
		t.Fatal("child sort lost on reselect")
	}
	browser.PurgeConn(sc)
	if child := show(other); child.grid.Sort() != (controls.GridSort{Column: "Name"}) {
		t.Fatal("purging one connection removed another connection's sort")
	}
	if child := show(sc); child.grid.Sort() != (controls.GridSort{}) {
		t.Fatal("purged connection retained child sort")
	}
}

func TestObjectDetailsEnterUsesMainNavigationOnlyForChild(t *testing.T) {
	for _, childFocused := range []bool{false, true} {
		t.Run(map[bool]string{false: "summary", true: "child"}[childFocused], func(t *testing.T) {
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
			want := a.explorer.Selected()
			if childFocused {
				tabThroughObjectSummary(t, browser)
				want = leaf
			}
			handled := browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			if childFocused && !handled || a.explorer.Selected() != want {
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
			if browser.grid.Bounds().W != 0 || browser.grid.ParentRowAt(b.X+1, b.Y+1) {
				t.Fatal("retired selector exposed owner parent chrome")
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
	for i, row := range db.base.rows {
		if p.tabs.Labels[i] != row[0] {
			t.Fatal("native tab did not retain the accepted folder label")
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
	if !strings.Contains(buf.Row(top.Y), "Name") || !strings.Contains(buf.Row(top.Y), "Orders") {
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
	x, y := db.refreshButton().X, db.refreshButton().Y
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	drainUntil(t, a, func() bool { return db.run.Idle() && p.child.run.Idle() }, "refreshed Keys details")
	if p.child.currentNode.data.Type != NodeKeys || p.tabs.ActiveIndex() != keys {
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
			rows, _ := tableSummaryRows(t.Context(), sc, tablePaneNode(nodeData{conn: sc}))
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
		rows, _ := tableSummaryRows(t.Context(), sc, node)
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
			rows, _ := tableSummaryRows(t.Context(), sc, tablePaneNode(nodeData{conn: sc}))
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
	drv        driver.Driver
	conn       driver.Conn
	attempts   int
	failures   int
	err        error
	useErr     error
	scanCancel context.CancelFunc
	scanDone   <-chan struct{}
	scanned    bool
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
		if c.connector.scanCancel != nil {
			return &healthCancelledScanRows{
				Rows: rows, connector: c.connector, values: make([]driver.Value, len(rows.Columns())),
			}, nil
		}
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

// awaitDone reads Err twice, storing Rows' terminal error between those calls.
// Wait for that store while Scan still holds the read lock, before Close races it.
type healthScanContext struct {
	context.Context
	reads atomic.Int32
	done  chan struct{}
}

func (c *healthScanContext) Value(any) any { return nil }

// Schedule child cancellation after the Rows watcher has recorded its error,
// so its alternate closectx select branch cannot win this test's interleaving.
func (c *healthScanContext) AfterFunc(f func()) func() bool {
	stop := make(chan struct{})
	var claimed atomic.Bool
	go func() {
		select {
		case <-c.Done():
			select {
			case <-c.done:
				if !claimed.Swap(true) {
					f()
				}
			case <-stop:
			}
		case <-stop:
		}
	}()
	return func() bool {
		if claimed.Swap(true) {
			return false
		}
		close(stop)
		return true
	}
}

func (c *healthScanContext) Err() error {
	err := c.Context.Err()
	if err != nil && c.reads.Add(1) == 2 {
		close(c.done)
	}
	return err
}

type healthCancelledScanRows struct {
	driver.Rows
	connector *healthCompletionConnector
	values    []driver.Value
}

func (r *healthCancelledScanRows) NextRow() error { return r.Rows.Next(r.values) }

func (r *healthCancelledScanRows) ScanColumn(_ driver.ScanContext, index int, dest any) error {
	*dest.(*any) = r.values[index]
	if index == len(r.values)-1 {
		r.connector.scanned = true
		r.connector.scanCancel()
		<-r.connector.scanDone
	}
	return nil
}

func TestReviewHealthCancellationAfterScanIsNotSuccessful(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		base, _ := newGConnFabric(t, true, fakeResponse{
			match: "EXEC sys.sp_get_table_health_metrics", cols: 1,
			colNames: []string{"PhysicalRowCount"}, rows: [][]driver.Value{{int64(365)}},
		})
		lease, err := base.Server.DB().Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Close()
		parent, cancel := context.WithCancel(t.Context())
		defer cancel()
		ctx := &healthScanContext{Context: parent, done: make(chan struct{})}
		connector := &healthCompletionConnector{
			drv: base.Server.DB().Driver(), scanCancel: cancel, scanDone: ctx.done,
		}
		if err := lease.Raw(func(conn any) error { connector.conn = conn.(driver.Conn); return nil }); err != nil {
			t.Fatal(err)
		}
		pool := sql.OpenDB(connector)
		server, err := gosmo.NewServer(t.Context(), pool)
		if err != nil {
			pool.Close()
			t.Fatal(err)
		}
		defer server.Close()
		sc := &dbconn.ServerConn{Server: server}
		rows, err := readTableHealthRows(ctx, sc, nodeData{Schema: idxSchema, Name: idxTable})
		if !connector.scanned || !errors.Is(err, context.Canceled) || rows != nil {
			t.Fatalf("cancelled scanned metrics presented as success: scanned=%v rows=%v err=%v",
				connector.scanned, rows, err)
		}
	})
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
			rows, _ := tableSummaryRows(t.Context(), sc, node)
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
		rows, _ := tableSummaryRows(t.Context(), sc, tablePaneNode(nodeData{conn: sc}))
		if tablePaneValue(rows, "Size (MB)") != tc.want || tablePaneValue(rows, "File size (bytes)") != "" {
			t.Fatalf("size %v rendered as %v", tc.bytes, rows)
		}
	}
}

func TestFabricHealthDoesNotRunAfterContextCancellation(t *testing.T) {
	sc, inst := newGConnFabric(t, true)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rows, _ := tableSummaryRows(ctx, sc, tablePaneNode(nodeData{conn: sc}))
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
		short  bool
	}{
		{name: "Table"},
		{name: "View", view: true},
		{name: "Fabric View", view: true, fabric: true},
		{name: "short View", view: true, short: true},
		{name: "short Fabric View", view: true, fabric: true, short: true},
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
			if p.tabs == nil || browser.grid.Bounds().W != 0 {
				t.Fatal("Details retained a side selector instead of native lower tabs")
			}
			key := func(k tcell.Key) { a.handleKey(tcell.NewEventKey(k, "", tcell.ModNone)) }
			firstStop := func() {
				t.Helper()
				if a.focus != focusOnPanels || p.child.grid.Focused() ||
					browser.grid.Focused() ||
					(tc.view && !p.definition.Focused()) || (!tc.view && !p.summary.Focused()) {
					t.Fatal("Tab did not focus the first visible Details control")
				}
			}
			for _, hidden := range []bool{false, true} {
				if hidden {
					a.hideExplorer()
				}
				if tc.short {
					browser.SetBounds(0, 0, 100, 6)
				}
				wantChildVisible := !tc.short
				if got := p.childVisible(); got != wantChildVisible {
					t.Fatalf("child visibility = %v, want %v (Explorer hidden=%v)", got, wantChildVisible, hidden)
				}
				if !hidden {
					a.focusExplorer()
					key(tcell.KeyTab)
				}
				firstStop()
				if !tc.view {
					for range len(p.summary.Rows()) - 1 {
						key(tcell.KeyTab)
					}
				}
				if wantChildVisible {
					if !tc.view {
						if !p.summary.Focused() || browser.grid.Focused() || p.child.grid.Focused() {
							t.Fatal("Tab skipped the summary Form")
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
				key(tcell.KeyBacktab)
				if !tc.view {
					if !p.summary.Focused() {
						t.Fatal("Shift+Tab skipped the summary Form")
					}
					for range len(p.summary.Rows()) - 1 {
						key(tcell.KeyBacktab)
					}
				}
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

func TestReviewObjectDetailsTinyFocusTargets(t *testing.T) {
	for _, h := range []int{2, 3, 4} {
		t.Run(string(rune('0'+h)), func(t *testing.T) {
			qualified := "[" + idxSchema + "].[vOrders]"
			columns := typedColumnResp()
			columns.match, columns.arg = "OBJECT_ID(@p1)", qualified
			sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5),
				moduleDefinitionResponse(qualified, "SELECT 1 AS ID;"), columns)
			st := parentRouterTree(t)
			a, screen := st.a, st.a.screen
			a.setScreen(nil)
			a.connections = append(a.connections, sc)
			node := tablePaneNode(nodeData{conn: sc})
			node.data.Type, node.data.Name = NodeView, "vOrders"
			a.explorer.SetChildren(st.root, []*explorerNode{node})
			a.explorer.tree.Select(node)
			browser := a.detailBrowser
			defer browser.Close()
			drainUntil(t, a, func() bool {
				return browser.objectPane != nil && browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "View Details")
			a.setScreen(screen)
			a.hideExplorer()
			p := browser.objectPane
			browser.SetBounds(0, 0, 80, 2*h+1)
			p.split.SetRatio(0.5)
			p.layout(browser.bodyRect())
			wantSourceH := h
			switch h {
			case 3:
				wantSourceH = 1
			case 4:
				wantSourceH = 2
			}
			if browser.grid.Bounds().H != 0 || p.tabs == nil || p.propsRect.H != wantSourceH {
				t.Fatalf("unexpected layout/focus: selector=%+v definition=%+v", browser.grid.Bounds(), p.propsRect)
			}
			p.focusGroup.Select(objectDefinition)
			p.focus()
			a.handleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
			if h >= 3 {
				if !p.child.grid.Focused() {
					t.Fatal("minimum-height visible lower grid was skipped by Backtab")
				}
				a.handleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			if a.explorer.Selected() != node || browser.grid.Focused() || !p.definition.Focused() || !a.explorerHidden() {
				t.Fatal("invisible selector accepted Backtab/Enter or changed Explorer visibility")
			}
			for _, bounds := range []core.Rect{{W: 0, H: 10}, {W: 80, H: 1}, {}} {
				browser.SetBounds(0, 0, bounds.W, bounds.H)
				for _, k := range []tcell.Key{tcell.KeyTab, tcell.KeyBacktab, tcell.KeyEnter, tcell.KeyDown} {
					a.handleKey(tcell.NewEventKey(k, "", 0))
				}
				if browser.grid.Focused() || p.child.grid.Focused() || p.definition.Focused() ||
					a.explorer.Selected() != node || !a.explorerHidden() {
					t.Fatal("zero-visible-stop layout retained actionable focus")
				}
			}
			browser.SetBounds(0, 0, 80, 35)
			p.focus()
			if browser.grid.Focused() || !p.definition.Focused() {
				t.Fatal("restored full-width definition did not regain focus")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
			if !p.child.grid.Focused() || a.explorer.Selected() != node {
				t.Fatal("restored lower table did not regain focus")
			}
		})
	}
}

func TestTableDetailsKeyboardFocusAndSmallLayouts(t *testing.T) {
	sc, _ := newGConn(t, tablePaneResponses()...)
	a := newTestApp()
	db := a.newDetailBrowser()
	defer db.Close()
	db.SetBounds(0, 0, 100, 35)
	db.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool { return db.objectPane != nil && db.run.Idle() && db.objectPane.child.run.Idle() }, "initial Table details")
	db.SetActive(true)
	tabThroughObjectSummary(t, db)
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
	browser.SetBounds(0, 0, 100, 35)
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "Table details")
	child := browser.objectPane.child
	child.grid.SetSelectedRow(1)
	tabThroughObjectSummary(t, browser)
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
			summary: func(context.Context, *dbconn.ServerConn, *explorerNode) ([][]string, error) {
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
		if len(browser.base.rows) != 0 || len(browser.rowObjs) != 0 || browser.reload != nil ||
			browser.objectPane.child.currentNode != nil || !browser.objectPane.child.run.Idle() {
			t.Fatal("summary panic retained actionable partial state")
		}
		if tablePaneValue(browser.objectPane.properties, "Status") != errDetailFetchPanicked.Error() {
			t.Fatal("summary panic retained stale owner properties")
		}
		browser.grid.SortByColumn(0)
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
	if child.reload != nil || len(child.rowObjs) != 0 {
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
	browser.SetBounds(0, 0, 100, 35)
	browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "Table details")
	columns := slices.IndexFunc(browser.rowObjs, func(object nodeData) bool { return object.Type == NodeColumns })
	if columns < 0 {
		t.Fatal("Columns folder is missing")
	}
	selectTablePaneFolder(browser, columns)
	child := browser.objectPane.child
	child.grid.SortByColumn(child.grid.ColumnIndex("Name"))
	child.grid.SortByColumn(child.grid.ColumnIndex("Name"))
	child.grid.SetSelectedRow(1)
	want := child.grid.Row(1)[0]
	browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && child.run.Idle()
	}, "repeated Refresh")
	if child.currentNode.data.Type != NodeColumns || browser.objectPane.tabs.ActiveIndex() != columns {
		t.Fatal("repeated Refresh changed the selected folder")
	}
	if child.grid.Row(child.grid.SelectedRow())[0] != want ||
		child.grid.Sort() != (controls.GridSort{Column: "Name", Descending: true}) {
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
			browser.SetBounds(0, 0, 100, 35)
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
	r := browser.refreshButton()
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
	responses := append(tablePaneResponses(),
		fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5,
			rows: [][]driver.Value{{"sales", "report", "VIEW", false, false}}},
		fakeResponse{match: "FROM   sys.all_objects o", arg: "report", db: idxDatabase, cols: 10,
			rows: [][]driver.Value{{int64(1), "sales", "report", "V", "VIEW", "", "",
				treeFamilyCreated, treeFamilyCreated, false}}})
	sc, _ := newGConn(t, responses...)
	a := newTestApp()
	db := a.newDetailBrowser()
	defer db.Close()
	db.SetBounds(0, 0, 100, 35)
	db.SetActive(true)
	db.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
	drainUntil(t, a, func() bool { return db.run.Idle() && db.objectPane.child.run.Idle() }, "initial Table details")
	p := db.objectPane
	r := p.tabs.Rects().Tabs
	keys := slices.IndexFunc(db.rowObjs, func(n nodeData) bool { return n.Type == NodeKeys })
	x := r.X
	for x < r.Right() && p.tabs.BarView().TabAt(x, r.Y) != keys {
		x++
	}
	if x == r.Right() {
		t.Fatal("Keys tab has no native mouse target")
	}
	ratio := p.split.Ratio()
	db.HandleMouse(tcell.NewEventMouse(x, r.Y, tcell.Button1, 0))
	if p.child.currentNode.data.Type != NodeKeys {
		t.Fatal("clicking Keys did not select its existing detail view")
	}
	bottom := p.split.SecondRect()
	db.HandleMouse(tcell.NewEventMouse(bottom.X+2, bottom.Y+2, tcell.Button1, 0))
	if p.child.currentNode.data.Type != db.rowObjs[p.tabs.ActiveIndex()].Type ||
		p.focusGroup.Selected() != objectChild || p.split.Ratio() != ratio {
		t.Fatal("tab-strip drag crossing into content changed its gesture owner")
	}
	db.HandleMouse(tcell.NewEventMouse(bottom.X+2, bottom.Y+2, tcell.ButtonNone, 0))
	y := p.split.SplitPos()
	db.HandleMouse(tcell.NewEventMouse(30, y, tcell.Button1, 0))
	db.HandleMouse(tcell.NewEventMouse(30, y+3, tcell.Button1, 0))
	db.HandleMouse(tcell.NewEventMouse(30, y+3, tcell.ButtonNone, 0))
	if p.split.Ratio() == ratio {
		t.Fatal("divider did not resize")
	}
	drainUntil(t, a, func() bool { return p.child.run.Idle() }, "selected folder details")
	bottom = p.split.SecondRect()
	db.HandleMouse(tcell.NewEventMouse(bottom.X+2, bottom.Y+1, tcell.Button1, 0))
	db.HandleMouse(tcell.NewEventMouse(bottom.X+2, bottom.Y+1, tcell.ButtonNone, 0))
	if p.focusGroup.Selected() != objectChild || db.grid.Focused() || !p.child.grid.Focused() {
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
			child.grid.SortByColumn(child.grid.ColumnIndex("Name"))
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
			if owner.Loaded || child.grid.Sort().Column != "Name" {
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
				db.objectPane.tabs.SetPages([]controls.TabPage{{Label: "Columns"}})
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
			button := db.refreshButton()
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
		db.objectPane.setProperties([][]string{{"Name", "pvt"}, {"Schema", "dbo"}, {"Size", "2 MB"}})
		screen := core.NewBuffer(100, 35)
		core.FillRect(screen, core.Rect{W: 100, H: 35}, ' ', tcell.StyleDefault.Background(tcell.NewRGBColor(128, 0, 128)))
		db.Draw(screen)
		r := db.objectPane.propsRect
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X; x < r.X+r.W; x++ {
				text, style, _ := screen.Get(x, y)
				want := theme.StyleDialog()
				if i := y - r.Y; i < len(db.objectPane.properties) {
					row := db.objectPane.properties[i]
					if x >= r.X && x < r.X+core.DisplayWidth(row[0]) {
						want = theme.StyleDialogDim()
					}
				}
				if style != want {
					t.Fatalf("property cell (%d,%d) %q style = %v, want %v", x, y, text, style, want)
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
				if browser.frame.Bounds().Contains(x, y) {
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
				if browser.frame.Bounds().Contains(x, y) {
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
				if browser.frame.Bounds().Contains(x, y) {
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
			rows, _ := tableSummaryRows(t.Context(), sc, tablePaneNode(nodeData{conn: sc}))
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

func TestReviewAzureCompositeSharesUnfilteredColumns(t *testing.T) {
	sc, inst := newGConnOnAzure(t, 5, tablePaneResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 35)
	owner := tablePaneNode(nodeData{conn: sc})
	filter := &nodeFilter{criteria: []filterCriterion{{prop: nameProp(), op: opEquals, value: "Title"}}}
	owner.Loaded = true
	owner.Children = []*explorerNode{{Parent: owner, data: nodeData{
		Type: NodeColumns, Name: idxTable, Schema: idxSchema, DBName: idxDatabase, Filter: filter,
	}}}
	browser.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Azure Table")
	assertColumns := func(wantReads int, wantCount string) {
		t.Helper()
		if got := len(inst.Reads("FROM   sys.all_columns c")); got != wantReads {
			t.Errorf("full column reads = %d, want %d", got, wantReads)
		}
		if got := tablePaneValue(browser.objectPane.properties, "Columns"); got != wantCount {
			t.Errorf("unfiltered summary count = %q, want %s", got, wantCount)
		}
		if child := browser.objectPane.child; len(child.base.rows) != 1 || child.base.rows[0][0] != "Title" {
			t.Errorf("filtered child = %v", child.base.rows)
		}
	}
	assertColumns(1, "2")
	a.staleObjectSummary(sc, nodeData{DBName: idxDatabase, Schema: idxSchema, TableName: idxTable})
	drainUntil(t, a, func() bool { return browser.run.Idle() }, "Azure summary-only refresh")
	assertColumns(1, "2")
	responses := tablePaneResponses()
	for i := range responses {
		if responses[i].match == "FROM   sys.all_columns c" {
			responses[i] = ftTableColumnsResp(
				ftCol{"ID", "int", false}, ftCol{"Title", "nvarchar", true}, ftCol{"Added", "int", true})
			responses[i].db = idxDatabase
		}
	}
	inst.Rescript(responses)
	for _, reads := range []int{2, 3} {
		browser.RefreshCurrent(a)
		drainUntil(t, a, func() bool {
			return browser.run.Idle() && browser.objectPane.child.run.Idle()
		}, "Azure composite refresh")
		assertColumns(reads, "3")
	}
	child := browser.objectPane.child
	child.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return child.run.Idle() }, "independent Columns refresh")
	assertColumns(4, "3")
}

func TestReviewAzureRefreshSupersedesBlockedSharedColumns(t *testing.T) {
	for _, refresh := range []string{"composite", "summary-only", "inactive-folder"} {
		t.Run(refresh, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gate := make(chan struct{})
				defer close(gate)
				responses := tablePaneResponses()
				for i := range responses {
					if responses[i].match == "FROM   sys.all_columns c" {
						responses[i].block = gate
					}
				}
				sc, inst := newGConnOnAzure(t, 5, responses...)
				a := newTestApp()
				browser := a.newDetailBrowser()
				a.detailBrowser = browser
				defer browser.Close()
				browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
				synctest.Wait()
				a.drainPending()
				synctest.Wait()
				a.drainPending()
				child := browser.objectPane.child
				if len(inst.Reads("FROM   sys.all_columns c")) != 1 || browser.run.Idle() || child.run.Idle() {
					t.Fatal("test did not block the shared owner/child load")
				}
				responses = tablePaneResponses()
				for i := range responses {
					if responses[i].match == "FROM   sys.all_columns c" {
						responses[i] = ftTableColumnsResp(ftCol{"Fresh", "int", false})
						responses[i].db = idxDatabase
					}
				}
				inst.Rescript(responses)
				switch refresh {
				case "composite":
					browser.RefreshCurrent(a)
				case "summary-only":
					a.staleObjectSummary(sc, nodeData{DBName: idxDatabase, Schema: idxSchema, TableName: idxTable})
				case "inactive-folder":
					browser.InvalidateWhere(a, func(n *explorerNode) bool { return n.data.Type == NodeKeys })
				}
				drainUntil(t, a, func() bool { return browser.run.Idle() && child.run.Idle() }, "replacement Columns")
				synctest.Wait()
				a.drainPending()
				if got := len(inst.Reads("FROM   sys.all_columns c")); got != 2 {
					t.Fatalf("superseding refresh issued %d full Columns reads, want 2 total", got)
				}
				if tablePaneValue(browser.objectPane.properties, "Columns") != "1" ||
					len(child.base.rows) != 1 || child.base.rows[0][0] != "Fresh" ||
					len(child.run.pending) != 0 || len(browser.run.pending) != 0 {
					t.Fatal("cancelled Columns outlived its replacement or left pending state")
				}
			})
		})
	}
}

func TestReviewAzureFailedSharedColumnsRetriesOnRevisit(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		retry bool
	}{
		{"deadline", context.DeadlineExceeded, true},
		{"canceled", context.Canceled, true},
		{"transient", mssql.Error{Number: 1205}, true},
		{"permanent", errors.New("column metadata denied"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				responses := tablePaneResponses()
				for i := range responses {
					if responses[i].match == "FROM   sys.all_columns c" {
						responses[i].err = tc.err
					}
				}
				sc, inst := newGConnOnAzure(t, 5, responses...)
				a := newTestApp()
				browser := a.newDetailBrowser()
				defer browser.Close()
				browser.SetBounds(0, 0, 100, 35)
				browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
				drainUntil(t, a, func() bool {
					return browser.run.Idle() && browser.objectPane.child.run.Idle()
				}, "failed shared Columns")
				child := browser.objectPane.child
				before := len(inst.Reads("FROM   sys.all_columns c"))
				if before == 0 || len(child.base.rows) != 0 ||
					(child.cache[child.currentNode] == nil) != tc.retry {
					t.Fatal("test did not produce the expected initial Columns error/cache policy")
				}
				if tc.name != "transient" && before != 1 {
					t.Fatal("initial failure was read again instead of shared with the child")
				}
				for _, typ := range []NodeType{NodeKeys, NodeColumns} {
					selectTablePaneFolder(browser, slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == typ }))
					drainUntil(t, a, func() bool { return child.run.Idle() }, "still-failing revisit")
				}
				if tc.retry && child.cache[child.currentNode] != nil {
					t.Fatal("a second retryable failure became a permanent Columns cache hit")
				}
				if !tc.retry && len(inst.Reads("FROM   sys.all_columns c")) != before {
					t.Fatal("permanent failure was retried")
				}
				before = len(inst.Reads("FROM   sys.all_columns c"))
				inst.Rescript(tablePaneResponses())
				for range 2 {
					for _, typ := range []NodeType{NodeKeys, NodeColumns} {
						selectTablePaneFolder(browser, slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == typ }))
						drainUntil(t, a, func() bool { return child.run.Idle() }, "folder revisit")
					}
					wantReads, wantRows := before, 0
					if tc.retry {
						wantReads, wantRows = before+1, 2
					}
					if len(inst.Reads("FROM   sys.all_columns c")) != wantReads || len(child.base.rows) != wantRows {
						t.Fatalf("Columns revisit: reads=%d rows=%v, want reads=%d rows=%d",
							len(inst.Reads("FROM   sys.all_columns c")), child.base.rows, wantReads, wantRows)
					}
				}
			})
		})
	}
}

func TestReviewGenericChildTransientRecovery(t *testing.T) {
	for _, target := range []struct {
		typ   NodeType
		query string
	}{{NodeColumns, "FROM   sys.all_columns c"}, {NodeKeys, "FROM   sys.indexes i"}, {NodeIndexes, "FROM   sys.indexes i"}} {
		for _, mode := range []string{"transient", "permanent", "healthy"} {
			for _, replaceOwner := range []bool{false, true} {
				t.Run(fmt.Sprintf("%v/%s/replace=%v", target.typ, mode, replaceOwner), func(t *testing.T) {
					responses := tablePaneResponses()
					for i := range responses {
						if responses[i].match == target.query {
							if mode == "transient" {
								responses[i].err = mssql.Error{Number: 1205}
							} else if mode == "permanent" {
								responses[i].err = mssql.Error{Number: 229}
							}
						}
					}
					sc, inst := newGConn(t, responses...)
					a := newTestApp()
					browser := a.newDetailBrowser()
					a.detailBrowser = browser
					defer browser.Close()
					browser.SetBounds(0, 0, 100, 35)
					owner := tablePaneNode(nodeData{conn: sc})
					show := func() {
						browser.ShowNodeDetails(a, owner)
						drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "owner")
					}
					selectFolder := func(typ NodeType) *DetailBrowser {
						selectTablePaneFolder(browser, slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == typ }))
						child := browser.objectPane.child
						drainUntil(t, a, func() bool { return child.run.Idle() }, "child")
						return child
					}
					show()
					selectFolder(target.typ)
					before := len(inst.Reads(target.query))
					inst.Rescript(tablePaneResponses())
					if replaceOwner {
						browser.ShowNodeDetails(a, &explorerNode{data: nodeData{Type: NodeColumn, Name: "Other", conn: sc}})
						drainUntil(t, a, func() bool { return browser.run.Idle() }, "other leaf")
						show()
					} else {
						other := NodeColumns
						if target.typ == other {
							other = NodeKeys
						}
						selectFolder(other)
					}
					child := selectFolder(target.typ)
					if mode == "transient" && (len(child.base.rows) == 0 || len(inst.Reads(target.query)) <= before) {
						t.Fatal("generic child retained an exhausted transient failure after healthy revisit")
					}
					if mode == "permanent" && (len(child.base.rows) != 0 || len(inst.Reads(target.query)) != before) {
						t.Fatal("permanent failure was incorrectly retried")
					}
					if mode == "healthy" && (len(child.base.rows) == 0 || len(inst.Reads(target.query)) != before) {
						t.Fatal("healthy child lost its warm cache")
					}
				})
			}
		}
	}
}

func TestReviewAzureRecoveredColumnsRemainSummaryMetadata(t *testing.T) {
	for _, filtered := range []bool{false, true} {
		t.Run(map[bool]string{false: "all", true: "filtered"}[filtered], func(t *testing.T) {
			responses := tablePaneResponses()
			for i := range responses {
				if responses[i].match == "FROM   sys.all_columns c" {
					responses[i].err = context.DeadlineExceeded
				}
			}
			sc, inst := newGConnOnAzure(t, 5, responses...)
			a := newTestApp()
			browser := a.newDetailBrowser()
			a.detailBrowser = browser
			defer browser.Close()
			browser.SetBounds(0, 0, 100, 35)
			owner := tablePaneNode(nodeData{conn: sc})
			if filtered {
				filter := &nodeFilter{criteria: []filterCriterion{{prop: nameProp(), op: opEquals, value: "Title"}}}
				owner.Loaded = true
				owner.Children = []*explorerNode{{Parent: owner, data: nodeData{
					Type: NodeColumns, Name: idxTable, Schema: idxSchema, DBName: idxDatabase, Filter: filter,
				}}}
			}
			browser.ShowNodeDetails(a, owner)
			drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "failed Columns")
			child := browser.objectPane.child
			inst.Rescript(tablePaneResponses())
			for _, typ := range []NodeType{NodeKeys, NodeColumns} {
				selectTablePaneFolder(browser, slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == typ }))
				drainUntil(t, a, func() bool { return child.run.Idle() }, "Columns recovery")
			}
			wantRows := 2
			if filtered {
				wantRows = 1
			}
			if len(child.base.rows) != wantRows {
				t.Fatal("Columns fallback did not recover the filtered display")
			}
			reads := len(inst.Reads("FROM   sys.all_columns c"))
			for i := range responses {
				if responses[i].match == "FROM   sys.all_columns c" {
					responses[i].err = errors.New("new Columns reads denied")
				}
			}
			inst.Rescript(responses)
			a.staleObjectSummary(sc, nodeData{DBName: idxDatabase, Schema: idxSchema, TableName: idxTable})
			drainUntil(t, a, func() bool { return browser.run.Idle() && child.run.Idle() }, "warm recovered summary")
			if len(inst.Reads("FROM   sys.all_columns c")) != reads ||
				tablePaneValue(browser.objectPane.properties, "Columns") != "2" || len(child.base.rows) != wantRows {
				t.Fatal("summary reread or lost healthy unfiltered metadata after fallback recovery")
			}
		})
	}
}

func TestReviewAzureProducerRejoinsFailedAndRetryingColumns(t *testing.T) {
	for _, pending := range []bool{false, true} {
		t.Run(map[bool]string{false: "idle-error", true: "independent-retry"}[pending], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gate := make(chan struct{})
				defer close(gate)
				responses := tablePaneResponses()
				for i := range responses {
					if responses[i].match == "FROM   sys.all_columns c" {
						responses[i].err = context.DeadlineExceeded
					}
				}
				sc, inst := newGConnOnAzure(t, 5, responses...)
				a := newTestApp()
				browser := a.newDetailBrowser()
				a.detailBrowser = browser
				defer browser.Close()
				browser.SetBounds(0, 0, 100, 35)
				browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
				drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "failed Columns")
				child := browser.objectPane.child
				if pending {
					responses = tablePaneResponses()
					for i := range responses {
						if responses[i].match == "FROM   sys.all_columns c" {
							responses[i].block = gate
						}
					}
					inst.Rescript(responses)
					for _, typ := range []NodeType{NodeKeys, NodeColumns} {
						selectTablePaneFolder(browser, slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == typ }))
						synctest.Wait()
						a.drainPending()
					}
					if child.run.Idle() || child.sharedColumns != nil {
						t.Fatal("fixture did not start an independent pending retry")
					}
				}
				oldNode, oldToken := child.currentNode, child.run.token
				responses = tablePaneResponses()
				for i := range responses {
					if responses[i].match == "FROM   sys.all_columns c" {
						responses[i] = ftTableColumnsResp(ftCol{"Fresh", "int", false})
						responses[i].db = idxDatabase
					}
				}
				inst.Rescript(responses)
				a.staleObjectSummary(sc, nodeData{DBName: idxDatabase, Schema: idxSchema, TableName: idxTable})
				drainUntil(t, a, func() bool { return browser.run.Idle() && child.run.Idle() }, "replacement producer")
				child.postFinalResult(a, oldNode, oldToken, &detailResult{cols: []string{"Name"}, rows: [][]string{{"Obsolete"}}})
				synctest.Wait()
				a.drainPending()
				cached := child.cache[child.currentNode]
				if tablePaneValue(browser.objectPane.properties, "Columns") != "1" ||
					len(child.base.rows) != 1 || child.base.rows[0][0] != "Fresh" ||
					cached == nil || len(cached.rows) != 1 || cached.rows[0][0] != "Fresh" ||
					len(child.run.pending) != 0 || len(browser.run.pending) != 0 {
					t.Fatal("replacement producer did not supersede failed/independent consumer and obsolete final result")
				}
			})
		})
	}
}

func TestReviewAzureFoldersNavigateWhileColumnsAreBlocked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		responses := tablePaneResponses()
		for i := range responses {
			if responses[i].match == "FROM   sys.all_columns c" {
				responses[i].block = gate
			}
		}
		sc, inst := newGConnOnAzure(t, 5, responses...)
		a := newTestApp()
		browser := a.newDetailBrowser()
		defer browser.Close()
		browser.SetBounds(0, 0, 100, 35)
		browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
		synctest.Wait()
		a.drainPending()
		synctest.Wait()
		a.drainPending()
		p := browser.objectPane
		keys := slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == NodeKeys })
		if keys < 0 {
			t.Error("blocked Columns withheld the fixed folder selector")
		} else {
			selectTablePaneFolder(browser, keys)
			synctest.Wait()
			a.drainPending()
			if p.child.currentNode.data.Type != NodeKeys || len(p.child.base.rows) == 0 {
				t.Error("Keys could not load independently of blocked Columns")
			}
		}
		if browser.run.Idle() {
			t.Error("test did not keep the summary's Columns read blocked")
		}
		close(gate)
		drainUntil(t, a, func() bool { return browser.run.Idle() && p.child.run.Idle() }, "released Columns")
		if keys >= 0 && p.child.currentNode.data.Type != NodeKeys {
			t.Fatal("late Columns completion retargeted the child")
		}
		columns := slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == NodeColumns })
		selectTablePaneFolder(browser, columns)
		drainUntil(t, a, func() bool { return p.child.run.Idle() }, "Columns revisit")
		if len(inst.Reads("FROM   sys.all_columns c")) != 1 ||
			tablePaneValue(p.properties, "Columns") != "2" || len(p.child.base.rows) != 2 {
			t.Fatal("early folder publication broke shared Columns")
		}
	})
}

func TestReviewChildCacheEvictionWithoutOwnerSummary(t *testing.T) {
	for _, purge := range []bool{false, true} {
		t.Run(map[bool]string{false: "invalidate", true: "disconnect"}[purge], func(t *testing.T) {
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			sc := &dbconn.ServerConn{}
			owner := tablePaneNode(nodeData{conn: sc})
			child := &explorerNode{Parent: owner, data: nodeData{Type: NodeColumns}}
			browser.embeddedFolders[owner] = map[nodeKey]*explorerNode{child.data.key(): child}
			browser.childCache[child] = &detailResult{}
			if purge {
				browser.PurgeConn(sc)
			} else {
				browser.InvalidateWhere(a, func(n *explorerNode) bool { return n == child })
			}
			if len(browser.childCache) != 0 {
				t.Fatal("child result survived without an owner summary cache entry")
			}
			if purge && len(browser.embeddedFolders) != 0 {
				t.Fatal("disconnect retained synthetic folder identities")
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

func TestViewDetailsTabsUseFullWidthDefinition(t *testing.T) {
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
	if len(browser.rowObjs) != 2 || browser.rowObjs[0].Type != NodeViewColumns || browser.rowObjs[1].Type != NodeUsedBy {
		t.Fatal("View must expose exactly Columns and Used by tabs")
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
				if browser.frame.Bounds().Contains(x, y) {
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
		wasChild := pane.child.grid.Focused()
		browser.HandleKey(tcell.NewEventKey(key, "", 0))
		if pane.child.grid.Focused() == wasChild || pane.definition.Focused() == pane.child.grid.Focused() {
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
	if pane.definition.Bounds().W != browser.bodyRect().W || pane.detailTabsRect().Y <= pane.definition.Bounds().Y {
		t.Fatal("View tabs did not stay beneath the full-width definition")
	}
}

func TestTableDetailsKeepsSingleFolderNativeTab(t *testing.T) {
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
	if browser.grid.Bounds().W != 0 || browser.objectPane.tabs.ActiveIndex() != 0 ||
		browser.objectPane.detailTabsRect().H != 1 ||
		browser.objectPane.propsRect != browser.objectPane.split.FirstRect() {
		t.Fatal("single-folder data bypassed native tabs or narrowed Properties")
	}
}

func TestViewDetailsShowsDefinitionAndReturnedColumns(t *testing.T) {
	const body = "CREATE VIEW sales.vOrders AS\n    SELECT PlacedAt, ContactPhone FROM sales.Orders;"
	columns := typedColumnResp()
	columns.match, columns.arg = "c.object_id = OBJECT_ID(@p1)", "["+idxSchema+"].[vOrders]"
	sc, inst := newGConn(t, moduleDetailsResponses(dbByNameResp(idxDatabase, 5),
		moduleDefinitionResponse("["+idxSchema+"].[vOrders]", " \r\n\t"+body+"\r\n\t "),
		columns,
	)...)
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
	if !pane.definition.Focused() || browser.FocusedClipboardTarget() != pane.definition {
		t.Fatal("initial focus and clipboard did not belong to definition editor")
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
	standalone := a.newDetailBrowser()
	defer standalone.Close()
	for _, typ := range []NodeType{NodeViewColumns, NodeUsedBy} {
		row := slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == typ })
		if row < 0 {
			t.Fatalf("View is missing folder %v", typ)
		}
		pane.tabs.SetActiveIndex(row)
		drainUntil(t, a, func() bool {
			return child.currentNode.data.Type == typ && child.run.Idle()
		}, "selected View folder")
		standalone.ShowNodeDetails(a, child.currentNode)
		drainUntil(t, a, standalone.run.Idle, "standalone View folder")
		if (typ == NodeViewColumns && len(standalone.base.rows) == 0) ||
			!slices.Equal(standalone.base.cols, child.base.cols) ||
			!slices.EqualFunc(standalone.base.rows, child.base.rows, slices.Equal) {
			t.Fatalf("embedded View folder %v differs from standalone Details", typ)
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
			browser.objectPane.focusGroup.Select(objectDefinition)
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
			config.summary = func(context.Context, *dbconn.ServerConn, *explorerNode) ([][]string, error) {
				if fail {
					panic("definition failed")
				}
				return [][]string{{"Definition", body}}, nil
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
				pane.focusGroup.Select(objectDefinition)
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
				config.summary = func(context.Context, *dbconn.ServerConn, *explorerNode) ([][]string, error) {
					summaryReads++
					return [][]string{{"Definition", "CREATE VIEW sales.vOrders AS SELECT 1 AS ID;"}}, nil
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

func TestTabbedViewRefreshKeepsParentChromeHidden(t *testing.T) {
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
	before := len(inst.Queries())
	browser.SetActive(true)
	browser.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", 0))
	if browser.grid.Focused() || child.grid.OnParentClick != nil || browser.grid.Bounds().W != 0 {
		t.Fatal("source or lower table exposed parent chrome")
	}
	browser.showRows(browser.base.cols, browser.base.rows, browser.base.objs)
	if browser.objectPane.tabs.ActiveIndex() != 0 || browser.grid.SelectedRow() != -1 ||
		child.currentNode.data.Type != NodeViewColumns ||
		browser.grid.Bounds().W != 0 || len(inst.Queries()) != before {
		t.Fatal("source refresh restored hidden selector state or reloaded the existing child")
	}
}

func TestObjectDetailsOverlayConsumesInputBeforeOtherGrid(t *testing.T) {
	for _, owner := range []bool{true, false} {
		t.Run(map[bool]string{true: "child", false: "summary"}[owner], func(t *testing.T) {
			sc, _ := newGConn(t, tablePaneResponses()...)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.SetBounds(0, 0, 100, 35)
			browser.ShowNodeDetails(a, tablePaneNode(nodeData{conn: sc}))
			drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "Table details")
			pane := browser.objectPane
			browser.SetActive(true)
			pane.focus()
			zone := objectSummary
			if owner {
				zone = objectChild
			}
			pane.focusGroup.Select(zone)
			grid := pane.child.grid
			grid.ShowValue()
			if !grid.OverlayActive() {
				t.Fatal("fixture did not open Show Value")
			}
			browser.Draw(core.NewBuffer(100, 35))
			selected := pane.tabs.ActiveIndex()
			browser.HandleMouse(tcell.NewEventMouse(pane.propsRect.X, pane.propsRect.Y, tcell.WheelDown, 0))
			if (pane.focusGroup.Selected() == objectChild) != owner || pane.tabs.ActiveIndex() != selected {
				t.Fatal("child overlay mouse input reached the summary or another tab")
			}
			browser.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
			if grid.OverlayActive() || (pane.focusGroup.Selected() == objectChild) != owner {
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
	if !pane.definition.Focused() || pane.focusGroup.Selected() == objectChild || pane.definition.Text() != body {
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
	screen := core.NewBuffer(100, 12)
	browser.Draw(screen)
	if !strings.Contains(screen.Row(b.Bottom()-1), "Unused (MB)") {
		t.Fatal("standard Form scrolling did not reach the last summary row")
	}
	for range len(pane.properties) + 2 {
		browser.HandleMouse(tcell.NewEventMouse(b.X, b.Y, tcell.WheelUp, 0))
	}
	browser.Draw(screen)
	if !strings.Contains(screen.Row(b.Y), "Name") {
		t.Fatal("standard Form scrolling did not return to the first summary row")
	}
	selected := pane.tabs.ActiveIndex()
	browser.HandleMouse(tcell.NewEventMouse(b.X, b.Y, tcell.Button1, 0))
	r := pane.tabs.Rects().Tabs
	x := r.X
	for x < r.Right() && pane.tabs.BarView().TabAt(x, r.Y) != 1 {
		x++
	}
	if x == r.Right() {
		t.Fatal("fixture has no second visible tab")
	}
	browser.HandleMouse(tcell.NewEventMouse(x, r.Y, tcell.Button1, 0))
	browser.HandleMouse(tcell.NewEventMouse(x, r.Y, tcell.ButtonNone, 0))
	if pane.tabs.ActiveIndex() != selected {
		t.Fatal("summary press transferred to the tab strip")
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
			rows, _ := tableSummaryRows(t.Context(), sc, tablePaneNode(nodeData{conn: sc}))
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
				summary: func(_ context.Context, _ *dbconn.ServerConn, n *explorerNode) ([][]string, error) {
					return [][]string{{"Object type", nodeDisplayType(n.data)}}, nil
				},
			}
			if typ != NodeView {
				config.topRatio = 0.6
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
			if db.grid.Bounds().W != 0 || pane.tabs == nil || pane.propsRect.W != db.bodyRect().W ||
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
			rows, _ := tableSummaryRows(t.Context(), sc, node)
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
