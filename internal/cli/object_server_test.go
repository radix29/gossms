package cli

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	mssql "github.com/microsoft/go-mssqldb"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/cli/clitest"
	"github.com/radix29/gossms/internal/cli/cmd"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
)

// objectServer is the object and data groups' test server: real gosmo over
// canned rows (gosmotest), answering the reads object list, search,
// describe, definition, dependencies, indexes and stats make, and the data
// commands' (resolving, the columns, the row count, a collation's code
// page), for database app on a SQL Server 2022. Its database:
// Sales.Customer (a table with every child describe shows), a schema-bound
// view, procedures (one encrypted, one CLR), a scalar and an inline function,
// a trigger, a synonym, a sequence, three types, and a few shipped objects.
//
// Each rule answers from the fields at the time of the query, so a test sets
// a knob before it runs the command. The rows are the server's, column for
// column in the order gosmo's query selects them (the *Row encoders below):
// a gosmo change to a query's shape or its scanning fails these tests.
type objectServer struct {
	*gosmotest.Fake
	t       *testing.T
	objects []*gosmo.ObjectInfo

	// hidden reads every computed, default and check definition, and
	// IX_Customer_Name's and st_multi's filters, as the server shows them to
	// a login without VIEW DEFINITION: NULL. CustomerName's type reads as one
	// the login cannot see (no sys.types row). The dependency reads answer no
	// rows, and the database's VIEW DEFINITION probe false.
	hidden bool
	// heap makes the usage read answer index 0, a heap, first.
	heap bool
	// usageHidden answers the usage read as without VIEW SERVER STATE.
	usageHidden bool
	// untrackedIDs are the index ids the usage read reports Untracked, as
	// for a spatial or memory-optimized index.
	untrackedIDs []int
	// depErr fails the dependents read.
	depErr error
	// statsColumns is each statistic's columns, by name.
	statsColumns map[string][]string
	// tableColumns, when set, is Sales.Customer's columns in place of
	// columns(false)'s.
	tableColumns []*gosmo.Column

	mu        sync.Mutex
	reads     []string // each dependency read, as "uses:schema.name" or "used-by:schema.name"
	modes     []string // each fragmentation read's mode
	codePages []string // each collation whose code page was read (all 1252)
}

var objectsAt = time.Date(2026, 3, 14, 9, 12, 44, 0, time.UTC)

func newObjectServer(t *testing.T) *objectServer { return newObjectServerWith(t, nil) }

// newObjectServerWith is newObjectServer with first's rules ahead of the
// object group's: gosmotest answers from the first rule that matches, so a
// caller's more specific rules must come first.
func newObjectServerWith(t *testing.T, first func(*objectServer)) *objectServer {
	obj := func(id int, schema, name, typ, desc string) *gosmo.ObjectInfo {
		return &gosmo.ObjectInfo{ObjectID: id, Schema: schema, Name: name, Type: typ, TypeDesc: desc, Created: objectsAt, Modified: objectsAt}
	}
	trigger := obj(9, "Sales", "trCustomer", "TR", "SQL_TRIGGER")
	trigger.ParentSchema, trigger.ParentName = "Sales", "Customer"
	s := &objectServer{Fake: gosmotest.New(t), t: t, objects: []*gosmo.ObjectInfo{
		obj(1, "Sales", "Customer", "U", "USER_TABLE"),
		obj(2, "dbo", "Customer", "U", "USER_TABLE"),
		obj(3, "Sales", "vCustomer", "V", "VIEW"),
		obj(4, "Sales", "usp_Get", "P", "SQL_STORED_PROCEDURE"),
		obj(5, "Sales", "p_secret", "P", "SQL_STORED_PROCEDURE"),
		obj(6, "Sales", "p_clr", "PC", "CLR_STORED_PROCEDURE"),
		obj(7, "dbo", "fScalar", "FN", "SQL_SCALAR_FUNCTION"),
		obj(8, "dbo", "fInline", "IF", "SQL_INLINE_TABLE_VALUED_FUNCTION"),
		trigger,
		obj(10, "dbo", "sn", "SN", "SYNONYM"),
		obj(11, "dbo", "seq", "SO", "SEQUENCE_OBJECT"),
		obj(12, "Sales", "PK_Customer", "PK", "PRIMARY_KEY_CONSTRAINT"),
	}, statsColumns: map[string][]string{
		"PK_Customer": {"id"}, "_WA_Sys_00000002": {"CustomerName"}, "st_multi": {"CustomerName", "pct"},
	}}
	if first != nil {
		first(s)
	}
	s.connectRules()
	s.listRules()
	s.describeRules()
	s.storageRules()
	return s
}

// objectDeps is profileDeps (dev) dialling s, with gosmo's own catalog.
func objectDeps(t *testing.T, s *objectServer) cmd.Deps {
	d := profileDeps(t, func(ctx context.Context, _ config.Connection, _ db.Role) (*db.ServerConn, error) {
		srv, err := s.Connect(ctx)
		if err != nil {
			return nil, err
		}
		return &db.ServerConn{Server: srv}, nil
	})
	return d
}

// has is whether q's text contains every one of subs.
func has(q gosmotest.Query, subs ...string) bool {
	for _, s := range subs {
		if !strings.Contains(q.Text, s) {
			return false
		}
	}
	return true
}

// on answers the queries containing every one of subs with fn's rows.
func (s *objectServer) on(fn func(gosmotest.Query) [][]any, subs ...string) {
	s.OnFunc(func(q gosmotest.Query) bool { return has(q, subs...) },
		func(q gosmotest.Query) gosmotest.Result {
			return gosmotest.Result{Sets: []gosmotest.Set{{Rows: fn(q)}}}
		})
}

func str(v any) string { s, _ := v.(string); return s }

// splitName undoes gosmo.QualifiedName: "[Sales].[Customer]" is Sales, Customer.
func splitName(qualified string) (schema, name string) {
	schema, name, _ = strings.Cut(qualified, "].[")
	return gosmo.UnquoteName(schema + "]"), gosmo.UnquoteName("[" + name)
}

func (s *objectServer) object(schema, name string) *gosmo.ObjectInfo {
	for _, o := range s.objects {
		if o.Schema == schema && o.Name == name {
			return o
		}
	}
	return nil
}

// -- connecting and resolving ----------------------------------------------

func (s *objectServer) connectRules() {
	s.on(func(gosmotest.Query) [][]any { return [][]any{{"app"}} }, "SELECT DB_NAME()")
	s.on(func(q gosmotest.Query) [][]any {
		if !strings.EqualFold(str(q.Arg(0)), "app") {
			return nil
		}
		return [][]any{clitest.DatabaseRow("app", 5, objectsAt)}
	}, "FROM sys.databases", "WHERE name = @p1")
	// ObjectByName and ObjectsNamed: the catalog compares names exactly.
	s.on(func(q gosmotest.Query) [][]any {
		var rows [][]any
		for _, o := range s.objects {
			if has(q, "@p2") && o.Schema == q.Arg(0) && o.Name == q.Arg(1) || !has(q, "@p2") && o.Name == q.Arg(0) {
				rows = append(rows, clitest.ObjectInfoRow(o))
			}
		}
		return rows
	}, "OBJECT_SCHEMA_NAME(o.parent_object_id)", "FROM   sys.all_objects o")
	s.on(func(q gosmotest.Query) [][]any {
		var rows [][]any
		for _, o := range s.objects {
			if slices.Contains([]string{"U", "V", "P", "FN", "IF", "TF", "TR"}, o.Type) && likes(o.Name, str(q.Arg(0))) {
				rows = append(rows, []any{o.Schema, o.Name, o.TypeDesc})
			}
		}
		return rows
	}, "LOWER(o.name) LIKE '%' + LOWER(@p1) + '%'")
	s.on(func(q gosmotest.Query) [][]any {
		s.record(&s.codePages, str(q.Arg(0)))
		return [][]any{{1252}}
	}, "COLLATIONPROPERTY(@p1, 'CodePage')")
}

// likes is LIKE '%pattern%' for a pattern with no wildcards of its own.
func likes(s, pattern string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(pattern))
}

// -- object list and search ------------------------------------------------

var (
	// filterText is one text criterion an ObjectFilter clause pushes down: the
	// column (the name, or the schema), RTRIM for Equals and Not Equals, NOT
	// for the negative operators, and the pattern's parameter.
	filterText = regexp.MustCompile(`(RTRIM\()?\(?(SCHEMA_NAME\([a-z]\.schema_id\) COLLATE DATABASE_DEFAULT|[a-z]\.name)\)? ` +
		`COLLATE Latin1_General_100_BIN2 (NOT )?LIKE @p(\d+) ESCAPE`)
)

// keeps is the WHERE an ObjectFilter clause adds, applied as the server
// would: each pattern LIKE under the binary collation, on the column trimmed
// of trailing spaces for Equals and Not Equals.
func keeps(q gosmotest.Query, schema, name string) bool {
	for _, m := range filterText.FindAllStringSubmatch(q.Text, -1) {
		v := name
		if strings.HasPrefix(m[2], "SCHEMA_NAME") {
			v = schema
		}
		if m[1] != "" {
			v = strings.TrimRight(v, " ")
		}
		n, _ := strconv.Atoi(m[4])
		if likeBinary(v, str(q.Arg(n-1))) == (m[3] != "") {
			return false
		}
	}
	return true
}

// likeBinary is v LIKE pattern ESCAPE '\' under a binary collation: %, _,
// bracket classes and \ escapes, every other character compared exactly.
func likeBinary(v, pattern string) bool {
	var re strings.Builder
	re.WriteString(`(?s)^`)
	rs := []rune(pattern)
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; r {
		case '%':
			re.WriteString(`.*`)
		case '_':
			re.WriteString(`.`)
		case '\\':
			i++
			re.WriteString(regexp.QuoteMeta(string(rs[i])))
		case '[':
			re.WriteString(`[`)
			for i++; rs[i] != ']'; i++ {
				if rs[i] == '\\' {
					i++
				}
				fmt.Fprintf(&re, `\x{%x}`, rs[i])
			}
			re.WriteString(`]`)
		default:
			re.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	re.WriteString(`$`)
	return regexp.MustCompile(re.String()).MatchString(v)
}

// modules is the rows of s's objects of types the listing keeps, each
// moduleColumns then extra(o).
func (s *objectServer) modules(q gosmotest.Query, types []string, extra func(*gosmo.ObjectInfo) []any) [][]any {
	var rows [][]any
	for _, o := range s.objects {
		if slices.Contains(types, o.Type) && keeps(q, o.Schema, o.Name) {
			rows = append(rows, append([]any{o.ObjectID, o.Schema, o.Name, o.Created, o.Modified}, extra(o)...))
		}
	}
	return rows
}

func none(*gosmo.ObjectInfo) []any { return nil }

// sysObject is one object SQL Server ships, in the sys schema unless named.
func sysObject(q gosmotest.Query, schema, name string, extra ...any) [][]any {
	if !keeps(q, schema, name) {
		return nil
	}
	return [][]any{append([]any{-100, schema, name, objectsAt, objectsAt}, extra...)}
}

func (s *objectServer) listRules() {
	s.on(func(q gosmotest.Query) [][]any {
		if has(q, "t.is_ms_shipped = 1") {
			if !keeps(q, "dbo", "sysdiagrams") {
				return nil
			}
			return [][]any{clitest.TableRow(&gosmo.Table{ObjectID: 13, Schema: "dbo", Name: "sysdiagrams", IsSystem: true}, objectsAt)}
		}
		var rows [][]any
		for _, o := range s.objects {
			if o.Type == "U" && keeps(q, o.Schema, o.Name) {
				rows = append(rows, clitest.TableRow(&gosmo.Table{ObjectID: o.ObjectID, Schema: o.Schema, Name: o.Name}, objectsAt))
			}
		}
		return rows
	}, "FROM   sys.tables t", "ORDER  BY SCHEMA_NAME(t.schema_id), t.name")
	s.on(func(q gosmotest.Query) [][]any {
		return s.modules(q, []string{"V"}, func(*gosmo.ObjectInfo) []any { return []any{true} })
	}, "FROM   sys.views o", "ORDER  BY")
	s.on(func(q gosmotest.Query) [][]any { return sysObject(q, "sys", "objects", false) },
		"FROM   sys.all_objects o", "o.type = 'V' AND o.is_ms_shipped = 1")
	s.on(func(q gosmotest.Query) [][]any { return s.modules(q, []string{"P", "PC"}, none) }, "FROM   sys.procedures o")
	s.on(func(q gosmotest.Query) [][]any { return sysObject(q, "sys", "sp_who") },
		"FROM   sys.all_objects o", "o.type IN ('P','PC') AND o.is_ms_shipped = 1")
	s.on(func(q gosmotest.Query) [][]any {
		return s.modules(q, []string{"FN", "IF", "TF", "FS", "FT"}, func(o *gosmo.ObjectInfo) []any { return []any{o.Type} })
	}, "FROM   sys.objects o", "o.type IN ('FN','TF','IF','FS','FT') AND o.is_ms_shipped = 0")
	s.on(func(gosmotest.Query) [][]any { return nil },
		"FROM   sys.all_objects o", "o.type IN ('FN','TF','IF') AND o.is_ms_shipped = 1")
	s.on(func(gosmotest.Query) [][]any { return [][]any{{"sn", "dbo", 10, "[other].[dbo].[t]"}} },
		"FROM   sys.synonyms")
	s.on(func(gosmotest.Query) [][]any {
		return [][]any{{"seq", "dbo", 11, "decimal", "sys", 12, 0, "1", "5", "1", "999", false, true, 50, "11", "11", false}}
	}, "FROM   sys.sequences s")
	s.on(func(gosmotest.Query) [][]any {
		return [][]any{{"Phone", "dbo", 257, "varchar", 20, 0, 0, "SQL_Latin1_General_CP1_CI_AS", true, "", "", "", ""}}
	}, "WHERE  t.is_user_defined = 1 AND t.is_table_type = 0")
	s.on(func(gosmotest.Query) [][]any { return [][]any{{"OrderLines", "Sales", 258, 14, false}} },
		"FROM   sys.table_types tt")
	s.on(func(gosmotest.Query) [][]any {
		return [][]any{
			{"Point", "dbo", 259, 8000, 0, 0, true, "Geo", "Geo.Point"},
			{"geography", "sys", 130, -1, 0, 0, true, "Microsoft.SqlServer.Types", "Microsoft.SqlServer.Types.SqlGeography"},
		}
	}, "WHERE  t.is_assembly_type = 1")
	s.on(func(gosmotest.Query) [][]any {
		return [][]any{{"db_owner", 16384, "db_owner"}, {"dbo", 1, "dbo"}, {"guest", 2, "guest"}, {"Sales", 5, "dbo"}, {"sys", 4, "sys"}}
	}, "FROM   sys.schemas s", "ORDER  BY s.name")
	s.on(func(q gosmotest.Query) [][]any {
		if q.Arg(0) != "GETDATE()" {
			return nil
		}
		return [][]any{{"Sales", "usp_Get", "SQL_STORED_PROCEDURE"}}
	}, "FROM   sys.sql_modules m")
	s.on(func(gosmotest.Query) [][]any {
		return [][]any{{"Sales", "Customer", "USER_TABLE", "CustomerName", "nvarchar", 100, 0, 0, "sys", false, false}}
	}, "LOWER(c.name) LIKE")
}

// -- object describe and definition ----------------------------------------

// The table's and view's object ids, which their children are read by.
const (
	customerID  = 1
	vCustomerID = 3
)

func (s *objectServer) describeRules() {
	s.on(func(q gosmotest.Query) [][]any {
		o := s.object(str(q.Arg(0)), str(q.Arg(1)))
		if o == nil || o.Type != "U" {
			return nil
		}
		return [][]any{clitest.TableRow(&gosmo.Table{ObjectID: o.ObjectID, Schema: o.Schema, Name: o.Name}, objectsAt)}
	}, "FROM   sys.tables t", "AND  t.name")
	s.on(func(q gosmotest.Query) [][]any {
		o := s.object(str(q.Arg(0)), str(q.Arg(1)))
		if o == nil || o.Type != "V" {
			return nil
		}
		return [][]any{clitest.ViewRow(&gosmo.View{ObjectID: o.ObjectID, Schema: o.Schema, Name: o.Name, IsSchemaBound: true}, objectsAt)}
	}, "FROM   sys.all_views o", "AND  o.name")
	s.on(func(gosmotest.Query) [][]any { return [][]any{{int64(1234)}} }, "SELECT SUM(p.rows)")
	s.on(func(q gosmotest.Query) [][]any {
		cols := s.columns(q.Arg(0) == int64(vCustomerID))
		if q.Arg(0) == int64(customerID) && s.tableColumns != nil {
			cols = s.tableColumns
		}
		var rows [][]any
		for _, c := range cols {
			rows = append(rows, clitest.ColumnRow(c))
		}
		return rows
	}, "FROM   sys.all_columns c", "WHERE  c.object_id = @p1")
	s.on(func(q gosmotest.Query) [][]any {
		var rows [][]any
		for _, ix := range s.indexes(q.Arg(0) == int64(vCustomerID)) {
			rows = append(rows, clitest.IndexRow(ix))
		}
		return rows
	}, "FROM   sys.indexes i", "WHERE  i.object_id = @p1 AND i.type > 0")
	s.on(func(q gosmotest.Query) [][]any {
		var rows [][]any
		for _, ix := range s.indexes(q.Arg(0) == int64(vCustomerID)) {
			for _, c := range ix.KeyColumns {
				rows = append(rows, []any{ix.IndexID, c.Name, c.Descending, false, 0})
			}
			for _, c := range ix.IncludedColumns {
				rows = append(rows, []any{ix.IndexID, c.Name, false, true, 0})
			}
		}
		return rows
	}, "FROM   sys.index_columns ic")
	s.on(func(gosmotest.Query) [][]any {
		return [][]any{{"FK_Customer_Region", false, true, false, "CASCADE", "NO_ACTION", "dbo", "Region", `[{"v":"pct"}]`, `[{"v":"id"}]`}}
	}, "FROM   sys.foreign_keys fk")
	s.on(func(gosmotest.Query) [][]any {
		def := "([pct]>=(0))"
		if s.hidden {
			def = ""
		}
		return [][]any{{"CK_pct", def, false, "pct", false, false}}
	}, "FROM   sys.check_constraints cc")
	trigger := []any{"trCustomer", "Customer", "Sales", false, `[{"v":"INSERT"},{"v":"UPDATE"}]`}
	s.on(func(q gosmotest.Query) [][]any {
		switch {
		case has(q, "tr.parent_id = OBJECT_ID(@p1)"): // a view's
			return nil
		case has(q, "tr.name = @p2") && (q.Arg(0) != "Sales" || q.Arg(1) != "trCustomer"):
			return nil
		}
		return [][]any{trigger}
	}, "FROM   sys.triggers tr")
	s.on(func(q gosmotest.Query) [][]any {
		if q.Arg(0) != "dbo" || q.Arg(1) != "sn" {
			return nil
		}
		return [][]any{{"sn", "dbo", 10, "[other].[dbo].[t]"}}
	}, "FROM   sys.synonyms", "@p2")
	s.on(func(q gosmotest.Query) [][]any {
		if has(q, "p.parameter_id = 0") {
			if q.Arg(1) != "fScalar" {
				return nil
			}
			return [][]any{clitest.ParameterRow("", 0, "decimal", 9, 2, false, false)}
		}
		return [][]any{clitest.ParameterRow("@id", 1, "int", 0, 0, false, false), clitest.ParameterRow("@total", 2, "decimal", 9, 2, true, true)}
	}, "FROM   sys.parameters p\n")
	s.on(func(q gosmotest.Query) [][]any {
		schema, name := splitName(str(q.Arg(0)))
		switch {
		case name == "p_secret":
			return [][]any{{nil}} // encrypted: the object is there, its text NULL
		case has(q, "o.type = 'V'") && name == "vCustomer":
			return [][]any{{"CREATE VIEW Sales.vCustomer WITH SCHEMABINDING\r\nAS\r\nSELECT id FROM Sales.Customer\r\n"}}
		}
		return [][]any{{"CREATE PROCEDURE " + schema + "." + name + " AS SELECT 1"}}
	}, "SELECT OBJECT_DEFINITION(o.object_id)")
}

// columns is Sales.Customer's columns, or with view vCustomer's: the
// table's first two, the identity without its seed, as
// sys.identity_columns has no row for a view's column.
func (s *objectServer) columns(view bool) []*gosmo.Column {
	cols := []*gosmo.Column{
		{Name: "id", OrdinalPosition: 1, DataType: "int", MaxLength: 4, Precision: 10, IsIdentity: true, IdentitySeed: "1",
			IdentityIncrement: "1", IsPrimaryKey: true, TypeSchema: "sys"},
		{Name: "CustomerName", OrdinalPosition: 2, DataType: "nvarchar", MaxLength: 100, IsNullable: true,
			Collation: "Latin1_General_CI_AS", DefaultValue: &gosmo.ColumnDefault{Name: "DF_n", Definition: "(N'x')"}, TypeSchema: "sys"},
		{Name: "pct", OrdinalPosition: 3, DataType: "int", MaxLength: 4, Precision: 10, IsComputed: true, ComputedText: "([id]*(2))",
			IsPersisted: true, IsNullable: true, TypeSchema: "sys"},
	}
	if s.hidden {
		cols[1].DefaultValue.Definition, cols[2].ComputedText = "", ""
		cols[1].IsTypeHidden, cols[1].IsUserDefinedType, cols[1].TypeSchema = true, true, ""
	}
	if view {
		cols[0].IdentitySeed, cols[0].IdentityIncrement, cols[0].IsPrimaryKey = "", "", false
		cols = cols[:2]
	}
	return cols
}

// indexes is Sales.Customer's indexes — a hypothetical one among them — or
// with view vCustomer's.
func (s *objectServer) indexes(view bool) []*gosmo.Index {
	if view {
		return []*gosmo.Index{{Name: "CIX_vCustomer", IndexID: 1, Type: gosmo.IndexTypeClustered, IsUnique: true,
			KeyColumns: []gosmo.IndexColumn{{Name: "id"}}}}
	}
	ixs := []*gosmo.Index{
		{Name: "PK_Customer", IndexID: 1, Type: gosmo.IndexTypeClustered, IsUnique: true, IsPrimaryKey: true,
			KeyColumns: []gosmo.IndexColumn{{Name: "id"}}},
		{Name: "IX_Customer_Name", IndexID: 2, Type: gosmo.IndexTypeNonClustered,
			KeyColumns:      []gosmo.IndexColumn{{Name: "CustomerName", Descending: true}},
			IncludedColumns: []gosmo.IndexColumn{{Name: "pct", IsIncluded: true}}, FilterDefinition: "([pct]>(0))"},
		{Name: "UQ_Customer_Name", IndexID: 3, Type: gosmo.IndexTypeNonClustered, IsUnique: true, IsUniqueConstraint: true,
			KeyColumns: []gosmo.IndexColumn{{Name: "CustomerName"}}},
		{Name: "_dta_index", IndexID: 9, Type: gosmo.IndexTypeNonClustered, IsHypothetical: true,
			KeyColumns: []gosmo.IndexColumn{{Name: "pct"}}},
	}
	if s.hidden {
		ixs[1].FilterDefinition, ixs[1].IsFilterHidden = "", true
	}
	return ixs
}

// -- object dependencies, indexes and stats --------------------------------

// edge is one row of sys.sql_expression_dependencies, as object
// dependencies reads it.
type edge struct {
	from, to   [2]string
	bound, cal bool
}

// edges is the uses graph, with a cycle: usp_Get → vCustomer → Customer →
// fScalar → vCustomer. The dependents read is the same graph reversed.
var edges = []edge{
	{[2]string{"Sales", "usp_Get"}, [2]string{"Sales", "vCustomer"}, false, false},
	{[2]string{"Sales", "usp_Get"}, [2]string{"dbo", "fScalar"}, false, true},
	{[2]string{"Sales", "vCustomer"}, [2]string{"Sales", "Customer"}, true, false},
	{[2]string{"Sales", "Customer"}, [2]string{"dbo", "fScalar"}, false, false},
	// A filtered index's reference to its own table.
	{[2]string{"Sales", "Customer"}, [2]string{"Sales", "Customer"}, true, false},
	{[2]string{"dbo", "fScalar"}, [2]string{"Sales", "vCustomer"}, false, false},
}

var usageAt = time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)

func (s *objectServer) record(list *[]string, v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	*list = append(*list, v)
}

// recorded is a copy of list.
func (s *objectServer) recorded(list *[]string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(*list)
}

func (s *objectServer) storageRules() {
	dependencyRows := func(dependents bool) func(q gosmotest.Query) [][]any {
		return func(q gosmotest.Query) [][]any {
			if s.hidden {
				return nil // all-or-nothing on VIEW DEFINITION on the database
			}
			schema, name := splitName(str(q.Arg(0)))
			var rows [][]any
			for _, e := range edges {
				near, far := e.from, e.to
				if dependents {
					near, far = e.to, e.from
				}
				if near == [2]string{schema, name} {
					rows = append(rows, []any{far[0], far[1], s.object(far[0], far[1]).TypeDesc, e.bound, e.cal})
				}
			}
			return rows
		}
	}
	s.on(func(gosmotest.Query) [][]any { return [][]any{{!s.hidden}} }, "HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', @p1)")
	s.OnFunc(func(q gosmotest.Query) bool { return has(q, "sys.dm_sql_referencing_entities(@p1") },
		func(q gosmotest.Query) gosmotest.Result {
			schema, name := splitName(str(q.Arg(0)))
			s.record(&s.reads, "used-by:"+schema+"."+name)
			if s.depErr != nil {
				return gosmotest.Result{Err: s.depErr}
			}
			return gosmotest.Result{Sets: []gosmotest.Set{{Rows: dependencyRows(true)(q)}}}
		})
	s.on(func(q gosmotest.Query) [][]any {
		schema, name := splitName(str(q.Arg(0)))
		s.record(&s.reads, "uses:"+schema+"."+name)
		return dependencyRows(false)(q)
	}, "FROM   sys.sql_expression_dependencies sed", "sed.referencing_id = OBJECT_ID(@p1)")

	s.on(func(q gosmotest.Query) [][]any {
		view := q.Arg(0) == "[Sales].[vCustomer]"
		ids := []int{1, 2, 3}
		switch {
		case view:
			ids = []int{1}
		case s.heap:
			ids = []int{0, 2, 3}
		}
		var rows [][]any
		for _, id := range ids {
			name := ""
			for _, ix := range s.indexes(view) {
				if ix.IndexID == id {
					name = ix.Name
				}
			}
			untracked := slices.Contains(s.untrackedIDs, id)
			switch {
			case untracked:
				rows = append(rows, []any{name, id, true, !s.usageHidden, 0, 0, 0, 0, nil, nil, nil, nil})
			case s.usageHidden:
				rows = append(rows, []any{name, id, false, false, 0, 0, 0, 0, nil, nil, nil, nil})
			default:
				rows = append(rows, []any{name, id, false, true, 10 * id, id, 0, 7, usageAt, nil, nil, usageAt})
			}
		}
		return rows
	}, "sys.dm_db_index_usage_stats u")

	modeOf := regexp.MustCompile(`NULL, N'(\w+)'\)`)
	s.on(func(q gosmotest.Query) [][]any {
		s.record(&s.modes, modeOf.FindStringSubmatch(q.Text)[1])
		ids := []int{1, 2}
		if q.Arg(0) == "[Sales].[vCustomer]" {
			ids = []int{1}
		}
		var rows [][]any
		for _, id := range ids {
			rows = append(rows, []any{"ix", id, 12.346, 100, 4, 88.5})
		}
		return rows
	}, "sys.dm_db_index_physical_stats(DB_ID(), i.object_id")

	s.on(func(q gosmotest.Query) [][]any {
		if q.Arg(0) == int64(vCustomerID) {
			return [][]any{clitest.StatisticRow("PK_Customer", 1, false, false, false, "", usageAt, 10, 10, 3, 0, false)}
		}
		filter := "([pct]>(0))"
		if s.hidden {
			filter = "" // NULL, read as ''
		}
		return [][]any{
			clitest.StatisticRow("PK_Customer", 1, false, false, false, "", usageAt, 50, 200, 120, 3, false),
			clitest.StatisticRow("_WA_Sys_00000002", 2, true, false, false, "", nil, nil, nil, nil, nil, false),
			clitest.StatisticRow("st_multi", 3, false, true, true, filter, usageAt, 0, 0, 0, 0, true),
		}
	}, "FROM   sys.stats s\nOUTER  APPLY sys.dm_db_stats_properties(s.object_id, s.stats_id) sp")
	s.on(func(q gosmotest.Query) [][]any {
		var rows [][]any
		for _, c := range s.statsColumns[str(q.Arg(0))] {
			rows = append(rows, []any{c})
		}
		return rows
	}, "JOIN   sys.stats_columns sc")
}

// deniedDependents is the server refusing the dependents read: Msg 229.
var deniedDependents = mssql.Error{Number: 229, Class: 14, Message: "The SELECT permission was denied on the object 'sql_expression_dependencies'"}
