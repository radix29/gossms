package dataload

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"slices"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/tsql"
)

// load.go runs a load the TUI asks for. The command line's data import, whose
// steps answer with exit codes and a record, drives its own.

// Mapping is a file column and the table column it loads into, nil for none.
type Mapping struct {
	File string
	Col  *gosmo.Column
}

// LoadSpec is a file and how it goes into a Target.
type LoadSpec struct {
	Path    string
	Format  Format
	Options Options
	Columns []Mapping // the file's columns, in its order
	// Truncate empties the table first.
	Truncate bool
	// Bulk tunes the load; KeepNulls is always on.
	Bulk gosmo.BulkOptions
}

// LoadResult is a load that succeeded: the rows stored, and what the file made
// of it that the caller may not expect.
type LoadResult struct {
	Rows     int64
	Warnings []string
}

// EmptiedError is a load that failed after its TRUNCATE, which cannot share
// the load's transaction: the table is empty.
type EmptiedError struct{ Err error }

func (e *EmptiedError) Error() string {
	return e.Err.Error() + " (the table had already been truncated and is empty)"
}
func (e *EmptiedError) Unwrap() error { return e.Err }

// PermissionError is a load the server refused for want of a permission; it
// says "does not exist or you do not have permissions" of a table just read.
type PermissionError struct {
	Hint string // Plan.PermissionHint
	Err  error
}

func (e *PermissionError) Error() string { return e.Hint + " " + e.Err.Error() }
func (e *PermissionError) Unwrap() error { return e.Err }

func refused(err error) bool { return gosmo.IsMissingOrDenied(err) || gosmo.IsPermissionDenied(err) }

// Load runs spec into t: one batch, all or nothing. With Truncate the whole
// file is read and converted first, so a fault in it leaves the table as it
// was; what the server then refuses is an *EmptiedError. progress hears the
// rows read so far, at most every progressEvery.
func Load(ctx context.Context, t *Target, spec LoadSpec, progress func(rows int64)) (LoadResult, error) {
	plan := &Plan{}
	for _, m := range spec.Columns {
		if err := plan.Add(ctx, t, m.File, m.Col); err != nil {
			return LoadResult{}, err
		}
	}
	if spec.Truncate {
		if err := readThrough(ctx, plan, spec); err != nil {
			return LoadResult{}, err
		}
	}
	file, closer, err := spec.open()
	if err != nil {
		return LoadResult{}, err
	}
	defer closer.Close()
	if spec.Truncate {
		if err := t.Table.Truncate(ctx); err != nil {
			if refused(err) {
				err = &PermissionError{"Truncating needs ALTER on the table.", err}
			}
			return LoadResult{}, err
		}
	}
	bc := gosmo.BulkCopy{Schema: t.Table.Schema, Table: t.Table.Name, Columns: plan.LoadColumns(), Options: spec.Bulk}
	bc.Options.KeepNulls = true
	read := &Rows{}
	n, err := t.dbase.BulkInsert(ctx, bc, counted(read.Read(plan, file), read, progress))
	if err != nil {
		if fe, ok := errors.AsType[*FileError](err); ok {
			err = fe // without "bulk insert into ...: reading row n"
		} else if refused(err) {
			err = &PermissionError{plan.PermissionHint(), err}
		}
		if spec.Truncate {
			err = &EmptiedError{err}
		}
		return LoadResult{}, err
	}
	return LoadResult{Rows: n, Warnings: read.Warnings(file, spec.Format)}, nil
}

// open opens the file, which must still have the columns spec maps.
func (s LoadSpec) open() (File, io.Closer, error) {
	file, closer, err := Open(s.Path, s.Format, s.Options)
	if err != nil {
		return nil, nil, err
	}
	if !slices.EqualFunc(file.Columns(), s.Columns, func(name string, m Mapping) bool { return name == m.File }) {
		closer.Close()
		return nil, nil, errors.New("the file's columns are not those it had when it was opened: open it again")
	}
	return file, closer, nil
}

// readThrough reads and converts the whole file, loading nothing.
func readThrough(ctx context.Context, p *Plan, spec LoadSpec) error {
	file, closer, err := spec.open()
	if err != nil {
		return err
	}
	defer closer.Close()
	for _, err := range new(Rows).Read(p, file) {
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// ScriptNote is spec's load into t as a script can say it: a comment, for its
// rows are a TDS stream and not T-SQL.
func ScriptNote(t *Target, spec LoadSpec) string {
	cols := make([]string, 0, len(spec.Columns))
	for _, m := range spec.Columns {
		if m.Col != nil {
			cols = append(cols, m.Col.Name)
		}
	}
	return "-- Then goSSMS bulk-loads the rows of " + tsql.CommentSafe(spec.Path) + " into\n-- " +
		tsql.CommentSafe(fmt.Sprintf("%s (%s)", t.Table.FullName(), SelectList(cols))) +
		"\n-- The rows are sent from this machine, not as T-SQL: running this script does not load them.\n"
}

// progressEvery is the least time between two progress reports.
const progressEvery = 200 * time.Millisecond

// counted is rows reporting read.Count as they are taken.
func counted(rows iter.Seq2[[]any, error], read *Rows, progress func(int64)) iter.Seq2[[]any, error] {
	last := time.Now()
	return func(yield func([]any, error) bool) {
		for r, err := range rows {
			if !yield(r, err) {
				return
			}
			if now := time.Now(); now.Sub(last) >= progressEvery {
				last = now
				progress(read.Count)
			}
		}
	}
}
