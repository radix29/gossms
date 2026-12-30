package tui

import (
	"database/sql/driver"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
)

const ssisTypeName = "SQL Server Integration Services Package"

func ssisPackageRows(names ...string) fakeResponse {
	r := fakeResponse{match: "catalog.packages", cols: 12}
	for i, n := range names {
		r.rows = append(r.rows, []driver.Value{"etl", "load", int64(i + 1), n, "", true, int64(1), int64(0), int64(0), int64(8), "N", nil})
	}
	return r
}

// Choose Package is there for an SSIS step alone, lists the catalog, and puts the
// command of the options chosen in the step, which runs under an SSIS proxy.
func TestJobStepFromACatalogPackage(t *testing.T) {
	inst, apply, form, _ := loadTypedSteps(t, ssisAccessRow(true, true), ssisPackageRows("Copy.dtsx", "Main.dtsx"),
		fakeResponse{match: "catalog.object_parameters", cols: 11},
		fakeResponse{match: "catalog.environment_references", cols: 5},
		fakeResponse{match: "WHEN DB_ID(@p1) IS NULL", cols: 1, rows: [][]driver.Value{{true}}},
		fakeResponse{match: "catalog.catalog_properties", cols: 2})
	d := openStep(t, form, "New...")
	app := d.app
	if d.panel.choosePackage.Enabled() {
		t.Error("a T-SQL step offers a package")
	}
	editText(t, d.general(), "Step name", "Run it")
	editSelect(t, d.general(), "Type", ssisTypeName)
	if got, want := selectRow(t, d.general(), "Run as").Items(), []string{agentServiceAccountItem, "etl"}; !slices.Equal(got, want) {
		t.Errorf("Run as %q, want %q", got, want)
	}
	editSelect(t, d.general(), "Run as", "etl")
	clickButton(t, d.general(), "Choose Package...")
	list := app.ssisPackagesDialog()
	drainUntil(t, app, list.Visible, "the packages")
	if len(list.packages) != 2 || list.packages[1].SSISFolder != "etl" || list.packages[1].SSISProject != "load" {
		t.Fatalf("packages = %+v", list.packages)
	}
	list.HandleKey(key(tcell.KeyDown))
	list.HandleKey(key(tcell.KeyEnter))
	if list.Visible() {
		t.Error("the list stays open")
	}

	options := app.executeSSISDialog()
	if !options.Visible() {
		t.Fatal("the options did not open")
	}
	drainUntil(t, app, func() bool { return options.prefetch != nil }, "the options")
	editCheck(t, options.forms[ssisRunGeneral], "32-bit runtime", true)
	options.OnOK()
	if options.Visible() || app.newJobDialog().Visible() || !d.Visible() {
		t.Error("OK does not go back to the step")
	}
	command := editorRow(t, d.general(), "Command").Value()
	if !strings.HasPrefix(command, `/ISSERVER "\"\SSISDB\etl\load\Main.dtsx\"" /SERVER "\"`+options.prefetch.server+`\"" /X86`) {
		t.Errorf("command = %s", command)
	}
	d.pressOK(t)
	applyOneStatement(t, inst, apply, "sp_add_jobstep", "@subsystem = N'SSIS'", "@proxy_name = N'etl'", "Main.dtsx")
}

// Without a catalog the dialog says so and keeps the command typed.
func TestJobStepChoosePackageWithoutACatalog(t *testing.T) {
	_, _, form, _ := loadTypedSteps(t, fakeResponse{match: "WHERE sid = SUSER_SID()", cols: 5, rows: [][]driver.Value{{false, false, false, true, true}}})
	d := openStep(t, form, "New...")
	editSelect(t, d.general(), "Type", ssisTypeName)
	editEditor(t, d.general(), "Command", "/FILE a.dtsx")
	clickButton(t, d.general(), "Choose Package...")
	drainUntil(t, d.app, func() bool { return d.Message() != "" }, "the refusal")
	if !strings.Contains(d.Message(), "no SSISDB catalog") || d.app.ssisPackagesDialog().Visible() || d.panel.commandField.Value() != "/FILE a.dtsx" {
		t.Errorf("message %q, command %q", d.Message(), d.panel.commandField.Value())
	}
}

// An SSIS step made elsewhere is edited like any other.
func TestJobStepsEditAnSSISStep(t *testing.T) {
	inst, apply, form, _ := loadJobSteps(t, 1, 1, fakeResponse{match: "FROM   msdb.dbo.sysjobsteps", cols: 24,
		rows: [][]driver.Value{jobStepRow(1, "Load", "SSIS", "/FILE a.dtsx", "master")}})
	setCommand(t, form, "/FILE b.dtsx")
	applyOneStatement(t, inst, apply, "sp_update_jobstep", "@subsystem = N'SSIS'", "@command = N'/FILE b.dtsx'")
}
