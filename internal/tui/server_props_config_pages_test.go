package tui

import (
	"context"
	"database/sql/driver"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

func TestServerPropPagesHideOnlyUnsupportedFabricPages(t *testing.T) {
	for _, edition := range []int{0, 5, 6, 8, 11, 12} {
		sc, _ := newGConnFabric(t, edition == 11)
		if edition != 0 && edition != 11 {
			sc, _ = newGConnOnAzure(t, edition)
		}
		want := []string{"General", "Memory", "Processors", "Security", "Connections",
			"Database Settings", "Advanced", "Permissions"}
		if edition == 11 {
			want = []string{"General", "Permissions"}
		}
		pages := serverPropPages(sc)
		if got := propPageTitles(pages); !slices.Equal(got, want) {
			t.Errorf("edition %d: pages = %v, want %v", edition, got, want)
		}
		if p := pages[len(pages)-1]; len(p.requires) != 1 || p.requires[0].Name != "CONTROL SERVER" {
			t.Errorf("edition %d: Permissions lost its write gate: %v", edition, p.requires)
		}
	}
}

func TestServerGeneralHidesOnlyFabricInstanceInformation(t *testing.T) {
	for _, edition := range []int{0, 5, 6, 8, 11, 12} {
		t.Run(strconv.Itoa(edition), func(t *testing.T) {
			var sc *db.ServerConn
			var inst *gFake
			if edition == 11 {
				sc, inst = newGConnFabric(t, true)
			} else if edition == 0 {
				sc, inst = newGConn(t, configResponses()...)
			} else {
				sc, inst = newGConnOnAzure(t, edition, configResponses()...)
			}
			before := len(inst.Reads(""))
			form, apply := loadPageG(t, pageServerGeneral(sc), inst)
			if apply != nil {
				t.Fatal("General became writable")
			}
			for _, label := range []string{"Name", "Product", "Version", "Edition", "Engine edition",
				"Collation", "Language", "Platform", "Version string"} {
				if _, ok := findStatic(form, label); !ok {
					t.Errorf("basic information %q is missing", label)
				}
			}
			if got := staticValue(t, form, "Engine edition"); got != gosmo.EngineEdition(edition).String() && edition != 0 {
				t.Errorf("Engine edition = %q, want %q", got, gosmo.EngineEdition(edition).String())
			}
			for _, label := range []string{"Is clustered", "HADR enabled", "Single-user mode",
				"Authentication", "CPU count", "Memory", "Max worker threads"} {
				if _, ok := findStatic(form, label); ok != (edition != 11) {
					t.Errorf("instance information %q present = %v, want %v", label, ok, edition != 11)
				}
			}
			if edition == 11 {
				if len(inst.Reads("")) != before {
					t.Errorf("Fabric General issued instance queries: %v", inst.Reads("")[before:])
				}
				if hasNoteMentioning(form, "VIEW SERVER STATE") {
					t.Error("Fabric General asks for permissions to hidden instance information")
				}
			}
		})
	}
}

// The Memory, Processors, Advanced, Connections, Database Settings and
// Security pages are one mechanism seen six times: a label, an sp_configure
// option name stored next to it, and a tracked-rows slice apply walks. Nothing
// on screen shows the option name, so a label paired with the wrong one is
// invisible until the server changes.
//
// The blast radius is what makes these worth pinning ahead of the other forty
// pages. "max server memory (MB)" set to a small number makes an instance
// unable to start a query; "affinity mask" set from the wrong checkbox column
// pins SQL Server to CPUs it does not own; "xp_cmdshell" ticked from a
// neighbouring label is a security change nobody made deliberately.

// configOptionRows is the label-to-option-name pairing the three pages
// promise, written out rather than derived from them.
var configOptionRows = []struct {
	page   string
	label  string
	option string
	isBool bool
}{
	{"Memory", "Minimum server memory", "min server memory (MB)", false},
	{"Memory", "Maximum server memory", "max server memory (MB)", false},
	{"Memory", "Index creation memory", "index create memory (KB)", false},
	{"Memory", "Minimum memory per query", "min memory per query (KB)", false},

	{"Processors", "Maximum worker threads", "max worker threads", false},
	{"Processors", "Boost SQL Server priority", "priority boost", true},
	{"Processors", "Use Windows fibers", "lightweight pooling", true},
	{"Processors", "Max degree of parallelism", "max degree of parallelism", false},
	{"Processors", "Cost threshold for parallelism", "cost threshold for parallelism", false},

	{"Advanced", "Optimize for ad hoc workloads", "optimize for ad hoc workloads", true},
	{"Advanced", "Blocked process threshold", "blocked process threshold (s)", false},
	{"Advanced", "Cursor threshold", "cursor threshold", false},
	{"Advanced", "In-doubt xact resolution", "in-doubt xact resolution", false},
	{"Advanced", "Scan for startup procs", "scan for startup procs", true},
	{"Advanced", "Common criteria compliance enabled", "common criteria compliance enabled", true},
	{"Advanced", "Default trace enabled", "default trace enabled", true},
	{"Advanced", "Ad Hoc Distributed Queries", "Ad Hoc Distributed Queries", true},
	{"Advanced", "Agent XPs", "Agent XPs", true},
	{"Advanced", "CLR enabled", "clr enabled", true},
	{"Advanced", "CLR strict security", "clr strict security", true},
	{"Advanced", "Database Mail XPs", "Database Mail XPs", true},
	{"Advanced", "External scripts enabled", "external scripts enabled", true},
	{"Advanced", "Ole Automation Procedures", "Ole Automation Procedures", true},
	{"Advanced", "Remote admin connections", "remote admin connections", true},
	{"Advanced", "Show advanced options", "show advanced options", true},
	{"Advanced", "xp_cmdshell", "xp_cmdshell", true},

	{"Connections", "Maximum concurrent connections", "user connections", false},
	{"Connections", "Allow remote connections to this server", "remote access", true},
	{"Connections", "Require distributed transactions", "remote proc trans", true},
	{"Connections", "Remote query timeout", "remote query timeout (s)", false},
	{"Connections", "Remote login timeout", "remote login timeout (s)", false},
	{"Connections", "Estimated query cost limit", "query governor cost limit", false},
	{"Connections", "Network packet size", "network packet size (B)", false},
	{"Connections", "Default language", "default language", false},
	{"Connections", "Default full-text language", "default full-text language", false},
	{"Connections", "Two digit year cutoff", "two digit year cutoff", false},

	{"Database Settings", "Default index fill factor", "fill factor (%)", false},
	{"Database Settings", "Backup media retention", "media retention", false},
	{"Database Settings", "Backup compression default", "backup compression default", true},
	{"Database Settings", "Backup checksum default", "backup checksum default", true},
	{"Database Settings", "Recovery interval", "recovery interval (min)", false},

	{"Security", "Allow contained database authentication", "contained database authentication", true},
	{"Security", "Cross database ownership chaining", "cross db ownership chaining", true},
	{"Security", "Enable C2 audit tracing", "c2 audit mode", true},
}

// configPage returns the page a row belongs to, so the table above can be
// walked in one loop.
func configPage(t *testing.T, sc *db.ServerConn, name string) propPage {
	t.Helper()
	switch name {
	case "Memory":
		return pageServerMemory(sc)
	case "Processors":
		return pageServerProcessors(sc)
	case "Advanced":
		return pageServerAdvanced(sc)
	case "Connections":
		return pageServerConnections(sc)
	case "Database Settings":
		return pageServerDatabaseSettings(sc)
	case "Security":
		return pageServerSecurity(sc)
	}
	t.Fatalf("no page named %q", name)
	return propPage{}
}

// configResponses scripts sys.configurations with every option the three pages
// edit, all at 0, plus the two affinity masks and the DMV reads Memory and
// Processors make.
func configResponses() []fakeResponse {
	var rows [][]driver.Value
	add := func(name string) {
		rows = append(rows, []driver.Value{
			int64(len(rows) + 1), name, int64(0), int64(0),
			int64(0), int64(2147483647), true, true, name + " description",
		})
	}
	for _, o := range configOptionRows {
		add(o.option)
	}
	add("affinity mask")
	add("affinity I/O mask")
	add("filestream access level")

	// The by-name read the Processors page makes for the two affinity masks,
	// ahead of the list read: the query contains "FROM   sys.configurations"
	// too, so behind it the list answer serves it and every by-name lookup
	// resolves to whichever option sorts first.
	byName := func(name string) fakeResponse {
		return fakeResponse{match: "FROM   sys.configurations", arg: name, cols: 9, rows: [][]driver.Value{
			{int64(900), name, int64(0), int64(0), int64(0), int64(2147483647), true, true, name},
		}}
	}

	return []fakeResponse{
		byName("affinity mask"),
		byName("affinity I/O mask"),
		byName("filestream access level"),
		{match: "FROM   sys.configurations", cols: 9, rows: rows},
		{match: "sys.dm_os_sys_memory", cols: 4, rows: [][]driver.Value{
			{int64(16384), int64(8192), int64(4096), int64(2048)},
		}},
		{match: "cpu_count, hyperthread_ratio", cols: 2, rows: [][]driver.Value{
			{int64(8), int64(2)},
		}},
		{match: "FROM   sys.dm_os_schedulers", cols: 2, rows: [][]driver.Value{
			{int64(0), int64(0)}, {int64(1), int64(0)}, {int64(2), int64(0)}, {int64(3), int64(0)},
			{int64(4), int64(1)}, {int64(5), int64(1)}, {int64(6), int64(1)}, {int64(7), int64(1)},
		}},
		// Database Settings' disk list and Security's authentication mode.
		{match: "sys.dm_os_volume_stats", cols: 5, rows: [][]driver.Value{
			{`C:\`, "OS", `C:\Data\appdb.mdf`, float64(500000), float64(120000)},
		}},
		{match: "IsIntegratedSecurityOnly", cols: 1, rows: [][]driver.Value{{"MIXED"}}},
	}
}

// spConfigureChange matches one change line of gosmo's ApplyConfiguration
// batch. The "show advanced options" enable and restore sit indented inside
// their IF blocks, so the anchor at column 0 leaves them out.
var spConfigureChange = regexp.MustCompile(`(?m)^EXEC sys\.sp_configure N'((?:[^']|'')*)', (-?\d+);$`)

// configWrites asserts stmts is the single ApplyConfiguration batch a page
// sends — its changes and one RECONFIGURE together — and returns the changes
// as "option=value", in batch order.
func configWrites(t *testing.T, stmts []string) []string {
	t.Helper()
	if len(stmts) != 1 {
		t.Fatalf("want one ApplyConfiguration batch, got %d statements:\n%s", len(stmts), strings.Join(stmts, "\n"))
	}
	// The RECONFIGURE after the changes sits in a TRY block when the batch
	// may restore show advanced options, so it is looked for after the last
	// change rather than at column 0.
	changes := spConfigureChange.FindAllStringSubmatchIndex(stmts[0], -1)
	if len(changes) == 0 || !strings.Contains(stmts[0][changes[len(changes)-1][1]:], "RECONFIGURE;") {
		t.Fatalf("the batch has no RECONFIGURE after its changes:\n%s", stmts[0])
	}
	var out []string
	for _, m := range spConfigureChange.FindAllStringSubmatch(stmts[0], -1) {
		out = append(out, strings.ReplaceAll(m[1], "''", "'")+"="+m[2])
	}
	return out
}

// wantConfigWrites fails unless the page sent exactly want.
func wantConfigWrites(t *testing.T, stmts []string, want ...string) {
	t.Helper()
	if got := configWrites(t, stmts); !slices.Equal(got, want) {
		t.Errorf("sp_configure changes = %q, want %q; batch:\n%s", got, want, stmts[0])
	}
}

// TestEverySpConfigureRowWritesTheOptionItIsLabelled walks the whole table,
// one page load per row, so the single statement that comes out can only have
// come from the row under test.
func TestEverySpConfigureRowWritesTheOptionItIsLabelled(t *testing.T) {
	for _, o := range configOptionRows {
		t.Run(o.page+"/"+o.label, func(t *testing.T) {
			sc, inst := newGConn(t, configResponses()...)
			form, apply := loadPageG(t, configPage(t, sc, o.page), inst)

			if o.isBool {
				editCheck(t, form, o.label, true)
			} else {
				editText(t, form, o.label, "17")
			}
			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}

			// One batch: this option's sp_configure and the single
			// RECONFIGURE, with nothing else changed.
			want := "17"
			if o.isBool {
				want = "1"
			}
			wantConfigWrites(t, inst.Statements(), o.option+"="+want)
		})
	}
}

// TestSpConfigurePagesWriteNothingWhenUntouched. RECONFIGURE is the tell here:
// the pages call it only when something changed, so a page that dirtied a row
// on load would reconfigure an instance whose Properties were opened to look
// at, which applies every *other* pending sp_configure change with it.
func TestSpConfigurePagesWriteNothingWhenUntouched(t *testing.T) {
	for _, page := range []string{"Memory", "Processors", "Advanced",
		"Connections", "Database Settings", "Security"} {
		t.Run(page, func(t *testing.T) {
			sc, inst := newGConn(t, configResponses()...)
			_, apply := loadPageG(t, configPage(t, sc, page), inst)
			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			if stmts := inst.Statements(); len(stmts) != 0 {
				t.Fatalf("an untouched page wrote:\n%s", strings.Join(stmts, "\n"))
			}
		})
	}
}

// TestSpConfigureOffersNoControlForAnOptionTheServerDoesNotHave.
// sys.configurations is edition- and version-dependent, so several of the
// options the Advanced page lists are simply absent on a lesser instance.
// Before this was fixed the boolean ones still rendered as a live checkbox
// left out of the page's tracked list: ticking xp_cmdshell and pressing OK
// reported success and sent nothing.
//
// Asserted through the widget, not the statement log — the old behaviour wrote
// nothing either, so "no statement" passes on the bug.
func TestSpConfigureOffersNoControlForAnOptionTheServerDoesNotHave(t *testing.T) {
	resp := configResponses()
	list := -1
	for i, r := range resp {
		if r.match == "FROM   sys.configurations" && r.arg == "" {
			list = i
		}
	}
	var kept [][]driver.Value
	for _, r := range resp[list].rows {
		if r[1] == "xp_cmdshell" || r[1] == "cursor threshold" {
			continue
		}
		kept = append(kept, r)
	}
	resp[list].rows = kept

	sc, inst := newGConn(t, resp...)
	form, apply := loadPageG(t, pageServerAdvanced(sc), inst)

	for _, label := range []string{"xp_cmdshell", "Cursor threshold"} {
		row := textRow(t, form, label)
		if row.Value() != "N/A" {
			t.Errorf("%q shows %q for a missing option, want N/A", label, row.Value())
		}
		row.Edit("1")
		if row.Dirty() {
			t.Errorf("%q accepted an edit for an option this server does not have", label)
		}
	}
	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Fatalf("wrote:\n%s", strings.Join(stmts, "\n"))
	}
}

const (
	affinityCol   = 0 // the affinity grid's Affinity toggle column
	ioAffinityCol = 1 // ... and its I/O Affinity one
)

// TestProcessorAffinityBitFollowsTheProcessorItIsLabelled is the one pairing on
// these pages that a round-trip test cannot reach. affinityBits and
// bitsToAffinity are inverses and are unit-tested as such, which proves
// nothing about *which* CPU a checkbox is over: shifting the grid by one row
// leaves the round trip intact and pins SQL Server to the wrong processors.
// Naming the row and asserting the bit is what closes that.
func TestProcessorAffinityBitFollowsTheProcessorItIsLabelled(t *testing.T) {
	for _, cpu := range []int{0, 3, 7} {
		t.Run("Processor "+strconv.Itoa(cpu), func(t *testing.T) {
			sc, inst := newGConn(t, configResponses()...)
			form, apply := loadPageG(t, pageServerProcessors(sc), inst)

			// The scripted mask is 0, so the page opens with "automatically
			// set ... for all processors" ticked, and that overrides the grid
			// outright. Unticking it is what a user does before choosing CPUs.
			editCheck(t, form, "Automatically set processor affinity mask for all processors", false)
			toggleByName(t, toggleGrid(t, form), "Processor "+strconv.Itoa(cpu), affinityCol)

			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			wantConfigWrites(t, inst.Statements(), "affinity mask="+strconv.FormatInt(1<<uint(cpu), 10))
		})
	}
}

// TestProcessorIOAffinityIsADifferentColumnAndADifferentOption. The grid has
// two toggle columns over one row of CPUs, and they write two different
// sp_configure options. Reading the columns back in the wrong order sets I/O
// affinity from the CPU column and vice versa — both statements look right in
// isolation.
func TestProcessorIOAffinityIsADifferentColumnAndADifferentOption(t *testing.T) {
	sc, inst := newGConn(t, configResponses()...)
	form, apply := loadPageG(t, pageServerProcessors(sc), inst)

	editCheck(t, form, "Automatically set I/O affinity mask for all processors", false)
	toggleByName(t, toggleGrid(t, form), "Processor 2", ioAffinityCol)

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	wantConfigWrites(t, inst.Statements(), "affinity I/O mask=4")
}

// TestAutomaticProcessorAffinityOverridesTheGrid pins the precedence the two
// checkboxes claim. Leaving "automatically set ..." ticked has to send mask 0
// whatever the grid says — and here that means sending nothing at all, since 0
// is what the server already has.
func TestAutomaticProcessorAffinityOverridesTheGrid(t *testing.T) {
	sc, inst := newGConn(t, configResponses()...)
	form, apply := loadPageG(t, pageServerProcessors(sc), inst)

	tg := toggleGrid(t, form)
	toggleByName(t, tg, "Processor 1", affinityCol)
	toggleByName(t, tg, "Processor 5", ioAffinityCol)

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Fatalf("ticking CPUs with automatic affinity still on wrote:\n%s", strings.Join(stmts, "\n"))
	}
}

// configResponsesWithAffinity is configResponses with 'affinity mask' already
// configured and in use at mask, so a test can tell "left alone" from
// "already 0".
func configResponsesWithAffinity(mask int64) []fakeResponse {
	return configResponsesWith("affinity mask", mask, mask, true)
}

// configResponsesWith is configResponses with option name configured at
// value, running at inUse, and dynamic or not.
func configResponsesWith(name string, value, inUse int64, dynamic bool) []fakeResponse {
	rs := configResponses()
	for i := range rs {
		for _, row := range rs[i].rows {
			if len(row) > 6 && row[1] == name {
				row[2], row[3], row[6] = value, inUse, dynamic // value, value_in_use, is_dynamic
			}
		}
	}
	return rs
}

// withoutResponse is withoutResponses over a script a test has already built,
// for one that needs both a filtered script and an edited one.
func withoutResponse(rs []fakeResponse, drop string) []fakeResponse {
	out := make([]fakeResponse, 0, len(rs))
	for _, r := range rs {
		if r.match == drop {
			out = append(out, refusedRead(drop))
		} else {
			out = append(out, r)
		}
	}
	return out
}

// hasCheckRow reports whether the page carries a checkbox with this label,
// without failing the test when it does not — checkRow's Fatal is the wrong
// answer for an assertion about a row being *absent*.
func hasCheckRow(f *propsheet.Form, label string) bool {
	for _, r := range f.Rows() {
		if cr, ok := r.(*propsheet.CheckRow); ok && cr.Label() == label {
			return true
		}
	}
	return false
}

// TestProcessorsPageLeavesAffinityAloneWhenTheCPUListIsUnreadable.
//
// The affinity grid is sized from sys.dm_os_sys_info's CPU count, which a
// login without VIEW SERVER STATE is refused — so the grid holds no rows, and
// bitsToAffinity over no rows is 0. That made applying any *other* edit on the
// page (MAXDOP here) rewrite a live 'affinity mask' to 0 and RECONFIGURE,
// unpinning the instance from its CPUs with nothing on screen having said so.
// The masks come from sp_configure and are still readable; only the per-CPU
// list is not, so the page shows them and takes both writes out of apply.
func TestProcessorsPageLeavesAffinityAloneWhenTheCPUListIsUnreadable(t *testing.T) {
	// Both sys.dm_os_sys_info reads refused, which is what the one right
	// covers: newGConnWithoutSysInfo drops the connect-time one, and the
	// filter drops the Processors page's own.
	sc, inst := newGConnWithoutSysInfo(t,
		withoutResponse(configResponsesWithAffinity(15), "cpu_count, hyperthread_ratio")...)
	form, apply := loadPageG(t, pageServerProcessors(sc), inst)

	// A control that cannot mean anything must not be offered: with no CPU
	// rows, unticking "automatically set ..." selects an empty set.
	if hasCheckRow(form, "Automatically set processor affinity mask for all processors") ||
		hasCheckRow(form, "Automatically set I/O affinity mask for all processors") {
		t.Error("the affinity checkboxes are still editable with no CPU list to apply them to")
	}
	if got, ok := findStatic(form, "Processor affinity mask"); !ok || got != "0xf" {
		t.Errorf("Processor affinity mask reads %q (found=%v), want the mask the server has", got, ok)
	}

	editText(t, form, "Max degree of parallelism", "4")
	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}

	// No affinity write — and the edit that *was* made still lands, or "no
	// affinity" passes on a page that wrote nothing at all.
	wantConfigWrites(t, inst.Statements(), "max degree of parallelism=4")
}

// TestProcessorsPageStillEditsAffinityWhenTheCPUListIsReadable is the other
// half: the guard above must not disarm the affinity editor on a login that
// can read the DMV, which is every test server and every sysadmin.
func TestProcessorsPageStillEditsAffinityWhenTheCPUListIsReadable(t *testing.T) {
	sc, inst := newGConn(t, configResponsesWithAffinity(15)...)
	form, apply := loadPageG(t, pageServerProcessors(sc), inst)

	editCheck(t, form, "Automatically set processor affinity mask for all processors", true)
	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	wantConfigWrites(t, inst.Statements(), "affinity mask=0")
}

// FILESTREAM is the one control on these six pages that is not a configRow:
// a three-item Select whose *index* is the value sp_configure takes. Nothing
// else on the page works that way, so a wrong index here writes a level the
// user did not choose — and level 2 grants file-system access to the share,
// which is not a setting to arrive at by accident.
func TestFilestreamSelectWritesItsLevelNotItsLabel(t *testing.T) {
	for level, label := range filestreamLevels {
		if level == 0 {
			continue // the scripted starting value; selecting it is not an edit
		}
		t.Run(label, func(t *testing.T) {
			sc, inst := newGConn(t, configResponses()...)
			form, apply := loadPageG(t, pageServerDatabaseSettings(sc), inst)

			editSelect(t, form, "FILESTREAM access level", label)
			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}

			wantConfigWrites(t, inst.Statements(), "filestream access level="+strconv.Itoa(level))
		})
	}
}

// An instance with no FILESTREAM option at all must not offer a live control
// for it: the page swaps the list for a single "N/A" item, and apply has no
// configuration to write to. Same failure the sp_configure rows had — a
// widget that accepts an edit nothing sends.
func TestFilestreamOffersNoControlWhenTheServerHasNone(t *testing.T) {
	resp := configResponses()
	for i := range resp {
		if resp[i].arg == "filestream access level" {
			resp[i].rows = nil
		}
		if resp[i].match == "FROM   sys.configurations" && resp[i].arg == "" {
			var kept [][]driver.Value
			for _, r := range resp[i].rows {
				if r[1] != "filestream access level" {
					kept = append(kept, r)
				}
			}
			resp[i].rows = kept
		}
	}

	sc, inst := newGConn(t, resp...)
	form, apply := loadPageG(t, pageServerDatabaseSettings(sc), inst)

	row := selectRow(t, form, "FILESTREAM access level")
	if got := row.Items(); len(got) != 1 || got[0] != "N/A" {
		t.Errorf("FILESTREAM offers %q for a server without it, want [N/A]", got)
	}
	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("an untouched page wrote:\n%s", strings.Join(stmts, "\n"))
	}
}

// The authentication mode is read-only here — changing it needs a registry
// write and a service restart, which this build does not do. It has to stay a
// Static row: a live-looking editor for it would report a change that never
// happened.
func TestServerSecurityAuthenticationModeIsReadOnly(t *testing.T) {
	sc, inst := newGConn(t, configResponses()...)
	form, _ := loadPageG(t, pageServerSecurity(sc), inst)

	for _, r := range form.Rows() {
		if tr, ok := r.(*propsheet.TextRow); ok && tr.Label() == sheetLabel("Authentication mode") {
			t.Fatal("Authentication mode is an editable text row; this build cannot write it")
		}
	}
	if _, ok := findStatic(form, "Authentication mode"); !ok {
		t.Error("Authentication mode is not shown at all")
	}
}

// findStatic returns the value of a Static row by label.
func findStatic(f *propsheet.Form, label string) (string, bool) {
	for _, r := range f.Rows() {
		if sr, ok := r.(*propsheet.StaticRow); ok && sr.Label() == label {
			return sr.Value(), true
		}
	}
	return "", false
}

// TestXpCmdshellIsNotEditableOnLinux. SQL Server on Linux has no xp_cmdshell,
// but still lists the option in sys.configurations at 0 — so the row loads
// like any other and the only thing that says otherwise is the server's
// refusal on OK (Msg 15392, "not supported by this edition"). Verified live on
// ubusql1: the option is present in the catalog there.
//
// Asserted through the widget, since a page that offered the checkbox and let
// the write fail writes a statement this fake would happily accept.
func TestXpCmdshellIsNotEditableOnLinux(t *testing.T) {
	sc, inst := newGConnOnLinux(t, configResponses()...)
	form, apply := loadPageG(t, pageServerAdvanced(sc), inst)

	row := textRow(t, form, "xp_cmdshell")
	if !strings.Contains(row.Value(), "Linux") {
		t.Errorf("xp_cmdshell shows %q on a Linux host, want it to say why it is unavailable", row.Value())
	}
	row.Edit("1")
	if row.Dirty() {
		t.Error("xp_cmdshell accepted an edit on a Linux host, where it can never be turned on")
	}
	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Fatalf("a Linux Advanced page wrote:\n%s", strings.Join(stmts, "\n"))
	}
}

// TestXpCmdshellStaysEditableOnWindows guards the other direction: the check
// above is satisfied by a page that withholds the option everywhere.
func TestXpCmdshellStaysEditableOnWindows(t *testing.T) {
	sc, inst := newGConn(t, configResponses()...)
	form, apply := loadPageG(t, pageServerAdvanced(sc), inst)

	editCheck(t, form, "xp_cmdshell", true)
	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	wantConfigWrites(t, inst.Statements(), "xp_cmdshell=1")
}

// TestSpConfigurePageSendsEveryEditInOneBatch. Two edits on one page are one
// ApplyConfiguration batch with one RECONFIGURE, not a batch per row: the
// batch is what turns "show advanced options" on around the changes, and a
// second one would toggle it — and RECONFIGURE the instance — twice.
func TestSpConfigurePageSendsEveryEditInOneBatch(t *testing.T) {
	sc, inst := newGConn(t, configResponses()...)
	form, apply := loadPageG(t, pageServerProcessors(sc), inst)

	editText(t, form, "Max degree of parallelism", "4")
	editText(t, form, "Cost threshold for parallelism", "50")
	editCheck(t, form, "Automatically set processor affinity mask for all processors", false)
	toggleByName(t, toggleGrid(t, form), "Processor 1", affinityCol)
	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	wantConfigWrites(t, inst.Statements(),
		"max degree of parallelism=4", "cost threshold for parallelism=50", "affinity mask=2")
}

// TestProcessorAffinityWithCPU31IsLeftAloneAndStaysInRange. 'affinity mask' is
// 32-bit: CPU 31 is its sign bit, so a mask holding it is stored negative.
// Built as an int64 the page read it back as a different number from the one
// it rebuilt, and wrote it on every Apply — a MAXDOP edit then failed with
// Msg 8114, since CPU 31 came out as 2147483648. The fake server has 8 CPUs,
// so bit 31 is also off the grid, which must keep it as read.
func TestProcessorAffinityWithCPU31IsLeftAloneAndStaysInRange(t *testing.T) {
	const cpu0and31 = -2147483647 // 0x80000001
	sc, inst := newGConn(t, configResponsesWithAffinity(cpu0and31)...)
	form, apply := loadPageG(t, pageServerProcessors(sc), inst)
	editText(t, form, "Max degree of parallelism", "4")
	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	wantConfigWrites(t, inst.Statements(), "max degree of parallelism=4")

	sc, inst = newGConn(t, configResponsesWithAffinity(cpu0and31)...)
	form, apply = loadPageG(t, pageServerProcessors(sc), inst)
	toggleByName(t, toggleGrid(t, form), "Processor 1", affinityCol)
	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	wantConfigWrites(t, inst.Statements(), "affinity mask=-2147483645") // 0x80000003
}

// noteUnder returns the text of the note directly under the row labelled
// label, or "".
func noteUnder(f *propsheet.Form, label string) string {
	rows := f.Rows()
	for i, r := range rows {
		l, ok := r.(interface{ Label() string })
		if !ok || l.Label() != label || i+1 >= len(rows) {
			continue
		}
		if n, ok := rows[i+1].(*propsheet.NoteRow); ok {
			return n.Text()
		}
	}
	return ""
}

// TestSpConfigureRowsEditTheConfiguredValueNotTheRunningOne. win10cli had
// 'scan for startup procs' configured 1 and running 0 (non-dynamic, so until
// a restart). Seeded from the running value the row read unticked; unticking
// it to keep it off was no edit, nothing was sent, and it came on at the next
// restart. The row shows what is configured, says what is running, and sends
// 0 when unticked.
func TestSpConfigureRowsEditTheConfiguredValueNotTheRunningOne(t *testing.T) {
	sc, inst := newGConn(t, configResponsesWith("scan for startup procs", 1, 0, false)...)
	form, apply := loadPageG(t, pageServerAdvanced(sc), inst)

	if !checkRow(t, form, "Scan for startup procs").Checked() {
		t.Error("the row shows the running value (off), not the configured one (on)")
	}
	if n := noteUnder(form, "Scan for startup procs"); !strings.Contains(n, "Running value: off") || !strings.Contains(n, "restart") {
		t.Errorf("note under the row = %q, want the running value and that it waits for a restart", n)
	}
	if n := noteUnder(form, "Default trace enabled"); n != "" {
		t.Errorf("an option whose values agree has a note: %q", n)
	}

	editCheck(t, form, "Scan for startup procs", false)
	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	wantConfigWrites(t, inst.Statements(), "scan for startup procs=0")
}

// TestPendingIntOptionShowsBothValuesAndWritesNothingUntouched: the Int-row
// counterpart, on a dynamic option (pending until RECONFIGURE), plus the
// Advanced grid's two columns.
func TestPendingIntOptionShowsBothValuesAndWritesNothingUntouched(t *testing.T) {
	sc, inst := newGConn(t, configResponsesWith("cursor threshold", 100, -1, true)...)
	form, apply := loadPageG(t, pageServerAdvanced(sc), inst)

	if v := textRow(t, form, "Cursor threshold").Value(); v != "100" {
		t.Errorf("Cursor threshold shows %q, want the configured 100", v)
	}
	if n := noteUnder(form, "Cursor threshold"); !strings.Contains(n, "Running value: -1") || !strings.Contains(n, "RECONFIGURE") {
		t.Errorf("note under the row = %q, want the running value and RECONFIGURE", n)
	}
	grid := firstGrid(t, form)
	configured, running := grid.ColumnIndex("Configured"), grid.ColumnIndex("Running")
	if configured < 0 || running < 0 {
		t.Fatal("the options grid lacks a Configured or Running column")
	}
	found := false
	for i := 0; ; i++ {
		r := grid.Row(i)
		if r == nil {
			break
		}
		if r[0] == "cursor threshold" {
			found = true
			if r[configured] != "100" || r[running] != "-1" {
				t.Errorf("grid row = %q, want configured 100 and running -1", r)
			}
		}
	}
	if !found {
		t.Error("no cursor threshold row in the grid")
	}

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Fatalf("an untouched page wrote:\n%s", strings.Join(stmts, "\n"))
	}
}
