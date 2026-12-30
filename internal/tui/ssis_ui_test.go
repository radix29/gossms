package tui

import (
	"database/sql/driver"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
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
	set := newSSISParameterEdit(&gosmo.SSISParameter{Name: "Region", DataType: "String", ValueSet: true, Value: new("APAC"), DesignDefault: new("EMEA")})
	set.source = ssisFromProject
	if cells := set.cells(); !slices.Contains(cells, "EMEA") || slices.Contains(cells, "APAC") {
		t.Errorf("back to the deployed value shows %q", cells)
	}
	if set.source = ssisFromValue; set.changed() || set.shown() != "APAC" {
		t.Errorf("the value set here is lost on the way: %q", set.shown())
	}
	unset := newSSISParameterEdit(&gosmo.SSISParameter{Name: "Key", DataType: "String", Sensitive: true})
	if unset.source = ssisFromValue; unset.refusal() == nil {
		t.Error("an empty sensitive value would replace the deployed one")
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
		{Name: "Token", DataType: "String", Value: `$(DATE)`}, // Agent does not start the step (17, 2026-12-30)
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

// Protecting a stored value and then clearing the masked field keeps the value,
// as the page says: an empty one was once sent in its place.
func TestSSISProtectedVariableKeepsItsValue(t *testing.T) {
	e := newSSISVariableEdit(&gosmo.SSISVariable{Name: "key", DataType: "String", Value: new("abc")})
	e.sensitive, e.value = true, ""
	if c := e.changes(); e.refusal() != nil || c.Value != nil || c.Sensitive == nil || !*c.Sensitive {
		t.Errorf("sends %+v, refusal %v; want the protection alone", c, e.refusal())
	}
}

func TestRenamedSSISFolderKey(t *testing.T) {
	folder := nodeData{Type: NodeSSISFolder, Name: "etl", SSISFolder: "etl"}
	if got, want := renamedKey(folder, "new"), (nodeData{Type: NodeSSISFolder, Name: "new", SSISFolder: "new"}).key(); got != want {
		t.Errorf("a renamed folder is looked for as %+v, listed as %+v", got, want)
	}
	env := nodeData{Type: NodeSSISEnvironment, Name: "prod", SSISFolder: "etl"}
	if k := renamedKey(env, "new"); k.SSISFolder != "etl" || k.Name != "new" {
		t.Errorf("a renamed environment = %+v", k)
	}
}

// dtexec takes True and False alone; the page takes 1 and 0 too.
func TestSSISJobCommandSpellsBooleans(t *testing.T) {
	for value, want := range map[string]string{"1": "True", " true ": "True", "0": "False", "False": "False"} {
		got, err := ssisJobCommand("SRV", nodeData{}, gosmo.SSISExecuteRequest{Package: "a.dtsx",
			Parameters: []gosmo.SSISRunParameter{{Name: "Full", DataType: "Boolean", Value: value}}})
		if err != nil || !strings.Contains(got, `/Par "\"Full(Boolean)\"";"\"`+want+`\""`) {
			t.Errorf("%q: %s, %v; want %s", value, got, err, want)
		}
	}
	got, err := ssisJobCommand("SRV", nodeData{}, gosmo.SSISExecuteRequest{Package: "a.dtsx",
		Parameters: []gosmo.SSISRunParameter{{Name: "N", DataType: "Int32", Value: "1"}}})
	if err != nil || !strings.Contains(got, `"\"1\""`) {
		t.Errorf("a number is respelled: %s, %v", got, err)
	}
}

// After Apply, OK on another folder deploys there; on the same one it closes.
func TestSSISDeployToAnotherFolderIsAnotherDeployment(t *testing.T) {
	sc, _ := newGConn(t)
	d := newTestApp().deploySSISProjectDialog()
	d.sc, d.at = sc, nodeData{SSISFolder: "a"}
	d.forms, d.applyFns = make([]*propsheet.Form, 1), make([]propApply, 1)
	d.buildPages(&ssisDeployPrefetch{folders: []string{"a", "b"}})
	textRow(t, d.forms[0], "Project file").SetValue("x.ispac")
	d.read = &ssisDeployRead{source: "file:x.ispac", file: &gosmo.SSISProjectFile{Name: "load"}}
	if err := d.preflight(); err != nil {
		t.Fatal(err)
	}
	d.created = true
	d.afterCreate()
	folder := selectRow(t, d.forms[0], "Folder")
	if folder.Edit(1); d.created {
		t.Error("folder b counts as deployed to")
	}
	if folder.Edit(0); !d.created {
		t.Error("back on folder a, OK would deploy again")
	}
	path := textRow(t, d.forms[0], "Project file")
	if path.Edit("y.ispac"); d.created {
		t.Error("another file counts as deployed")
	}
	if path.Edit("x.ispac"); !d.created {
		t.Error("back on the file deployed, OK would deploy again")
	}
}

// The Details were read again when the operation started, and say that it runs.
func TestSSISOperationsEndDropsTheDetails(t *testing.T) {
	sc, _ := newGConn(t, fakeResponse{match: "catalog.operations", cols: 11, rows: [][]driver.Value{
		{int64(7), int64(301), "Main.dtsx", int64(7), time.Now(), time.Now(), time.Now(), "me", "", int64(0), ""}}},
		fakeResponse{match: "catalog.event_messages", cols: 8})
	a := newTestApp()
	a.detailBrowser = NewDetailBrowser("test")
	a.connections = append(a.connections, sc)
	node := ssisTestNode(sc, NodeSSISProjects, "", false)
	p := NewSSISOperationsPanel(a, sc, ssisOpsView{})
	for _, was := range []gosmo.SSISStatus{gosmo.SSISStatusSucceeded, gosmo.SSISStatusRunning} {
		a.detailBrowser.cache[node] = &detailResult{}
		p.open, p.op = 7, &ssisOpRow{id: 7, typ: gosmo.SSISOpValidatePackage, status: was}
		p.Load()
		waitAndDrain(t, a)
		if p.op.status != gosmo.SSISStatusSucceeded {
			t.Fatalf("read as %v: %s", p.op.status, p.Grid.Status())
		}
		if _, cached := a.detailBrowser.cache[node]; cached != was.Finished() {
			t.Errorf("after %v then Succeeded the Details are cached: %v", was, cached)
		}
	}
}

// The catalog refuses to stop an operation that is only pending (Msg 27124).
func TestSSISOnlyARunningOperationStops(t *testing.T) {
	for st, want := range map[gosmo.SSISStatus]bool{gosmo.SSISStatusRunning: true, gosmo.SSISStatusPending: false,
		gosmo.SSISStatusStopping: false, gosmo.SSISStatusSucceeded: false} {
		if got := (&ssisOpRow{typ: gosmo.SSISOpExecute, status: st}).stoppable(); got != want {
			t.Errorf("%v: stoppable %v", st, got)
		}
	}
}

// A file still being read when the source changes to a catalog with no project
// must not land as the project to deploy.
func TestSSISDeploySourceChangeAbandonsTheRead(t *testing.T) {
	sc, _ := newGConn(t)
	d := newTestApp().deploySSISProjectDialog()
	d.sc = sc
	d.forms, d.applyFns = make([]*propsheet.Form, 1), make([]propApply, 1)
	d.buildPages(&ssisDeployPrefetch{folders: []string{"a"}})
	_, token := d.sourceRead.BeginTimeout(t.Context(), serverWriteTimeout)
	radioRow(t, d.forms[0], "Deploy from").Edit(1)
	if d.sourceRead.Done(token) {
		t.Error("the file's read is still wanted")
	}
}

// A running operation is read again every few seconds under the row being read.
func TestSSISFollowKeepsTheDetailsScroll(t *testing.T) {
	sc, _ := newGConn(t)
	p := NewSSISOperationsPanel(newTestApp(), sc, ssisOpsView{})
	p.SetBounds(0, 0, 120, 40)
	p.columns = []string{"Message"}
	row := func(key string) ssisRowText { return ssisRowText{key: key, cells: []string{key}} }
	p.entries = []ssisRowText{row("msg0"), row("msg1")}
	p.applyFilter()
	p.Grid.SetSelectedRow(1)
	p.Details.Scroll = 5
	p.entries = append(slices.Clone(p.entries), row("msg2"))
	if p.applyFilter(); p.Details.Scroll != 5 {
		t.Errorf("a re-read scrolls the details to %d, want 5", p.Details.Scroll)
	}
	p.filter.SetValue("msg2")
	if p.applyFilter(); p.Details.Scroll != 0 {
		t.Errorf("another row keeps scroll %d", p.Details.Scroll)
	}
}

// A re-read list has moved: new operations on top, ended ones gone. The cursor,
// and Stop with it, stays on its operation, also when its status changed.
func TestSSISRefreshKeepsTheOperationSelected(t *testing.T) {
	sc, _ := newGConn(t)
	p := NewSSISOperationsPanel(newTestApp(), sc, ssisOpsView{})
	p.SetBounds(0, 0, 120, 40)
	p.columns = ssisOpsColumns
	list := func(status gosmo.SSISStatus, ids ...int64) {
		p.entries = nil
		for _, id := range ids {
			p.entries = append(p.entries, (&ssisOpRow{id: id, typ: gosmo.SSISOpExecute, status: status}).row(time.Now()))
		}
		p.applyFilter()
	}
	list(gosmo.SSISStatusPending, 9, 8, 7)
	p.Grid.SetSelectedRow(1)
	list(gosmo.SSISStatusRunning, 11, 10, 9, 8, 7)
	if op := p.target(); op == nil || op.id != 8 {
		t.Errorf("after two new operations the cursor is on %+v, want 8", op)
	}
	list(gosmo.SSISStatusRunning, 8, 7)
	if op := p.target(); op == nil || op.id != 8 {
		t.Errorf("after others ended the cursor is on %+v, want 8", op)
	}
}

// Looking at another source and coming back keeps a value just typed.
func TestSSISParameterSourceKeepsATypedValue(t *testing.T) {
	sc, _ := newGConn(t,
		fakeResponse{match: "catalog.object_parameters", cols: 11, rows: [][]driver.Value{
			{int64(1), "", "Region", "String", false, false, "", "EMEA", "APAC", true, ""}}},
		fakeResponse{match: "catalog.environment_references", cols: 5})
	page := pageSSISParameters(func() *gosmo.SSISProject {
		return ssisProjectOf(sc, nodeData{SSISFolder: "etl", SSISProject: "load"})
	}, "Parameters", false)
	f, _, err := page.load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	value, source := textRow(t, f, "Value"), selectRow(t, f, "Value from")
	value.Edit("LATAM")
	source.Edit(int(ssisFromProject))
	if value.Value() != "EMEA" {
		t.Errorf("the deployed project's value shows as %q", value.Value())
	}
	source.Edit(int(ssisFromValue))
	if value.Value() != "LATAM" {
		t.Errorf("back on the value set here it is %q, want the one typed", value.Value())
	}
}

func TestSSISRequiredSensitiveParameterSaysItHasNoValue(t *testing.T) {
	e := newSSISParameterEdit(&gosmo.SSISParameter{Name: "Key", DataType: "String", Required: true, Sensitive: true})
	if cells := e.cells(); slices.Contains(cells, ssisSensitiveText) {
		t.Errorf("a required parameter without a value reads %q", cells)
	}
}

// The catalog finds a project whatever the case of its name.
func TestSSISIsProjectIgnoresCase(t *testing.T) {
	sc, _ := newGConn(t)
	p := sc.Server.IntegrationServices().FolderRef("ETL").ProjectRef("Load")
	if !ssisIsProject(p, "etl", "LOAD") || ssisIsProject(p, "etl", "Load2") || ssisIsProject(p, "other", "Load") {
		t.Error("a project is not told by its folder and name")
	}
}

// Following a running operation reads only the messages logged since the last
// read; once it has ended all are read, one that was passed by included.
func TestSSISFollowReadsOnlyNewMessages(t *testing.T) {
	op := func(status gosmo.SSISStatus) [][]driver.Value {
		return [][]driver.Value{{int64(7), int64(301), "Main.dtsx", int64(status), time.Now(), time.Now(), nil, "me", "", int64(0), ""}}
	}
	msg := func(id int64) []driver.Value {
		return []driver.Value{id, time.Now(), int64(70), "text", "", "", "", ""}
	}
	const operation, since, all = 0, 1, 3
	sc, g := newGConn(t,
		fakeResponse{match: "catalog.operations", cols: 11, rows: op(gosmo.SSISStatusRunning)},
		fakeResponse{match: "m.event_message_id > @p2", arg: "12", cols: 8, rows: [][]driver.Value{msg(14)}},
		fakeResponse{match: "SELECT TOP (", cols: 8, rows: [][]driver.Value{msg(12), msg(11)}},
		fakeResponse{match: "catalog.event_messages", cols: 8})
	a := newTestApp()
	a.connections = append(a.connections, sc)
	p := NewSSISOperationsPanel(a, sc, ssisOpsView{})
	defer p.Close()
	check := func(when string, want ...string) {
		t.Helper()
		waitAndDrain(t, a)
		var got []string
		for _, r := range p.entries {
			got = append(got, r.key)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q (%s)", when, got, want, p.Grid.Status())
		}
	}
	p.Show(ssisOpsView{}, 7)
	check("opened", "msg11", "msg12")
	p.load(p.messages)
	check("followed", "msg11", "msg12", "msg14")
	if p.messages.last != 14 {
		t.Errorf("the next read starts after %d, want 14", p.messages.last)
	}
	p.stopFollowing()
	g.responses[operation].rows = op(gosmo.SSISStatusSucceeded)
	g.responses[all].rows = [][]driver.Value{msg(11), msg(12), msg(13), msg(14), msg(15)}
	g.responses[since].arg = "14"
	p.load(p.messages)
	check("ended", "msg11", "msg12", "msg13", "msg14", "msg15")
}

// Opening an operation reads its newest messages only. Following adds to them,
// and the read at its end goes back no further than they did.
func TestSSISOpenReadsTheNewestMessages(t *testing.T) {
	op := func(status gosmo.SSISStatus) [][]driver.Value {
		return [][]driver.Value{{int64(7), int64(301), "Main.dtsx", int64(status), time.Now(), time.Now(), nil, "me", "", int64(0), ""}}
	}
	msg := func(id int64) []driver.Value {
		return []driver.Value{id, time.Now(), int64(70), "text", "", "", "", ""}
	}
	const first = 101
	const last = first + ssisMessageLimit - 1
	var newest [][]driver.Value
	for id := int64(last); id >= first; id-- {
		newest = append(newest, msg(id))
	}
	const operation, since = 0, 2
	sc, g := newGConn(t,
		fakeResponse{match: "catalog.operations", cols: 11, rows: op(gosmo.SSISStatusRunning)},
		fakeResponse{match: fmt.Sprintf("SELECT TOP (%d) ", ssisMessageLimit), cols: 8, rows: newest},
		fakeResponse{match: "m.event_message_id > @p2", arg: strconv.Itoa(last), cols: 8, rows: [][]driver.Value{msg(last + 1)}})
	a := newTestApp()
	a.connections = append(a.connections, sc)
	p := NewSSISOperationsPanel(a, sc, ssisOpsView{})
	defer p.Close()
	check := func(when string, n int, lastID int64) {
		t.Helper()
		waitAndDrain(t, a)
		if len(p.entries) != n {
			t.Fatalf("%s: %d rows, want %d (%s)", when, len(p.entries), n, p.Grid.Status())
		}
		if a, b := p.entries[0].key, p.entries[n-1].key; a != "msg101" || b != fmt.Sprintf("msg%d", lastID) {
			t.Errorf("%s: %s to %s, want msg101 to msg%d", when, a, b, lastID)
		}
		if !strings.Contains(p.Grid.Status(), "the server has more") {
			t.Errorf("%s: the status hides that there are more: %s", when, p.Grid.Status())
		}
	}
	p.Show(ssisOpsView{}, 7)
	check("opened", ssisMessageLimit, last)
	p.load(p.messages)
	check("followed", ssisMessageLimit+1, last+1)
	p.stopFollowing()
	g.responses[operation].rows = op(gosmo.SSISStatusSucceeded)
	slices.Reverse(newest)
	g.responses[since].arg = strconv.Itoa(first - 1)
	g.responses[since].rows = append(newest, msg(last+1), msg(last+2))
	p.load(p.messages)
	check("ended", ssisMessageLimit+2, last+2)
}
