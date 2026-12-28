package tui

import (
	"context"
	"database/sql/driver"
	"fmt"
	"slices"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/deadlock"
	"github.com/radix29/gossms/internal/xevent"
	"github.com/radix29/tuikit/controls"
)

// dlProc is a <process> of a test graph; dbName empty writes no
// currentdbname, as 2017 RTM.
func dlProc(id string, spid, ecid int, mode, dbName, frame, batch string) string {
	name := ""
	if dbName != "" {
		name = ` currentdbname="` + dbName + `"`
	}
	return fmt.Sprintf(`<process id="%s" spid="%d" ecid="%d" lockMode="%s" waittime="989" loginname="app" hostname="web1" `+
		`clientapp="api" currentdb="5"%s isolationlevel="read committed (2)" waitresource="KEY: 5:1 (81) ">`+
		`<executionStack>%s</executionStack><inputbuf>%s</inputbuf></process>`, id, spid, ecid, mode, name, frame, batch)
}

func dlGraph(victim, procs, resources string) string {
	if victim != "" {
		victim = `<victimProcess id="` + victim + `"/>`
	}
	return `<deadlock><victim-list>` + victim + `</victim-list><process-list>` + procs +
		`</process-list><resource-list>` + resources + `</resource-list></deadlock>`
}

// dlRows is the two-session row deadlock: spid a the victim, wanting b's key
// of dbo.t1 and holding dbo.t2's.
func dlRows(a, b int, dbName string) string {
	lock := func(table, owner, waiter string) string {
		return `<keylock dbid="5" objectname="Sales.dbo.` + table + `" indexname="PK_` + table + `" mode="X">` +
			`<owner-list><owner id="` + owner + `" mode="X"/></owner-list>` +
			`<waiter-list><waiter id="` + waiter + `" mode="U" requestType="wait"/></waiter-list></keylock>`
	}
	return dlGraph("pa",
		dlProc("pa", a, 0, "U", dbName, `<frame procname="Sales.dbo.Pay" line="7">UPDATE t1 SET v = 1</frame>`, "EXEC Pay")+
			dlProc("pb", b, 0, "U", dbName, `<frame procname="adhoc" line="1">unknown</frame>`, "UPDATE t2 SET v = 2"),
		lock("t1", "pb", "pa")+lock("t2", "pa", "pb"))
}

func dlEvent(graph string) *xevent.Event {
	return new(xevent.Event{Name: deadlock.EventName, Package: "sqlserver",
		Fields: []xevent.Value{{Name: deadlock.ReportField, Value: graph, IsXML: true}}})
}

// dlSection is graph's Deadlock section unwrapped, runs of blanks folded.
func dlSection(graph string, names map[int]string) []string {
	var out []string
	for _, l := range deadlockLines(dlEvent(graph), names, 0) {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func wantLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	at := 0
	for _, w := range want {
		i := slices.Index(got[at:], w)
		if i < 0 {
			t.Fatalf("no %q from line %d of\n%s", w, at, strings.Join(got, "\n"))
		}
		at += i + 1
	}
}

func TestDeadlockLinesSayWhoWaitedForWhom(t *testing.T) {
	got := dlSection(dlRows(51, 52, ""), map[int]string{5: "Sales"})
	wantLines(t, got, "Deadlock",
		"Session 51 (victim: its transaction was rolled back)",
		"Waited for U on key Sales.dbo.t1 index PK_t1", "Held by session 52 (X)",
		"Module Sales.dbo.Pay line 7", "Running UPDATE t1 SET v = 1",
		"Login app, host web1, api", "Database Sales", "Wait time 989 ms",
		"Session 52",
		"Waited for U on key Sales.dbo.t2 index PK_t2", "Held by session 51 (X)",
		"Running UPDATE t2 SET v = 2")
	wantLines(t, dlSection(dlRows(51, 52, ""), nil), "Database id 5")
}

// A converting waiter is in the owner list itself, and so is a request queued
// ahead of it, which holds nothing.
func TestDeadlockLinesConvertAndQueue(t *testing.T) {
	got := dlSection(dlGraph("pa", dlProc("pa", 51, 0, "X", "Sales", "", "a")+dlProc("pb", 52, 0, "X", "Sales", "", "b")+
		dlProc("pc", 53, 0, "X", "Sales", "", "c"),
		`<objectlock dbid="5" objectname="Sales.dbo.t"><owner-list><owner id="pa" mode="S"/><owner id="pb" mode="S"/>`+
			`<owner id="pc" mode="IX" requestType="wait"/></owner-list>`+
			`<waiter-list><waiter id="pa" mode="X" requestType="convert"/></waiter-list></objectlock>`), nil)
	wantLines(t, got, "Waited for X on object Sales.dbo.t (converting a lock it held)",
		"Held by session 52 (S)", "Behind session 53 (IX)",
		// Waiting on nothing the report lists: what the process itself says.
		"Session 52", "Waited for X KEY: 5:1 (81)")
}

// A session can deadlock on a lock it holds itself (seen live, this resource
// list): then it is the blocker, and the pane says so, without the mode it was
// only asking for.
func TestDeadlockLinesSelfDeadlock(t *testing.T) {
	got := dlSection(dlGraph("pa", dlProc("pa", 85, 0, "S", "tempdb", "", "a"),
		`<keylock dbid="2" objectname="tempdb.sys.syscolpars" indexname="nc" mode="U"><owner-list><owner id="pa" mode="U"/>`+
			`<owner id="pa" mode="S"/><owner id="pa" mode="X" requestType="convert"/></owner-list>`+
			`<waiter-list><waiter id="pa" mode="X" requestType="convert"/></waiter-list></keylock>`), nil)
	wantLines(t, got, "Waited for X on key tempdb.sys.syscolpars index nc (converting a lock it held)", "Held by itself (U, S)")
}

// A parallel plan's workers share a session: the ecid tells them apart, and
// an exchange has no lock mode. Nobody is killed.
func TestDeadlockLinesParallel(t *testing.T) {
	got := dlSection(dlGraph("", dlProc("pa", 51, 0, "", "Sales", "", "a")+dlProc("pb", 51, 3, "", "Sales", "", "a"),
		`<exchangeEvent id="Pipe1" WaitType="e_waitPipeGetRow"><owner-list><owner id="pb"/></owner-list>`+
			`<waiter-list><waiter id="pa"/></waiter-list></exchangeEvent>`), nil)
	wantLines(t, got, "Victim none: the server resolved it without ending a session", "Session 51 ecid 0",
		"Waited for parallel exchange e_waitPipeGetRow", "Held by session 51 ecid 3", "Session 51 ecid 3")
}

func TestDeadlockLinesOnlyForDeadlocks(t *testing.T) {
	if got := deadlockLines(new(xeTestEvent("sql_batch_completed", 1)), nil, 0); got != nil {
		t.Errorf("another event got %q", got)
	}
	if got := dlSection("<oops/>", nil); len(got) != 2 || !strings.HasPrefix(got[1], "Unreadable ") {
		t.Errorf("an undecodable graph: %q", got)
	}
}

// systemHealthRows is system_health's by-name read, on one target.
func systemHealthRows(running bool, target string) []fakeResponse {
	return []fakeResponse{
		{match: "s.event_retention_mode_desc", arg: "system_health", cols: 12,
			rows: [][]driver.Value{xeSessionRow(2, "system_health", running, 0)}},
		{match: "e.predicate", cols: 5},
		{match: "FROM   sys.server_event_session_actions", cols: 4},
		{match: "FROM   sys.server_event_session_targets", cols: 4,
			rows: [][]driver.Value{{int64(2), int64(3), "package0", target}}},
		{match: "FROM   sys.server_event_session_fields", cols: 5,
			rows: [][]driver.Value{{int64(2), int64(3), "filename", "system_health.xel", "nvarchar"}}},
	}
}

func dlEventXML(sec int, graph string) string {
	return fmt.Sprintf(`<event name="xml_deadlock_report" package="sqlserver" timestamp="2026-12-28T10:00:%02d.000Z">`+
		`<data name="xml_report"><type name="xml" package="package0"/><value>%s</value></data></event>`, sec, graph)
}

// The Deadlocks viewer asks the server for the deadlock events alone, lists
// them in time order with the newest selected, sums each up in columns, and
// keeps one it cannot decode.
func TestDeadlocksViewerReadsSystemHealth(t *testing.T) {
	const f = `C:\log\system_health_0_1.xel`
	sc, inst := newGConn(t, append(systemHealthRows(true, "event_file"),
		fakeResponse{match: "fn_xe_file_target_read_file", cols: 3, rows: [][]driver.Value{
			{f, int64(1024), dlEventXML(9, dlRows(61, 62, "Sales"))},
			{f, int64(2048), dlEventXML(5, dlRows(51, 52, "Sales"))},
			{f, int64(4096), dlEventXML(1, "<oops/>")},
		}})...)
	a := newTestApp()
	v := newDeadlocksViewer(a, sc)
	v.SetBounds(0, 0, 160, 40)
	r := &xeReader{sc: sc, deadlocks: true, capacity: 100}
	if err := r.run(context.Background(), v.applyBatch); err != nil {
		t.Fatal(err)
	}
	args := fileArgs(inst, "system_health*.xel")
	if len(args) != 4 || args[3] != deadlock.EventName {
		t.Fatalf("event_file read with %v, want only %s", args, deadlock.EventName)
	}
	var got []string
	for _, e := range v.shown {
		victims, _ := e.Field("victims")
		objects, _ := e.Field("objects")
		got = append(got, fmt.Sprintf("%d %s %s", e.Timestamp.Second(), victims.Value, objects.Value))
	}
	if want := []string{"1  ", "5 51 Sales.dbo.t1, Sales.dbo.t2", "9 61 Sales.dbo.t1, Sales.dbo.t2"}; !slices.Equal(got, want) {
		t.Errorf("deadlocks %q, want %q", got, want)
	}
	if e, ok := v.selectedEvent(); !ok || e.Timestamp.Second() != 9 {
		t.Errorf("selected %+v, want the newest", e)
	}
	if s := v.Grid.Status(); !strings.Contains(s, "3 deadlocks") {
		t.Errorf("status %q", s)
	}
	if v.Title() != "Deadlocks" || v.exportBaseName() != "deadlocks" || v.columnsKey() == "system_health" {
		t.Errorf("title %q, export %q, columns %q", v.Title(), v.exportBaseName(), v.columnsKey())
	}
	if n := len(inst.StatementsIn("")); n != 0 {
		t.Errorf("a read wrote %d statements", n)
	}
}

// A report naming no database (2017 RTM) is named from the catalog, in the
// grid and in the pane.
func TestDeadlocksViewerNamesDatabasesByID(t *testing.T) {
	v := newDeadlocksViewer(newTestApp(), nil)
	v.applyBatch(xeBatch{events: []xevent.Event{*dlEvent(dlRows(51, 52, ""))}, databaseNames: map[int]string{5: "Sales"}})
	e, _ := v.selectedEvent()
	if e == nil || !slices.ContainsFunc(v.eventLines(e, 0), func(l string) bool {
		return slices.Equal(strings.Fields(l), []string{"Database", "Sales"})
	}) {
		t.Error("the details pane does not name database 5")
	}
	rep, _ := gosmo.DecodeDeadlockReport([]byte(dlRows(51, 52, "")))
	if f := deadlockFields(rep, map[int]string{5: "Sales"}); f[2].Value != "Sales" {
		t.Errorf("databases column %q", f[2].Value)
	}
}

// A stopped system_health says how to start it, and nothing is read.
func TestDeadlocksViewerStoppedSystemHealth(t *testing.T) {
	sc, inst := newGConn(t, systemHealthRows(false, "event_file")...)
	err := (&xeReader{sc: sc, deadlocks: true}).run(context.Background(), func(xeBatch) { t.Error("posted a batch") })
	if err == nil || !strings.Contains(err.Error(), "not running") || !strings.Contains(err.Error(), "STATE = START") {
		t.Errorf("err = %v", err)
	}
	if fileArgs(inst, "system_health*.xel") != nil {
		t.Error("read the files of a stopped session")
	}
}

// Deadlocks is on the server's Extended Events folder, and on no database's:
// Azure SQL Database has no system_health.
func TestExtendedEventsFolderOffersDeadlocks(t *testing.T) {
	offered := func(items []controls.MenuItem) bool {
		return slices.ContainsFunc(items, func(it controls.MenuItem) bool { return it.Label == "Deadlocks" })
	}
	server, _ := newGConn(t)
	azure, _ := newGConnOnAzureSQLDB(t)
	item := controls.MenuItem{Label: "x"}
	if !offered(extendedEventsMenuItems(newTestApp(), server, &explorerNode{}, item, item)) || !deadlocksAvailable(server) {
		t.Error("not offered on a server")
	}
	if offered(extendedEventsMenuItems(newTestApp(), azure, &explorerNode{}, item, item)) || deadlocksAvailable(azure) {
		t.Error("offered on Azure SQL Database")
	}
}
