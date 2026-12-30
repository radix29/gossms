package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/cli/connect"
	"github.com/radix29/gossms/internal/cli/output"
	"github.com/radix29/gossms/internal/cli/spec"
	"github.com/radix29/gossms/internal/dataload"
)

// data import's options.
const (
	optInFile             = "in-file"
	optInFormat           = "in-format"
	optTruncateFirst      = "truncate-first"
	optNoCheckConstraints = "no-check-constraints"
	optFireTriggers       = "fire-triggers"
	optTablock            = "tablock"
	optDelimiter          = "delimiter"
	optEncoding           = "encoding"
	optHeader             = "header" // given as --no-header
)

func dataImportCommand(d Deps) *spec.Command {
	return &spec.Command{
		Path:    []string{"data", "import"},
		Summary: "Load a .csv, .tsv or .jsonl file into a table (bulk copy)",
		Description: "Streams --in-file into the table through SQL Server's bulk copy, the way bcp and the Import " +
			"wizard load. The file is what data export writes: .csv or .tsv with a header row (NULL an empty " +
			"field, the empty string \"\"; a byte order mark is ignored), or gossms's .jsonl (a _resultSet line, " +
			"one object per row, a _summary line); one result set per file. A .jsonl that is not the whole result — its " +
			"_summary says a limit cut it or its command failed, or a cell ends in --max-col-width's marker, as query " +
			"run -o jsonl writes by default — is exit 2, before any TRUNCATE; one with no _summary loads with a " +
			"warning. A .csv or .tsv carries no such mark. A .csv or .tsv from elsewhere: --delimiter for fields " +
			"separated by another character, --encoding for text that is not UTF-8 (without it, a UTF-16 byte order " +
			"mark is honoured), --no-header for a file whose first row is data. --in-format names the format " +
			"for stdin (--in-file -) or another extension. File columns are matched to the table's by name, " +
			"exactly or else ignoring case; a name the table lacks is exit 2; with --no-header they are the table's " +
			"columns in order, computed, rowversion and GENERATED ALWAYS ones left out, or those --columns names, and " +
			"the file must have as many. The table's columns missing from the " +
			"file take their defaults; computed, rowversion and GENERATED ALWAYS columns in the file are skipped " +
			"with a warning, so an export loads back; an identity column in the file keeps the file's values. " +
			"Each cell is converted to its column's type and checked before it is sent — range, length, scale, " +
			"code page — and the first that fails is exit 2 naming the line and column. sql_variant, CLR " +
			"(geography, geometry, hierarchyid) and Always Encrypted columns are exit 11 before loading. The load " +
			"is one batch, all or nothing: on any failure the table is as it was. NULLs stay NULL (KEEPNULLS); " +
			"CHECK and FOREIGN KEY constraints are checked unless --no-check-constraints; triggers fire only with " +
			"--fire-triggers. Needs --allow write and INSERT on the table (exit 9 without). --truncate-first " +
			"empties the table first (TRUNCATE TABLE): it is ddl, needs ALTER on the table, and needs --confirm " +
			"with the table as given; it cannot share the load's transaction, so a load that then fails leaves " +
			"the table empty. --dry-run reads and converts the whole file and loads nothing. A record — object, " +
			"type, inFile, format, truncateFirst, rows, dryRun (and tsql, the TRUNCATE, on a dry run) — and set " +
			"columns: each file column and the table column it loads (action load or skipped), then the table's " +
			"columns left to their defaults (action default).",
		Args: []spec.Arg{{Name: "table", Help: "The table to load: schema.name, or a name alone when one schema has it",
			Format: "schema.name", Required: true}},
		Options: slices.Concat(ConnectOptions(), writeOptions(), []spec.Option{
			{Name: optInFile, Type: spec.TypeString, Help: "The file to load: .csv, .tsv or .jsonl; - reads stdin (with --in-format)"},
			{Name: optInFormat, Type: spec.TypeEnum, Enum: dataload.Formats,
				Help: "The file's format when its extension does not name one, or for stdin"},
			{Name: optDelimiter, Type: spec.TypeString,
				Help: "What separates a .csv's or .tsv's fields: one ASCII character, or tab (default: the format's)"},
			{Name: optEncoding, Type: spec.TypeString,
				Help: "A .csv's or .tsv's encoding: windows-1252, iso-8859-1, utf-16le...; an unknown name lists them " +
					"(default: by its byte order mark, UTF-8 without one)"},
			{Name: optHeader, Type: spec.TypeBool, Default: "true",
				Help: "The .csv's or .tsv's first row names its columns; --no-header reads it as data"},
			columnsOption("With --no-header: the table columns the file's fields load into, in the file's order, " +
				"comma-separated (default: every column but computed, rowversion and GENERATED ALWAYS ones)"),
			{Name: optTruncateFirst, Type: spec.TypeBool,
				Help: "TRUNCATE TABLE before loading: ddl, needs ALTER on the table and --confirm"},
			{Name: optConfirm, Type: spec.TypeString, Help: "The table, as given: accepts --truncate-first"},
			{Name: optNoCheckConstraints, Type: spec.TypeBool,
				Help: "Do not check CHECK and FOREIGN KEY constraints on the loaded rows (bcp's default; marks them untrusted)"},
			{Name: optFireTriggers, Type: spec.TypeBool, Help: "Fire the table's INSERT triggers"},
			{Name: optTablock, Type: spec.TypeBool, Help: "Take a bulk-update table lock for the load"},
			{Name: optTimeout, Type: spec.TypeInt, Default: strconv.Itoa(defaultTimeout),
				Help: "Seconds the load may take; 0 is no limit"},
		}),
		Class: spec.ClassWrite,
		Run:   d.dataImport,
		Examples: []string{
			"gossms data import -p dev Sales.Customer --in-file customers.csv --allow write --dry-run",
			"gossms data import -p dev Sales.Customer --in-file customers.jsonl --allow write",
			"gossms data import -p dev Sales.Customer --in-file bank.csv --delimiter ';' --encoding windows-1252 --no-header " +
				"--columns CustomerID,Name --allow write",
			"gossms data import -p dev Sales.Customer --in-file customers.csv --truncate-first --confirm Sales.Customer --allow ddl",
		},
	}
}

// importInput is --in-file, its format and how it is written.
type importInput struct {
	path    string // "-" is stdin
	format  dataload.Format
	options dataload.Options
	columns []string // --columns, nil when not given
}

// readImportInput checks --in-file and the options saying how it is written.
func readImportInput(inv *spec.Invocation) (importInput, error) {
	in, err := readImportFormat(inv)
	if err != nil {
		return in, err
	}
	if in.format == dataload.JSONL {
		for _, n := range []string{optDelimiter, optEncoding, optHeader, optColumns} {
			if inv.Given[n] {
				return in, usageError("--"+n+" describes a .csv or .tsv file",
					"A .jsonl is read as gossms writes it: UTF-8, its columns named.")
			}
		}
	}
	if inv.Given[optDelimiter] {
		if in.options.Delimiter, err = dataload.ParseDelimiter(inv.Values[optDelimiter].(string)); err != nil {
			return in, usageError("--delimiter: "+err.Error(), "")
		}
	}
	if inv.Given[optEncoding] {
		in.options.Encoding = strings.ToLower(inv.Values[optEncoding].(string))
		if _, ok := dataload.EncodingByName(in.options.Encoding); !ok {
			return in, usageError(fmt.Sprintf("--encoding %q: not an encoding data import reads", in.options.Encoding),
				"Use one of "+strings.Join(dataload.EncodingNames(), ", ")+".")
		}
	}
	in.options.NoHeader = !inv.Values[optHeader].(bool)
	if inv.Given[optColumns] && !in.options.NoHeader {
		return in, usageError("--columns: only with --no-header", "The header row names the file's columns.")
	}
	in.columns, err = readColumnNames(inv)
	return in, err
}

// readImportFormat checks --in-file and settles its format: --in-format, or
// the extension.
func readImportFormat(inv *spec.Invocation) (importInput, error) {
	if !inv.Given[optInFile] {
		return importInput{}, usageError("data import needs --in-file",
			"Name the file to load (.csv, .tsv or .jsonl), or - for stdin with --in-format.")
	}
	in := importInput{path: inv.Values[optInFile].(string)}
	if in.path == "" {
		return in, usageError("--in-file: empty path", "")
	}
	if inv.Given[optInFormat] {
		in.format = dataload.Format(inv.Values[optInFormat].(string))
		return in, nil
	}
	if in.path == "-" {
		return in, usageError("--in-file -: stdin has no extension to name its format", "Add --in-format csv, tsv or jsonl.")
	}
	if f, ok := dataload.FormatOf(in.path); ok {
		in.format = f
		return in, nil
	}
	switch strings.ToLower(filepath.Ext(in.path)) {
	case ".json":
		return in, usageError("--in-file "+in.path+": .json is not imported",
			"Export to .jsonl instead — the same rows, one per line, which a load streams.")
	default:
		return in, usageError("--in-file "+in.path+": the extension names no format",
			"Use .csv, .tsv or .jsonl, or add --in-format.")
	}
}

// openImportFile opens in and reads its header. The caller closes the
// returned closer. checkWhole reads a .jsonl to its end first, so that one
// that is not the whole result is refused here.
func openImportFile(ctx context.Context, inv *spec.Invocation, in importInput, checkWhole bool) (dataload.File, io.Closer, error) {
	var r io.Reader
	var closer io.Closer = io.NopCloser(nil)
	if in.path == "-" {
		if inv.Stdin == nil {
			return nil, closer, usageError("--in-file -: no stdin to read", "")
		}
		r = inv.Stdin
	} else {
		f, err := os.Open(in.path)
		if err != nil {
			return nil, closer, usageError(fmt.Sprintf("--in-file %s: %v", in.path, errors.Unwrap(err)), "")
		}
		if fi, err := f.Stat(); err == nil && fi.IsDir() {
			f.Close()
			return nil, closer, usageError("--in-file "+in.path+": is a directory", "")
		}
		r, closer = f, f
	}
	if checkWhole && in.format == dataload.JSONL {
		checked, err := dataload.CheckJSONL(ctx, r)
		if err != nil {
			closer.Close()
			if ctx.Err() != nil {
				return nil, io.NopCloser(nil), err
			}
			return nil, io.NopCloser(nil), importFileError(in, err)
		}
		r, closer = checked, closers{checked, closer}
	}
	file, err := dataload.NewFile(r, in.format, in.options)
	if err != nil {
		closer.Close()
		return nil, io.NopCloser(nil), importFileError(in, err)
	}
	return file, closer, nil
}

// closers closes each in turn.
type closers []io.Closer

func (cs closers) Close() error {
	var errs []error
	for _, c := range cs {
		errs = append(errs, c.Close())
	}
	return errors.Join(errs...)
}

// importFileError is a failure reading the file: USAGE_ERROR naming where.
func importFileError(in importInput, err error) *output.Error {
	if ie, ok := errors.AsType[*dataload.FileError](err); ok {
		return usageError(fmt.Sprintf("--in-file %s: %v", in.path, ie), cmp.Or(ie.Hint, encodingHint(in, ie)))
	}
	return usageError(fmt.Sprintf("--in-file %s: %v", in.path, err), "")
}

// encodingHint is what to do about a .csv or .tsv that is not in the encoding
// it was read as, "" for any other failure.
func encodingHint(in importInput, err error) string {
	if in.format != dataload.JSONL && errors.Is(err, dataload.ErrEncoding) {
		return "Name the file's encoding with --encoding (windows-1252, utf-16le, ...)."
	}
	return ""
}

// readTruncate is --truncate-first and its --confirm, checked before
// connecting: TRUNCATE removes every row, so --confirm must repeat the table
// exactly as given (BLOCKED otherwise).
func readTruncate(inv *spec.Invocation) (bool, error) {
	truncate := inv.Values[optTruncateFirst].(bool)
	confirm, _ := inv.Values[optConfirm].(string)
	if !truncate {
		if inv.Given[optConfirm] {
			return false, usageError("--confirm accepts --truncate-first, which was not given", "")
		}
		return false, nil
	}
	table := inv.Args[0]
	if confirm != table {
		msg := "--truncate-first removes every row of " + table + " before the load, and a failed load leaves it empty"
		if inv.Given[optConfirm] {
			msg += fmt.Sprintf("; --confirm %q is not the table as given", confirm)
		}
		// Logged as the ddl gateClass would have checked.
		inv.Audit.Class = spec.ClassDDL
		return false, output.NewError(output.CodeBlocked, msg, "Add --confirm "+table+" to accept it.")
	}
	return true, nil
}

// planImport maps the file's columns onto t's and builds each loaded column's
// parser. A file column the table lacks, or two naming one column, is
// USAGE_ERROR; a loaded column of a type with no text form is UNSUPPORTED —
// both before anything is loaded.
func (s *dataSource) planImport(ctx context.Context, fileCols []string, t *dataload.Target) (*dataload.Plan, error) {
	p := &dataload.Plan{}
	named := map[*gosmo.Column]string{}
	for _, name := range fileCols {
		c := t.Match(name)
		if c == nil {
			return nil, usageError(fmt.Sprintf("the file's column %s is not a column of %s", gosmo.QuoteName(name), s.name()),
				columnNotFound(name, t.Columns, s.name()).Hint+" Remove the column from the file, or rename it.")
		}
		if other, ok := named[c]; ok {
			return nil, usageError(fmt.Sprintf("the file's columns %s and %s both name %s",
				gosmo.QuoteName(other), gosmo.QuoteName(name), gosmo.QuoteName(c.Name)), "")
		}
		named[c] = name
		if err := addColumn(ctx, p, t, name, c); err != nil {
			return nil, err
		}
	}
	return finishPlan(p, t)
}

// planHeaderless maps a file without a header row onto t's columns by
// position: those named, or every column a file can load into. A count that
// differs is USAGE_ERROR; the rest is planImport's.
func (s *dataSource) planHeaderless(ctx context.Context, fileCols, named []string, t *dataload.Target) (*dataload.Plan, error) {
	into := t.Targets()
	if named != nil {
		names, err := matchColumns(named, t.Columns, s.name())
		if err != nil {
			return nil, err
		}
		into = slicex.Map(names, t.Match)
	}
	if len(fileCols) != len(into) {
		what, hint := s.name()+" takes", "Name the columns the file's fields load into, in order, with --columns."
		if named != nil {
			what, hint = "--columns names", ""
		}
		return nil, usageError(fmt.Sprintf("the file has %d columns, and %s %d", len(fileCols), what, len(into)), hint)
	}
	p := &dataload.Plan{}
	for i, c := range into {
		if err := addColumn(ctx, p, t, fileCols[i], c); err != nil {
			return nil, err
		}
	}
	return finishPlan(p, t)
}

// addColumn is p.Add with its failure as the command's answer.
func addColumn(ctx context.Context, p *dataload.Plan, t *dataload.Target, file string, c *gosmo.Column) error {
	err := p.Add(ctx, t, file, c)
	if ue, ok := errors.AsType[*dataload.UnsupportedError](err); ok {
		return output.NewError(output.CodeUnsupported, ue.Error(),
			"Leave the column out of the file (it then takes its default), or load it with gossms query run.")
	}
	if err != nil {
		return readError(err)
	}
	return nil
}

// finishPlan is p once every file column is added.
func finishPlan(p *dataload.Plan, t *dataload.Target) (*dataload.Plan, error) {
	if len(p.Load) == 0 {
		return nil, usageError("no column of the file can be loaded: each is one the server computes", "")
	}
	p.SetDefaults(t)
	return p, nil
}

// mappingSet is set columns: the file's columns and what each loads into,
// then the table's columns left to their defaults.
func mappingSet(p *dataload.Plan) output.Set {
	set := output.Set{Name: "columns", Columns: []output.Column{
		{Name: "file_column", Nullable: true}, {Name: "column"}, {Name: "type"}, {Name: "action"},
	}}
	str := func(s string) *string { return &s }
	for _, ic := range p.Columns {
		action := "load"
		if ic.Skip != "" {
			action = "skipped (" + ic.Skip + ")"
		}
		set.Rows = append(set.Rows, []*string{str(ic.File), str(ic.Col.Name), str(ic.Col.TypeString()), str(action)})
	}
	for _, c := range p.Defaults {
		set.Rows = append(set.Rows, []*string{nil, str(c.Name), str(c.TypeString()), str("default")})
	}
	set.TotalRowCount = len(set.Rows)
	return set
}

// skippedWarning names the file columns the load leaves out, or "".
func skippedWarning(p *dataload.Plan) string {
	var skipped []string
	for _, ic := range p.Columns {
		if ic.Skip != "" {
			skipped = append(skipped, gosmo.QuoteName(ic.File)+" ("+ic.Skip+")")
		}
	}
	if len(skipped) == 0 {
		return ""
	}
	return "Not loaded — the server writes these columns itself, so the file's values are ignored: " +
		strings.Join(skipped, ", ") + "."
}

func (d Deps) dataImport(ctx context.Context, inv *spec.Invocation) (*output.Result, error) {
	in, err := readImportInput(inv)
	if err != nil {
		return nil, err
	}
	if in.path == "-" && inv.Values[connect.OptPasswordStdin].(bool) {
		return nil, usageError("--in-file - and --password-stdin both read stdin",
			"Pass the password another way (--password-env), or load from a file.")
	}
	truncate, err := readTruncate(inv)
	if err != nil {
		return nil, d.confirmRefusal(inv, err)
	}
	timeout, err := readTimeout(inv)
	if err != nil {
		return nil, err
	}
	class := spec.ClassWrite
	if truncate {
		class = spec.ClassDDL
	}
	res := &output.Result{}
	cfg, profile, err := d.gateClass(inv, res, class)
	if err != nil {
		return res, err
	}
	// The header is read before connecting: a file that is not one to load
	// never costs a connection. With --truncate-first so is a .jsonl's end:
	// the load alone would find it incomplete with the table already empty. A
	// dry run truncates nothing and reads the whole file anyway.
	file, closer, err := openImportFile(ctx, inv, in, truncate && !dryRun(inv))
	if err != nil {
		return res, err
	}
	defer closer.Close()

	t, sc, err := d.dial(ctx, inv, cfg, profile, res)
	if err != nil {
		return res, err
	}
	defer sc.Close()
	s := &dataSource{target: t, conn: sc}
	if err := s.resolve(ctx, inv.Args[0], res); err != nil {
		return res, err
	}
	if s.kind != kindTable {
		return res, usageError(s.name()+" is a view: data import loads a table", "Load the view's base table.")
	}
	table, err := s.dbase.TableByName(ctx, s.obj.Schema, s.obj.Name)
	if err != nil {
		return res, readError(err)
	}
	target, err := dataload.ReadTarget(ctx, s.dbase, table)
	if err != nil {
		return res, readError(err)
	}
	var plan *dataload.Plan
	if in.options.NoHeader {
		plan, err = s.planHeaderless(ctx, file.Columns(), in.columns, target)
	} else {
		plan, err = s.planImport(ctx, file.Columns(), target)
	}
	if err != nil {
		return res, err
	}
	if w := skippedWarning(plan); w != "" {
		res.Warnings = append(res.Warnings, w)
	}
	res.Sets = []output.Set{mappingSet(plan)}
	format := in.format
	dry := dryRun(inv)
	rowsField := output.Field{Key: "rows", Value: "0"}
	res.Fields = append(s.fields(),
		output.Field{Key: "inFile", Value: in.path},
		output.Field{Key: "format", Value: string(format)},
		output.Field{Key: "truncateFirst", Value: strconv.FormatBool(truncate)})
	finish := func() {
		res.Fields = append(res.Fields, rowsField, output.Field{Key: "dryRun", Value: strconv.FormatBool(dry)})
	}

	read := &dataload.Rows{}
	rows := read.Read(plan, file)
	warnFile := func() { res.Warnings = append(res.Warnings, read.Warnings(file, format)...) }

	if dry {
		var tsql string
		if truncate {
			sctx, script := gosmo.WithScript(ctx)
			if err := table.Truncate(sctx); err != nil {
				finish()
				return res, writeError(err)
			}
			tsql = script.String()
		}
		for _, err := range rows {
			if err != nil {
				finish()
				return res, importLoadError(in, err, plan, false)
			}
		}
		rowsField.Value = strconv.FormatInt(read.Count, 10)
		finish()
		if truncate {
			res.Fields = append(res.Fields, output.Field{Key: "tsql", Value: tsql, Verbatim: true})
		}
		warnFile()
		return res, nil
	}

	truncated := false
	if truncate {
		if err := table.Truncate(ctx); err != nil {
			finish()
			return res, truncateError(err, s.name())
		}
		truncated = true
	}
	rctx, cancel := withTimeout(ctx, timeout)
	defer cancel()
	bc := gosmo.BulkCopy{Schema: s.obj.Schema, Table: s.obj.Name, Columns: plan.LoadColumns(),
		Options: gosmo.BulkOptions{
			KeepNulls:        true,
			CheckConstraints: !inv.Values[optNoCheckConstraints].(bool),
			FireTriggers:     inv.Values[optFireTriggers].(bool),
			TableLock:        inv.Values[optTablock].(bool),
		}}
	n, err := s.dbase.BulkInsert(rctx, bc, rows)
	if err != nil {
		finish()
		if ctx.Err() == nil && errors.Is(rctx.Err(), context.DeadlineExceeded) {
			return res, loadTimeoutError(timeout, truncated)
		}
		return res, importLoadError(in, err, plan, truncated)
	}
	rowsField.Value = strconv.FormatInt(n, 10)
	finish()
	warnFile()
	return res, nil
}

// truncatedNote ends a failed load's hint when --truncate-first ran.
func truncatedNote(truncated bool) string {
	if !truncated {
		return ""
	}
	return " --truncate-first had already emptied the table, and it stays empty."
}

// importLoadError is a failed load's answer. A file or cell fault is
// USAGE_ERROR naming the line and column; the server's errors map as a
// write's. A refused load is PERMISSION_DENIED: the server says Msg 1088
// "does not exist or you do not have permissions" for a missing INSERT, and
// for a missing ALTER when the file supplies identity values (live on 17),
// but the table was resolved just before, so it is the permission; and Msg
// 5304 for a missing ALTER when constraints go unchecked. Nothing was loaded
// either way: the load is one batch.
func importLoadError(in importInput, err error, plan *dataload.Plan, truncated bool) *output.Error {
	if ie, ok := errors.AsType[*dataload.FileError](err); ok {
		hint := "Fix the file and run again: nothing was loaded."
		if h := cmp.Or(ie.Hint, encodingHint(in, ie)); h != "" {
			hint = h + " Nothing was loaded."
		}
		return usageError(fmt.Sprintf("--in-file %s: %v", in.path, ie), hint+truncatedNote(truncated))
	}
	var e *output.Error
	if gosmo.IsMissingOrDenied(err) {
		e = output.NewError(output.CodePermissionDenied, err.Error(), "")
	} else {
		e = writeError(err)
	}
	if e.Code == output.CodePermissionDenied {
		e.Hint = plan.PermissionHint() + " Nothing was loaded."
	} else {
		e.Hint = strings.TrimSpace(e.Hint + " Nothing was loaded: the load is all or nothing.")
	}
	e.Hint += truncatedNote(truncated)
	return e
}

func loadTimeoutError(d time.Duration, truncated bool) *output.Error {
	return output.NewError(output.CodeTimeout,
		fmt.Sprintf("the load ran longer than --timeout %d s and was cancelled; nothing was loaded", int(d/time.Second)),
		"Raise --timeout (0 is no limit)."+truncatedNote(truncated))
}

// truncateError is a refused TRUNCATE TABLE. The table was just resolved, so
// the server's "does not exist or you do not have permission" (Msg 1088) is
// the missing ALTER.
func truncateError(err error, table string) *output.Error {
	if gosmo.IsMissingOrDenied(err) {
		return output.NewError(output.CodePermissionDenied, err.Error(),
			"--truncate-first needs ALTER on "+table+". Nothing was truncated or loaded.")
	}
	return writeError(err)
}
