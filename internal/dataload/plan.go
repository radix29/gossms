package dataload

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"slices"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/query"
)

// plan.go is what a load does with a file: which column goes where, and each
// cell converted to its column's type.

// Target is the table a file is loaded into.
type Target struct {
	Table   *gosmo.Table
	Columns []*gosmo.Column

	dbase   *gosmo.Database // read from the catalog: its collation is used
	aliases map[string]string
	// codePages are the collations' code pages read so far, by Add, which is
	// for one goroutine at a time.
	codePages map[string]int
}

// ReadTarget reads what a load into table, one of dbase's, needs of it. dbase
// is read from the catalog, not a DatabaseRef.
func ReadTarget(ctx context.Context, dbase *gosmo.Database, table *gosmo.Table) (*Target, error) {
	cols, err := table.Columns(ctx)
	if err != nil {
		return nil, err
	}
	aliases, err := AliasTypes(ctx, dbase, cols)
	if err != nil {
		return nil, err
	}
	return &Target{Table: table, Columns: cols, dbase: dbase, aliases: aliases, codePages: map[string]int{}}, nil
}

// AliasTypes maps each alias type among cols' types, "schema.name", to its
// base type; nil when no column has a visible user-defined type, so only a
// table that needs them reads the database's types.
func AliasTypes(ctx context.Context, dbase *gosmo.Database, cols []*gosmo.Column) (map[string]string, error) {
	if !slices.ContainsFunc(cols, isAliasTyped) {
		return nil, nil
	}
	types, err := dbase.UserDefinedDataTypes(ctx)
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(types))
	for _, t := range types {
		m[t.Schema+"."+t.Name] = t.BaseType
	}
	return m, nil
}

func isAliasTyped(c *gosmo.Column) bool { return c.IsUserDefinedType && !c.IsTypeHidden }

// base is c's system type, in lower case.
func (t *Target) base(c *gosmo.Column) string {
	b := string(c.DataType)
	if isAliasTyped(c) {
		b = t.aliases[c.TypeSchema+"."+b]
	}
	if b = strings.ToLower(b); b == "sysname" {
		b = "nvarchar"
	}
	return b
}

// SkipReason is why a file column naming c is not loaded: the server writes
// c itself, so an exported value cannot go back. "" for a loadable column.
func (t *Target) SkipReason(c *gosmo.Column) string {
	switch base := t.base(c); {
	case c.IsComputed:
		return "computed"
	case base == "timestamp" || base == "rowversion":
		return "rowversion"
	case c.GeneratedAlwaysType != 0:
		return "generated always"
	}
	return ""
}

// Targets are the columns a file's can load into, in table order: what a file
// that names none maps onto by position.
func (t *Target) Targets() []*gosmo.Column {
	return slices.DeleteFunc(slices.Clone(t.Columns), func(c *gosmo.Column) bool {
		return t.SkipReason(c) != "" || !Loadable(c)
	})
}

// Match is the table column a file column names: exactly, else the one that
// matches ignoring case; nil for none.
func (t *Target) Match(name string) *gosmo.Column {
	var folded []*gosmo.Column
	for _, c := range t.Columns {
		if c.Name == name {
			return c
		}
		if strings.EqualFold(c.Name, name) {
			folded = append(folded, c)
		}
	}
	if len(folded) == 1 {
		return folded[0]
	}
	return nil
}

// UnsupportedError is a column of a type no file's text can be loaded into.
type UnsupportedError struct {
	Column *gosmo.Column
	Why    string
}

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("column %s (%s): %s", gosmo.QuoteName(e.Column.Name), e.Column.TypeString(), e.Why)
}

// parser is query.NewCellParser for c; a type with no text form is an
// *UnsupportedError.
func (t *Target) parser(ctx context.Context, c *gosmo.Column) (func(string) (any, error), error) {
	if c.ColumnEncryptionKey != "" {
		return nil, &UnsupportedError{c, "an Always Encrypted column is loaded only by a client holding its key"}
	}
	bc := gosmo.BulkColumn{Type: t.base(c), Length: c.MaxLength, Precision: c.Precision, Scale: c.Scale}
	switch bc.Type {
	case "nchar", "nvarchar":
		if bc.Length > 0 {
			bc.Length /= 2 // max_length is bytes; the parser counts UTF-16 units
		}
	case "char", "varchar", "text":
		var err error
		if bc.CodePage, err = t.codePage(ctx, c.Collation); err != nil {
			return nil, err
		}
		if bc.DatabaseCodePage, err = t.codePage(ctx, t.dbase.Collation); err != nil {
			return nil, err
		}
	}
	parse, err := query.NewCellParser(bc)
	if errors.Is(err, query.ErrUnsupportedType) {
		return nil, &UnsupportedError{c, "no text form a bulk load can send (" + err.Error() + ")"}
	}
	return parse, err
}

func (t *Target) codePage(ctx context.Context, collation string) (int, error) {
	if cp, ok := t.codePages[collation]; ok {
		return cp, nil
	}
	if collation == "" {
		return 0, errors.New("a char column's collation, or the database's, was not read")
	}
	cp, err := t.dbase.Server().CollationCodePage(ctx, collation)
	if err != nil {
		return 0, err
	}
	t.codePages[collation] = cp
	return cp, nil
}

// Column is one file column and what the load does with it.
type Column struct {
	File string
	Col  *gosmo.Column // the table's column it names; nil when the user left it out
	Skip string        // why it is not loaded; "" when it is

	parse func(string) (any, error)
}

// NotLoaded is the Skip of a column left out by choice.
const NotLoaded = "not loaded"

// Plan is the file's columns mapped onto the table's.
type Plan struct {
	Columns  []Column        // in file order
	Load     []int           // the file columns loaded, in load order
	Defaults []*gosmo.Column // the table's columns the file does not name (SetDefaults)
}

// Add appends the file's next column, loading t's column col, or nothing for
// nil. A column the server writes itself is skipped.
func (p *Plan) Add(ctx context.Context, t *Target, file string, col *gosmo.Column) error {
	c := Column{File: file, Col: col, Skip: NotLoaded}
	if col != nil {
		c.Skip = t.SkipReason(col)
	}
	if c.Skip == "" {
		var err error
		if c.parse, err = t.parser(ctx, col); err != nil {
			return err
		}
		p.Load = append(p.Load, len(p.Columns))
	}
	p.Columns = append(p.Columns, c)
	return nil
}

// SetDefaults sets p.Defaults, once every file column is added.
func (p *Plan) SetDefaults(t *Target) {
	for _, c := range t.Columns {
		named := slices.ContainsFunc(p.Columns, func(pc Column) bool { return pc.Col == c })
		if !named && Loadable(c) {
			p.Defaults = append(p.Defaults, c)
		}
	}
}

// Loadable reports a column a user sees: not a graph table's internal one or
// one a ledger table keeps after its drop.
func Loadable(c *gosmo.Column) bool { return c.GraphType == 0 && !c.IsDroppedLedgerColumn }

// LoadColumns is the destination columns of the load, in load order.
func (p *Plan) LoadColumns() []string {
	return slicex.Map(p.Load, func(fi int) string { return p.Columns[fi].Col.Name })
}

// PermissionHint is what a refused load needs.
func (p *Plan) PermissionHint() string {
	hint := "A bulk load needs INSERT on the table, and ALTER on it to keep the file's identity values"
	for _, fi := range p.Load {
		if c := p.Columns[fi].Col; c.IsIdentity {
			hint += " (the file has identity column " + gosmo.QuoteName(c.Name) + ")"
			break
		}
	}
	return hint + ", to leave constraints unchecked or triggers unfired on a table that has them."
}

// Rows is a load's rows as read. Count is the rows yielded so far, and
// EmptyCells the empty strings read (a one-column .csv cannot tell them from
// NULL).
type Rows struct{ Count, EmptyCells int64 }

// Read is file's rows: p's loaded cells, converted.
func (r *Rows) Read(p *Plan, file File) iter.Seq2[[]any, error] {
	return func(yield func([]any, error) bool) {
		for {
			cells, isNull, line, err := file.Next()
			if err == io.EOF {
				return
			}
			if err != nil {
				yield(nil, err)
				return
			}
			vals := make([]any, len(p.Load))
			for i, fi := range p.Load {
				if isNull[fi] {
					continue
				}
				if cells[fi] == "" {
					r.EmptyCells++
				}
				v, err := p.Columns[fi].parse(cells[fi])
				if err != nil {
					yield(nil, &FileError{Line: line, Column: gosmo.QuoteName(p.Columns[fi].File), Err: err})
					return
				}
				vals[i] = v
			}
			r.Count++
			if !yield(vals, nil) {
				return
			}
		}
	}
}

// Warnings is what file, of format f and read to its end, may hold that a user
// does not expect.
func (r *Rows) Warnings(file File, f Format) []string {
	var w []string
	if j, ok := file.(*jsonlImport); ok && j.noSummary {
		w = append(w, "The file has no _summary line, which gossms writes last: it may have been "+
			"cut short, and nothing in it says whether these are all the rows.")
	}
	if len(file.Columns()) == 1 && f != JSONL && r.EmptyCells > 0 {
		w = append(w, fmt.Sprintf("A one-column %s file writes a NULL as \"\", the same as "+
			"an empty string: its %d \"\" cells were read as empty strings, none as NULL. Export to .jsonl to keep NULLs.",
			f, r.EmptyCells))
	}
	return w
}
