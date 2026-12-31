package sqlpackage

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gosmo/dac"
	"github.com/radix29/gosmo/dac/dacpac"
	"github.com/radix29/gosmo/dac/model"
	"github.com/radix29/gossms/internal/cli/output"
)

// handler runs an action.
type handler func(context.Context, *Request) (*output.Result, error)

// Run runs the action of a command line that [Read] took.
func Run(ctx context.Context, r *Request) (*output.Result, error) {
	run := r.Action.handler()
	if run == nil {
		return nil, usage("Available: "+strings.Join(actionNames(true), ", ")+".",
			"the %s action is not available in this version of gossms", r.Action)
	}
	res, err := run(ctx, r)
	if res != nil {
		res.Warnings = append(slices.Clone(r.Warnings), res.Warnings...)
	}
	return res, err
}

// inspect is /Action:Inspect. Damage is an error, after which what could be read
// is still shown; what this version merely does not know is a warning.
func inspect(ctx context.Context, r *Request) (*output.Result, error) {
	file := r.Value(paramSourceFile)
	p, err := dacpac.Open(file, dacpac.Limits{})
	if errors.Is(err, dacpac.ErrFormat) || errors.Is(err, dacpac.ErrTooLarge) {
		return nil, output.NewError(output.CodeGeneralError, err.Error(), "")
	}
	if err != nil {
		return nil, usage("", "/SourceFile: %v", err)
	}
	defer p.Close()
	in, err := dac.Inspect(ctx, p)
	if err != nil {
		return nil, err
	}

	res := &output.Result{}
	add := func(key, value string) {
		res.Fields = append(res.Fields, output.Field{Key: key, Value: value, Null: value == ""})
	}
	o := p.Origin
	add("file", file)
	add("name", p.Metadata.Name)
	add("version", p.Metadata.Version)
	add("description", p.Metadata.Description)
	if m := in.Model; m != nil {
		add("platform", platformName(m))
		add("schemaVersion", m.SchemaVersion)
		add("collationLcid", strconv.Itoa(m.CollationLCID))
		add("caseSensitive", strconv.FormatBool(m.CaseSensitive))
	}
	add("containsData", strconv.FormatBool(o.ContainsExportedData))
	created := ""
	if !o.Start.IsZero() {
		created = o.Start.Format(time.RFC3339)
	}
	add("created", created)
	product, _, _ := strings.Cut(o.ProductName, ",") // the rest names a .NET assembly
	add("createdBy", strings.TrimSpace(product+" "+o.ProductVersion))
	add("sourceServer", strings.Join(strings.Fields(o.ServerVersion), " "))
	checksum := "ok"
	if slices.ContainsFunc(in.Damage, func(err error) bool { return errors.Is(err, dacpac.ErrChecksum) }) {
		checksum = "wrong"
	}
	add("modelChecksum", checksum)
	add("rows", strconv.FormatInt(in.Rows, 10))
	add("dataBytes", strconv.FormatInt(p.DataSize(), 10))
	add("sound", strconv.FormatBool(len(in.Damage) == 0))

	if in.Model != nil {
		res.Sets = append(res.Sets, objectsSet(in.Model))
	}
	res.Sets = append(res.Sets, tablesSet(in.Tables), partsSet(p))
	if len(in.Problems) > 0 {
		res.Sets = append(res.Sets, problemsSet(in.Problems))
		res.Warnings = append(res.Warnings, fmt.Sprintf(
			"The model has %d things that this version of gossms does not know: see unknown.", len(in.Problems)))
	}
	if s := o.Statistics; s != nil && o.ContainsExportedData && len(in.Damage) == 0 && s.TableRowCount != in.Rows {
		// Not damage: Origin.xml has the count of the source's catalog, which a
		// DACPAC without rows has too.
		res.Warnings = append(res.Warnings, fmt.Sprintf(
			"The package has %d rows, and says that its source had %d.", in.Rows, s.TableRowCount))
	}
	if len(in.Damage) > 0 {
		set := newSet("damage", textual("problem"))
		for _, err := range in.Damage {
			set.add(err.Error())
		}
		res.Sets = append(res.Sets, set.done())
		res.Errors = append(res.Errors, output.NewError(output.CodeGeneralError,
			fmt.Sprintf("the package is damaged: %v", in.Damage[0]), "The set damage lists all that is wrong with it."))
	}
	return res, nil
}

func platformName(m *model.Model) string {
	p, err := m.Platform()
	switch {
	case err != nil:
		return m.Provider
	case p.Azure:
		return "Azure SQL Database"
	}
	name := map[int]string{9: "2005", 10: "2008", 11: "2012", 12: "2014", 13: "2016", 14: "2017", 15: "2019", 16: "2022", 17: "2025"}[p.Major]
	if name == "" {
		return fmt.Sprintf("SQL Server (version %d)", p.Major)
	}
	return "SQL Server " + name
}

func objectsSet(m *model.Model) output.Set {
	counts := map[string]int{}
	for _, e := range m.Elements {
		counts[strings.TrimPrefix(e.Type, "Sql")]++
	}
	types := make([]string, 0, len(counts))
	for t := range counts {
		types = append(types, t)
	}
	slices.SortFunc(types, func(a, b string) int { return cmp.Compare(strings.ToLower(a), strings.ToLower(b)) })
	set := newSet("objects", textual("type"), number("count"))
	for _, t := range types {
		set.add(t, strconv.Itoa(counts[t]))
	}
	return set.done()
}

func tablesSet(tables []dac.TableRows) output.Set {
	set := newSet("tables", textual("schema"), textual("table"), number("rows"), number("files"), number("large_values"), number("bytes"))
	for _, t := range tables {
		size := int64(0)
		for _, part := range slices.Concat(t.Data.Rows, t.Data.Blobs) {
			size += part.Size
		}
		set.add(t.Schema, t.Table, strconv.FormatInt(t.Rows, 10), strconv.Itoa(len(t.Data.Rows)),
			strconv.Itoa(len(t.Data.Blobs)), strconv.FormatInt(size, 10))
	}
	return set.done()
}

// partsSet is the files of the package but for the data, which tablesSet has.
func partsSet(p *dacpac.Package) output.Set {
	set := newSet("parts", textual("name"), number("bytes"), number("compressed_bytes"))
	for _, part := range p.Parts {
		if part.Kind != dacpac.KindRows && part.Kind != dacpac.KindBlob {
			set.add(part.Name, strconv.FormatInt(part.Size, 10), strconv.FormatInt(part.CompressedSize, 10))
		}
	}
	return set.done()
}

func problemsSet(problems []model.Problem) output.Set {
	set := newSet("unknown", textual("type"), textual("object"), textual("problem"))
	for _, p := range problems {
		typ, name := "", ""
		if p.Element != nil {
			typ, name = strings.TrimPrefix(p.Element.Type, "Sql"), p.Element.Name
			if name == "" {
				name, _ = p.Element.InlineName()
			}
		}
		set.add(typ, name, p.Text)
	}
	return set.done()
}

type setBuilder struct{ output.Set }

func newSet(name string, columns ...output.Column) *setBuilder {
	return &setBuilder{output.Set{Name: name, Columns: columns}}
}

func textual(name string) output.Column { return output.Column{Name: name, Type: "nvarchar(max)"} }
func number(name string) output.Column  { return output.Column{Name: name, Type: "bigint"} }

func (s *setBuilder) add(cells ...string) {
	s.Rows = append(s.Rows, slicex.Map(cells, func(c string) *string { return &c }))
}

func (s *setBuilder) done() output.Set {
	s.TotalRowCount = len(s.Rows)
	return s.Set
}
