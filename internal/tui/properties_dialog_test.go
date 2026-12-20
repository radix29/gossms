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

func TestDependenciesDriverFailureReleasesLoadingAndRespectsRetarget(t *testing.T) {
	for _, retarget := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			a := newTestApp()
			sc, inst := newGConn(t)
			defer sc.Close()
			inst.OnFunc(func(q gosmotest.Query) bool { return strings.Contains(q.Text, "FROM sys.databases") },
				gosmotest.Fail(errors.New("dependency driver failure")))
			d := NewPropertiesDialog(a)
			d.ShowDependencies(a, sc, "appdb", "dbo", "old")
			synctest.Wait()
			if a.wake.Pending() == 0 {
				t.Fatal("actual read did not queue its failed completion")
			}
			if retarget {
				d.ShowDependencies(a, nil, "appdb", "dbo", "new")
			}
			a.drainPending()
			want := "dependency driver failure"
			if retarget {
				want = "Not connected"
			}
			if !strings.Contains(d.SelectedText(), want) || !d.run.Idle() {
				t.Fatalf("dependency failure left %q, want %q and an idle run", d.SelectedText(), want)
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
			fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5},
			fakeResponse{match: "HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', @p1)", arg: "VIEW DEFINITION",
				cols: 1, rows: [][]driver.Value{{true}}})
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

func TestDependenciesEmptyListsRequireDatabaseVisibility(t *testing.T) {
	const unavailable = "N/A (database VIEW DEFINITION required)"
	probeErr := errors.New("visibility read failed")
	for _, tc := range []struct {
		name                   string
		depends, used, visible bool
		probeErr               error
		want                   []string
	}{
		{"visible empty", false, false, true, nil, []string{"(none)", "(none)"}},
		{"hidden empty", false, false, false, nil, []string{unavailable, unavailable}},
		{"hidden depends", false, true, false, nil, []string{unavailable, "dbo.consumer (VIEW)"}},
		{"hidden used by", true, false, false, nil, []string{"dbo.parent (USER_TABLE)", unavailable}},
		{"populated", true, true, false, nil, []string{"dbo.parent (USER_TABLE)", "dbo.consumer (VIEW)"}},
		{"probe error", false, false, false, probeErr, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				deps := fakeResponse{match: "WHERE  sed.referencing_id = OBJECT_ID(@p1)", cols: 5}
				used := fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5}
				if tc.depends {
					deps.rows = [][]driver.Value{{"dbo", "parent", "USER_TABLE", false, false}}
				}
				if tc.used {
					used.rows = [][]driver.Value{{"dbo", "consumer", "VIEW", false, false}}
				}
				sc, inst := newGConn(t, dbByNameResp("appdb", 5), deps, used,
					fakeResponse{match: "HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', @p1)", arg: "VIEW DEFINITION",
						cols: 1, rows: [][]driver.Value{{tc.visible}}, err: tc.probeErr})
				defer sc.Close()
				a := newTestApp()
				d := NewPropertiesDialog(a)
				d.ShowDependencies(a, sc, "appdb", "dbo", "target")
				synctest.Wait()
				a.drainPending()
				if !d.run.Idle() {
					t.Fatal("dependency visibility read retained its loading state")
				}
				if tc.probeErr != nil {
					if !strings.Contains(d.SelectedText(), probeErr.Error()) {
						t.Fatalf("visibility error was hidden as an empty list: %q", d.SelectedText())
					}
					return
				}
				for i, want := range tc.want {
					if i != 0 {
						d.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
					}
					if got := d.SelectedText(); got != want {
						t.Fatalf("dependency row %d = %q, want %q", i, got, want)
					}
				}
				wantProbes := 1
				if tc.depends && tc.used {
					wantProbes = 0
				}
				if got := len(inst.Reads("HAS_PERMS_BY_NAME")); got != wantProbes {
					t.Fatalf("visibility probes = %d, want %d", got, wantProbes)
				}
			})
		})
	}
}

func TestDependenciesVisibilityReadCancelsOnRetarget(t *testing.T) {
	for _, action := range []string{"about", "close"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gate := make(chan struct{})
				defer close(gate)
				sc, inst := newGConn(t, dbByNameResp("appdb", 5),
					fakeResponse{match: "WHERE  sed.referencing_id = OBJECT_ID(@p1)", cols: 5},
					fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5},
					fakeResponse{match: "HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', @p1)",
						arg: "VIEW DEFINITION", cols: 1, block: gate})
				defer sc.Close()
				a := newTestApp()
				d := NewPropertiesDialog(a)
				d.ShowDependencies(a, sc, "appdb", "dbo", "target")
				synctest.Wait()
				contexts := readContexts(inst, "HAS_PERMS_BY_NAME")
				if len(contexts) != 1 || contexts[0].Err() != nil {
					t.Fatal("fixture did not block the actual visibility read")
				}
				if action == "about" {
					d.ShowGenericProperties("About", []PropertyRow{{Key: "Version", Value: "current"}})
				} else {
					d.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
				}
				synctest.Wait()
				a.drainPending()
				if contexts[0].Err() == nil || !d.run.Idle() {
					t.Fatal("obsolete visibility read kept its context or loading state")
				}
				if action == "about" && d.SelectedText() != "current" || action == "close" && d.Visible() {
					t.Fatal("obsolete visibility completion changed the replacement showing")
				}
			})
		})
	}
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
