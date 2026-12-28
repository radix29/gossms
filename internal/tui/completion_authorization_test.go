package tui

import (
	"strings"
	"testing"

	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
)

func newAuthorizationTestPanel(t *testing.T) *QueryPanel {
	t.Helper()
	p := newSecurityCompletionPanel(t)
	seed := func(database, kind string, names ...securityName) {
		p.app.completion.security[securityInventoryKey(p.conn, database, kind)].names = names
	}
	seed(p.database, "ROLE", securityName{class: "ROLE", name: "db_owner", fixed: true}, securityName{class: "ROLE", name: "team"})
	seed(p.database, "CERTIFICATE", securityName{class: "CERTIFICATE", name: "my cert"})
	seed("", "SERVER ROLE", securityName{class: "SERVER ROLE", name: "ops"}, securityName{class: "SERVER ROLE", name: "public"},
		securityName{class: "SERVER ROLE", name: "sysadmin", fixed: true})
	return p
}

// Each case is what the popup holds, exactly.
func TestAuthorizationSecurables(t *testing.T) {
	for _, tt := range []struct{ sql, want string }{
		{"ALTER AUTHORIZATION |", "ON"},
		{"ALTER AUTHORIZATION ON SCHEMA::|", "empty, sales"}, // not dbo nor sys: Msg 15150
		{"ALTER AUTHORIZATION ON SCHEMA::| TO dbo", "empty, sales"},
		{"ALTER AUTHORIZATION ON SCHEMA::e|", "empty, sales"},
		{"ALTER AUTHORIZATION ON SCHEMA::sales |", "TO"},
		{"ALTER AUTHORIZATION ON SCHEMA::dbo.|", ""},
		{"ALTER AUTHORIZATION ON SCHEMA |", "::, TO"},
		{"ALTER AUTHORIZATION ON ROLE::|", "db_owner, team"},
		{"ALTER AUTHORIZATION ON SERVER ROLE::|", "ops"},
		{"ALTER AUTHORIZATION ON SERVER |", "ROLE::, TO"},
		{"ALTER AUTHORIZATION ON DATABASE::|", "testdb"},
		{"ALTER AUTHORIZATION ON OBJECT::dbo.|", "Customers, MessageQueue, Orders, RunReport"},
		{"ALTER AUTHORIZATION ON dbo.Ord|", "Orders"},
		{"ALTER AUTHORIZATION ON dbo.Orders |", "TO"},
		{"ALTER AUTHORIZATION ON USER::|", ""}, // Msg 15344
		{"ALTER AUTHORIZATION ON CERTIFICATE::|", "my cert"},
		{"SELECT 1;\nALTER AUTHORIZATION ON SCHEMA::sa|", "sales"},
		{"CREATE PROCEDURE p AS ALTER AUTHORIZATION ON SCHEMA::sa|", "sales"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := newAuthorizationTestPanel(t).sqlCompletionCandidates(completionReq(lines, row, col))
			if got := strings.Join(labels(items), ", "); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestAuthorizationClasses(t *testing.T) {
	for _, tt := range []struct {
		engine       gosmo.EngineEdition
		want, absent string
	}{
		{gosmo.EngineEnterprise, "SERVER ROLE::, SCHEMA::, ROLE::, DATABASE::, dbo.Orders", "USER::, LOGIN::, APPLICATION ROLE::"},
		{gosmo.EngineAzureSQLDatabase, "SCHEMA::, ROLE::, DATABASE::", "SERVER ROLE::, ENDPOINT::, CONTRACT::"},
		{gosmo.EngineAzureSynapseSrvls, "SCHEMA::, OBJECT::, dbo.Orders", "ROLE::, DATABASE::"},
	} {
		f := gosmotest.New(t)
		f.Info.EngineEdition = tt.engine
		p := newAuthorizationTestPanel(t)
		p.conn.Server = f.Server()
		// The names of permissions fall back to those in the code.
		p.app.completion.security[securityInventoryKey(p.conn, "", "permissions")] = &securityInventory{}
		lines, row, col := linesAndCursor(t, "ALTER AUTHORIZATION ON |")
		items, _ := p.sqlCompletionCandidates(completionReq(lines, row, col))
		for want := range strings.SplitSeq(tt.want, ", ") {
			if !containsLabel(items, want) {
				t.Errorf("%v: missing %q in %v", tt.engine, want, labels(items))
			}
		}
		for absent := range strings.SplitSeq(tt.absent, ", ") {
			if containsLabel(items, absent) {
				t.Errorf("%v: unexpected %q", tt.engine, absent)
			}
		}
	}
}

// A new object can go in an empty schema, which the catalog does not list. It
// stands in for the names while they are read.
func TestCreateOffersEmptySchemas(t *testing.T) {
	for _, tt := range []struct {
		sql     string
		loading bool
		want    string
	}{
		{"CREATE VIEW |", false, "dbo, empty, sales"},
		{"CREATE PROCEDURE e|", false, "empty, sales"},
		{"CREATE TABLE |", false, "dbo, empty, sales, testdb"},
		{"CREATE VIEW |", true, "dbo, sales, " + loadingCompletionItem.Label},
		{"GRANT SELECT ON SCHEMA::|", true, "dbo, sales, " + loadingCompletionItem.Label},
	} {
		p := newSecurityCompletionPanel(t)
		if tt.loading {
			inv := p.app.completion.security[securityInventoryKey(p.conn, p.database, "schemas")]
			inv.names, inv.loading = nil, true
		}
		lines, row, col := linesAndCursor(t, tt.sql)
		items, _ := p.sqlCompletionCandidates(completionReq(lines, row, col))
		if got := strings.Join(labels(items), ", "); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.sql, got, tt.want)
		}
	}
}

// A fixed role's schema is recognised as it is read, and is listed only when
// it holds something.
func TestFixedRoleSchemas(t *testing.T) {
	for _, used := range []bool{false, true} {
		f := gosmotest.New(t)
		f.On("sys.schemas", gosmotest.Rows([]any{"db_owner", 16384, "db_owner"}, []any{"dbo", 1, "dbo"}, []any{"empty", 7, "dbo"}))
		p := newSecurityCompletionPanel(t)
		p.conn.Server = f.Server()
		p.app.completion.security[securityInventoryKey(p.conn, "", "permissions")] = &securityInventory{}
		key := securityInventoryKey(p.conn, p.database, "schemas")
		delete(p.app.completion.security, key)
		want := "dbo, empty"
		if used {
			inv := p.currentInventory()
			inv.catalog.Schemas = append(inv.catalog.Schemas, "db_owner")
			want = "db_owner, dbo, empty"
		}
		lines, row, col := linesAndCursor(t, "GRANT SELECT ON SCHEMA::|")
		p.sqlCompletionCandidates(completionReq(lines, row, col))
		drainUntil(t, p.app, func() bool { return !p.app.completion.security[key].loading }, "schemas")
		items, _ := p.sqlCompletionCandidates(completionReq(lines, row, col))
		if got := strings.Join(labels(items), ", "); got != want {
			t.Errorf("used=%v: got %s, want %s", used, got, want)
		}
	}
}
