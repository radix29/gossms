package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"testing"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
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
		fakeResponse{match: "sys.dm_os_sys_memory", cols: 4})
	a := newTestApp()
	addTestConnOf(a, sc)
	root := a.explorer.Selected()
	root.Expanded = true
	node := &explorerNode{label: "Files", data: nodeData{Type: NodeExternalDataSource, DBName: propTypeDB, Name: "Files", conn: sc}}
	a.explorer.SetChildren(root, []*explorerNode{node})
	db := a.newDetailBrowser()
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
	if !db.OnRowEnter(0) {
		t.Fatal("Enter on a folder did not drill")
	}
	if r := db.grid.Row(0); len(r) == 0 || r[0] != "Loading..." || db.OnRowEnter(0) {
		t.Errorf("while drilling row 0 is %v, want an inert Loading... label", r)
	}
	drainUntil(t, a, rowsAre("a.parquet"), "the subfolder's listing")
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
}
