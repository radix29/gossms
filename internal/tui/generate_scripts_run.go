package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/radix29/gokit/fileutil"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/scripting"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/loop"
)

// generate_scripts_run.go runs Generate Scripts and a table's Script Data as
// INSERT: a Background Task with progress and Cancel, under no timeout, that
// writes to a file or opens a query window.
//
// The schema is at least one round trip per object, so a large database takes
// minutes (~25 ms an object on a LAN). It went through generateScript once,
// whose 30 s childFetchTimeout failed any database past about 1,200 modules
// and threw the work away. Data has no bound at all, so it is streamed.

// maxQueryScriptMB caps a script with data opened in a query window: the
// editor holds it whole.
const maxQueryScriptMB = 10

// scriptWriter writes a script to w, reporting progress.
type scriptWriter func(ctx context.Context, w io.Writer, progress func(pct int, what string)) (*scripting.DatabaseObjectsResult, error)

// runDatabaseScript runs Generate Scripts into path, or a query window for "".
func (a *App) runDatabaseScript(sc *db.ServerConn, dbName string, req scripting.DatabaseScript, path string) {
	limit := 0
	if req.Data {
		limit = maxQueryScriptMB << 20
	}
	a.runScriptTask(sc, dbName, "Generate Scripts: "+dbName, path, limit,
		func(ctx context.Context, w io.Writer, progress func(int, string)) (*scripting.DatabaseObjectsResult, error) {
			req.Progress = progress
			return scripting.WriteDatabase(ctx, sc.Server, dbName, req, w)
		})
}

// scriptTableDataItem is a table's "Script Data as INSERT" cascade.
func (a *App) scriptTableDataItem(sc *db.ServerConn, n nodeData) controls.MenuItem {
	run := func(path string) {
		if !a.requireConn(sc) {
			return
		}
		a.runScriptTask(sc, n.DBName, "Script Data: "+gosmo.QualifiedName(n.Schema, n.Name), path, maxQueryScriptMB<<20,
			func(ctx context.Context, w io.Writer, progress func(int, string)) (*scripting.DatabaseObjectsResult, error) {
				return scripting.WriteTableData(ctx, sc.Server, n.DBName, n.Schema, n.Name, progress, w)
			})
	}
	return controls.MenuItem{Label: "Script Data as INSERT", Sub: []controls.MenuItem{
		{Label: "New Query Editor Window", Action: func() { run("") }},
		{Label: "File...", Action: func() { a.fileDialog().ShowSave("Script To File", scriptFileName(n), run) }},
	}}
}

// runScriptTask runs write as a Background Task into path, or into a query
// window on dbName for "", refusing one over limit bytes (0 for none). A file
// is replaced only by a finished script: an error or a cancel leaves what was
// there.
func (a *App) runScriptTask(sc *db.ServerConn, dbName, label, path string, limit int, write scriptWriter) {
	// Parented on the connection, so a disconnect cancels it.
	task, ctx := a.tasks.Start(sc.Server.Context(), label)
	task.Message = "reading the catalog"
	a.setStatus(task.Label + " started — Tools > Background Tasks to follow or cancel it")
	// One postAndWake per object or INSERT would queue thousands of redraws.
	last, at := -1, time.Time{}
	progress := func(pct int, what string) {
		if now := time.Now(); pct != last || now.Sub(at) >= time.Second {
			last, at = pct, now
			a.tasks.Progress(task, pct, what)
		}
	}
	// safegoRepair: only the posted tasks.Finish finishes the task, and a
	// panic past it would leave one the status bar counts as running forever.
	a.safegoRepair("generating scripts", func() { a.tasks.Finish(task, loop.ErrTaskPanicked) }, func() {
		var r *scripting.DatabaseObjectsResult
		var text string
		var err error
		if path != "" {
			r, err = writeScriptFile(ctx, path, progress, write)
		} else {
			buf := &cappedBuilder{limit: limit}
			if r, err = write(ctx, buf, progress); err == nil {
				text = buf.String()
			}
		}
		a.postAndWake(func() {
			a.tasks.Finish(task, err)
			if err != nil {
				return
			}
			msg := scriptedMessage(r)
			if path != "" {
				a.setStatus(msg + " to " + path + r.StatusSuffix())
				return
			}
			a.openQueryWithTextThen(sc, dbName, text, func() { a.setStatus(msg + r.StatusSuffix()) })
		})
	})
}

// writeScriptFile streams write into path through a temp file beside it.
func writeScriptFile(ctx context.Context, path string, progress func(int, string), write scriptWriter) (*scripting.DatabaseObjectsResult, error) {
	f, err := fileutil.CreateStream(path, 0o644)
	if err != nil {
		return nil, err
	}
	defer f.Abort() // nothing after Commit
	r, err := write(ctx, f, progress)
	if err == nil {
		err = ctx.Err() // cancelled with the last row
	}
	if err != nil {
		return nil, err
	}
	return r, f.Commit()
}

// scriptedMessage counts what a script holds: "Scripted 12 objects, 340 rows
// of 5 tables".
func scriptedMessage(r *scripting.DatabaseObjectsResult) string {
	var parts []string
	if r.Objects > 0 || r.DataTables == 0 {
		parts = append(parts, fmt.Sprintf("%d objects", r.Objects))
	}
	if r.DataTables > 0 {
		tables := "tables"
		if r.DataTables == 1 {
			tables = "table"
		}
		parts = append(parts, fmt.Sprintf("%d rows of %d %s", r.Rows, r.DataTables, tables))
	}
	return "Scripted " + strings.Join(parts, ", ")
}

// errScriptTooLarge ends a script that outgrew a query window.
var errScriptTooLarge = errors.New("the script is too large for a query window: script to a file instead")

// cappedBuilder is a strings.Builder that fails past limit bytes (0 for no
// limit), so a large table stops being read rather than filling memory.
type cappedBuilder struct {
	strings.Builder
	limit int
}

func (b *cappedBuilder) Write(p []byte) (int, error) {
	if b.limit > 0 && b.Len()+len(p) > b.limit {
		return 0, errScriptTooLarge
	}
	return b.Builder.Write(p)
}

// WriteString shadows the embedded one, which io.WriteString would find and
// which has no limit.
func (b *cappedBuilder) WriteString(s string) (int, error) { return b.Write([]byte(s)) }
