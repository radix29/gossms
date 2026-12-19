package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
)

// Object Dependencies and the About box share one PropertiesDialog instance, so
// repurposing it has to supersede the dependency fetch in flight: without it
// the fetch lands later and overwrites the About box with dependency rows, and
// its two catalog reads go on holding a pool connection nobody is waiting on.
func TestShowGenericPropertiesSupersedesTheDependencyFetch(t *testing.T) {
	for _, c := range []struct {
		name string
		show func(d *PropertiesDialog)
	}{
		{"ShowGenericProperties", func(d *PropertiesDialog) {
			d.ShowGenericProperties("About", []PropertyRow{{Key: "Version", Value: "v0"}})
		}},
		{"ShowGenericPropertiesSized", func(d *PropertiesDialog) {
			d.ShowGenericPropertiesSized("About", []PropertyRow{{Key: "Version", Value: "v0"}}, 60, 24)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := NewPropertiesDialog(newTestApp())

			// Stand in for ShowDependencies' fetch, which starts its run the
			// same way.
			ctx, token := d.run.BeginTimeout(context.Background(), time.Minute)
			c.show(d)

			if ctx.Err() == nil {
				t.Error("the dependency fetch's reads were not cancelled; they keep a pool connection until they time out")
			}
			if d.run.Current(token) {
				t.Error("the dependency fetch's token is still current; its rows would overwrite what is shown now")
			}
		})
	}
}

func TestDependenciesQueuedReadCannotReplaceADeclinedOrRepurposedShowing(t *testing.T) {
	for _, action := range []string{"not connected", "about", "close"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newTestApp()
				sc, _ := newGConn(t, fakeResponse{match: "FROM sys.databases", err: errors.New("obsolete dependency failure")})
				defer sc.Close()
				d := NewPropertiesDialog(a)
				d.ShowDependencies(a, sc, "appdb", "dbo", "old")
				synctest.Wait()
				if a.wake.Pending() == 0 {
					t.Fatal("dependency completion was not actually queued")
				}
				switch action {
				case "not connected":
					d.ShowDependencies(a, nil, "appdb", "dbo", "new")
				case "about":
					d.ShowGenericProperties("About", []PropertyRow{{Key: "Version", Value: "current version"}})
				case "close":
					d.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
				}
				want := d.SelectedText()
				a.drainPending()
				if d.SelectedText() != want || action == "close" && d.Visible() || !d.run.Idle() {
					t.Fatal("obsolete dependency completion changed the replacement showing")
				}
			})
		})
	}
}

func TestDependenciesActualReadPanicReleasesLoadingAndRespectsRetarget(t *testing.T) {
	for _, retarget := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			a := newTestApp()
			sc, inst := newGConn(t)
			defer sc.Close()
			inst.OnFunc(func(q gosmotest.Query) bool { return strings.Contains(q.Text, "FROM sys.databases") },
				func(gosmotest.Query) gosmotest.Result { panic("dependency fixture panic") })
			d := NewPropertiesDialog(a)
			d.ShowDependencies(a, sc, "appdb", "dbo", "old")
			synctest.Wait()
			if a.wake.Pending() < 2 {
				t.Fatal("actual read did not queue panic repair before reporting")
			}
			if retarget {
				d.ShowDependencies(a, nil, "appdb", "dbo", "new")
			}
			a.drainPending()
			want := "stopped unexpectedly"
			if retarget {
				want = "Not connected"
			}
			if !strings.Contains(d.SelectedText(), want) || !d.run.Idle() {
				t.Fatalf("dependency panic left %q, want %q and an idle run", d.SelectedText(), want)
			}
		})
	}
}

func TestDependenciesReopenAppliesOnlyTheNewObjectsActualRows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestApp()
		sc, inst := newGConn(t, dbByNameResp("appdb", 5),
			fakeResponse{match: "WHERE  sed.referencing_id = OBJECT_ID(@p1)", cols: 5,
				rows: [][]driver.Value{{"dbo", "old_table", "USER_TABLE", false, false}}},
			fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5})
		defer sc.Close()
		d := NewPropertiesDialog(a)
		d.ShowDependencies(a, sc, "appdb", "dbo", "old")
		synctest.Wait()
		if a.wake.Pending() == 0 {
			t.Fatal("old populated result was not queued")
		}
		d.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
		inst.Rescript([]fakeResponse{dbByNameResp("appdb", 5),
			{match: "WHERE  sed.referencing_id = OBJECT_ID(@p1)", cols: 5,
				rows: [][]driver.Value{{"sales", "new_table", "USER_TABLE", false, false}}},
			{match: "sys.dm_sql_referencing_entities", cols: 5,
				rows: [][]driver.Value{{"sales", "consumer", "VIEW", false, false}}},
		})
		d.ShowDependencies(a, sc, "appdb", "sales", "new")
		synctest.Wait()
		a.drainPending()
		if !d.Visible() || !d.run.Idle() || d.SelectedText() != "sales.new_table (USER_TABLE)" {
			t.Fatalf("reopened dialog did not accept the new dependency: %q", d.SelectedText())
		}
		d.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
		if d.SelectedText() != "sales.consumer (VIEW)" {
			t.Fatalf("Used By did not retain the actual new result: %q", d.SelectedText())
		}
	})
}

// An unqualified EXEC target is matched by name, not by the catalog, so its row
// must not read like a resolved reference: another caller's default schema can
// reach a different object.
func TestDependencyLabelMarksACallerDependentEdge(t *testing.T) {
	for _, c := range []struct {
		dep  gosmo.Dependency
		want string
	}{
		{gosmo.Dependency{Schema: "dbo", Name: "parent", TypeDesc: "USER_TABLE"}, "dbo.parent (USER_TABLE)"},
		{gosmo.Dependency{Schema: "dbo", Name: "dep_b", TypeDesc: "SQL_STORED_PROCEDURE", IsCallerDependent: true},
			"dbo.dep_b (SQL_STORED_PROCEDURE, caller-dependent)"},
	} {
		if got := dependencyLabel(&c.dep); got != c.want {
			t.Errorf("dependencyLabel(%+v) = %q, want %q", c.dep, got, c.want)
		}
	}
}
