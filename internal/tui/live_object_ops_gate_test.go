//go:build livedb

// Live check that Object Explorer offers Delete, Rename, Move to Schema and
// Script As exactly where the server takes them.
//
//	go test -tags livedb ./internal/tui/ -run TestLiveObjectOpsGate -v \
//	  -livedb 'sqlserver://sa:PASS@host?TrustServerCertificate=true'
//
// Creates and drops its own throwaway database and logins. Every action runs in
// a transaction that is rolled back.
package tui

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
)

// opsRefusedToAll are the errors a sysadmin gets too: what another object, or a
// table's system versioning, holds. That state changes under an open tree, so
// the menu does not ask about it (docs/decisions.md).
var opsRefusedToAll = map[int32]string{
	3726:  "drop a table a foreign key references",
	3727:  "drop a key a foreign key, an XML index or versioning needs",
	3729:  "drop a table a schema-bound view reads",
	4922:  "drop or rename a column something depends on",
	4923:  "drop a table's only column",
	13551: "drop a column of a history table",
	13552: "drop a system-versioned table or its history",
	13759: "rename a column of a history table",
	15336: "rename what a schema-bound view or a constraint names",
	15348: "move a table a schema-bound view reads",
}

func TestLiveObjectOpsGateMatchesTheServer(t *testing.T) {
	sa, ctx := livePropConn(t)
	raw, err := sql.Open("sqlserver", *liveDSN)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// A cleanup, not a defer: the cleanups that drop the database run after it.
	t.Cleanup(func() { raw.Close() })
	const (
		dbName   = "gossms_live_ops_gate"
		password = "Gate-probe-7x!"
		dropDB   = `IF DB_ID('` + dbName + `') IS NOT NULL BEGIN
ALTER DATABASE [` + dbName + `] SET SINGLE_USER WITH ROLLBACK IMMEDIATE; DROP DATABASE [` + dbName + `] END`
	)
	exec := func(q string) {
		t.Helper()
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatalf("exec %.80q: %v", q, err)
		}
	}
	inDB := func(stmt string) {
		t.Helper()
		exec(`EXEC [` + dbName + `].sys.sp_executesql N'` + strings.ReplaceAll(stmt, "'", "''") + `'`)
	}
	exec(dropDB)
	exec(`CREATE DATABASE [` + dbName + `]`)
	t.Cleanup(func() {
		if _, err := raw.ExecContext(context.Background(), dropDB); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	for _, stmt := range []string{
		`CREATE SCHEMA src`,
		`CREATE SCHEMA dest`,
		`CREATE RULE src.ru AS @v > 0`,
		`CREATE DEFAULT src.df AS 1`,
		`CREATE TYPE src.alias FROM int`,
		`CREATE TYPE src.tabletype AS TABLE (a int)`,
		`CREATE XML SCHEMA COLLECTION src.xsc AS '<schema xmlns="http://www.w3.org/2001/XMLSchema"><element name="r" type="string"/></schema>'`,
		`CREATE SEQUENCE src.sq AS int`,
		`CREATE TABLE src.parent (x int NOT NULL CONSTRAINT pk_parent PRIMARY KEY)`,
		`CREATE TABLE src.t (
			id int NOT NULL CONSTRAINT pk_t PRIMARY KEY,
			code int NOT NULL CONSTRAINT uq_t UNIQUE,
			amount int CONSTRAINT ck_t CHECK (amount > 0),
			parent int CONSTRAINT fk_t REFERENCES src.parent,
			doc xml, free int, b int)`,
		`CREATE INDEX ix_t ON src.t (b)`,
		`CREATE PRIMARY XML INDEX ix_xml ON src.t (doc)`,
		`CREATE STATISTICS st_t ON src.t (b, amount)`,
		`CREATE TRIGGER src.tr_t ON src.t AFTER INSERT AS RETURN`,
		`CREATE TABLE src.cs (a int, INDEX cci CLUSTERED COLUMNSTORE)`,
		`CREATE TABLE src.temporal (id int NOT NULL CONSTRAINT pk_temporal PRIMARY KEY, v int,
			f datetime2 GENERATED ALWAYS AS ROW START NOT NULL, u datetime2 GENERATED ALWAYS AS ROW END NOT NULL,
			PERIOD FOR SYSTEM_TIME (f, u)) WITH (SYSTEM_VERSIONING = ON (HISTORY_TABLE = src.history))`,
		`CREATE TABLE src.base (a int NOT NULL, b int)`,
		`CREATE VIEW src.v WITH SCHEMABINDING AS SELECT a, b FROM src.base`,
		`CREATE UNIQUE CLUSTERED INDEX ix_v ON src.v (a)`,
		`CREATE STATISTICS st_v ON src.v (b)`,
		`CREATE VIEW src.plain AS SELECT 1 AS a`,
		`CREATE TRIGGER src.tr_v ON src.plain INSTEAD OF INSERT AS RETURN`,
		`CREATE PROCEDURE src.p AS RETURN`,
		`CREATE FUNCTION src.fn() RETURNS int AS BEGIN RETURN 1 END`,
		`CREATE FUNCTION src.itf() RETURNS TABLE AS RETURN SELECT 1 AS a`,
		`CREATE SYNONYM src.syn FOR src.t`,
	} {
		inDB(stmt)
	}

	// A rule or a default takes no permission of its own.
	onEveryObject := func(verb string) string {
		return `DECLARE @s nvarchar(max) = N'';
SELECT @s += N'` + verb + ` ON src.' + QUOTENAME(name) + N' TO [%[1]s];' FROM sys.objects
	WHERE schema_id = SCHEMA_ID('src') AND parent_object_id = 0 AND type NOT IN ('R', 'D');
EXEC (@s)`
	}
	// What a sysadmin is refused says nothing about anyone's rights.
	refused := map[string]bool{}
	for _, tc := range []struct {
		name  string
		grant string // run in the database; %[1]s is the user
	}{
		{"sysadmin", ""},
		{"no right", `SELECT 1`},
		{"ALTER on each object", onEveryObject("GRANT ALTER")},
		{"CONTROL on each object", onEveryObject("GRANT CONTROL") +
			`; GRANT CONTROL ON TYPE::src.alias TO [%[1]s]; GRANT CONTROL ON TYPE::src.tabletype TO [%[1]s];
			GRANT CONTROL ON XML SCHEMA COLLECTION::src.xsc TO [%[1]s]`},
		{"ALTER on the schema", `GRANT ALTER ON SCHEMA::src TO [%[1]s]`},
		{"db_ddladmin", `ALTER ROLE db_ddladmin ADD MEMBER [%[1]s]`},
		{"db_owner", `ALTER ROLE db_owner ADD MEMBER [%[1]s]`},
		{"db_owner, DENY ALTER on each object", `ALTER ROLE db_owner ADD MEMBER [%[1]s]; ` + onEveryObject("DENY ALTER")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := sa
			if tc.grant != "" {
				const login = "gossms_live_ops_gate"
				dropLogin := `IF SUSER_ID('` + login + `') IS NOT NULL DROP LOGIN [` + login + `]`
				exec(dropLogin)
				exec(`CREATE LOGIN [` + login + `] WITH PASSWORD = '` + password + `', CHECK_POLICY = OFF`)
				t.Cleanup(func() {
					if _, err := raw.ExecContext(context.Background(), `EXEC [`+dbName+`].sys.sp_executesql N'DROP USER [`+login+`]'; `+dropLogin); err != nil {
						t.Errorf("cleanup: %v", err)
					}
				})
				inDB(`CREATE USER [` + login + `] FOR LOGIN [` + login + `]`)
				inDB(`GRANT VIEW DEFINITION TO [` + login + `]; GRANT ALTER ON SCHEMA::dest TO [` + login + `]`)
				inDB(strings.ReplaceAll(tc.grant, "%[1]s", login))
				opts := sa.Opts
				opts.User, opts.Password = login, password
				if sc, err = db.Connect(ctx, opts, db.RoleExplorer); err != nil {
					t.Fatalf("connect: %v", err)
				}
				// Closed before the login is dropped, which a session refuses.
				defer sc.Close()
			}
			if !sc.DatabaseCapabilities(ctx, dbName).Probed() || !sc.Capabilities().Probed() {
				t.Fatal("not probed; the gate would fail open and prove nothing")
			}
			checkLiveObjectOps(t, ctx, sc, dbName, refused)
		})
	}
}

// checkLiveObjectOps runs every Delete, Rename, Move to Schema and Script As the
// tree has for the objects in schema src, and compares each with its menu item.
// The sysadmin's run, the first, fills refused with what opsRefusedToAll covers.
func checkLiveObjectOps(t *testing.T, ctx context.Context, sc *db.ServerConn, dbName string, refused map[string]bool) {
	t.Helper()
	undo := errors.New("rolled back on purpose")
	kinds := map[NodeType]int{}
	check := func(n *explorerNode) {
		op, d := objectOpFor(n.data.Type), n.data
		if op == nil || d.IsSystem || d.Schema != "src" {
			return
		}
		kinds[d.Type]++
		what := fmt.Sprintf("%s %s %s", op.noun, d.TableName, d.Name)
		drop := op.drop
		if op.dropWithOption != nil {
			drop = func(ctx context.Context, sc *db.ServerConn, d nodeData) error {
				return op.dropWithOption(ctx, sc, d, false)
			}
		}
		acts := map[string]func(context.Context) error{
			"Delete...":         func(ctx context.Context) error { return drop(ctx, sc, d) },
			"Rename...":         func(ctx context.Context) error { return op.rename(ctx, sc, d, "renamed") },
			"Move to Schema...": func(ctx context.Context) error { return op.transfer(ctx, sc, d, "dest") },
		}
		for _, it := range (&App{}).objectOpsMenuItems(n) {
			err := sc.Server.InTransaction(ctx, func(ctx context.Context) error {
				return cmp.Or(acts[it.Label](ctx), undo)
			})
			offered, ok := it.Enabled == nil || it.Enabled(), errors.Is(err, undo)
			key := what + it.Label
			var number int32
			if se, is := gosmo.AsSQLError(err); is {
				number = se.Number
			}
			if sc.Capabilities().IsSysadmin() && opsRefusedToAll[number] != "" {
				refused[key] = true
			}
			if refused[key] {
				continue
			}
			if offered != ok {
				t.Errorf("%s: %s offered %v, the server says Msg %d: %v", what, it.Label, offered, number, err)
			}
		}
		scripts := (&App{}).scriptMenuItems(n) // none on a column
		for i, v := range scriptables[d.Type].verbs {
			it := scripts[0].Sub[i]
			offered := it.Enabled == nil || it.Enabled()
			_, err := v.gen(ctx, sc, d)
			if offered != (err == nil) {
				t.Errorf("%s: %s offered %v, scripting says %v", what, v.label, offered, err)
			}
		}
	}
	l := loaderCtx{ctx: ctx, sc: sc}
	var walk func(n *explorerNode)
	walk = func(n *explorerNode) {
		switch n.data.Type {
		case NodeSystemTables, NodeSystemViews, NodeSystemProcedures, NodeSystemFunctions, NodeSystemDataTypes, NodeUsedBy:
			return
		}
		check(n)
		load, ok := childLoaders[n.data.Type]
		if !ok {
			return
		}
		children, err := load(l, n)
		if err != nil {
			t.Fatalf("list under %s: %v", n.label, err)
		}
		for _, c := range children {
			c.Parent = n
			walk(c)
		}
	}
	for _, typ := range []NodeType{NodeTables, NodeViews, NodeStoredProcedures, NodeFunctions, NodeSequences,
		NodeSynonyms, NodeTypes, NodeRules, NodeDefaults} {
		walk(l.node("", typ, "", "", dbName))
	}
	for _, typ := range []NodeType{NodeTable, NodeColumn, NodeKey, NodeForeignKey, NodeCheck, NodeIndex, NodeStatistic,
		NodeTrigger, NodeView, NodeStoredProcedure, NodeFunction, NodeSequence, NodeSynonym, NodeUserDefinedDataType,
		NodeUserDefinedTableType, NodeXMLSchemaCollection, NodeRule, NodeDefault} {
		if kinds[typ] == 0 {
			t.Errorf("no %s was tried", objectOpFor(typ).noun)
		}
	}
}
