package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/db"
)

func TestReviewReorganizeDeadlineInvalidatesOnlyOwnerSummary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(),
			idxListResp("IX_Orders_CustomerID", 3, plainIndex()),
			idxColumnsResp([]driver.Value{int64(3), "CustomerID", false, false}))
		inst.OnFunc(func(q gosmotest.Query) bool {
			return strings.HasPrefix(q.Text, "ALTER INDEX")
		}, func(q gosmotest.Query) gosmotest.Result {
			<-q.Ctx.Done()
			return gosmotest.Result{Err: q.Ctx.Err()}
		})
		a := newTestApp()
		a.detailBrowser = a.newDetailBrowser()
		defer a.detailBrowser.Close()
		owner := tablePaneNode(nodeData{conn: sc})
		other := tablePaneNode(nodeData{conn: sc})
		other.data.Name = "Other"
		a.detailBrowser.cache[owner], a.detailBrowser.cache[other] = &detailResult{}, &detailResult{}
		node := opTestNode(sc, NodeIndex, idxSchema, "IX_Orders_CustomerID", idxTable)
		a.maintainIndex(sc, node, indexReorganize)
		answerConfirm(t, a, false)
		time.Sleep(serverWriteTimeout + time.Second)
		synctest.Wait()
		a.drainPending()
		if len(inst.StatementsIn(idxDatabase)) != 1 {
			t.Fatal("REORGANIZE was not attempted")
		}
		if a.detailBrowser.cache[owner] != nil || a.detailBrowser.cache[other] == nil {
			t.Fatal("deadline did not evict only the affected storage summary")
		}
		if !strings.HasPrefix(a.statusText, "Failed:") {
			t.Fatalf("deadline was not reported as a failure: %s", a.statusText)
		}
	})
}

// The Indexes folder carries what an index's menu decides on: whether it is
// disabled (its label says so, and only Rebuild is offered), its type (a
// clustered one's Disable takes the data offline) and whether it is
// hypothetical (nothing is offered).
func TestIndexesFolderCarriesMaintenanceState(t *testing.T) {
	disabled := idxListResp("PK_Orders", 1, indexFixture{typeDesc: "CLUSTERED", unique: true, primaryKey: true, compression: "NONE"})
	disabled.rows[0][6] = true // is_disabled
	plain := idxListResp("IX_Orders_CustomerID", 3, plainIndex())
	hypo := plainIndex()
	hypo.hypothetical = true
	hypothetical := idxListResp("_dta_index_Orders_5", 5, hypo)
	list := disabled
	list.rows = append(list.rows, plain.rows[0], hypothetical.rows[0])

	sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(), list, idxColumnsResp(
		[]driver.Value{int64(1), "OrderID", false, false},
		[]driver.Value{int64(3), "CustomerID", false, false},
		[]driver.Value{int64(5), "OrderDate", false, false},
	))
	l := loaderCtx{ctx: context.Background(), sc: sc}
	children, err := loadIndexesChildren(l, &explorerNode{data: nodeData{
		Type: NodeIndexes, Schema: idxSchema, Name: idxTable, DBName: idxDatabase, conn: sc}})
	if err != nil {
		t.Fatalf("loadIndexesChildren: %v", err)
	}
	byName := map[string]*explorerNode{}
	for _, c := range children {
		byName[c.data.Name] = c
	}
	if n := byName["PK_Orders"]; n == nil || n.data.IsEnabled || !indexClustered(n.data.IndexType) ||
		n.label != "PK_Orders (Clustered, Unique, Disabled)" {
		t.Errorf("disabled clustered index: %+v", n)
	}
	if n := byName["IX_Orders_CustomerID"]; n == nil || !n.data.IsEnabled || indexClustered(n.data.IndexType) || n.data.IsHypothetical {
		t.Errorf("plain index: %+v", n)
	}
	if n := byName["_dta_index_Orders_5"]; n == nil || !n.data.IsHypothetical {
		t.Errorf("hypothetical index: %+v", n)
	}
}

// indexMenuLabels is node's menu, as labels, under a principal granted ALTER
// on Sales.Orders only (the probe fixture withholds ALTER on the Sales schema).
func indexMenuLabels(t *testing.T, data nodeData) map[string]bool {
	t.Helper()
	sc := objectProbedConn(t, "appdb", []string{"Sales.Orders"}, nil)
	data.Type, data.DBName, data.conn = NodeIndex, "appdb", sc
	out := map[string]bool{}
	for _, it := range (&App{}).nodeMenuItems(&explorerNode{data: data}) {
		if it.Label != "" {
			out[it.Label] = it.Enabled == nil || it.Enabled()
		}
	}
	return out
}

// An enabled index offers all three verbs; a disabled one only the Rebuild
// that enables it (REORGANIZE on it fails, Msg 1973); a hypothetical or hash
// index none. Each is gated on the parent table: ALTER INDEX checks ALTER on
// it, so a principal granted ALTER on one table keeps the items there and
// loses them on another's index, even one named after the granted table.
func TestIndexMenuOffersWhatItsStateAllows(t *testing.T) {
	verbs := []string{"Rebuild...", "Reorganize...", "Disable...", "Rebuild (enables it)..."}
	for _, c := range []struct {
		what string
		data nodeData
		want []string
	}{
		{"enabled", nodeData{Schema: "Sales", Name: "IX", TableName: "Orders", IsEnabled: true, IndexType: "NONCLUSTERED"}, verbs[:3]},
		{"disabled", nodeData{Schema: "Sales", Name: "IX", TableName: "Orders", IndexType: "NONCLUSTERED"}, verbs[3:]},
		{"hypothetical", nodeData{Schema: "Sales", Name: "IX", TableName: "Orders", IsEnabled: true, IsHypothetical: true}, nil},
		{"hash", nodeData{Schema: "Sales", Name: "IX", TableName: "Orders", IsEnabled: true, IndexType: "NONCLUSTERED HASH"}, nil},
	} {
		t.Run(c.what, func(t *testing.T) {
			got := indexMenuLabels(t, c.data)
			for _, v := range verbs {
				enabled, present := got[v]
				switch want := slices.Contains(c.want, v); {
				case want && !present:
					t.Errorf("%q missing; menu %v", v, got)
				case want && !enabled:
					t.Errorf("%q withheld on an index of the table the principal may alter", v)
				case !want && present:
					t.Errorf("%q offered; menu %v", v, got)
				}
			}
			if !got["Properties..."] {
				t.Error("Properties... missing")
			}
		})
	}
	other := indexMenuLabels(t, nodeData{Schema: "Sales", Name: "Orders", TableName: "Customers", IsEnabled: true, IndexType: "NONCLUSTERED"})
	for _, v := range verbs[:3] {
		if other[v] {
			t.Errorf("%q offered on another table's index — the gate asked about the index, not its table", v)
		}
	}
}

// Each verb confirms, then sends its ALTER INDEX naming the index and the
// table it is on; a declined confirmation sends nothing.
func TestIndexMaintenanceIssuesItsStatement(t *testing.T) {
	for _, c := range []struct {
		verb       indexVerb
		wantStmt   string
		wantStatus string
		clustered  bool
	}{
		{indexRebuild, "ALTER INDEX [IX_Orders_CustomerID] ON [sales].[Orders] REBUILD", "Index [IX_Orders_CustomerID] on [sales].[Orders] rebuilt", false},
		{indexReorganize, "ALTER INDEX [IX_Orders_CustomerID] ON [sales].[Orders] REORGANIZE", "Index [IX_Orders_CustomerID] on [sales].[Orders] reorganized", false},
		{indexDisable, "ALTER INDEX [IX_Orders_CustomerID] ON [sales].[Orders] DISABLE", "Index [IX_Orders_CustomerID] on [sales].[Orders] disabled", false},
		{indexDisable, "ALTER INDEX [IX_Orders_CustomerID] ON [sales].[Orders] DISABLE", "Index [IX_Orders_CustomerID] on [sales].[Orders] disabled", true},
	} {
		for _, confirm := range []bool{true, false} {
			t.Run(c.wantStatus, func(t *testing.T) {
				a := newTestApp()
				index := plainIndex()
				if c.clustered {
					index.typeDesc = "CLUSTERED"
				}
				sc, inst := newGConn(t,
					dbByNameResp(idxDatabase, 5),
					idxTableResp(),
					idxListResp("IX_Orders_CustomerID", 3, index),
					idxColumnsResp([]driver.Value{int64(3), "CustomerID", false, false}),
				)
				node := opTestNode(sc, NodeIndex, idxSchema, "IX_Orders_CustomerID", idxTable)
				node.data.IsEnabled, node.data.IndexType = true, gosmo.IndexType(index.typeDesc)
				a.detailBrowser = NewDetailBrowser("Details")
				related := map[*explorerNode]bool{}
				for _, data := range []nodeData{
					{Type: NodeTable, DBName: idxDatabase, Schema: idxSchema, Name: idxTable},
					{Type: NodeTable, DBName: idxDatabase, Schema: "other", Name: idxTable},
					{Type: NodeTable, DBName: "otherdb", Schema: idxSchema, Name: idxTable},
					{Type: NodeKeys, DBName: idxDatabase, Schema: idxSchema, Name: idxTable},
					{Type: NodeStatistics, DBName: idxDatabase, Schema: idxSchema, Name: idxTable},
					{Type: NodeKeys, DBName: idxDatabase, Schema: idxSchema, Name: "Child"},
					{Type: NodeIndexes, DBName: idxDatabase, Schema: idxSchema, Name: "vOrders", OnView: true},
					{Type: NodeKeys, DBName: "otherdb", Schema: idxSchema, Name: idxTable},
				} {
					for _, conn := range []*db.ServerConn{sc, {}} {
						data.conn = conn
						n := &explorerNode{data: data}
						a.detailBrowser.cache[n] = &detailResult{}
						related[n] = confirm && conn == sc && data.DBName == idxDatabase &&
							(data.Type == NodeTable && data.Schema == idxSchema && data.Name == idxTable ||
								data.Type != NodeTable && c.verb != indexReorganize &&
									(data.Name == idxTable || c.verb == indexDisable && (data.Type == NodeKeys || c.clustered && data.OnView)))
					}
				}

				a.maintainIndex(sc, node, c.verb)
				if !confirm {
					a.confirmDialog().HandleKey(esc())
					if a.confirmDialog().Visible() {
						t.Fatal("Escape left the confirmation open")
					}
					if stmts := inst.StatementsIn(idxDatabase); len(stmts) != 0 {
						t.Errorf("declined, yet sent %q", stmts)
					}
					for n := range related {
						if _, cached := a.detailBrowser.cache[n]; !cached {
							t.Error("declining maintenance invalidated a related cache")
						}
					}
					return
				}
				answerConfirm(t, a, false)
				waitAndDrain(t, a)

				stmts := inst.StatementsIn(idxDatabase)
				if !slices.ContainsFunc(stmts, func(s string) bool { return strings.Contains(s, c.wantStmt) }) {
					t.Errorf("statements = %q, want one containing %q", stmts, c.wantStmt)
				}
				if a.statusText != c.wantStatus {
					t.Errorf("status = %q, want %q", a.statusText, c.wantStatus)
				}
				for n, stale := range related {
					if _, cached := a.detailBrowser.cache[n]; cached == stale {
						t.Errorf("related folder %v %s cached=%v, want %v", n.data.Type, n.data.Name, cached, !stale)
					}
				}
			})
		}
	}
}

func TestIndexMaintenanceFailureAndCancellationPreserveTruthfulState(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		t.Run(map[bool]string{false: "server failure", true: "cancel in flight"}[canceled], func(t *testing.T) {
			a := newTestApp()
			hold := make(chan struct{})
			defer close(hold)
			write := fakeResponse{match: "ALTER INDEX", err: errors.New("maintenance denied")}
			if canceled {
				write.err, write.blockExec = nil, hold
			}
			sc, inst := newGConn(t, write, dbByNameResp(idxDatabase, 5), idxTableResp(),
				idxListResp("IX_Orders_CustomerID", 3, plainIndex()),
				idxColumnsResp([]driver.Value{int64(3), "CustomerID", false, false}))
			addTestConnOf(a, sc)
			root := a.explorer.Selected()
			root.Expanded = true
			folder := &explorerNode{label: "Indexes", data: nodeData{
				Type: NodeIndexes, DBName: idxDatabase, Schema: idxSchema, Name: idxTable, conn: sc}}
			a.explorer.SetChildren(root, []*explorerNode{folder})
			node := opTestNode(sc, NodeIndex, idxSchema, "IX_Orders_CustomerID", idxTable)
			node.data.IsEnabled, node.data.IndexType = true, "NONCLUSTERED"
			a.explorer.SetChildren(folder, []*explorerNode{node})
			a.detailBrowser = a.newDetailBrowser()
			defer a.detailBrowser.Close()
			summary := tablePaneNode(nodeData{conn: sc})
			unrelated := tablePaneNode(nodeData{conn: sc})
			unrelated.data.Name = "Other"
			for _, n := range []*explorerNode{node, summary, unrelated} {
				a.detailBrowser.cache[n] = &detailResult{}
			}

			a.maintainIndex(sc, node, indexRebuild)
			answerConfirm(t, a, false)
			if canceled {
				waitForStatement(t, inst, "ALTER INDEX")
				a.progressDialog().HandleKey(escapeKey())
			}
			waitAndDrain(t, a)
			if a.progressDialog().Visible() || a.progressDialog().Running() {
				t.Fatal("completed maintenance left the progress dialog running")
			}
			want := "maintenance denied"
			if canceled {
				want = "cancelled"
			}
			if !strings.Contains(a.statusText, want) || strings.Contains(a.statusText, "rebuilt") {
				t.Fatalf("failed maintenance reported success: %q", a.statusText)
			}
			if folder.Loaded == canceled || node.Retired() != canceled ||
				(a.detailBrowser.cache[summary] == nil) != canceled || a.detailBrowser.cache[unrelated] == nil {
				t.Fatal("cancellation did not reload uncertain state, or failure invalidated unchanged/unrelated state")
			}
			if !canceled && a.detailBrowser.cache[node] == nil {
				t.Fatal("a rejected maintenance operation evicted the unchanged index")
			}
		})
	}
}

// Disabling a clustered index is the one verb that takes data offline, and
// what it takes differs by what the index is on; the confirmation has to say
// which. A rebuild of a clustered index blocks reads too, not only writes.
func TestIndexVerbPromptSaysWhatAClusteredIndexTakes(t *testing.T) {
	table := nodeData{Schema: "sales", Name: "PK", TableName: "Orders", IsEnabled: true, IndexType: "CLUSTERED"}
	view := table
	view.OnView, view.TableName = true, "vOrders"
	nonclustered := table
	nonclustered.IndexType = "NONCLUSTERED"

	for _, c := range []struct {
		what    string
		data    nodeData
		verb    indexVerb
		want    string
		mustNot string
	}{
		{"table clustered disable", table, indexDisable, "takes [sales].[Orders] offline", "materialized"},
		{"view clustered disable", view, indexDisable, "materialized data is deleted", "offline"},
		{"nonclustered disable", nonclustered, indexDisable, "queries stop using it", "offline"},
		{"clustered rebuild", table, indexRebuild, "every read and write of", "That enables it"},
		{"nonclustered rebuild", nonclustered, indexRebuild, "blocking writes to", "every read"},
	} {
		_, prompt := indexVerbPrompt(c.data, c.verb)
		if !strings.Contains(prompt, c.want) || strings.Contains(prompt, c.mustNot) {
			t.Errorf("%s: prompt %q, want %q and not %q", c.what, prompt, c.want, c.mustNot)
		}
	}
	disabled := nonclustered
	disabled.IsEnabled = false
	if _, prompt := indexVerbPrompt(disabled, indexRebuild); !strings.Contains(prompt, "That enables it") {
		t.Errorf("a disabled index's rebuild prompt %q does not say it enables the index", prompt)
	}
}

// Rebuild All Indexes opens gosmo's RebuildAllIndexesScript: the one ALTER
// INDEX ALL off Fabric, reading nothing; on SQL database in Fabric, which
// refuses ALL, one ALTER INDEX per index (the hypothetical one left out), and
// nothing for a heap. A view's folder (OnView) scripts the view.
func TestRebuildAllIndexesScript(t *testing.T) {
	ctx := context.Background()
	table := nodeData{Type: NodeIndexes, Schema: "Sales", Name: "Orders", DBName: "appdb"}
	view := table
	view.Name, view.OnView = "vTotals", true

	sc, f := newGConn(t)
	for _, n := range []nodeData{table, view} {
		got, err := rebuildAllIndexesScript(ctx, sc, n)
		if want := "ALTER INDEX ALL ON [Sales].[" + n.Name + "] REBUILD"; err != nil || got != want {
			t.Errorf("on-prem %s: %q, %v; want %q", n.Name, got, err, want)
		}
	}
	for _, q := range f.Queries() {
		if strings.Contains(q.Text, "sys.indexes") {
			t.Errorf("on-prem read the indexes: %s", q.Text)
		}
	}

	fabric := func(rows ...[]driver.Value) string {
		t.Helper()
		sc, _ := newGConnWith(t, func(i *gosmotest.Info) { i.EngineEdition = gosmo.EngineFabricSQLDatabase },
			fakeResponse{match: "LEFT   JOIN sys.indexes i", cols: 4, rows: rows})
		got, err := rebuildAllIndexesScript(ctx, sc, table)
		if err != nil {
			t.Fatalf("Fabric: %v", err)
		}
		return got
	}
	got := fabric(
		[]driver.Value{int64(42), "PK_Orders", false, false},
		[]driver.Value{int64(42), "IX_Orders_CustomerID", true, false},
		[]driver.Value{int64(42), "_dta_hyp", false, true},
	)
	want := "ALTER INDEX [PK_Orders] ON [Sales].[Orders] REBUILD;\nALTER INDEX [IX_Orders_CustomerID] ON [Sales].[Orders] REBUILD;"
	if got != want {
		t.Errorf("Fabric:\n%s\nwant\n%s", got, want)
	}
	if got := fabric([]driver.Value{int64(42), nil, false, false}); got != "" {
		t.Errorf("Fabric heap: %q, want empty", got)
	}
}
