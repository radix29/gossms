package tui

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	mssql "github.com/microsoft/go-mssqldb"
)

func fabricStatisticResponse(fabric, byName bool) fakeResponse {
	row := []driver.Value{
		"ST_Selected", int64(7), false, true, false, "",
		time.Date(2026, 10, 22, 8, 0, 0, 0, time.UTC),
		int64(50), int64(100), int64(10), int64(150),
		false, false, int64(9),
		true, 24.68,
	}
	if fabric {
		for _, i := range []int{7, 8, 9, 10, 13, 15} {
			row[i] = nil
		}
		row[14] = false
	}
	r := fakeResponse{match: "FROM   sys.stats s", db: idxDatabase, cols: 16}
	if byName {
		r.arg = "ST_Selected"
		r.rows = [][]driver.Value{row}
	} else {
		first := append([]driver.Value(nil), row...)
		first[0], first[1] = "ST_First", int64(1)
		r.rows = [][]driver.Value{first, row}
	}
	return r
}

func TestFabricDWStatisticsFolderAndGeneral(t *testing.T) {
	for _, fabric := range []bool{true, false} {
		t.Run(fmt.Sprintf("fabric=%v", fabric), func(t *testing.T) {
			sc, inst := newGConnFabric(t, fabric,
				dbByNameResp(idxDatabase, 5), idxTableResp(),
				fabricStatisticResponse(fabric, true), fabricStatisticResponse(fabric, false))
			folder := &explorerNode{data: nodeData{Type: NodeStatistics, DBName: idxDatabase,
				Schema: idxSchema, Name: idxTable, conn: sc}}
			children, err := loadStatisticsChildren(loaderCtx{ctx: t.Context(), sc: sc}, folder)
			if err != nil || len(children) != 2 {
				t.Fatalf("statistics folder = %v, %v; want two leaves", children, err)
			}
			n := children[1].data
			if n.Type != NodeStatistic || n.Name != "ST_Selected" || n.TableName != idxTable ||
				n.Schema != idxSchema || n.DBName != idxDatabase {
				t.Fatalf("selected statistic lost its identity: %+v", n)
			}
			form, _ := loadPageG(t, pageStatisticGeneral(sc, n.DBName, n.Schema, n.TableName, n.Name), inst)
			if got := staticValue(t, form, "Statistics name"); got != "ST_Selected" {
				t.Errorf("General shows %q, want the selected statistic", got)
			}
			want := map[string]string{
				"Rows": "100", "Rows sampled": "50", "Sampling rate": "50.0 %",
				"Steps": "10", "Unfiltered rows": "150", "Modification counter": "9",
			}
			for label, value := range want {
				if fabric {
					value = "n/a"
				}
				if got := staticValue(t, form, label); got != value {
					t.Errorf("%s = %q, want %q", label, got, value)
				}
			}
			// AUTO_DROP and the persisted sample (B1, 2026-12-04).
			autoDrop, persisted := "True", "24.68 %"
			if fabric {
				autoDrop, persisted = "False", "n/a"
			}
			if got := staticValue(t, form, "Auto drop"); got != autoDrop {
				t.Errorf("Auto drop = %q, want %q", got, autoDrop)
			}
			if got := staticValue(t, form, "Persisted sample"); got != persisted {
				t.Errorf("Persisted sample = %q, want %q", got, persisted)
			}
			if got := staticValue(t, form, "Last updated"); !strings.Contains(got, "2026-10-22") {
				t.Errorf("Last updated = %q, want the available STATS_DATE value", got)
			}
			for _, q := range inst.Reads("FROM   sys.stats s") {
				if strings.Contains(q, "dm_db_stats_properties") == fabric {
					t.Errorf("fabric=%v: incorrect statistics query:\n%s", fabric, q)
				}
			}
		})
	}
}

func TestStatisticsFolderCatalogMetadata(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		for _, onView := range []bool{false, true} {
			t.Run(fmt.Sprintf("fabric=%v/view=%v", fabric, onView), func(t *testing.T) {
				response := fabricStatisticResponse(fabric, false)
				missing := append([]driver.Value(nil), response.rows[0]...)
				missing[0], missing[6] = "ST_Missing", nil
				for _, i := range []int{7, 8, 9, 10, 13} {
					missing[i] = nil
				}
				empty := append([]driver.Value(nil), response.rows[0]...)
				empty[0], empty[7], empty[8] = "ST_Empty", int64(0), int64(0)
				response.rows = [][]driver.Value{empty, response.rows[0], missing, response.rows[1]}
				if fabric {
					missing[2], missing[3] = true, false
				}
				name := idxTable
				if onView {
					name = idxView
				}
				sc, inst := newGConnFabric(t, fabric,
					dbByNameResp(idxDatabase, 5), idxTableResp(), idxViewResp(), response)
				node := &explorerNode{data: nodeData{
					Type: NodeStatistics, DBName: idxDatabase, Schema: idxSchema, Name: name,
					OnView: onView, conn: sc,
				}}
				var objects []nodeData
				headers, rows, err := fetchNodeDetails(t.Context(), sc, node, &objects)
				if err != nil {
					t.Fatal(err)
				}
				wantHeaders := []string{"Name", "Rows", "Sampling Rate", "Last Updated"}
				want := [][]string{
					{"ST_Empty", "0", "N/A", "2026-10-22 08:00:00"},
					{"ST_First", "100", "50.0 %", "2026-10-22 08:00:00"},
					{"ST_Missing", "N/A", "N/A", "N/A"},
					{"ST_Selected", "100", "50.0 %", "2026-10-22 08:00:00"},
				}
				if fabric {
					wantHeaders = []string{"Name", "Auto Created", "User Created", "Last Updated"}
					for i, row := range want {
						row[1], row[2] = "False", "True"
						if i == 2 {
							row[1], row[2] = "True", "False"
						}
					}
				}
				if !reflect.DeepEqual(headers, wantHeaders) {
					t.Fatalf("headers = %v, want %v", headers, wantHeaders)
				}
				if !reflect.DeepEqual(rows, want) {
					t.Fatalf("rows = %v, want %v", rows, want)
				}
				if len(objects) != len(want) {
					t.Fatalf("row objects = %d, want %d", len(objects), len(want))
				}
				for i, object := range objects {
					if object.Type != NodeStatistic || object.Name != want[i][0] ||
						object.TableName != name || object.OnView != onView ||
						object.DBName != idxDatabase || object.Schema != idxSchema {
						t.Errorf("row %d lost statistic identity: %+v", i, object)
					}
				}
				node.data.Filter = nameFilter("Selected")
				objects = nil
				_, rows, err = fetchNodeDetails(t.Context(), sc, node, &objects)
				if err != nil || len(rows) != 1 || !reflect.DeepEqual(rows[0], want[3]) ||
					len(objects) != 1 || objects[0].Name != "ST_Selected" {
					t.Fatalf("filtered details = %v, %v, %v", rows, objects, err)
				}
				if len(inst.Reads("DBCC SHOW_STATISTICS")) != 0 {
					t.Fatal("the catalog stage must not wait for per-statistic header reads")
				}
			})
		}
	}
}

func TestStatisticsFolderDetailsPreserveCatalogErrors(t *testing.T) {
	refused := errors.New("statistics access refused")
	sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(),
		fakeResponse{match: "FROM   sys.stats s", db: idxDatabase, err: refused})
	node := &explorerNode{data: nodeData{
		Type: NodeStatistics, DBName: idxDatabase, Schema: idxSchema, Name: idxTable, conn: sc,
	}}
	var objects []nodeData
	_, _, err := statisticsFolderDetail(t.Context(), sc, node, &objects)
	if !errors.Is(err, refused) {
		t.Fatalf("error = %v, want the actual catalog failure", err)
	}
}

func TestStatisticsFolderDetailsUseOnlyCatalogReads(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		for _, onView := range []bool{false, true} {
			t.Run(fmt.Sprintf("fabric=%v/view=%v", fabric, onView), func(t *testing.T) {
				sc, inst := newGConnFabric(t, fabric,
					dbByNameResp(idxDatabase, 5), idxTableResp(), idxViewResp(),
					fabricStatisticResponse(fabric, false),
					fakeResponse{match: "DBCC SHOW_STATISTICS", err: errors.New("folder must not read headers")})
				a := newTestApp()
				a.detailBrowser = a.newDetailBrowser()
				db := a.detailBrowser
				name := idxTable
				if onView {
					name = idxView
				}
				folder := &explorerNode{label: "Statistics", data: nodeData{
					Type: NodeStatistics, DBName: idxDatabase, Schema: idxSchema, Name: name, OnView: onView, conn: sc,
				}}
				db.ShowNodeDetails(a, folder)
				drainUntil(t, a, func() bool { _, ok := db.cache[folder]; return ok }, "the statistics catalog")
				result := db.cache[folder]
				want := [][]string{
					{"ST_First", "100", "50.0 %", "2026-10-22 08:00:00"},
					{"ST_Selected", "100", "50.0 %", "2026-10-22 08:00:00"},
				}
				if fabric {
					for _, row := range want {
						row[1], row[2] = "False", "True"
					}
				}
				if result.err != nil || !reflect.DeepEqual(result.rows, want) {
					t.Fatalf("statistics details = %v, %v; want %v", result.rows, result.err, want)
				}
				db.grid.SortByColumn(0)
				for i := range want {
					row := db.grid.Row(i)
					obj, ok := db.rowObject(i)
					if !ok || obj.Type != NodeStatistic || obj.Name != row[0] || obj.TableName != name ||
						obj.OnView != onView || obj.DBName != idxDatabase || obj.Schema != idxSchema {
						t.Fatalf("sort lost statistic identity: %v, %+v", row, obj)
					}
				}
				db.ShowNodeDetails(a, folder)
				if len(inst.Reads("FROM   sys.stats s")) != 1 {
					t.Fatal("reselection bypassed the completed folder cache")
				}
				folder.data.Filter = nameFilter("Selected")
				db.RefreshCurrent(a)
				drainUntil(t, a, func() bool { _, ok := db.cache[folder]; return ok }, "the filtered statistics refresh")
				filtered := db.cache[folder]
				if filtered.err != nil || !reflect.DeepEqual(filtered.rows, want[1:]) ||
					len(filtered.objs) != 1 || filtered.objs[0].Name != "ST_Selected" {
					t.Fatalf("filtered statistics = %+v", filtered)
				}
				if len(inst.Reads("DBCC SHOW_STATISTICS")) != 0 ||
					len(inst.Reads("FROM   sys.stats s")) != 2 {
					t.Fatal("statistics folder added per-statistic reads")
				}
			})
		}
	}
}

func TestFabricDWStatisticErrorsAreNotHidden(t *testing.T) {
	want := errors.New("statistics access refused")
	sc, _ := newGConnFabric(t, true, dbByNameResp(idxDatabase, 5), idxTableResp(),
		fakeResponse{match: "FROM   sys.stats s", db: idxDatabase, err: want})
	_, _, err := pageStatisticGeneral(sc, idxDatabase, idxSchema, idxTable, "ST_Selected").load(t.Context())
	if !errors.Is(err, want) {
		t.Fatalf("General error = %v, want the actual catalog failure", err)
	}
}

func fabricStatisticHeaderResponse(match string) fakeResponse {
	return fakeResponse{match: match, db: idxDatabase, cols: 10,
		colNames: []string{"Updated", "Rows", "Rows Sampled", "Steps", "Density",
			"Average key length", "String Index", "Filter Expression", "Unfiltered Rows", "Name"},
		rows: [][]driver.Value{{"Oct 22 2026 08:00AM", int64(100), int64(50), int64(10),
			float64(0.01), float64(4), "NO", nil, int64(150), "ST_Selected"}}}
}

func TestFabricDWStatisticSelectionShowsHeaderInDetails(t *testing.T) {
	for _, tc := range []struct {
		name, schema, table, statistic, want string
		onView                               bool
	}{
		{"table", "sales", "Orders", "ST_Selected",
			"DBCC SHOW_STATISTICS (N'[sales].[Orders]', N'ST_Selected') WITH STAT_HEADER", false},
		{"quoted names", "s]a'les", "Order's]", "st_']",
			"DBCC SHOW_STATISTICS (N'[s]]a''les].[Order''s]]]', N'st_'']') WITH STAT_HEADER", false},
		{"view", "sales", "vOrders", "ST_Selected",
			"DBCC SHOW_STATISTICS (N'[sales].[vOrders]', N'ST_Selected') WITH STAT_HEADER", true},
		{"supported ACE header", "sales", "Orders", "ACE-Cardinality",
			"DBCC SHOW_STATISTICS (N'[sales].[Orders]', N'ACE-Cardinality') WITH STAT_HEADER", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.detailBrowser = a.newDetailBrowser()
			a.panels.AddPanel(a.detailBrowser)
			original := NewQueryPanel(a, "Existing query")
			original.editor.SetText("SELECT 42;")
			a.panels.SetActiveIndex(a.panels.AddPanel(original))
			a.focusExplorer()
			sc, inst := newGConnFabric(t, true, append(capabilityResponses(true, nil, nil, nil, nil),
				fabricStatisticHeaderResponse(tc.want))...)
			sc.DatabaseCapabilities(t.Context(), idxDatabase)
			n := &explorerNode{label: tc.statistic, data: nodeData{Type: NodeStatistic, DBName: idxDatabase,
				Schema: tc.schema, TableName: tc.table, Name: tc.statistic, OnView: tc.onView, conn: sc}}

			a.onNodeSelected(n)
			drainUntil(t, a, func() bool { _, ok := a.detailBrowser.cache[n]; return ok },
				"the selected statistic's header to appear in Explorer Details")
			result := a.detailBrowser.cache[n]
			if result.err != nil {
				t.Fatalf("header failed: %v", result.err)
			}
			want := map[string]string{
				"Name": tc.statistic, "Database": idxDatabase, "Schema": tc.schema,
				"Last updated": "Oct 22 2026 08:00AM", "Rows": "100", "Rows sampled": "50",
				"Sampling rate": "50.0 %", "Steps": "10", "Density": "0.01000000",
				"Average key length": "4.0", "String index": "NO", "Unfiltered rows": "150",
				"Filter expression": "n/a",
			}
			got := make(map[string]string)
			for i := range result.rows {
				row := a.detailBrowser.grid.Row(i)
				if len(row) == 2 {
					got[row[0]] = row[1]
				}
			}
			for label, value := range want {
				if got[label] != value {
					t.Errorf("%s = %q, want %q", label, got[label], value)
				}
			}
			reads := inst.Reads("DBCC SHOW_STATISTICS")
			if len(reads) != 1 || !strings.Contains(reads[0], tc.want) || strings.Contains(reads[0], "NO_INFOMSGS") {
				t.Errorf("header reads = %q, want the selected statistic and supported Fabric options", reads)
			}
			if a.panels.Count() != 2 || a.queryPanelCnt != 0 || a.panels.ActivePanel() != a.detailBrowser {
				t.Fatal("selection must show Explorer Details without adding a query tab")
			}
			if a.focus != focusOnExplorer || a.detailBrowser.active {
				t.Fatal("showing the header stole keyboard focus from Object Explorer")
			}
			if original.editor.Text() != "SELECT 42;" {
				t.Fatal("selection overwrote the existing query")
			}
			if len(inst.Reads("dm_db_stats_properties")) != 0 {
				t.Fatal("the header must not use the unsupported DMV")
			}
			a.onNodeSelected(n)
			if len(inst.Reads("DBCC SHOW_STATISTICS")) != 1 {
				t.Fatal("reselection bypassed the Details cache")
			}
			a.detailBrowser.RefreshCurrent(a)
			drainUntil(t, a, func() bool { _, ok := a.detailBrowser.cache[n]; return ok }, "the header refresh")
			if len(inst.Reads("DBCC SHOW_STATISTICS")) != 2 {
				t.Fatal("refresh did not reload the DBCC header")
			}
		})
	}
}

func TestStatisticReselectionAndSQLServerSelectionKeepActivePanel(t *testing.T) {
	for _, fabric := range []bool{true, false} {
		t.Run(fmt.Sprintf("fabric=%v", fabric), func(t *testing.T) {
			a := newTestApp()
			a.detailBrowser = a.newDetailBrowser()
			a.panels.AddPanel(a.detailBrowser)
			original := NewQueryPanel(a, "Existing query")
			a.panels.SetActiveIndex(a.panels.AddPanel(original))
			sc, inst := newGConnFabric(t, fabric, append(capabilityResponses(true, nil, nil, nil, nil),
				fabricStatisticHeaderResponse("DBCC SHOW_STATISTICS"))...)
			sc.DatabaseCapabilities(t.Context(), idxDatabase)
			n := &explorerNode{label: "ST_Selected", data: nodeData{Type: NodeStatistic, DBName: idxDatabase,
				Schema: idxSchema, TableName: idxTable, Name: "ST_Selected", conn: sc}}
			if fabric {
				a.onNodeReselected(n, n)
			} else {
				a.onNodeSelected(n)
			}
			drainUntil(t, a, func() bool { _, ok := a.detailBrowser.cache[n]; return ok }, "the statistic's details")
			if a.panels.Count() != 2 || a.activeQueryPanel() != original || a.queryPanelCnt != 0 {
				t.Fatal("reselection or a non-Fabric statistic switched panels or created a query")
			}
			if !fabric {
				r := a.detailBrowser.cache[n]
				if !isFallback(r.cols, r.rows) || len(inst.Reads("DBCC SHOW_STATISTICS")) != 0 {
					t.Fatal("non-Fabric statistics must retain the existing identity-only details")
				}
			}
		})
	}
}

func TestFabricDWStatisticDetailsShowDBCCErrors(t *testing.T) {
	refused := errors.New("SHOW_STATISTICS access refused")
	for _, tc := range []struct {
		name string
		resp fakeResponse
		want error
	}{
		{"server error", fakeResponse{match: "DBCC SHOW_STATISTICS", db: idxDatabase, err: refused}, refused},
		{"missing header", fakeResponse{match: "DBCC SHOW_STATISTICS", db: idxDatabase, cols: 1,
			colNames: []string{"Rows"}}, sql.ErrNoRows},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			sc, _ := newGConnFabric(t, true, append(capabilityResponses(true, nil, nil, nil, nil), tc.resp)...)
			sc.DatabaseCapabilities(t.Context(), idxDatabase)
			n := &explorerNode{label: "ST_Selected", data: nodeData{Type: NodeStatistic, DBName: idxDatabase,
				Schema: idxSchema, TableName: idxTable, Name: "ST_Selected", conn: sc}}

			a.onNodeSelected(n)
			drainUntil(t, a, func() bool { _, ok := a.detailBrowser.cache[n]; return ok }, "the header error")
			if err := a.detailBrowser.cache[n].err; !errors.Is(err, tc.want) {
				t.Errorf("header error = %v, want %v", err, tc.want)
			}
			if a.detailBrowser.grid.Status() != "Error" ||
				!strings.Contains(a.detailBrowser.grid.Row(0)[0], tc.want.Error()) {
				t.Fatal("the actual DBCC failure was not displayed in Explorer Details")
			}
			if a.panels.Count() != 1 || a.queryPanelCnt != 0 {
				t.Fatal("a failed header read must not open a query tab")
			}
		})
	}
}

func TestFabricDWACECardinalityHeaderFallback(t *testing.T) {
	for _, tc := range []struct {
		name, statistic string
		fabric          bool
		number          int32
		wantNote        bool
		wantError       bool
	}{
		{"unsupported ACE header", "ACE-Cardinality", true, 16542, true, false},
		{"ACE permission failure", "ACE-Cardinality", true, 229, false, true},
		{"other statistic", "ST_Selected", true, 16542, false, true},
		{"other ACE statistic", "ACE-Other", true, 16542, false, true},
		{"SQL Server", "ACE-Cardinality", false, 16542, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.detailBrowser = a.newDetailBrowser()
			a.panels.AddPanel(a.detailBrowser)
			refused := mssql.Error{Number: tc.number, Class: 16, Message: "Statistics header unavailable"}
			sc, inst := newGConnFabric(t, tc.fabric, append(capabilityResponses(true, nil, nil, nil, nil),
				fakeResponse{match: "DBCC SHOW_STATISTICS", db: idxDatabase, err: refused})...)
			sc.DatabaseCapabilities(t.Context(), idxDatabase)
			node := &explorerNode{label: tc.statistic, data: nodeData{
				Type: NodeStatistic, DBName: idxDatabase, Schema: idxSchema,
				TableName: idxTable, Name: tc.statistic, conn: sc,
			}}

			a.onNodeSelected(node)
			drainUntil(t, a, func() bool { _, ok := a.detailBrowser.cache[node]; return ok }, "the statistic details")
			result := a.detailBrowser.cache[node]
			if tc.wantError {
				serverErr, ok := errors.AsType[mssql.Error](result.err)
				if !ok || serverErr.Number != tc.number || a.detailBrowser.grid.Status() != "Error" {
					t.Fatalf("DBCC failure was hidden: %v", result.err)
				}
				return
			}
			if result.err != nil || a.detailBrowser.grid.Status() == "Error" {
				t.Fatalf("details failed: %v", result.err)
			}
			values := make(map[string]string)
			for _, row := range result.rows {
				values[row[0]] = row[1]
			}
			if values["Name"] != tc.statistic || values["Database"] != idxDatabase || values["Schema"] != idxSchema {
				t.Fatalf("statistic identity was lost: %v", result.rows)
			}
			if tc.wantNote {
				if !strings.Contains(values["Note"], "ACE-Cardinality") || !strings.Contains(values["Note"], "16542") ||
					values["Object"] == "" {
					t.Fatalf("missing explanation or owning object: %v", result.rows)
				}
			} else if values["Note"] != "" {
				t.Fatalf("non-Fabric statistic received a Fabric note: %v", result.rows)
			}
			if _, ok := values["Rows"]; ok {
				t.Fatal("an unavailable header must not display fabricated row counts")
			}
			wantReads := 0
			if tc.fabric {
				wantReads = 1
			}
			if got := len(inst.Reads("DBCC SHOW_STATISTICS")); got != wantReads {
				t.Fatalf("DBCC reads = %d, want Fabric-only header lookup", got)
			}
		})
	}
}

func TestMovingOnCancelsFabricDWStatisticHeader(t *testing.T) {
	gate := make(chan struct{})
	resp := fabricStatisticHeaderResponse("DBCC SHOW_STATISTICS")
	resp.block = gate
	defer func() {
		if gate != nil {
			close(gate)
		}
	}()
	a := newTestApp()
	sc, inst := newGConnFabric(t, true, append(capabilityResponses(true, nil, nil, nil, nil), resp)...)
	sc.DatabaseCapabilities(t.Context(), idxDatabase)
	n := &explorerNode{label: "ST_Selected", data: nodeData{Type: NodeStatistic, DBName: idxDatabase,
		Schema: idxSchema, TableName: idxTable, Name: "ST_Selected", conn: sc}}

	a.onNodeSelected(n)
	drainUntil(t, a, func() bool { _, ok := inst.ReadContext(resp.match); return ok }, "the header read")
	ctx, _ := inst.ReadContext(resp.match)
	other := &explorerNode{label: "Other column", data: nodeData{Type: NodeColumn, conn: sc}}
	a.onNodeSelected(other)
	if ctx.Err() == nil {
		t.Fatal("moving to another node did not cancel the DBCC header read")
	}
	drainUntil(t, a, func() bool { _, ok := a.detailBrowser.cache[other]; return ok }, "the next node's details")
	close(gate)
	gate = nil
	settleDetails(a)
	if _, ok := a.detailBrowser.cache[n]; ok {
		t.Fatal("the cancelled header result was cached")
	}
	if row := a.detailBrowser.grid.Row(0); len(row) != 2 || row[1] != other.label {
		t.Fatalf("the late header replaced the new selection: %v", row)
	}
}
