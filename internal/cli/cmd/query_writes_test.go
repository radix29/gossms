package cmd

import (
	"context"
	"fmt"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/cli/clitest"
	"github.com/radix29/gossms/internal/cli/safety"
	"github.com/radix29/gossms/internal/cli/spec"
)

// writeTargetTable is one dbo table of writeTargetServer's, with the AFTER
// UPDATE trigger it has ("" for none). A node table has edges: the edge
// constraints naming it, and hidden when the login cannot see every table.
type writeTargetTable struct {
	id            int
	name, trigger string
	node, hidden  bool
	edges         []writeTargetEdge
}

// writeTargetEdge is an edge constraint on dbo.Knows naming a node table.
type writeTargetEdge struct {
	name, action string
	disabled     bool
}

// writeTargetServer is a server whose catalog compares every name exactly —
// a case-sensitive one — holding dbs' tables, run's the connection's database.
func writeTargetServer(t *testing.T, collation, run string, dbs map[string][]writeTargetTable) *gosmo.Server {
	f := gosmotest.New(t)
	f.Info.Collation = collation
	table := func(q gosmotest.Query, name string) *writeTargetTable {
		for i, tb := range dbs[q.Database] {
			if tb.name == name {
				return &dbs[q.Database][i]
			}
		}
		return nil
	}
	rows := func(fn func(gosmotest.Query) [][]any) gosmotest.Responder {
		return func(q gosmotest.Query) gosmotest.Result {
			return gosmotest.Result{Sets: []gosmotest.Set{{Rows: fn(q)}}}
		}
	}
	f.On("SELECT DB_NAME()", gosmotest.Rows([]any{run}))
	f.OnFunc(func(q gosmotest.Query) bool { return has(q, "FROM sys.databases", "WHERE name = @p1") },
		rows(func(q gosmotest.Query) [][]any {
			if _, ok := dbs[argString(q, 0)]; !ok {
				return nil
			}
			return [][]any{clitest.DatabaseRow(argString(q, 0), 5, catalogAt)}
		}))
	f.OnFunc(func(q gosmotest.Query) bool {
		return has(q, "OBJECT_SCHEMA_NAME(o.parent_object_id)", "FROM   sys.all_objects o")
	},
		rows(func(q gosmotest.Query) [][]any {
			name := argString(q, 0)
			if has(q, "@p2") {
				if argString(q, 0) != "dbo" {
					return nil
				}
				name = argString(q, 1)
			}
			tb := table(q, name)
			if tb == nil {
				return nil
			}
			return [][]any{clitest.ObjectInfoRow(&gosmo.ObjectInfo{ObjectID: tb.id, Schema: "dbo", Name: tb.name, Type: "U", TypeDesc: "USER_TABLE"})}
		}))
	f.OnFunc(func(q gosmotest.Query) bool { return has(q, "FROM   sys.tables t", "AND  t.name") },
		rows(func(q gosmotest.Query) [][]any {
			tb := table(q, argString(q, 1))
			if tb == nil {
				return nil
			}
			return [][]any{clitest.TableRow(&gosmo.Table{ObjectID: tb.id, Schema: "dbo", Name: tb.name, IsNode: tb.node}, catalogAt)}
		}))
	f.OnFunc(func(q gosmotest.Query) bool { return has(q, "FROM   sys.triggers tr") },
		rows(func(q gosmotest.Query) [][]any {
			id, _ := q.Arg(0).(int64)
			for _, tb := range dbs[q.Database] {
				if tb.id == int(id) && tb.trigger != "" {
					return [][]any{{tb.trigger, tb.name, "dbo", false, `[{"v":"UPDATE"}]`}}
				}
			}
			return nil
		}))
	f.On("FROM   sys.foreign_keys fk", gosmotest.Rows())
	// Referenced by no key: the list is complete.
	f.On("TableHasForeignRef", gosmotest.Rows([]any{false, true}))
	byID := func(q gosmotest.Query) *writeTargetTable {
		id, _ := q.Arg(0).(int64)
		for i, tb := range dbs[q.Database] {
			if tb.id == int(id) {
				return &dbs[q.Database][i]
			}
		}
		return nil
	}
	f.OnFunc(func(q gosmotest.Query) bool { return has(q, "FROM   sys.edge_constraints ec") },
		rows(func(q gosmotest.Query) [][]any {
			var out [][]any
			if tb := byID(q); tb != nil {
				for _, e := range tb.edges {
					clauses := fmt.Sprintf(`[{"fs":"dbo","ft":%q,"ts":"dbo","tt":%q}]`, tb.name, tb.name)
					out = append(out, []any{e.name, e.action, e.disabled, e.disabled, clauses, "dbo", "Knows"})
				}
			}
			return out
		}))
	f.OnFunc(func(q gosmotest.Query) bool { return has(q, "sys.user_token") },
		rows(func(q gosmotest.Query) [][]any {
			tb := byID(q)
			return [][]any{{tb == nil || !tb.hidden}}
		}))
	srv, err := f.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// checkWrites runs --max-rows-affected's server-side check of script.
func checkWrites(t *testing.T, srv *gosmo.Server, script string) *safety.Blocked {
	t.Helper()
	p := safety.Policy{Allow: spec.ClassWrite, Transaction: true, MaxRowsAffected: true}
	sc := safety.Classify(script)
	if b := safety.Check(sc, p); b != nil {
		t.Fatalf("refused offline: %s", b.Message)
	}
	b, err := checkWriteTargets(context.Background(), srv, sc, script, p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestWriteTargetsCaseSensitiveDatabase: in a _CS_ database t and T are two
// tables, so T's trigger refuses its write although t, written first under
// the other spelling, passed.
func TestWriteTargetsCaseSensitiveDatabase(t *testing.T) {
	srv := writeTargetServer(t, "Latin1_General_CI_AS", "cs", map[string][]writeTargetTable{
		"cs": {{id: 1, name: "t"}, {id: 2, name: "T", trigger: "tr_T"}},
	})
	b := checkWrites(t, srv, "UPDATE t SET a = 1; UPDATE T SET a = 1")
	if b == nil || !strings.Contains(b.Describe(), "has trigger [dbo].[tr_T]") || strings.Contains(b.Describe(), "UPDATE t ") {
		t.Errorf("refusal %v, want T's write refused for tr_T and t's not", b)
	}
}

// TestWriteTargetsCaseSensitiveServer: on a case-sensitive server the run's
// database sales and the script's USE Sales are two databases, both checked.
func TestWriteTargetsCaseSensitiveServer(t *testing.T) {
	dbs := map[string][]writeTargetTable{
		"sales": {{id: 1, name: "x"}},
		"Sales": {{id: 1, name: "x", trigger: "tr_x"}},
	}
	script := "UPDATE x SET a = 1\nUSE Sales\nUPDATE x SET a = 1"
	for _, tc := range []struct {
		collation string
		refused   bool
	}{
		{"Latin1_General_CS_AS", true},
		// A case-insensitive server's sales is Sales: the USE adds nothing,
		// and the catalog's sales has no trigger.
		{"Latin1_General_CI_AS", false},
	} {
		t.Run(tc.collation, func(t *testing.T) {
			b := checkWrites(t, writeTargetServer(t, tc.collation, "sales", dbs), script)
			if got := b != nil && strings.Contains(b.Describe(), "has trigger [dbo].[tr_x]"); got != tc.refused {
				t.Errorf("refusal %v, want refused %v", b, tc.refused)
			}
		})
	}
}

// TestWriteTargetsUseSpellings: USE Sales and USE sales in one script are two
// databases on a case-sensitive server, and the second's trigger refuses the
// write. safety.UseDatabases once folded them into Sales, leaving sales
// unchecked (2026-12-03 second review, C1).
func TestWriteTargetsUseSpellings(t *testing.T) {
	dbs := map[string][]writeTargetTable{
		"run":   nil,
		"Sales": {{id: 1, name: "x"}},
		"sales": {{id: 1, name: "x", trigger: "tr_x"}},
	}
	script := "USE Sales\nUPDATE dbo.x SET a = 1\nUSE sales\nUPDATE dbo.x SET a = 1"
	for _, tc := range []struct {
		collation string
		refused   bool
	}{
		{"Latin1_General_CS_AS", true},
		// A case-insensitive server has one of them: Sales, read once.
		{"Latin1_General_CI_AS", false},
	} {
		t.Run(tc.collation, func(t *testing.T) {
			b := checkWrites(t, writeTargetServer(t, tc.collation, "run", dbs), script)
			if got := b != nil && strings.Contains(b.Describe(), "has trigger [dbo].[tr_x]"); got != tc.refused {
				t.Errorf("refusal %v, want refused %v", b, tc.refused)
			}
		})
	}
}

// TestWriteTargetsEdgeConstraints: an ON DELETE CASCADE edge constraint
// deletes a node's edges uncounted, and is no foreign key, so a DELETE or
// MERGE of the node table is refused for it — and for one the login cannot
// see. An UPDATE cannot move a node, and NO ACTION or a disabled constraint
// changes nothing.
func TestWriteTargetsEdgeConstraints(t *testing.T) {
	const cascade = "edge constraint [ec_knows] on [dbo].[Knows] is ON DELETE CASCADE"
	const hidden = "edge constraints referencing [dbo].[Person] on edge tables the login cannot see are not visible (needs VIEW DEFINITION on the database)"
	for _, tc := range []struct {
		name   string
		person writeTargetTable
		script string
		want   string // "" for allowed
	}{
		{"cascade, delete", writeTargetTable{edges: []writeTargetEdge{{"ec_knows", "CASCADE", false}}}, "DELETE Person WHERE id = 1", cascade},
		{"cascade, merge", writeTargetTable{edges: []writeTargetEdge{{"ec_knows", "CASCADE", false}}},
			"MERGE Person AS t USING (SELECT 1 AS id) s ON t.id = s.id WHEN MATCHED THEN DELETE;", cascade},
		{"cascade, update", writeTargetTable{edges: []writeTargetEdge{{"ec_knows", "CASCADE", false}}}, "UPDATE Person SET a = 1", ""},
		{"no action", writeTargetTable{edges: []writeTargetEdge{{"ec_knows", "NO_ACTION", false}}}, "DELETE Person WHERE id = 1", ""},
		{"disabled", writeTargetTable{edges: []writeTargetEdge{{"ec_knows", "CASCADE", true}}}, "DELETE Person WHERE id = 1", ""},
		{"hidden edge table", writeTargetTable{hidden: true}, "DELETE Person WHERE id = 1", hidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.person
			p.id, p.name, p.node = 1, "Person", true
			srv := writeTargetServer(t, "Latin1_General_CI_AS", "g", map[string][]writeTargetTable{"g": {p}})
			b := checkWrites(t, srv, tc.script)
			switch {
			case tc.want == "" && b != nil:
				t.Errorf("refused: %s", b.Describe())
			case tc.want != "" && (b == nil || !strings.Contains(b.Describe(), tc.want)):
				t.Errorf("refusal %v, want one naming %q", b, tc.want)
			}
		})
	}
}
