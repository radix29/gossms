package tui

import (
	"database/sql/driver"
	"slices"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
)

// ssisAccessRow answers gosmo's IntegrationServices.Access.
func ssisAccessRow(sqlLogin, admin bool) fakeResponse {
	return fakeResponse{match: "WHERE sid = SUSER_SID()", cols: 5, rows: [][]driver.Value{{true, true, true, sqlLogin, admin}}}
}

func ssisTestNode(sc *db.ServerConn, typ NodeType, name string, sqlLogin bool) *explorerNode {
	n := opTestNode(sc, typ, "", name, "")
	n.data.DBName, n.data.SSISFolder, n.data.SSISProject, n.data.SSISSQLLogin = "", "etl", "load", sqlLogin
	return n
}

// Every change to the catalog's contents is withheld from a SQL Server login
// with the reason, and nothing that only reads, or drops SSISDB, is.
func TestSSISChangesAreWithheldFromASQLLogin(t *testing.T) {
	refused := map[NodeType][]string{
		NodeSSISCatalog:      {"New Folder..."},
		NodeSSISFolder:       {"Deploy Project...", "New Environment...", "Rename...", "Delete..."},
		NodeSSISProjects:     {"Deploy Project..."},
		NodeSSISProject:      {"Validate...", "Versions...", "Export...", "Move to Folder...", "Delete..."},
		NodeSSISPackage:      {"Execute...", "Validate..."},
		NodeSSISEnvironments: {"New Environment..."},
		NodeSSISEnvironment:  {"Move to Folder...", "Rename...", "Delete..."},
	}
	a := newTestApp()
	sc, _ := newGConn(t)
	for typ, want := range refused {
		for _, sqlLogin := range []bool{false, true} {
			var got []string
			for _, item := range a.contextMenuItemsForNode(ssisTestNode(sc, typ, "x", sqlLogin)) {
				if item.Enabled != nil && !item.Enabled() && item.Label != "" {
					got = append(got, item.Label)
					if item.Note != ssisLoginNote {
						t.Errorf("%s: %s notes %q", nodeTypeName(typ), item.Label, item.Note)
					}
				}
			}
			slices.Sort(got)
			sorted := slices.Sorted(slices.Values(want))
			if !sqlLogin {
				sorted = nil
			}
			if !slices.Equal(got, sorted) {
				t.Errorf("%s, SQL login %v: withheld %q, want %q", nodeTypeName(typ), sqlLogin, got, sorted)
			}
		}
	}
	item := gateDeleteSelection(controls.MenuItem{Label: "Delete"}, sc, []nodeData{ssisTestNode(sc, NodeSSISProject, "x", true).data})
	if item.Enabled() || item.Note != ssisLoginNote {
		t.Errorf("Details' Delete: enabled %v, note %q", item.Enabled(), item.Note)
	}
}

func TestSSISParameterName(t *testing.T) {
	for _, tc := range [][3]string{
		{"Region", "", "Region"},
		{"CM.Target.ConnectionString", "Target", "ConnectionString"},
		{"CM.host.db.UserName", "host.db", "UserName"},
	} {
		if owner, prop := ssisParameterName(tc[0]); owner != tc[1] || prop != tc[2] {
			t.Errorf("%s = %q, %q", tc[0], owner, prop)
		}
	}
}

func TestSSISVariableEditSendsOnlyWhatChanged(t *testing.T) {
	stored := func() *ssisVariableEdit {
		return newSSISVariableEdit(&gosmo.SSISVariable{Name: "n", DataType: "Int32", Value: new("5")})
	}
	secret := func() *ssisVariableEdit {
		return newSSISVariableEdit(&gosmo.SSISVariable{Name: "s", DataType: "String", Sensitive: true})
	}
	if e := stored(); e.changed() || e.refusal() != nil {
		t.Error("an untouched variable is changed")
	}
	if e := secret(); e.changed() || e.refusal() != nil {
		t.Error("an untouched sensitive variable is changed")
	}
	// A new type goes with the value, so that the server has none to convert.
	e := stored()
	e.dataType = "Int64"
	if c := e.changes(); c.DataType == nil || c.Value == nil || *c.Value != "5" || c.Name != nil {
		t.Errorf("a new type sends %+v", c)
	}
	e.value = "five"
	if e.refusal() == nil {
		t.Error("five is taken as an Int64")
	}
	// Made not sensitive, the stored value would be decrypted for all to read.
	e = secret()
	e.sensitive = false
	if err := e.refusal(); err == nil || !strings.Contains(err.Error(), "again") {
		t.Errorf("no longer sensitive without a value: %v", err)
	}
	e.value = "open"
	if c := e.changes(); e.refusal() != nil || c.Sensitive == nil || c.Value == nil || *c.Value != "open" {
		t.Errorf("no longer sensitive sends %+v", c)
	}
	e = secret()
	e.value = "hush"
	for _, cell := range e.cells() {
		if strings.Contains(cell, "hush") {
			t.Errorf("the grid shows the sensitive value: %q", cell)
		}
	}
}

func TestSSISParameterEditSources(t *testing.T) {
	bound := newSSISParameterEdit(&gosmo.SSISParameter{Name: "Region", DataType: "String", ValueSet: true, Variable: "region", DesignDefault: new("EMEA")})
	if bound.source != ssisFromVariable || bound.changed() {
		t.Fatalf("a bound parameter loads as %v, changed %v", bound.source, bound.changed())
	}
	bound.source = ssisFromValue
	if !bound.changed() || bound.value != "EMEA" || bound.refusal() != nil {
		t.Errorf("a value instead starts from %q: %v", bound.value, bound.refusal())
	}
	bound.reset()
	if bound.changed() {
		t.Error("reset leaves it changed")
	}
	bound.variable = ""
	if bound.refusal() == nil {
		t.Error("bound to no variable is accepted")
	}
	secret := newSSISParameterEdit(&gosmo.SSISParameter{Name: "Key", DataType: "String", Sensitive: true, ValueSet: true})
	if secret.changed() || !slices.Contains(secret.cells(), ssisSensitiveText) {
		t.Errorf("a stored sensitive value: changed %v, cells %q", secret.changed(), secret.cells())
	}
}

func TestSSISRunNeedsEveryValue(t *testing.T) {
	bound := newSSISRunEdit(&gosmo.SSISParameter{Package: "a.dtsx", Name: "Region", DataType: "String", ValueSet: true, Variable: "region"})
	if bound.refusal(false) == nil || bound.refusal(true) != nil {
		t.Error("a bound parameter needs an environment, and only that")
	}
	required := newSSISRunEdit(&gosmo.SSISParameter{Name: "Code", DataType: "Int32", Required: true, DesignDefault: new("0")})
	if required.refusal(true) == nil {
		t.Error("a required parameter without a value is accepted")
	}
	required.override, required.value = true, "7"
	if err := required.refusal(false); err != nil {
		t.Error(err)
	}
	got := ssisRunParameters([]*ssisRunEdit{bound, required})
	if want := (gosmo.SSISRunParameter{Project: true, Name: "Code", DataType: "Int32", Value: "7"}); len(got) != 1 || got[0] != want {
		t.Errorf("run parameters = %+v", got)
	}
}

func TestSSISJobCommand(t *testing.T) {
	n := nodeData{SSISFolder: "etl", SSISProject: "load", Name: "Main.dtsx"}
	got, err := ssisJobCommand("SRV", n, gosmo.SSISExecuteRequest{Package: "Main.dtsx", ReferenceID: 3, Use32Bit: true,
		LoggingLevel: new(gosmo.SSISLoggingVerbose),
		Parameters: []gosmo.SSISRunParameter{
			{Project: true, Name: "Region", DataType: "String", Value: "A B"},
			{Name: "Seconds", DataType: "Int32", Value: "5"},
		}})
	want := `/ISSERVER "\"\SSISDB\etl\load\Main.dtsx\"" /SERVER "\"SRV\"" /X86 /ENVREFERENCE 3` +
		` /Par "\"$Project::Region\"";"\"A B\"" /Par "\"Seconds(Int32)\"";"\"5\""` +
		` /Par "\"$ServerOption::LOGGING_LEVEL(Int16)\"";3 /Par "\"$ServerOption::SYNCHRONIZED(Boolean)\"";True /CALLERINFO SQLAGENT /REPORTING E`
	if err != nil || got != want {
		t.Errorf("command = %s, %v\nwant      %s", got, err, want)
	}
	for _, p := range []gosmo.SSISRunParameter{
		{Name: "Key", DataType: "String", Sensitive: true, Value: "hush"},
		{Name: "Path", DataType: "String", Value: `C:\in\`},
		{Name: "Text", DataType: "String", Value: `say "hi"`},
	} {
		_, err := ssisJobCommand("SRV", n, gosmo.SSISExecuteRequest{Package: "Main.dtsx", Parameters: []gosmo.SSISRunParameter{p}})
		if err == nil || strings.Contains(err.Error(), "hush") {
			t.Errorf("%s: %v", p.Name, err)
		}
	}
}

func TestSSISSetupRefusal(t *testing.T) {
	ready := gosmo.SSISSetup{Sysadmin: true, InstallPath: `C:\DTS\`, BackupFileFound: true}
	if why := ssisSetupRefusal(&ready); why != "" {
		t.Errorf("a server that has everything is refused: %s", why)
	}
	for name, change := range map[string]func(*gosmo.SSISSetup){
		"exists":         func(s *gosmo.SSISSetup) { s.CatalogExists = true },
		"not a sysadmin": func(s *gosmo.SSISSetup) { s.Sysadmin = false },
		"no backup":      func(s *gosmo.SSISSetup) { s.BackupFileFound = false },
	} {
		s := ready
		change(&s)
		if ssisSetupRefusal(&s) == "" {
			t.Errorf("%s: not refused", name)
		}
	}
}

// ssisWritablePages are the writable pages of the four property sheets.
func ssisWritablePages(sc *db.ServerConn) []propPage {
	n := nodeData{SSISFolder: "etl", SSISProject: "load", Name: "test"}
	pages := slices.Concat(ssisCatalogPropPages(sc), ssisFolderPropPages(sc, n), ssisEnvironmentPropPages(sc, n), ssisProjectPropPages(sc, n))
	return slices.DeleteFunc(pages, func(p propPage) bool { return p.refusal == nil })
}

func TestSSISPagesAreRefusedToASQLLogin(t *testing.T) {
	for _, sqlLogin := range []bool{true, false} {
		sc, _ := newGConn(t, ssisAccessRow(sqlLogin, true))
		pages := ssisWritablePages(sc)
		if len(pages) != 10 {
			t.Fatalf("%d pages ask, want 10", len(pages))
		}
		for _, p := range pages {
			if got := p.refusal(t.Context()); (got == ssisLoginRefusal) != sqlLogin || !sqlLogin && got != "" {
				t.Errorf("SQL login %v: %s says %q", sqlLogin, p.title, got)
			}
		}
	}
}

// The value rows: one of the two is in use, and a sensitive one is masked.
func TestSSISValueRows(t *testing.T) {
	r := newSSISValueRows()
	r.show("v", true, true)
	if r.plain.Enabled() || !r.secret.Enabled() || r.plain.Value() != "" || r.value(true) != "v" {
		t.Error("a sensitive value shows in the clear row")
	}
	r.show("v", false, true)
	if !r.plain.Enabled() || r.secret.Enabled() || r.secret.Value() != "" || r.value(false) != "v" {
		t.Error("a plain value is not in the plain row")
	}
}
