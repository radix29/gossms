package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/db"
)

// Each case is what the popup holds, exactly.
func TestSQLTriggerEventsExact(t *testing.T) {
	const dml = "INSERT, UPDATE, DELETE"
	for _, tt := range []struct{ sql, want string }{
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR |", dml},
		{"CREATE OR ALTER TRIGGER dbo.t ON [dbo].[Orders] AFTER |", dml},
		{"ALTER TRIGGER dbo.t ON dbo.Orders\nINSTEAD OF |", dml},
		{"CREATE TRIGGER dbo.t ON dbo.Orders INSTEAD |", "OF"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders WITH EXECUTE AS OWNER, ENCRYPTION FOR |", dml},
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR I|", "INSERT"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR INSERT|", "INSERT"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR INSERT, |", "UPDATE, DELETE"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR INSERT, UPDATE, D|", "DELETE"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR UPDATE |", "AS, NOT FOR REPLICATION"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR INSERT, UPDATE |", "AS, NOT FOR REPLICATION"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR UPDATE NOT |", "FOR REPLICATION"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR UPDATE NOT FOR REPLICATION |", "AS"},
		{"SELECT 1\nCREATE TRIGGER dbo.t ON dbo.Orders FOR DELETE, |", "INSERT, UPDATE"},
		// DDL triggers.
		{"CREATE TRIGGER t ON DATABASE FOR CREATE_TA|", "CREATE_TABLE"},
		{"CREATE TRIGGER t ON DATABASE FOR CREATE_TABLE |", "AS"},
		{"CREATE TRIGGER t ON DATABASE FOR CREATE_TABLE, DDL_TABLE_|", ""},
		{"CREATE TRIGGER t ON DATABASE FOR DDL_TABLE_EVENTS, CREATE_T|", "CREATE_TRIGGER, CREATE_TYPE"},
		{"CREATE TRIGGER t ON DATABASE FOR CREATE_LOG|", ""},
		{"CREATE TRIGGER t ON DATABASE FOR LOG|", ""},
		{"CREATE TRIGGER t ON DATABASE INSTEAD OF |", ""},
		{"CREATE TRIGGER t ON ALL SERVER FOR LOG|", "LOGON"},
		{"CREATE TRIGGER t ON ALL SERVER FOR LOGON, |", ""},
		{"CREATE TRIGGER t ON ALL SERVER WITH ENCRYPTION FOR CREATE_LOGIN, CREATE_LOG|", ""},
		{"CREATE TRIGGER t ON ALL SERVER FOR CREATE_DATABASE|", "CREATE_DATABASE, CREATE_DATABASE_AUDIT_SPECIFICATION, CREATE_DATABASE_ENCRYPTION_KEY"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			if got := strings.Join(settingLabels(t, newDDLTestPanel(t), tt.sql), ", "); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// The body, and the FORs of other statements, complete as before.
func TestSQLTriggerEventsLeaveOthers(t *testing.T) {
	for _, tt := range []struct{ sql, want string }{
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR INSERT AS SEL|", "SELECT"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR INSERT AS SELECT * FROM dbo.Orders WHERE |", "Total"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR INSERT AS SELECT * FROM dbo.Orders FOR |", "JSON"},
		{"SELECT * FROM dbo.Orders FOR |", "JSON"},
		{"CREATE TRIGGER t ON DATABASE FOR CREATE_TABLE AS |", "BEGIN"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR INSERT, UPDATE AS BEG|", "BEGIN"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders WITH EXECUTE AS |", "CALLER"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders FOR INSERT AS UPDATE dbo.Orders SET |", "Total"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders |", "INSTEAD OF"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			if got := settingLabels(t, newDDLTestPanel(t), tt.sql); !slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, tt.want) }) {
				t.Errorf("want %q in %v", tt.want, got)
			}
		})
	}
}

func TestSQLTriggerEventsByServer(t *testing.T) {
	boxed := func(version string) func(*testing.T) *db.ServerConn {
		return func(t *testing.T) *db.ServerConn { sc, _ := newGConnAtVersion(t, version); return sc }
	}
	const on = "CREATE TRIGGER t ON DATABASE FOR "
	for _, tt := range []struct {
		name string
		conn func(*testing.T) *db.ServerConn
		sql  string
		want string
	}{
		{"2016", boxed("13.0.6500.1"), on + "CREATE_EXTERNAL|", ""},
		{"2017", boxed("14.0.2160.6"), on + "CREATE_EXTERNAL|", "CREATE_EXTERNAL_LIBRARY"},
		{"2019", boxed("15.0.4430.1"), on + "CREATE_EXTERNAL|", "CREATE_EXTERNAL_LANGUAGE, CREATE_EXTERNAL_LIBRARY"},
		{"2019", boxed("15.0.4430.1"), on + "CREATE_JSON|", ""},
		{"Warehouse", fabricConn, "CREATE TRIGGER t ON dbo.Orders FOR |", ""},
	} {
		t.Run(tt.name+" "+tt.sql, func(t *testing.T) {
			qp := newDDLTestPanel(t)
			sc := tt.conn(t)
			sc.Opts = qp.conn.Opts
			qp.app.connections = append(qp.app.connections, sc)
			qp.conn = sc
			if got := strings.Join(settingLabels(t, qp, tt.sql), ", "); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// Every group is itself an event, under DDL_EVENTS, and a version names one.
func TestDDLEventGroups(t *testing.T) {
	for name, group := range ddlEventParent {
		if !inEventGroup(name, "DDL_EVENTS") {
			t.Errorf("%s in %s is not under DDL_EVENTS", name, group)
		}
	}
	for name := range ddlEventsSince {
		if ddlEventParent[name] == "" {
			t.Errorf("%s is no event", name)
		}
	}
	// What 2025 accepts ON DATABASE, less the events left out.
	if got, want := len(databaseTriggerEvents), 207; got != want {
		t.Errorf("%d database events, want %d", got, want)
	}
}
