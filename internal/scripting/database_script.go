package scripting

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/radix29/gosmo"
)

// DatabaseScript is what WriteDatabase scripts.
type DatabaseScript struct {
	// Schema writes the CREATE statements, Data the tables' rows; at least
	// one is set.
	Schema, Data bool
	// Permissions adds the principals and every GRANT/DENY; Schema only.
	Permissions bool
	// Select picks the objects; nil is every one. With Data it picks tables,
	// asked with Kind gosmo.ScriptedTable.
	Select func(gosmo.ScriptedObject) bool
	// Progress, if not nil, is called on the caller's goroutine with the
	// percentage done and what is being done.
	Progress func(pct int, what string)
}

// DataHeader is a data script's caveat: gosmo reads each table in its own
// statement.
const DataHeader = "-- The rows were read one table after another: changes made meanwhile can leave\n" +
	"-- them inconsistent between tables.\n"

// schemaDataHeader is DatabaseObjectsHeader for a script that has the data.
const schemaDataHeader = "-- Not scripted: server-level objects, system objects, CLR assemblies,\n" +
	notScriptedTail

// WriteDatabase writes dbName's script to w: the database context, what it
// leaves out, then the objects, their data, or both (gosmo's
// ScriptDatabaseObjectList, WriteTableData, WriteDatabaseObjectsWithData). The
// data is streamed. The result's Text is empty. On an error w holds part of a
// script.
func WriteDatabase(ctx context.Context, srv *gosmo.Server, dbName string, o DatabaseScript, w io.Writer) (*DatabaseObjectsResult, error) {
	d, err := srv.DatabaseByName(ctx, dbName)
	if err != nil {
		return nil, err
	}
	progress := o.Progress
	if progress == nil {
		progress = func(int, string) {}
	}
	opts := gosmo.DefaultScriptOptions()
	opts.Verb = gosmo.ScriptCreate
	s := gosmo.NewScripter(d, opts)

	// Of a script with both, each takes half the percentage.
	share, dataFrom := 100, 0
	if o.Schema && o.Data {
		share, dataFrom = 50, 50
	}
	objects := gosmo.ObjectScriptOptions{IncludePermissions: o.Permissions, Select: o.Select, Progress: func(done, total int) {
		pct := share
		if total > 0 {
			pct = done * share / total
		}
		progress(pct, fmt.Sprintf("%d of %d objects", done, total))
	}}
	data := gosmo.DataScriptOptions{Progress: func(p gosmo.DataProgress) {
		pct := share
		if p.Tables < p.TotalTables {
			// TotalRows is an estimate, which the rows may pass.
			pct = int(min(p.Rows*int64(share)/max(p.TotalRows, 1), int64(share)-1))
		}
		what := fmt.Sprintf("%d rows, %d of %d tables", p.Rows, p.Tables, p.TotalTables)
		if p.Table != "" {
			what += ": " + gosmo.QualifiedName(p.Schema, p.Table)
		}
		progress(dataFrom+pct, what)
	}}

	header := DatabaseObjectsHeader
	switch {
	case o.Schema && o.Data:
		header = schemaDataHeader + DataHeader
	case o.Data:
		header = DataHeader
	}
	if _, err := io.WriteString(w, s.DatabaseContext()+header); err != nil {
		return nil, err
	}

	res := &DatabaseObjectsResult{}
	var objs *gosmo.DatabaseObjectScript
	var rows *gosmo.DataScript
	switch {
	case o.Schema && o.Data:
		objs, rows, err = s.WriteDatabaseObjectsWithData(ctx, w, objects, data)
	case o.Data:
		if o.Select != nil {
			data.Select = func(schema, name string) bool {
				return o.Select(gosmo.ScriptedObject{Kind: gosmo.ScriptedTable, Schema: schema, Name: name})
			}
		}
		rows, err = s.WriteTableData(ctx, w, data)
	default:
		if objs, err = s.ScriptDatabaseObjectList(ctx, objects); err == nil {
			_, err = io.WriteString(w, objs.String())
		}
	}
	if err != nil {
		return nil, err
	}
	if objs != nil {
		res.Objects, res.Notes = countScripted(objs.Objects)
		res.Warnings = objs.Warnings
	}
	if rows != nil {
		res.Rows = rows.Rows()
		res.Warnings = append(res.Warnings, rows.Warnings...)
		for _, t := range rows.Tables {
			if t.Note == "" {
				res.DataTables++
			}
		}
	}
	return res, nil
}

// WriteTableData writes one table's rows to w as INSERT statements (gosmo's
// WriteTableData). A table whose data gosmo leaves out is an error saying why.
func WriteTableData(ctx context.Context, srv *gosmo.Server, dbName, schema, table string, progress func(pct int, what string), w io.Writer) (*DatabaseObjectsResult, error) {
	d, err := srv.DatabaseByName(ctx, dbName)
	if err != nil {
		return nil, err
	}
	s := gosmo.NewScripter(d, gosmo.DefaultScriptOptions())
	if _, err := io.WriteString(w, s.DatabaseContext()); err != nil {
		return nil, err
	}
	r, err := s.WriteTableData(ctx, w, gosmo.DataScriptOptions{
		Select: func(sch, n string) bool { return sch == schema && n == table },
		Progress: func(p gosmo.DataProgress) {
			if progress != nil {
				pct := 100
				if p.Tables < p.TotalTables {
					pct = int(min(p.Rows*100/max(p.TotalRows, 1), 99))
				}
				progress(pct, fmt.Sprintf("%d rows", p.Rows))
			}
		},
	})
	switch {
	case err != nil:
		return nil, err
	case len(r.Tables) == 0:
		return nil, fmt.Errorf("table %s was not found", gosmo.QualifiedName(schema, table))
	case r.Tables[0].Note != "":
		return nil, errors.New("not scripted: " + r.Tables[0].Note)
	}
	return &DatabaseObjectsResult{Rows: r.Rows(), DataTables: 1, Warnings: r.Warnings}, nil
}

// SelectableObjects lists what WriteDatabase's Select may pick: every object
// that is not part of another. A table's foreign keys, edge constraints and
// triggers are left out; Selection has them follow their table.
func SelectableObjects(ctx context.Context, srv *gosmo.Server, dbName string) ([]gosmo.ScriptedObject, error) {
	d, err := srv.DatabaseByName(ctx, dbName)
	if err != nil {
		return nil, err
	}
	return gosmo.NewScripter(d, gosmo.DefaultScriptOptions()).ListDatabaseObjects(ctx, gosmo.ObjectScriptOptions{Kinds: []gosmo.ScriptedKind{
		gosmo.ScriptedSchema, gosmo.ScriptedPartitionFunction, gosmo.ScriptedPartitionScheme,
		gosmo.ScriptedXMLSchemaCollection, gosmo.ScriptedRule, gosmo.ScriptedDefault, gosmo.ScriptedType,
		gosmo.ScriptedTableType, gosmo.ScriptedSequence, gosmo.ScriptedTable, gosmo.ScriptedFunction,
		gosmo.ScriptedView, gosmo.ScriptedProcedure, gosmo.ScriptedSynonym, gosmo.ScriptedDatabaseTrigger,
	}})
}

// Selection is the DatabaseScript.Select for objects picked from
// SelectableObjects: them, the foreign keys, edge constraints and triggers of
// the picked tables and views, and the schemas that hold them.
func Selection(picked []gosmo.ScriptedObject) func(gosmo.ScriptedObject) bool {
	type key struct {
		kind         gosmo.ScriptedKind
		schema, name string
	}
	keep := map[key]bool{}
	for _, o := range picked {
		keep[key{o.Kind, o.Schema, o.Name}] = true
		if o.Schema != "" {
			keep[key{gosmo.ScriptedSchema, "", o.Schema}] = true
		}
	}
	return func(o gosmo.ScriptedObject) bool {
		switch o.Kind {
		case gosmo.ScriptedForeignKey, gosmo.ScriptedEdgeConstraint, gosmo.ScriptedTrigger:
			return keep[key{gosmo.ScriptedTable, o.Schema, o.Table}] || keep[key{gosmo.ScriptedView, o.Schema, o.Table}]
		}
		return keep[key{o.Kind, o.Schema, o.Name}]
	}
}
