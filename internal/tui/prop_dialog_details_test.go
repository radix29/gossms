package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"

	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/db"
)

// A saved Properties change must drop the Details pane's cached view of what
// it edited — the node the dialog was opened over, its parent folder and its
// children — or the pane keeps listing pre-edit values until ⟳ (B8: a symmetric
// key's removed password still shown after OK). Script Changes writes nothing,
// so it must leave the cache alone.
func TestPropDialogApplyStalesTheDetailsItEdited(t *testing.T) {
	folder := &explorerNode{label: "Symmetric Keys"}
	key := &explorerNode{label: "k1", explorerItem: explorerItem{Parent: folder}}
	child := &explorerNode{label: "child", explorerItem: explorerItem{Parent: key}}
	sibling := &explorerNode{label: "k2", explorerItem: explorerItem{Parent: folder}}
	all := []*explorerNode{folder, key, child, sibling}

	setup := func() (*App, *PropDialog) {
		a := newTestApp()
		a.detailBrowser = NewDetailBrowser("Details")
		for _, n := range all {
			a.detailBrowser.cache[n] = &detailResult{}
		}
		d := newSheetDialog(t, []propPage{{title: "Encryption"}},
			map[int]propApply{0: func(context.Context) error { return nil }}, nil)
		d.app = a
		d.ctx = context.Background()
		d.detailNode = key
		return a, d
	}

	a, d := setup()
	d.runApply(true)
	drainUntil(t, a, func() bool { return !d.Applying() }, "the apply to report back")
	for _, n := range []*explorerNode{folder, key, child} {
		if _, ok := a.detailBrowser.cache[n]; ok {
			t.Errorf("%s: still cached after Apply", n.label)
		}
	}
	if _, ok := a.detailBrowser.cache[sibling]; !ok {
		t.Error("an unrelated sibling's cache entry was dropped")
	}

	a, d = setup()
	d.runScript()
	drainUntil(t, a, func() bool { return !d.Applying() }, "the script run to report back")
	for _, n := range all {
		if _, ok := a.detailBrowser.cache[n]; !ok {
			t.Errorf("%s: cache dropped by Script Changes, which writes nothing", n.label)
		}
	}
}

func TestTableChildSavesStaleRelatedDetailsWithoutReloadingTheTree(t *testing.T) {
	for _, create := range []bool{false, true} {
		t.Run(map[bool]string{false: "Properties Apply", true: "New Index refresh"}[create], func(t *testing.T) {
			a := newTestApp()
			sc := &db.ServerConn{}
			root := a.explorer.AddRoot("testsrv", sc)
			a.detailBrowser = NewDetailBrowser("Details")
			folder := &explorerNode{data: nodeData{Type: NodeIndexes, DBName: "appdb", Schema: "sales", Name: "Orders", conn: sc}}
			index := opTestNode(sc, NodeIndex, "sales", "IX_Orders", "Orders")
			a.explorer.SetChildren(folder, []*explorerNode{index})
			folders := []*explorerNode{folder}
			want := map[*explorerNode]bool{}
			for _, data := range []nodeData{
				{Type: NodeTable, DBName: idxDatabase, Schema: idxSchema, Name: idxTable},
				{Type: NodeTable, DBName: idxDatabase, Schema: "other", Name: idxTable},
				{Type: NodeTable, DBName: "otherdb", Schema: idxSchema, Name: idxTable},
				{Type: NodeKeys, DBName: "appdb", Schema: "sales", Name: "Orders"},
				{Type: NodeStatistics, DBName: "appdb", Schema: "sales", Name: "Orders"},
				{Type: NodeColumns, DBName: "appdb", Schema: "sales", Name: "Orders"},
				{Type: NodeStatistics, DBName: "otherdb", Schema: "sales", Name: "Orders"},
				{Type: NodeStatistics, DBName: "appdb", Schema: "other", Name: "Orders"},
				{Type: NodeStatistics, DBName: "appdb", Schema: "sales", Name: "Other"},
			} {
				for _, conn := range []*db.ServerConn{sc, {}} {
					data.conn = conn
					n := &explorerNode{data: data}
					a.detailBrowser.cache[n] = &detailResult{}
					a.explorer.SetChildren(n, []*explorerNode{{label: "unchanged child"}})
					folders = append(folders, n)
					want[n] = conn == sc && data.DBName == "appdb" && data.Schema == "sales" && data.Name == "Orders"
				}
			}
			a.explorer.SetChildren(root, folders)
			if create {
				d := NewNewIndexDialog(a)
				d.node = folder
				d.refresh(sc)
			} else {
				d := newSheetDialog(t, []propPage{{title: "Options"}},
					map[int]propApply{0: func(context.Context) error { return nil }}, nil)
				d.app, d.ctx, d.detailNode = a, context.Background(), index
				d.runApply(true)
				drainUntil(t, a, func() bool { return !d.Applying() }, "the index apply")
			}
			for n, stale := range want {
				if _, cached := a.detailBrowser.cache[n]; cached == stale {
					t.Errorf("related type=%v db=%s schema=%s object=%s conn=%p cached=%v, want %v",
						n.data.Type, n.data.DBName, n.data.Schema, n.data.Name, n.data.conn, cached, !stale)
				}
				if n.Children[0].Retired() {
					t.Error("a related tree folder was reloaded instead of invalidating only its Details")
				}
			}
		})
	}
}

func TestImmediatePropertiesMaintenanceStalesDetailsWithoutApply(t *testing.T) {
	for _, tc := range []struct {
		page   string
		button string
	}{
		{"Statistic", "Update Statistics"},
		{"Index", "Update Statistics"},
		{"Index", "Rebuild"},
		{"Index", "Reorganize"},
	} {
		for _, superseded := range []bool{false, true} {
			name := tc.page + "/" + tc.button
			if superseded {
				name += "/superseded"
			}
			t.Run(name, func(t *testing.T) {
				a := newTestApp()
				sc, inst := newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(),
					fakeResponse{match: "sys.dm_db_index_physical_stats", db: idxDatabase, cols: 6,
						rows: [][]driver.Value{{"ST_Selected", int64(7), float64(40), int64(100), int64(10), float64(80)}}},
					idxListResp("ST_Selected", 7, plainIndex()), idxColumnsResp(),
					fabricStatisticResponse(false, true), fabricStatisticHeaderResponse("DBCC SHOW_STATISTICS"))
				a.detailBrowser = NewDetailBrowser("Details")
				d := &PropDialog{app: a, ctx: t.Context()}
				objectName := "ST_Selected"
				p := pageIndexFragmentation(d, sc, idxDatabase, idxSchema, idxTable, &objectName)
				if tc.page == "Statistic" {
					p = pageStatisticDetails(d, sc, idxDatabase, idxSchema, idxTable, objectName)
				}
				form, _ := loadPageG(t, p, inst)
				want := map[*explorerNode]bool{}
				for _, data := range []nodeData{
					{Type: NodeTable, DBName: idxDatabase, Schema: idxSchema, Name: idxTable},
					{Type: NodeTable, DBName: "otherdb", Schema: idxSchema, Name: idxTable},
					{Type: NodeTable, DBName: idxDatabase, Schema: "other", Name: idxTable},
					{Type: NodeTable, DBName: idxDatabase, Schema: idxSchema, Name: "Other"},
					{Type: NodeStatistics, DBName: idxDatabase, Schema: idxSchema, Name: idxTable},
					{Type: NodeStatistic, DBName: idxDatabase, Schema: idxSchema, TableName: idxTable, Name: objectName},
					{Type: NodeStatistic, DBName: idxDatabase, Schema: idxSchema, TableName: idxTable, Name: "ST_Other"},
					{Type: NodeKeys, DBName: idxDatabase, Schema: idxSchema, Name: idxTable},
					{Type: NodeIndexes, DBName: idxDatabase, Schema: idxSchema, Name: idxTable},
					{Type: NodeColumns, DBName: idxDatabase, Schema: idxSchema, Name: idxTable},
					{Type: NodeStatistics, DBName: "otherdb", Schema: idxSchema, Name: idxTable},
					{Type: NodeStatistics, DBName: idxDatabase, Schema: "other", Name: idxTable},
					{Type: NodeStatistics, DBName: idxDatabase, Schema: idxSchema, Name: "Other"},
				} {
					for _, conn := range []*db.ServerConn{sc, {}} {
						data.conn = conn
						n := &explorerNode{data: data}
						a.detailBrowser.cache[n] = &detailResult{}
						changed := data.Type == NodeTable ||
							tc.button != "Reorganize" && (data.Type == NodeStatistics || data.Type == NodeStatistic) ||
							tc.button == "Rebuild" && (data.Type == NodeIndexes || data.Type == NodeKeys)
						want[n] = changed && conn == sc && data.DBName == idxDatabase &&
							data.Schema == idxSchema && (data.Name == idxTable || data.TableName == idxTable && data.Name == objectName)
					}
				}
				clickButton(t, form, tc.button)
				busy := staticValue(t, form, "Last action")
				if superseded {
					var cancel context.CancelFunc
					d.ctx, cancel = context.WithCancel(t.Context())
					defer cancel()
				}
				// This page load was synchronous and the action posts exactly one completion.
				waitAndDrain(t, a)
				stmts := strings.Join(inst.StatementsIn(idxDatabase), "\n")
				if !strings.Contains(stmts, "[ST_Selected]") {
					t.Fatalf("the selected object's maintenance did not run: %s", stmts)
				}
				verb := map[string]string{"Rebuild": " REBUILD", "Reorganize": " REORGANIZE", "Update Statistics": "UPDATE STATISTICS"}[tc.button]
				if !strings.Contains(stmts, verb) {
					t.Fatalf("the maintenance button sent the wrong operation: %s", stmts)
				}
				for n, stale := range want {
					if _, cached := a.detailBrowser.cache[n]; cached == stale {
						t.Errorf("related type=%v db=%s schema=%s object=%s conn=%p cached=%v, want %v",
							n.data.Type, n.data.DBName, n.data.Schema, n.data.Name, n.data.conn, cached, !stale)
					}
				}
				if superseded && staticValue(t, form, "Last action") != busy {
					t.Error("the obsolete showing's form was updated by the late completion")
				}
			})
		}
	}
}

func TestPrincipalWritesStaleRelatedDetailsWithoutReloadingTheTree(t *testing.T) {
	const database = "appdb"
	for _, tc := range []struct {
		name string
		open func(*App, *db.ServerConn)
		want []nodeData
		keep []nodeData
	}{
		{"User", func(a *App, sc *db.ServerConn) { a.showUserPropertiesFor(sc, database, "bob") },
			[]nodeData{{Type: NodeDatabaseRoles, DBName: database}, {Type: NodeSchemas, DBName: database}},
			[]nodeData{{Type: NodeDatabaseRoles, DBName: "otherdb"}, {Type: NodeSchemas, DBName: "otherdb"}, {Type: NodeServerRoles}}},
		{"Login", func(a *App, sc *db.ServerConn) { a.showLoginProperties(sc, "bob") },
			[]nodeData{{Type: NodeServerRoles}, {Type: NodeDatabaseRoles, DBName: database},
				{Type: NodeDatabaseRoles, DBName: "otherdb"}, {Type: NodeUsers, DBName: database}},
			[]nodeData{{Type: NodeSchemas, DBName: database}, {Type: NodeIndexes, DBName: database}}},
		{"Role", func(a *App, sc *db.ServerConn) { a.showRolePropertiesFor(sc, database, "readers") },
			[]nodeData{{Type: NodeSchemas, DBName: database}},
			[]nodeData{{Type: NodeSchemas, DBName: "otherdb"}, {Type: NodeServerRoles}}},
		{"Application Role", func(a *App, sc *db.ServerConn) { a.showApplicationRolePropertiesFor(sc, database, "app") },
			[]nodeData{{Type: NodeSchemas, DBName: database}, {Type: NodeDatabaseRoles, DBName: database}},
			[]nodeData{{Type: NodeSchemas, DBName: "otherdb"}, {Type: NodeDatabaseRoles, DBName: "otherdb"}, {Type: NodeServerRoles}}},
		{"New Login", func(a *App, sc *db.ServerConn) {
			d := NewNewLoginDialog(a)
			a.propDialog().onSaved = func() { d.refresh(sc) }
		},
			[]nodeData{{Type: NodeServerRoles}, {Type: NodeDatabaseRoles, DBName: database}, {Type: NodeUsers, DBName: database}},
			[]nodeData{{Type: NodeSchemas, DBName: database}}},
		{"New User", func(a *App, sc *db.ServerConn) {
			d := NewNewUserDialog(a)
			d.node = &explorerNode{data: nodeData{Type: NodeUsers, DBName: database}}
			a.propDialog().onSaved = func() { d.refresh(sc) }
		},
			[]nodeData{{Type: NodeDatabaseRoles, DBName: database}, {Type: NodeSchemas, DBName: database}},
			[]nodeData{{Type: NodeDatabaseRoles, DBName: "otherdb"}, {Type: NodeServerRoles}}},
		{"New Role", func(a *App, sc *db.ServerConn) {
			d := NewNewRoleDialog(a)
			d.node = &explorerNode{data: nodeData{Type: NodeDatabaseRoles, DBName: database}}
			a.propDialog().onSaved = func() { d.refresh(sc) }
		},
			[]nodeData{{Type: NodeSchemas, DBName: database}},
			[]nodeData{{Type: NodeSchemas, DBName: "otherdb"}, {Type: NodeServerRoles}}},
		{"New Application Role", func(a *App, sc *db.ServerConn) {
			d := NewNewApplicationRoleDialog(a)
			d.node = &explorerNode{data: nodeData{Type: NodeApplicationRoles, DBName: database}}
			a.propDialog().onSaved = func() { d.refresh(sc) }
		},
			[]nodeData{{Type: NodeSchemas, DBName: database}, {Type: NodeDatabaseRoles, DBName: database}},
			[]nodeData{{Type: NodeSchemas, DBName: "otherdb"}, {Type: NodeDatabaseRoles, DBName: "otherdb"}, {Type: NodeServerRoles}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, f := newGConn(t)
			f.OnFunc(func(gosmotest.Query) bool { return true }, gosmotest.Fail(errors.New("not scripted: the page load")))
			a := newTestApp()
			installDialog(a, NewPropDialog(a))
			a.connections = append(a.connections, sc)
			a.explorer.AddRoot("testsrv", sc)
			root := a.explorer.Selected()
			a.detailBrowser = NewDetailBrowser("Details")
			want := map[*explorerNode]bool{}
			var folders []*explorerNode
			add := func(data nodeData, stale bool) {
				n := &explorerNode{data: data}
				a.detailBrowser.cache[n] = &detailResult{}
				a.explorer.SetChildren(n, []*explorerNode{{label: "unchanged child"}})
				folders = append(folders, n)
				want[n] = stale
			}
			for _, data := range tc.want {
				data.conn = sc
				add(data, true)
				data.conn = &db.ServerConn{}
				add(data, false)
			}
			for _, data := range tc.keep {
				data.conn = sc
				add(data, false)
			}
			a.explorer.SetChildren(root, folders)
			tc.open(a, sc)
			drainUntil(t, a, func() bool { return len(a.propDialog().pageRuns) == 0 }, "the first page's load")
			a.propDialog().saved()
			for n, stale := range want {
				if _, cached := a.detailBrowser.cache[n]; cached == stale {
					t.Errorf("type=%v database=%q conn=%p cached=%v, want %v", n.data.Type, n.data.DBName, n.data.conn, cached, !stale)
				}
				if n.Children[0].Retired() {
					t.Errorf("related folder %v had its tree reloaded", n.data.Type)
				}
			}
		})
	}
}
