package tui

import (
	"slices"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

// wantCells checks grid row's cells, by column, and that it is still the
// selected one: following an edit must not move the cursor.
func wantCells(t *testing.T, g *controls.DataGrid, row int, want map[int]string) {
	t.Helper()
	if g.SelectedRow() != row {
		t.Errorf("row %d is selected after the edit, want %d", g.SelectedRow(), row)
	}
	for col, w := range want {
		if got := g.Row(row)[col]; got != w {
			t.Errorf("row %d column %d shows %q while it is edited, want %q", row, col, got, w)
		}
	}
}

// A list's grid row follows the fields below it as they are edited, on every
// page built that way, not only once the selection moves (C12).
func TestGridRowFollowsTheDetailFields(t *testing.T) {
	t.Run("database files", func(t *testing.T) {
		sc, inst := newGConn(t, filesPageResponses()...)
		f, _ := loadPageG(t, pageDatabaseFiles(sc, "appdb"), inst)
		g := plainGrid(t, f)
		selectGridRow(t, g, 0, "appdb_log")
		editText(t, f, "Logical name", "applog")
		editText(t, f, "Initial size", "4096")
		editRadio(t, f, "Growth by", "Percent")
		editText(t, f, "Growth amount", "15")
		editRadio(t, f, "Max size", "Limited")
		editText(t, f, "Max size limit", "8192")
		wantCells(t, g, 1, map[int]string{0: "applog", 3: "4096 MB", 4: "15%", 5: "8192 MB"})

		// A new file's type and filegroup have handlers of their own.
		editText(t, f, "Logical name", "extra")
		clickButton(t, f, "Add")
		editText(t, f, "Path", "/data/extra.ldf")
		row := g.SelectedRow()
		chooseSelect(t, f, "File type", logFileType)
		wantCells(t, g, row, map[int]string{0: "extra", 1: logFileType, 2: "", 6: "/data/extra.ldf"})
	})

	t.Run("job steps", func(t *testing.T) {
		_, _, f, g := loadJobStepsPage(t)
		selectGridRow(t, g, stepNameCol, "Rebuild indexes")
		editText(t, f, "Step name", "Reindex")
		editSelect(t, f, "Database", unchangedDatabaseItem)
		wantCells(t, g, 1, map[int]string{1: "Reindex", 3: ""})
	})

	t.Run("new job steps", func(t *testing.T) {
		sc, _ := newGConn(t)
		f, _, _ := buildNewJobStepsPage(sc, &njobPrefetch{dbNames: []string{"appdb"}}, func() string { return "j" }, 4)
		editText(t, f, "Step name", "one")
		clickButton(t, f, "New")
		editText(t, f, "Step name", "first")
		editSelect(t, f, "Database", "appdb")
		wantCells(t, plainGrid(t, f), 0, map[int]string{1: "first", 2: "appdb"})
	})

	t.Run("extended properties", func(t *testing.T) {
		_, _, f, g, _ := loadExtPropPage(t)
		selectGridRow(t, g, extPropNameCol, "Owner_Team")
		row := g.SelectedRow()
		editText(t, f, "Value", "Data")
		wantCells(t, g, row, map[int]string{1: "Data"})
	})

	t.Run("user mapping", func(t *testing.T) {
		_, _, f := loadMappingPage(t)
		g := plainGrid(t, f)
		selectGridRow(t, g, mapDatabaseCol, "appdb")
		row := g.SelectedRow()
		editText(t, f, "Default schema", "reporting")
		wantCells(t, g, row, map[int]string{3: "reporting"})
		// Map redraws the grid itself.
		activateGridCell(t, g, mapDatabaseCol, "appdb", mapCheckCol)
		wantCells(t, g, row, map[int]string{3: "reporting"})
	})

	t.Run("new login user mapping", func(t *testing.T) {
		sc, _ := newGConn(t)
		f, _ := buildNewLoginUserMappingPage(sc, &nloginPrefetch{dbRoles: []nloginDBRoles{
			{dbName: "a", schemaNames: []string{"dbo"}},
			{dbName: "b", schemaNames: []string{"dbo", "sales"}},
		}}, func() string { return "l" })
		g := plainGrid(t, f)
		selectGridRow(t, g, mapDatabaseCol, "b")
		editSelect(t, f, "Default schema", "sales")
		wantCells(t, g, 1, map[int]string{3: "sales"})
	})

	t.Run("availability group replicas", func(t *testing.T) {
		_, _, f, g := loadAGGeneralPage(t)
		selectReplica(t, g, agSecondary)
		row := g.SelectedRow()
		editSelect(t, f, "Readable secondary", "ALL")
		editText(t, f, "Session timeout", "25")
		wantCells(t, g, row, map[int]string{5: "ALL", 7: "25"})
	})

	t.Run("availability group backup priorities", func(t *testing.T) {
		_, _, f, g := loadAGBackupPage(t)
		selectReplica(t, g, agSecondary)
		row := g.SelectedRow()
		editText(t, f, "Backup priority", "0")
		wantCells(t, g, row, map[int]string{1: "0", 2: boolStr(true)})
	})

	t.Run("availability group routing", func(t *testing.T) {
		_, _, f, g := loadAGRoutingPage(t)
		selectReplica(t, g, agAsyncPeer)
		row := g.SelectedRow()
		editText(t, f, "Read-only routing URL", "TCP://x:1433")
		editText(t, f, "Read-only routing list", agSecondary)
		wantCells(t, g, row, map[int]string{1: "TCP://x:1433", 2: agSecondary})
	})

	t.Run("new availability group", func(t *testing.T) {
		d := &NewAGDialog{databases: []newAGDatabase{{name: "a"}, {name: "b"}}, replicas: newAGReplicaPair()}
		gridRow, include, _ := d.databaseRows()
		f := propsheet.NewForm(gridRow, include)
		g := plainGrid(t, f)
		selectGridRow(t, g, 0, "b")
		checkRow(t, f, "Include the selected database").Edit(true)
		wantCells(t, g, 1, map[int]string{1: boolStr(true)})

		rows, _ := d.replicaRows(true)
		f = propsheet.NewForm(rows...)
		g = plainGrid(t, f)
		gridKey(t, g, tcell.KeyDown)
		selectRow(t, f, "Seeding mode").Edit(1)
		wantCells(t, g, 1, map[int]string{4: agSeedingModeItems[1]})

		d.forms = make([]*propsheet.Form, 2)
		d.buildBackupPage(&newAGPrefetch{})
		g = plainGrid(t, d.forms[1])
		gridKey(t, g, tcell.KeyDown)
		textRow(t, d.forms[1], "Backup priority").Edit("0")
		wantCells(t, g, 1, map[int]string{1: "0", 2: boolStr(true)})
	})

	t.Run("new index key columns", func(t *testing.T) {
		d := nidxDialog(t, gosmo.IndexTypeNonClustered, nidxTestPrefetch())
		f := d.page(t, "General")
		addKeyColumn(t, f, selectRow(t, f, "Column to add").Items()[0])
		addKeyColumn(t, f, selectRow(t, f, "Column to add").Items()[1])
		g := plainGrid(t, f)
		g.SetSelectedRow(0)
		gridKey(t, g, tcell.KeyDown)
		selectRow(t, f, "Sort order").Edit(1)
		wantCells(t, g, 1, map[int]string{2: nidxSortOrders[1]})
	})

	t.Run("attach database", func(t *testing.T) {
		d := attachTestDialog(t, &db.ServerConn{}, attachTestFiles())
		g := plainGrid(t, d.forms[0])
		gridKey(t, g, tcell.KeyDown)
		textRow(t, d.forms[0], "Path of selected file").Edit(`D:\x.ndf`)
		wantCells(t, g, 1, map[int]string{2: `D:\x.ndf`})
	})

	t.Run("new snapshot", func(t *testing.T) {
		d := &NewSnapshotDialog{files: []gosmo.SnapshotFileSpec{{LogicalName: "a"}, {LogicalName: "b"}}}
		d.forms = make([]*propsheet.Form, 1)
		d.applyFns = make([]propApply, 1)
		d.sc = &db.ServerConn{}
		d.buildPages(&snapshotPrefetch{sources: []string{"src"}, existing: newNameSet("")})
		g := plainGrid(t, d.forms[0])
		gridKey(t, g, tcell.KeyDown)
		textRow(t, d.forms[0], "Path of selected file").Edit("/snap/b.ss")
		wantCells(t, g, 1, map[int]string{1: "/snap/b.ss"})
	})

	t.Run("resource pools", func(t *testing.T) {
		sc, inst := newGConn(t, rgReads(rgConfig(true))...)
		f, _ := loadPageG(t, pageRGPools(sc, &rgModel{}, "reports"), inst)
		g := plainGrid(t, f)
		row := g.SelectedRow()
		editText(t, f, "Maximum CPU %", "61")
		checkRow(t, f, "Automatic scheduler affinity").Edit(false)
		if got := g.Row(row); !slices.Contains(got, "61") || got[len(got)-1] == "Auto" {
			t.Errorf("the pool's row shows %q", got)
		}
	})

	t.Run("workload groups", func(t *testing.T) {
		sc, inst := newGConn(t, rgReads(rgConfig(true))...)
		f, _ := loadPageG(t, pageRGGroups(sc, &rgModel{}, rgFocus{group: "nightly"}), inst)
		g := plainGrid(t, f)
		editSelect(t, f, "Importance", "High")
		editText(t, f, "Maximum DOP", "4")
		wantCells(t, g, g.SelectedRow(), map[int]string{1: "High", 5: "4"})
	})

	t.Run("mail accounts and profiles", func(t *testing.T) {
		sc, inst := newGConn(t, mailPageReads()...)
		f, _ := loadPageG(t, pageMailAccounts(sc, &mailModel{}), inst)
		g := plainGrid(t, f)
		old := g.Row(0)[0]
		editText(t, f, "Account name", "relay9")
		editText(t, f, "E-mail address", "x@y.z")
		editText(t, f, "Port", "2525")
		editRadio(t, f, "Authentication", mailAuthItems[2])
		wantCells(t, g, 0, map[int]string{0: old + " → relay9", 1: "x@y.z", 3: "2525", 5: mailAuthItems[2]})

		sc, inst = newGConn(t, mailPageReads()...)
		f, _ = loadPageG(t, pageMailProfiles(sc, &mailModel{}), inst)
		g = f.Grids()[0]
		editText(t, f, "Description", "nightly mail")
		wantCells(t, g, 0, map[int]string{2: "nightly mail"})
	})
}

// The name field is also what Add names a new item by, so following it must
// not rename the selected one: Add would then find the name taken.
func TestFollowingTheNameFieldDoesNotRenameTheSelectedItem(t *testing.T) {
	check := func(t *testing.T, f *propsheet.Form, g *controls.DataGrid, col int, label, add, selected, other string) {
		t.Helper()
		selectGridRow(t, g, col, selected)
		n := len(columnCells(g, col))
		editText(t, f, label, "brand new")
		clickButton(t, f, add)
		if got := columnCells(g, col); len(got) != n+1 || got[n] != "brand new" || !slices.Contains(got, selected) {
			t.Fatalf("after %s: %q, want %s kept and brand new last", add, got, selected)
		}
		// Refused as listed: the typed name leaves the row it was typed over.
		selectGridRow(t, g, col, selected)
		editText(t, f, label, other)
		clickButton(t, f, add)
		if got := columnCells(g, col); !slices.Contains(got, selected) {
			t.Errorf("after a refused %s: %q, want %s back", add, got, selected)
		}
	}
	t.Run("files", func(t *testing.T) {
		sc, inst := newGConn(t, filesPageResponses()...)
		f, _ := loadPageG(t, pageDatabaseFiles(sc, "appdb"), inst)
		g := plainGrid(t, f)
		check(t, f, g, 0, "Logical name", "Add", "appdb_log", g.Row(0)[0])
	})
	t.Run("job steps", func(t *testing.T) {
		_, _, f, g := loadJobStepsPage(t)
		check(t, f, g, stepNameCol, "Step name", "New", "Rebuild indexes", "Check integrity")
	})
}

// An amount half typed is on the grid only: cleared and left, the row keeps
// what it had rather than the last digits that happened to parse.
func TestAnAmountClearedBeforeMovingOffIsNotKeptHalfTyped(t *testing.T) {
	_, _, f, g := loadAGGeneralPage(t)
	selectReplica(t, g, agSecondary)
	row := g.SelectedRow()
	was := g.Row(row)[7]
	timeout := textRow(t, f, "Session timeout")
	timeout.Edit("7")
	timeout.Edit("")
	selectReplica(t, g, agAsyncPeer)
	if got := g.Row(row)[7]; got != was {
		t.Errorf("the session timeout is %q after typing 7 and clearing it, want %q", got, was)
	}
}

// Ctrl+Z puts the grid back with the fields.
func TestRevertPutsTheFollowingGridRowBack(t *testing.T) {
	_, _, f, g := loadAGRoutingPage(t)
	selectReplica(t, g, agAsyncPeer)
	row := g.SelectedRow()
	was := g.Row(row)[1]
	editText(t, f, "Read-only routing URL", "TCP://x:1433")
	f.Revert()
	if got := g.Row(row)[1]; got != was {
		t.Errorf("the grid shows %q after Revert, want %q", got, was)
	}
}

func columnCells(g *controls.DataGrid, col int) []string {
	var out []string
	for i := 0; g.Row(i) != nil; i++ {
		out = append(out, g.Row(i)[col])
	}
	return out
}
