package tui

import (
	"database/sql/driver"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// importTestFile writes a policy file: autoclose_off on the databases db_sales
// names, evaluated on schedule and enabled, in category Safety.
func importTestFile(t *testing.T) string {
	t.Helper()
	data, err := gosmo.FormatPolicyFile(&gosmo.PolicyFile{
		Policy: gosmo.CreatePolicyRequest{Name: "pol", Condition: "autoclose_off", Facet: "IDatabaseOptions", Category: "Safety",
			Targets: []gosmo.PolicyTargetSpec{{TypeSkeleton: "Server/Database", IsEnabled: true,
				Levels: []gosmo.PolicyTargetLevelSpec{{TypeSkeleton: "Server/Database", Condition: "db_sales"}}}},
			EvaluationMode: gosmo.PolicyOnSchedule, IsEnabled: true, ScheduleUID: policySched3},
		ObjectSet: "pol_ObjectSet",
		Conditions: []gosmo.CreatePolicyConditionRequest{
			{Name: "autoclose_off", Facet: "IDatabaseOptions", Expression: policyCmp(t, "AutoClose", "=", "False")},
			{Name: "db_sales", Facet: "Database", Expression: policyCmp(t, "Name", "=", "sales")},
		},
		Schedule: &gosmo.CreateScheduleRequest{Name: "Daily", FreqType: gosmo.FreqDaily, FreqInterval: 1, FreqSubdayType: gosmo.SubdayOnce, ActiveEndTime: 235959},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "pol.xml")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func importCondition(t *testing.T, name, facet string, e gosmo.PolicyExpr, system bool) fakeResponse {
	t.Helper()
	xml, err := gosmo.FormatPolicyExpr(e)
	if err != nil {
		t.Fatal(err)
	}
	return fakeResponse{match: "WHERE c.name = @p1", arg: name, cols: 12, rows: [][]driver.Value{
		{int64(30), name, facet, xml, "", system, int64(0), "", "sa", policyCreated, "", nil}}}
}

// importServer has nothing the file names, but for what responses answer first.
func importServer(t *testing.T, responses ...fakeResponse) (*db.ServerConn, *gFake) {
	t.Helper()
	return newGConn(t, append(responses,
		fakeResponse{match: "WHERE c.name = @p1", cols: 12},
		fakeResponse{match: "WHERE p.name = @p1", cols: 23},
		fakeResponse{match: policyCategoryRead, cols: 3},
		fakeResponse{match: "WHERE sch.schedule_uid", cols: 17},
		noObjectSets)...)
}

func openImport(t *testing.T, sc *db.ServerConn) (*App, *ImportPolicyDialog) {
	t.Helper()
	a := newTestApp()
	eventSessionMenuItem(t, a, policyLeaf(sc, NodePolicies, "", false), "Import Policy...").Action()
	d := a.importPolicyDialog()
	drainUntil(t, a, func() bool { return d.prefetch != nil }, "Import Policy")
	return a, d
}

func readImport(t *testing.T, a *App, d *ImportPolicyDialog, path string) *propsheet.Form {
	t.Helper()
	f := d.forms[0]
	editText(t, f, "Policy file", path)
	clickButton(t, f, "Read File")
	drainUntil(t, a, func() bool { return hintText(t, f) != "Reading the file..." }, "the file")
	return f
}

func TestImportPolicyShowsWhatItWillMeet(t *testing.T) {
	t.Run("new server", func(t *testing.T) {
		sc, _ := importServer(t)
		a, d := openImport(t, sc)
		f := readImport(t, a, d, importTestFile(t))
		want := [][]string{{"Policy", "pol", "New"}, {"Condition", "autoclose_off", "New"}, {"Condition", "db_sales", "New"},
			{"Category", "Safety", "New: mandated for every database"}, {"Schedule", "Daily", "New"}}
		if got := gridRowsOf(t, f); !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("grid %q\nwant %q (%s)", got, want, hintText(t, f))
		}
		if n := formNotes(f); !strings.Contains(n, `Facet Database Options, evaluation "On schedule", enabled in the file.`) {
			t.Errorf("notes %s", n)
		}
		if d.read.replaces() {
			t.Error("a new policy counts as a replacement")
		}
		got := strings.Join(scriptRun(t, &d.newObjectDialog), "\n")
		for _, w := range []string{"sp_syspolicy_add_condition @name = N'db_sales'", "sp_syspolicy_add_policy_category", "@schedule_uid = N'" + policySched3 + "'", "sp_syspolicy_add_policy @name = N'pol'"} {
			if !strings.Contains(got, w) {
				t.Errorf("no %s in\n%s", w, got)
			}
		}
		// Disabled is the default, whatever the file says.
		if strings.Contains(got, "@is_enabled = 1") {
			t.Errorf("imported enabled:\n%s", got)
		}
		editSelect(t, f, "Policy state", "As in the file")
		if got := strings.Join(scriptRun(t, &d.newObjectDialog), "\n"); !strings.Contains(got, "@is_enabled = 1") {
			t.Errorf("the file's state is not kept:\n%s", got)
		}
	})
	t.Run("namesakes", func(t *testing.T) {
		pol := storedPolicy(gosmo.PolicyOnDemand, false, false, "", "")
		pol.match = "WHERE p.name = @p1"
		users := policyRows()
		users.match = "WHERE  p.condition_id"
		sc, _ := importServer(t, pol, users,
			importCondition(t, "autoclose_off", "IDatabaseOptions", policyCmp(t, "AutoClose", "=", "False"), false),
			importCondition(t, "db_sales", "Database", policyCmp(t, "Name", "=", "other"), false),
			fakeResponse{match: policyCategoryRead, cols: 3, rows: [][]driver.Value{{int64(2), "Safety", false}}},
			fakeResponse{match: "WHERE sch.schedule_uid", cols: 17, rows: [][]driver.Value{scheduleRow(3, "Hourly", 4, 1, 0, "sa")}})
		a, d := openImport(t, sc)
		f := readImport(t, a, d, importTestFile(t))
		rows := gridRowsOf(t, f)
		if len(rows) != 5 {
			t.Fatalf("grid %q (%s)", rows, hintText(t, f))
		}
		// no_autoclose has the replaced policy's id; the other two do not.
		for i, want := range []string{"Exists: will be replaced", "The same: used as it is", "Differs: will be replaced, also for AlwaysOnHealth, no_xp", "Exists"} {
			if rows[i][2] != want {
				t.Errorf("%s %s: %q, want %q", rows[i][0], rows[i][1], rows[i][2], want)
			}
		}

		// OK asks, and No sends nothing.
		confirm := a.confirmDialog()
		d.OnOK()
		if !confirm.Visible() || !strings.Contains(confirm.Message(), `Policy "pol" already exists.`) ||
			!strings.Contains(confirm.Message(), "also changes AlwaysOnHealth, no_xp.") {
			t.Fatalf("asked %v: %s", confirm.Visible(), confirm.Message())
		}
		confirm.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
		if d.Applying() || d.created {
			t.Error("declining imported")
		}
		if got := strings.Join(scriptRun(t, &d.newObjectDialog), "\n"); !strings.Contains(got, "sp_syspolicy_update_condition @name = N'db_sales'") ||
			!strings.Contains(got, "sp_syspolicy_update_policy @name = N'pol'") {
			t.Errorf("replacing wrote\n%s", got)
		}
	})
}

func TestImportPolicyRefusals(t *testing.T) {
	path := importTestFile(t)
	sc, inst := importServer(t)
	a, d := openImport(t, sc)
	refused := func(what, want string) {
		t.Helper()
		if err := d.preflight(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", what, err, want)
		}
	}
	refused("nothing read", "read the policy file first")
	f := readImport(t, a, d, path)
	if err := d.preflight(); err != nil {
		t.Fatal(err)
	}
	editText(t, f, "Policy file", path+"x")
	refused("another path typed", "read the policy file first")

	other := filepath.Join(t.TempDir(), "plan.xml")
	if err := os.WriteFile(other, []byte("<ShowPlanXML/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{other: "holds no policy", filepath.Join(t.TempDir(), "none.xml"): "none.xml"} {
		if readImport(t, a, d, file); !strings.Contains(hintText(t, f), want) || len(gridRowsOf(t, f)) != 0 {
			t.Errorf("%s: hint %q, grid %q", file, hintText(t, f), gridRowsOf(t, f))
		}
		refused("an unreadable file", "read the policy file first")
	}
	if got := inst.Statements(); len(got) != 0 {
		t.Errorf("reading files wrote %q", got)
	}

	// A system object is left alone: goSSMS protects it, the server does not.
	users := fakeResponse{match: "WHERE  p.condition_id", cols: 23}
	sc, _ = importServer(t, users, importCondition(t, "db_sales", "Database", policyCmp(t, "Name", "=", "other"), true))
	a, d = openImport(t, sc)
	readImport(t, a, d, path)
	refused("a system condition", `the condition "db_sales", which SQL Server installed`)
}

func TestExportPolicyWritesTheFile(t *testing.T) {
	sc, inst := newGConn(t, append([]fakeResponse{storedPolicy(gosmo.PolicyOnDemand, false, false, "", "")},
		append(policyTargetSets(""), importCondition(t, "autoclose_off", "IDatabaseOptions", policyCmp(t, "AutoClose", "=", "False"), false))...)...)
	a := newTestApp()
	for _, system := range []bool{false, true} {
		eventSessionMenuItem(t, a, policyLeaf(sc, NodePolicy, "pol", system), "Export Policy...").Action()
		drainUntil(t, a, a.fileDialog().Visible, "the save prompt")
		a.fileDialog().Hide()
	}
	data, err := policyFileOf(t.Context(), sc, "pol")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "pol.xml")
	a.writeExport(`Policy "pol"`, path, data)
	// Wait for the result, not for the file: on Windows os.Stat sees it while the
	// writer's rename still holds it, and opening it then fails.
	drainUntil(t, a, func() bool { return !strings.HasPrefix(a.statusText, "Exporting to ") }, "the export to finish")
	if want := fmt.Sprintf("Policy %q exported to %s", "pol", path); a.statusText != want {
		t.Fatalf("status = %q, want %q", a.statusText, want)
	}
	got, err := readPolicyFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := gosmo.ParsePolicyFile(got)
	if err != nil || f.Policy.Name != "pol" || f.Policy.HelpText != "help" || len(f.Policy.Targets) != 1 || len(f.Conditions) != 1 {
		t.Errorf("exported %+v, %v", f, err)
	}
	if got := inst.Statements(); len(got) != 0 {
		t.Errorf("exporting wrote %q", got)
	}
}
