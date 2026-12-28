package tui

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/scripting"
)

func genScriptsList() []gosmo.ScriptedObject {
	return []gosmo.ScriptedObject{
		{Kind: gosmo.ScriptedSchema, Name: "app"},
		{Kind: gosmo.ScriptedTable, Schema: "app", Name: "Orders"},
		{Kind: gosmo.ScriptedTable, Schema: "app", Name: "Lines"},
		{Kind: gosmo.ScriptedView, Schema: "app", Name: "OrdersView"},
	}
}

func genScriptsOpen(t *testing.T) (*App, *GenerateScriptsDialog) {
	t.Helper()
	sc, _ := newGConn(t, dbByNameResp("appdb", 7))
	a := newTestApp()
	d := NewGenerateScriptsDialog(a)
	d.show(sc, "appdb")
	return a, d
}

// Data defaults to a file, until the user picks an output.
func TestGenerateScriptsDataDefaultsToAFile(t *testing.T) {
	_, d := genScriptsOpen(t)
	d.perms.Edit(true)
	d.content.Edit(genScriptsData)
	if d.output.Selected() != genScriptsToFile {
		t.Error("Data left the output on a query window")
	}
	if req, _ := d.request(); req.Schema || !req.Data || req.Permissions {
		t.Errorf("Data asks for %+v: permissions have no place in it", req)
	}
	d.content.Edit(genScriptsSchema)
	if d.output.Selected() != genScriptsToQuery {
		t.Error("Schema again left the output on File")
	}
	d.output.Edit(genScriptsToFile)
	d.content.Edit(genScriptsBoth)
	d.content.Edit(genScriptsSchema)
	if d.output.Selected() != genScriptsToFile {
		t.Error("the user's own choice of File was undone")
	}
}

func TestGenerateScriptsSelection(t *testing.T) {
	_, d := genScriptsOpen(t)
	if req, msg := d.request(); req.Select != nil || msg != "" {
		t.Errorf("unopened Objects page: Select set %v, message %q; want everything", req.Select != nil, msg)
	}
	p := newGenScriptsObjects(genScriptsList())
	d.objects = p
	if req, _ := d.request(); req.Select != nil {
		t.Error("everything ticked set a Select, which would drop objects created since")
	}

	// Untick what the filter shows, and only that.
	p.grid.Filter.Edit("orders")
	p.tickShown(false)
	if got := p.count.Text(); got != "2 of 4 objects ticked" {
		t.Errorf("count = %q", got)
	}
	p.grid.Filter.Edit("")
	p.kinds.Edit(3) // view
	p.tickShown(true)
	p.kinds.Edit(0)
	req, _ := d.request()
	if req.Select == nil {
		t.Fatal("no Select for a part of the objects")
	}
	for o, want := range map[gosmo.ScriptedObject]bool{
		{Kind: gosmo.ScriptedTable, Schema: "app", Name: "Orders"}:                    false,
		{Kind: gosmo.ScriptedTable, Schema: "app", Name: "Lines"}:                     true,
		{Kind: gosmo.ScriptedView, Schema: "app", Name: "OrdersView"}:                 true,
		{Kind: gosmo.ScriptedForeignKey, Schema: "app", Name: "fk", Table: "Lines"}:   true,
		{Kind: gosmo.ScriptedForeignKey, Schema: "app", Name: "fk2", Table: "Orders"}: false,
		{Kind: gosmo.ScriptedTrigger, Schema: "app", Name: "tr", Table: "OrdersView"}: true,
	} {
		if req.Select(o) != want {
			t.Errorf("%s %s selected = %v, want %v", o.Kind, o.Name, !want, want)
		}
	}

	// A schema unticked still follows a ticked table in it.
	p.tickShown(false)
	p.items[1].ticked = true
	if req, _ = d.request(); !req.Select(gosmo.ScriptedObject{Kind: gosmo.ScriptedSchema, Name: "app"}) {
		t.Error("the schema of a ticked table is left out")
	}

	// Data needs a table.
	p.tickShown(false)
	p.items[3].ticked = true
	d.content.Edit(genScriptsData)
	if _, msg := d.request(); !strings.Contains(msg, "a table") {
		t.Errorf("Data with no table ticked: message %q", msg)
	}
	d.script()
	if !d.Visible() || d.app.fileDialog().Visible() {
		t.Error("Script went ahead with nothing to script")
	}
}

// File asks for the path over the sheet, before anything runs.
func TestGenerateScriptsAsksForTheFileFirst(t *testing.T) {
	a, d := genScriptsOpen(t)
	d.output.Edit(genScriptsToFile)
	d.script()
	if !a.fileDialog().Visible() || !d.Visible() || len(a.tasks.All()) != 0 {
		t.Errorf("save prompt %v, sheet %v, %d tasks; want the prompt over the sheet and nothing running",
			a.fileDialog().Visible(), d.Visible(), len(a.tasks.All()))
	}
}

// The desktop's picker leaves the sheet usable: the choices scripted are those it
// shows when the file is picked.
func TestGenerateScriptsUsesTheChoicesUnderThePicker(t *testing.T) {
	// reads is what the script asked appdb for, whose every answer is an error.
	reads := func(before, under int) []string {
		z := newFakeZenity(t)
		sc, inst := newGConn(t, dbByNameResp("appdb", 7), fakeResponse{db: "appdb", err: errors.New("stop here")})
		a := newTestApp()
		d := NewGenerateScriptsDialog(a)
		d.show(sc, "appdb")
		d.content.Edit(before)
		d.output.Edit(genScriptsToFile)
		d.script()
		d.content.Edit(under)
		z.pick(t, a, filepath.Join(t.TempDir(), "out.sql"))
		if d.Visible() || len(a.tasks.All()) != 1 {
			t.Fatalf("sheet up = %v, %d tasks; want it closed and one", d.Visible(), len(a.tasks.All()))
		}
		drainUntil(t, a, func() bool { return a.tasks.All()[0].Done }, "the task to finish")
		var out []string
		for _, q := range inst.Queries() {
			if q.Database == "appdb" {
				out = append(out, q.Text)
			}
		}
		return out
	}
	schema, data := reads(genScriptsSchema, genScriptsSchema), reads(genScriptsData, genScriptsData)
	if len(schema) == 0 || slices.Equal(schema, data) {
		t.Fatalf("the reads do not tell Schema from Data: %q", schema)
	}
	if got := reads(genScriptsSchema, genScriptsData); !slices.Equal(got, data) {
		t.Errorf("Data chosen under the picker read\n%q\nwant\n%q", got, data)
	}
}

func TestGenerateScriptsRefusesUnderThePicker(t *testing.T) {
	for _, tc := range []struct {
		name  string
		under func(a *App, d *GenerateScriptsDialog)
	}{
		{"sheet reopened", func(_ *App, d *GenerateScriptsDialog) {
			d.Dismiss()
			d.show(d.sc, "appdb")
			d.content.Edit(genScriptsData)
		}},
		{"everything unticked", func(_ *App, d *GenerateScriptsDialog) { d.objects.tickShown(false) }},
		{"objects being read again", func(_ *App, d *GenerateScriptsDialog) { d.cancelLoad = func() {} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			z := newFakeZenity(t)
			a, d := genScriptsOpen(t)
			d.objects = newGenScriptsObjects(genScriptsList())
			d.output.Edit(genScriptsToFile)
			d.script()
			tc.under(a, d)
			z.pick(t, a, filepath.Join(t.TempDir(), "out.sql"))
			if !d.Visible() || len(a.tasks.All()) != 0 {
				t.Errorf("sheet up = %v, %d tasks; want it still up and none", d.Visible(), len(a.tasks.All()))
			}
		})
	}
}

func TestRunScriptTaskFile(t *testing.T) {
	failed := errors.New("read failed")
	for _, tc := range []struct {
		name   string
		err    error
		cancel bool
		want   string
	}{
		{"finished", nil, false, "new"},
		{"failed", failed, false, "old"},
		{"cancelled", nil, true, "old"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, _ := newGConn(t, dbByNameResp("appdb", 7))
			a := newTestApp()
			dir := t.TempDir()
			path := filepath.Join(dir, "out.sql")
			if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
			a.runScriptTask(sc, "appdb", "Script", path, 1, func(ctx context.Context, w io.Writer, _ func(int, string)) (*scripting.DatabaseObjectsResult, error) {
				io.WriteString(w, "new")
				if tc.cancel {
					<-ctx.Done()
				}
				return &scripting.DatabaseObjectsResult{Rows: 3, DataTables: 1}, tc.err
			})
			task := a.tasks.All()[0]
			if tc.cancel {
				task.Cancel()
			}
			drainUntil(t, a, func() bool { return task.Done }, "the task to finish")
			got, _ := os.ReadFile(path)
			if string(got) != tc.want {
				t.Errorf("the file holds %q, want %q", got, tc.want)
			}
			if left, _ := os.ReadDir(dir); len(left) != 1 {
				t.Errorf("%d files in the folder, want no temp file left", len(left))
			}
			if tc.want == "new" && a.statusText != "Scripted 3 rows of 1 table to "+path {
				t.Errorf("status = %q", a.statusText)
			}
			if task.Cancelled != tc.cancel {
				t.Errorf("cancelled = %v", task.Cancelled)
			}
		})
	}
}

func TestRunScriptTaskCapsAQueryWindow(t *testing.T) {
	sc, _ := newGConn(t, dbByNameResp("appdb", 7))
	a := newTestApp()
	a.runScriptTask(sc, "appdb", "Script", "", 10, func(_ context.Context, w io.Writer, _ func(int, string)) (*scripting.DatabaseObjectsResult, error) {
		for range 3 {
			if _, err := io.WriteString(w, "12345"); err != nil {
				return nil, err
			}
		}
		return &scripting.DatabaseObjectsResult{}, nil
	})
	task := a.tasks.All()[0]
	drainUntil(t, a, func() bool { return task.Done }, "the task to finish")
	if !errors.Is(task.Err, errScriptTooLarge) || a.panels.Count() != 0 {
		t.Errorf("err = %v, %d windows; want the size refusal and none", task.Err, a.panels.Count())
	}
}

func TestScriptDataMenuIsForUserTables(t *testing.T) {
	a := newTestApp()
	sql, _ := newGConn(t)
	fabric, _ := newGConnFabric(t, true)
	for _, tc := range []struct {
		name string
		data nodeData
		want bool
	}{
		{"table", nodeData{Type: NodeTable, conn: sql}, true},
		{"system table", nodeData{Type: NodeTable, IsSystem: true, conn: sql}, false},
		{"view", nodeData{Type: NodeView, conn: sql}, false},
		{"warehouse table", nodeData{Type: NodeTable, conn: fabric}, false},
	} {
		tc.data.DBName, tc.data.Schema, tc.data.Name = "appdb", "dbo", "t"
		got := findMenuItem(a.contextMenuItemsForNode(&explorerNode{data: tc.data}), "Script Data as INSERT") != nil
		if got != tc.want {
			t.Errorf("%s: offered = %v, want %v", tc.name, got, tc.want)
		}
	}
}
