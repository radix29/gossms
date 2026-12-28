package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/config"
)

func dataSourceRow(location, credential string) fakeResponse {
	return fakeResponse{match: "FROM   sys.external_data_sources s", cols: 10, rows: [][]driver.Value{{
		"Files", int64(65536), location, "BLOB_STORAGE", "", credential, "", "", "", "",
	}}}
}

func dirRow(dir, name string, isDir bool, size int64) []driver.Value {
	d := int64(0)
	if isDir {
		d = 1
	}
	return []driver.Value{dir + `\` + name, name, d, size, time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)}
}

func TestServerLocalRootAcceptsOnlyCredentiallessHostFolders(t *testing.T) {
	linux := func(i *gosmotest.Info) { i.Version = "Microsoft SQL Server 2022 ... on Linux" }
	cases := []struct {
		linux      bool
		location   string
		credential string
		want       string
	}{
		{false, `C:\data\`, "", `C:\data`},
		{false, `d:/x`, "", `d:\x`},
		{false, `C:\`, "", `C:\`},
		{false, `C:\data`, "Cred", ""},
		{false, `\\host\share`, "", ""},
		{false, `https://acct.blob.core.windows.net/c`, "", ""},
		{false, `/var/data`, "", ""},
		{true, `/var/data/`, "", `/var/data`},
		{true, `C:\data`, "", ""},
	}
	for _, c := range cases {
		info := func(*gosmotest.Info) {}
		if c.linux {
			info = linux
		}
		sc, _ := newGConnWith(t, info)
		got, ok := serverLocalRoot(sc, &gosmo.ExternalDataSource{Location: c.location, Credential: c.credential})
		if got != c.want || ok != (c.want != "") {
			t.Errorf("linux=%v %q cred=%q: got %q %v, want %q", c.linux, c.location, c.credential, got, ok, c.want)
		}
	}
	// Fabric DW reads no host disk, and has no SINGLE_CLOB to read it with.
	fabric, _ := newGConnFabric(t, true)
	if got, ok := serverLocalRoot(fabric, &gosmo.ExternalDataSource{Location: `C:\data`}); ok {
		t.Errorf("Fabric DW lists %q", got)
	}
}

// Listing, drill into a folder, /.. back to the Location and /.. to the tree;
// a Location the server cannot list keeps Property/Value under a status line.
func TestExternalDataSourceListsItsFolder(t *testing.T) {
	sc, _ := newTypePropConn(t, dataSourceRow(`C:\data`, ""),
		fakeResponse{match: "sys.dm_os_enumerate_filesystem", arg: `C:\data`, cols: 5, rows: [][]driver.Value{
			dirRow(`C:\data`, "z.csv", false, 2048), dirRow(`C:\data`, "In", true, 0)}},
		fakeResponse{match: "sys.dm_os_enumerate_filesystem", arg: `C:\data\In`, cols: 5, rows: [][]driver.Value{
			dirRow(`C:\data\In`, "a.parquet", false, 10)}},
		// The server node's Details, once /.. selects it.
		fakeResponse{match: "sys.dm_os_sys_memory", cols: 4},
		fakeResponse{match: "sys.dm_os_sys_info", cols: 2},
		fakeResponse{match: "sys.dm_os_volume_stats", cols: 4})
	a := newTestApp()
	addTestConnOf(a, sc)
	root := a.explorer.Selected()
	root.Expanded = true
	node := &explorerNode{label: "Files", data: nodeData{Type: NodeExternalDataSource, DBName: propTypeDB, Name: "Files", conn: sc}}
	a.explorer.SetChildren(root, []*explorerNode{node})
	db := a.newDetailBrowser()
	db.SetBounds(0, 0, 80, 20)
	a.detailBrowser = db
	rowsAre := func(want ...string) func() bool {
		return func() bool {
			var got []string
			for i := range len(db.base.rows) {
				got = append(got, db.grid.Row(i)[0])
			}
			return db.run.Idle() && slices.Equal(got, want)
		}
	}

	db.ShowNodeDetails(a, node)
	if r := db.grid.Row(0); len(r) < 2 || r[1] != "Loading..." {
		t.Errorf("while loading row 0 is %v, want a Loading... label", r)
	}
	drainUntil(t, a, rowsAre("In", "z.csv"), "the Location's listing, folders first")
	if r := db.grid.Row(1); !slices.Equal(r[1:3], []string{"File", "2.0 KB"}) || !db.grid.ShowParentRow {
		t.Errorf("file row %v, /.. shown %v", r, db.grid.ShowParentRow)
	}
	if db.OnRowEnter(1) {
		t.Error("Enter on a file drilled")
	}
	db.grid.SetSelectedRow(0)
	if items := a.detailMenuItems(db); len(items) != 0 {
		t.Errorf("a folder offers %v", items)
	}
	db.grid.SetSelectedRow(1)
	items := a.detailMenuItems(db)
	if len(items) != 1 || items[0].Label != "Query" {
		t.Fatalf("a file offers %v, want Query", items)
	}
	items[0].Action()
	if qp := a.activeQueryPanel(); qp == nil || !strings.Contains(qp.editor.Text(), "OPENROWSET(BULK N'C:\\data\\z.csv',\n                SINGLE_CLOB)") {
		t.Errorf("Query opened %v", qp)
	}
	db.grid.SetSelectedRow(0)
	db.grid.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModShift))
	if items := a.detailMenuItems(db); len(items) != 0 {
		t.Errorf("several rows offer %v", items)
	}
	// Ctrl+click marks the file, Ctrl+click again unmarks it: the cursor stays
	// on the file, but only the folder is selected.
	db.grid.SetSelectedRow(0)
	b := db.grid.Bounds()
	y := b.Y
	for !db.grid.ParentRowAt(b.X+1, y) && y < b.Y+b.H {
		y++
	}
	for range 2 {
		db.grid.HandleMouse(tcell.NewEventMouse(b.X+1, y+2, tcell.Button1, tcell.ModCtrl))
		db.grid.HandleMouse(tcell.NewEventMouse(b.X+1, y+2, tcell.ButtonNone, tcell.ModCtrl))
	}
	if rows := db.grid.SelectedRows(); !slices.Equal(rows, []int{0}) || db.grid.SelectedRow() != 1 {
		t.Fatalf("selected %v, cursor %d: the setup did not hold", rows, db.grid.SelectedRow())
	}
	if items := a.detailMenuItems(db); len(items) != 0 {
		t.Errorf("a selected folder offers %v", items)
	}
	db.grid.SetSelectedRow(0)
	if !db.OnRowEnter(0) {
		t.Fatal("Enter on a folder did not drill")
	}
	if r := db.grid.Row(0); len(r) == 0 || r[0] != "Loading..." || db.OnRowEnter(0) {
		t.Errorf("while drilling row 0 is %v, want an inert Loading... label", r)
	}
	drainUntil(t, a, rowsAre("a.parquet"), "the subfolder's listing")
	up := func() {
		for _, act := range a.detailsStatusActions(db) {
			if act.key == "up" {
				act.Action()
			}
		}
	}
	db.RefreshCurrent(a)
	up() // while C:\data\In reloads: must not climb above the Location
	up()
	if db.extDir != `C:\data\In` {
		t.Errorf("Up while loading moved to %q", db.extDir)
	}
	drainUntil(t, a, func() bool { return db.run.Idle() }, "the reload")
	up()
	drainUntil(t, a, rowsAre("In", "z.csv"), "status-bar Up back at the Location")
	db.OnRowEnter(0)
	drainUntil(t, a, rowsAre("a.parquet"), "the subfolder's listing again")
	db.grid.OnParentClick()
	drainUntil(t, a, rowsAre("In", "z.csv"), "/.. back at the Location")
	if db.extDir != "" || !db.grid.CanNavigateParent() {
		t.Errorf("at the Location extDir=%q; /.. must lead to the tree parent", db.extDir)
	}
	db.grid.OnParentClick()
	if a.explorer.Selected() != root {
		t.Error("/.. at the Location did not select the tree parent")
	}

	// A failing read and a missing path show the properties under a status
	// line; an empty folder that exists lists empty.
	listing := fakeResponse{match: "sys.dm_os_enumerate_filesystem", cols: 5}
	exists := func(file, dir int64) fakeResponse {
		return fakeResponse{match: "xp_fileexist", cols: 3, rows: [][]driver.Value{{file, dir, int64(1)}}}
	}
	for _, c := range []struct {
		name      string
		responses []fakeResponse
		listed    bool
	}{
		{"read fails", []fakeResponse{{match: "sys.dm_os_enumerate_filesystem", err: errors.New("Access is denied")}}, false},
		{"missing", []fakeResponse{listing, exists(0, 0)}, false},
		{"a file", []fakeResponse{listing, exists(1, 0)}, false},
		{"empty folder", []fakeResponse{listing, exists(0, 1)}, true},
	} {
		sc2, _ := newTypePropConn(t, append([]fakeResponse{dataSourceRow(`C:\gone`, "")}, c.responses...)...)
		addTestConnOf(a, sc2)
		gone := &explorerNode{label: "Files", data: nodeData{Type: NodeExternalDataSource, DBName: propTypeDB, Name: "Files", conn: sc2}}
		db.ShowNodeDetails(a, gone)
		drainUntil(t, a, func() bool { return db.run.Idle() && db.grid.Status() != "Loading..." }, c.name)
		failed := len(db.base.rows) > 1 && db.base.rows[0][0] == "Status" && db.base.rows[0][1] == "The content cannot be listed"
		if failed == c.listed || db.grid.ShowParentRow != c.listed {
			t.Errorf("%s: rows %v, /.. shown %v", c.name, db.base.rows, db.grid.ShowParentRow)
		}
	}
	// A subfolder deleted since it was listed lists the Location again.
	sc3, _ := newTypePropConn(t, dataSourceRow(`C:\data`, ""),
		fakeResponse{match: "sys.dm_os_enumerate_filesystem", arg: `C:\data`, cols: 5, rows: [][]driver.Value{dirRow(`C:\data`, "In", true, 0)}},
		fakeResponse{match: "sys.dm_os_enumerate_filesystem", arg: `C:\data\In`, cols: 5}, exists(0, 0))
	addTestConnOf(a, sc3)
	moved := &explorerNode{label: "Files", data: nodeData{Type: NodeExternalDataSource, DBName: propTypeDB, Name: "Files", conn: sc3}}
	db.ShowNodeDetails(a, moved)
	drainUntil(t, a, func() bool { return db.run.Idle() && db.extRoot != "" }, "the Location")
	db.OnRowEnter(0)
	drainUntil(t, a, func() bool { return db.run.Idle() && db.extRoot != "" }, "the deleted folder")
	if db.extDir != "" || len(db.base.rows) != 1 || db.grid.Row(0)[0] != "In" {
		t.Errorf("a deleted folder: extDir %q, rows %v", db.extDir, db.base.rows)
	}
	// One the server may not read says so.
	sc4, _ := newTypePropConn(t, dataSourceRow(`C:\data`, ""),
		fakeResponse{match: "sys.dm_os_enumerate_filesystem", arg: `C:\data`, cols: 5, rows: [][]driver.Value{dirRow(`C:\data`, "In", true, 0)}},
		fakeResponse{match: "sys.dm_os_enumerate_filesystem", arg: `C:\data\In`, err: errors.New("Access is denied")})
	addTestConnOf(a, sc4)
	denied := &explorerNode{label: "Files", data: nodeData{Type: NodeExternalDataSource, DBName: propTypeDB, Name: "Files", conn: sc4}}
	db.ShowNodeDetails(a, denied)
	drainUntil(t, a, func() bool { return db.run.Idle() && db.extRoot != "" }, "the Location")
	db.OnRowEnter(0)
	drainUntil(t, a, func() bool { return db.run.Idle() && db.grid.Status() != "Loading..." }, "the denied folder")
	if r := db.grid.Row(0); r[0] != "Status" {
		t.Errorf("a denied folder: row 0 %v", r)
	}
}

func TestOpenrowsetQueryChoosesOptionsByExtension(t *testing.T) {
	for name, want := range map[string]string{
		"a.CSV": "SINGLE_CLOB)", "a.tsv": "SINGLE_CLOB)", "a.parquet": "SINGLE_BLOB)",
		"a.json": "SINGLE_CLOB)", "a.xlsx": "SINGLE_BLOB)", "README": "SINGLE_BLOB)", "it's.txt": "N'C:\\it''s.txt',\n                SINGLE_CLOB)",
	} {
		if got := openrowsetQuery(`C:\`+name, name); !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// A data source whose Details list a folder shows a folder in the tree.
func TestLocalDataSourceIsAFolderInTheTree(t *testing.T) {
	sc := newFamilyConn(t, fakeResponse{match: "FROM   sys.external_data_sources", cols: 10, rows: [][]driver.Value{
		{"Files", int64(1), `C:\data`, "BLOB_STORAGE", "", "", "", "", "", ""},
		{"S3", int64(2), "s3://bucket/p", "", "", "", "", "", "", ""},
		{"Lake", int64(3), "abfss://c@a.dfs.core.windows.net/p", "NONE", "", "", "", "", "", ""},
	}})
	got := loadFamily(t, sc, NodeExternalDataSources)
	folder := folderIcon(config.IconStyleEmoji, false)
	if len(got) != 3 || !got[0].data.LocalFolder || got[1].data.LocalFolder || !got[2].data.LocalFolder ||
		nodeIcon(got[0].data, config.IconStyleEmoji, false) != folder ||
		nodeIcon(got[1].data, config.IconStyleEmoji, false) == folder {
		t.Fatalf("nodes %+v", got)
	}
	// Where the tree marks folders with "/" instead of an icon, so is this one.
	a := newTestApp()
	for _, style := range []config.IconStyle{config.IconStylePortable, config.IconStyleSymbols} {
		a.cfg.Theme, a.cfg.IconStyle = config.ThemeMC, style
		local, blob := a.explorer.row(got[0], 3), a.explorer.row(got[1], 3)
		if local.Label != "/Files" || local.Icon != 0 || blob.Label != "S3" {
			t.Errorf("%v: rows %+v, %+v", style, local, blob)
		}
	}
}
