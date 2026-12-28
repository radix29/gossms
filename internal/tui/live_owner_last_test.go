//go:build livedb

// Live verification that an owner change is a run's last statement: a login
// whose every right on a database comes from owning it must be able to change
// the rest of the dialog in the same Apply (Msg 5011 when the owner went first).
//
//	go test -tags livedb ./internal/tui/ -run TestLiveOwnerChangedLast -v \
//	  -livedb 'sqlserver://sa:PASS@host?TrustServerCertificate=true'
//
// Creates and drops its own logins and database; touches nothing else.
package tui

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/tuikittest"
)

func TestLiveOwnerChangedLast(t *testing.T) {
	admin, ctx := livePropConn(t)
	raw, err := sql.Open("sqlserver", *liveDSN)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { raw.Close() })
	exec := func(q string) {
		t.Helper()
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatalf("exec %.60q: %v", q, err)
		}
	}
	base := fmt.Sprintf("gossms_owner_last_%08x", rand.Uint32())
	from, to := base+"_from", base+"_to"
	const pass = "0wner-Last!pw"
	// to first, so from is dropped first: a login named in a grant to another
	// cannot go before it (Msg 15173).
	for _, login := range []string{to, from} {
		exec("CREATE LOGIN [" + login + "] WITH PASSWORD = '" + pass + "', CHECK_POLICY = OFF")
		t.Cleanup(func() {
			// The closed pool's sessions linger and would refuse the drop.
			_, err := raw.ExecContext(context.Background(), `DECLARE @s nvarchar(max) = N'';
				SELECT @s += N'KILL ' + CAST(session_id AS nvarchar(9)) + N';' FROM sys.dm_exec_sessions WHERE login_name = N'`+login+`';
				EXEC (@s); DROP LOGIN [`+login+`]`)
			if err != nil {
				t.Errorf("drop login %s: %v", login, err)
			}
		})
	}
	exec("GRANT IMPERSONATE ON LOGIN::[" + to + "] TO [" + from + "]")
	exec("GRANT CREATE ANY DATABASE, VIEW SERVER STATE TO [" + from + "]")

	// asOwner connects as the login under test and drops dbName at the end.
	asOwner := func(t *testing.T, dbName string) *db.ServerConn {
		t.Helper()
		t.Cleanup(func() {
			_, err := raw.ExecContext(context.Background(), "IF DB_ID(N'"+dbName+"') IS NOT NULL BEGIN "+
				"ALTER DATABASE ["+dbName+"] SET SINGLE_USER WITH ROLLBACK IMMEDIATE; DROP DATABASE ["+dbName+"] END")
			if err != nil {
				t.Errorf("drop database %s: %v", dbName, err)
			}
		})
		sc, err := db.Connect(ctx, config.Connection{
			Server: admin.Opts.Server, AuthMethod: config.AuthSQLServer,
			User: from, Password: pass, TrustServerCertificate: true,
		}, db.RoleExplorer)
		if err != nil {
			t.Fatalf("connect as %s: %v", from, err)
		}
		t.Cleanup(sc.Close)
		return sc
	}
	check := func(t *testing.T, dbName string) {
		t.Helper()
		var owner, recovery string
		var shrink bool
		if err := raw.QueryRowContext(ctx, "SELECT SUSER_SNAME(owner_sid), recovery_model_desc, is_auto_shrink_on "+
			"FROM sys.databases WHERE name = @p1", dbName).Scan(&owner, &recovery, &shrink); err != nil {
			t.Fatal(err)
		}
		if owner != to || recovery != "BULK_LOGGED" || !shrink {
			t.Errorf("owner %q, recovery %s, auto shrink %v; want %q, BULK_LOGGED, true", owner, recovery, shrink, to)
		}
	}
	edits := map[string]func(*testing.T, *propsheet.Form){
		"General": func(t *testing.T, f *propsheet.Form) {
			editSelect(t, f, "Owner", to)
			editSelect(t, f, "Recovery model", "BULK_LOGGED")
		},
		"Options": func(t *testing.T, f *propsheet.Form) { editSelect(t, f, "Auto shrink", "ON") },
	}

	t.Run("Database Properties", func(t *testing.T) {
		dbName := base + "_props"
		sc := asOwner(t, dbName)
		exec("CREATE DATABASE [" + dbName + "]")
		exec("ALTER AUTHORIZATION ON DATABASE::[" + dbName + "] TO [" + from + "]")

		pages := databasePropPages(sc, dbName)
		titles := make([]string, len(pages))
		for i, p := range pages {
			titles[i] = p.title
		}
		d := &PropDialog{
			PropertySheet: withScreen(propsheet.NewPropertySheet("Database Properties"), tuikittest.NewScreen(120, 40)),
			pages:         pages, applyFn: map[int]propApply{},
		}
		d.SetPages(titles)
		d.OnLoadPage = func(page, seq int) {
			edit := edits[titles[page]]
			if edit == nil {
				return
			}
			f, apply, err := pages[page].load(sc.Server.Context())
			if err != nil {
				t.Fatalf("load %s: %v", titles[page], err)
			}
			d.applyFn[page] = apply
			d.SetPageForm(page, seq, f)
			edit(t, f)
		}
		d.Show()
		for i, title := range titles {
			if edits[title] != nil {
				d.SelectPage(i)
			}
		}
		order, fns := d.dirtyApplyFns()
		if len(fns) != len(edits) {
			t.Fatalf("%d dirty pages, want %d", len(fns), len(edits))
		}
		for i, fn := range fns {
			if err := fn(sc.Server.Context()); err != nil {
				t.Fatalf("apply %s: %v", titles[order[i]], err)
			}
		}
		check(t, dbName)
	})

	t.Run("New Database", func(t *testing.T) {
		dbName := base + "_new"
		d, _ := newDatabaseDialogOn(t, asOwner(t, dbName), nil)
		for title, edit := range edits {
			f, _ := d.page(t, title)
			if title == "General" {
				editText(t, f, "Database name", dbName)
			}
			edit(t, f)
		}
		for i, fn := range d.applyFns {
			if err := fn(d.sc.Server.Context()); err != nil {
				t.Fatalf("%s: %v", d.stepName(i), err)
			}
		}
		check(t, dbName)
	})
}
