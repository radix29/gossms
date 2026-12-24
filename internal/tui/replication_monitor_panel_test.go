package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/controls"
)

// Replication Monitor's wiring: what it does with the monitor procedures'
// answers — which publication each subscription and agent hangs on, what it
// says when there is nothing it may show, the row it keeps across a refresh,
// and the error detail it joins onto a session's actions. Statement text is
// gosmo's to test; acceptance is the live drive.

// rmInfo answers ReplicationInfo for a local distributor whose msdb tables
// this login cannot read (so no msdb read is scripted), with a distribution
// database and one published database.
func rmInfo() []fakeResponse {
	return []fakeResponse{
		{match: replDistributorRead, cols: 6, rows: [][]driver.Value{{"WIN10CLI", true, true, true, false, false}}},
		{match: replDatabasesRead, cols: 5, rows: [][]driver.Value{
			{"distribution", false, false, true, true},
			{"salesdb", true, false, false, true},
		}},
	}
}

// rmCanMonitor answers CanMonitor as sysadmin.
func rmCanMonitor() fakeResponse {
	return fakeResponse{match: "HAS_DBACCESS(@p1)", cols: 2, rows: [][]driver.Value{{true, true}}}
}

var rmPubCols = []string{"publisher", "publisher_db", "publication", "publication_type", "status", "warning",
	"worst_latency", "last_distsync", "subscriptioncount", "snapshot_agentname", "logreader_agentname"}

var rmSubCols = []string{"publisher", "publisher_db", "publication", "publication_type", "status", "warning",
	"subscriber", "subscriber_db", "subtype", "latency", "distribution_agentname", "mergeagentname"}

var rmAgentCols = []string{"agent_id", "name", "status", "publisher", "publisher_db", "publication",
	"subscriber", "subscriber_db", "start_time", "time", "comments", "error_id"}

// rmMonitorResponses scripts one distribution database: two transactional
// publications (sorted apart by name), a subscription to the second, and the
// agents, with the procedures naming them in a different case than
// sp_MSenum_* lists them — the fixture stores WIN10CLI and win10cli.
func rmMonitorResponses() []fakeResponse {
	at := time.Date(2026, 10, 7, 20, 0, 0, 0, time.UTC)
	return []fakeResponse{
		{match: "sp_replmonitorhelppublication", cols: len(rmPubCols), colNames: rmPubCols, rows: [][]driver.Value{
			{"WIN10CLI", "salesdb", "zeta_pub", int64(0), int64(2), int64(0), int64(4), at, int64(1), "SNAP-ZETA", "WIN10CLI-salesdb-1"},
			{"WIN10CLI", "salesdb", "alpha_pub", int64(0), int64(2), int64(0), nil, at, int64(0), "SNAP-ALPHA", "WIN10CLI-salesdb-1"},
		}},
		{match: "sp_replmonitorhelpsubscription", arg: "0", cols: len(rmSubCols), colNames: rmSubCols, rows: [][]driver.Value{
			{"win10cli", "SALESDB", "ZETA_PUB", int64(0), int64(6), int64(2), "SUBSRV", "subdb", int64(1), int64(12), "dist-zeta", ""},
		}},
		{match: "sp_replmonitorhelpsubscription", cols: len(rmSubCols), colNames: rmSubCols},
		{match: "sp_MSenum_snapshot", cols: len(rmAgentCols), colNames: rmAgentCols, rows: [][]driver.Value{
			{int64(1), "snap-zeta", int64(2), "win10cli", "salesdb", "zeta_pub", "", "", "20261007 19:55:00.000", "20261007 19:55:01.000", "snapshot ok", int64(0)},
		}},
		{match: "sp_MSenum_logreader", cols: len(rmAgentCols), colNames: rmAgentCols, rows: [][]driver.Value{
			{int64(1), "win10cli-salesdb-1", int64(4), "win10cli", "salesdb", "", "", "", "20261006 23:51:18.543", "20261007 20:42:17.560", "No replicated transactions are available.", int64(0)},
		}},
		{match: "sp_MSenum_distribution", cols: len(rmAgentCols), colNames: rmAgentCols, rows: [][]driver.Value{
			{int64(3), "DIST-ZETA", int64(2), "win10cli", "salesdb", "zeta_pub", "SUBSRV", "subdb", "20261007 20:45:56.920", "20261007 20:47:12.140", "Invalid object name 'dbo.OrderLine'.", int64(9)},
		}},
		{match: "sp_MSenum_merge", cols: len(rmAgentCols), colNames: rmAgentCols},
	}
}

func TestReplicationSnapshotHangsSubscriptionsAndAgentsOnTheirPublication(t *testing.T) {
	sc, _ := newGConn(t, slices.Concat(rmInfo(), []fakeResponse{rmCanMonitor()}, rmMonitorResponses())...)
	snap, err := readReplicationSnapshot(context.Background(), sc.Server)
	if err != nil {
		t.Fatal(err)
	}
	if snap.note != "" || len(snap.pubs) != 2 {
		t.Fatalf("snapshot = note %q, %d publications; want 2 and no note", snap.note, len(snap.pubs))
	}
	alpha, zeta := snap.pubs[0], snap.pubs[1]
	if alpha.mon.Publication != "alpha_pub" || zeta.mon.Publication != "zeta_pub" {
		t.Fatalf("publications in order %q, %q; want alpha_pub then zeta_pub", alpha.mon.Publication, zeta.mon.Publication)
	}
	if len(alpha.subs) != 0 {
		t.Errorf("alpha_pub has %d subscriptions, want none — the one there is zeta_pub's", len(alpha.subs))
	}
	if len(zeta.subs) != 1 || zeta.subs[0].agent == nil || zeta.subs[0].agent.Name != "DIST-ZETA" {
		t.Fatalf("zeta_pub's subscription and its agent = %+v", zeta.subs)
	}
	if zeta.snapshot == nil || zeta.snapshot.Name != "snap-zeta" || alpha.snapshot != nil {
		t.Errorf("Snapshot Agents: zeta %v, alpha %v; want snap-zeta on zeta only", zeta.snapshot, alpha.snapshot)
	}
	// One Log Reader serves both publications of the database.
	if zeta.logReader == nil || alpha.logReader != zeta.logReader {
		t.Errorf("Log Reader not shared by the database's publications: %v, %v", alpha.logReader, zeta.logReader)
	}

	// The agent grid: the subscription first, then the publication's agents;
	// the subscription's status is the monitor's (Failed), not the agent's
	// last history row (Succeeded).
	rows := agentRowsFor(zeta)
	var kinds []string
	for _, r := range rows {
		kinds = append(kinds, r.kind.String())
	}
	if want := []string{"Distribution Agent", "Snapshot Agent", "Log Reader Agent"}; !slices.Equal(kinds, want) {
		t.Fatalf("agent rows = %q, want %q", kinds, want)
	}
	c := rows[0].cells()
	if c[1] != "Failed" || c[2] != "[SUBSRV].[subdb] (Pull)" || c[3] != "Invalid object name 'dbo.OrderLine'." ||
		c[7] != "00:00:12" || !strings.Contains(c[9], "Latency") {
		t.Errorf("subscription row = %q", c)
	}
	// alpha_pub names a Snapshot Agent sp_MSenum_snapshot does not list.
	for _, r := range agentRowsFor(alpha) {
		if r.kind == gosmo.ReplSnapshotAgent && r.cells()[3] != "The distributor lists no such agent" {
			t.Errorf("a missing agent's row = %q", r.cells())
		}
	}
}

// The procedure names the previous row's agents for a publication that has none
// of its own: they are not this publication's, and not missing either.
func TestReplicationSnapshotDropsAnotherPublicationsAgents(t *testing.T) {
	agent := func(kind gosmo.ReplAgentKind, name, publisher, db, pub string) *gosmo.ReplicationAgent {
		return &gosmo.ReplicationAgent{Kind: kind, Name: name, Publisher: publisher, PublisherDB: db, Publication: pub}
	}
	agents := []*gosmo.ReplicationAgent{
		agent(gosmo.ReplSnapshotAgent, "snap", "one", "DB", "PUB"),
		agent(gosmo.ReplLogReaderAgent, "log", "one", "DB", ""),
	}
	for _, tc := range []struct {
		name, publisher, db, pub string
		want                     []gosmo.ReplAgentKind
	}{
		{"its own", "ONE", "db", "pub", []gosmo.ReplAgentKind{gosmo.ReplSnapshotAgent, gosmo.ReplLogReaderAgent}},
		{"same database, another publication", "ONE", "db", "other", []gosmo.ReplAgentKind{gosmo.ReplLogReaderAgent}},
		{"another database", "ONE", "db2", "pub", nil},
		{"another publisher", "TWO", "db", "pub", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pubs := joinReplication(nil, []gosmo.MonitorPublication{{Publisher: tc.publisher, PublisherDB: tc.db,
				Publication: tc.pub, SnapshotAgent: "SNAP", LogReaderAgent: "LOG"}}, nil, agents)
			var got []gosmo.ReplAgentKind
			for _, r := range agentRowsFor(pubs[0]) {
				if r.agent == nil {
					t.Errorf("%v row has no agent", r.kind)
				}
				got = append(got, r.kind)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("agent rows = %v, want %v", got, tc.want)
			}
		})
	}
}

// The procedure counts on below zero after a subscription expires; nil is one
// that never does.
func TestReplicationExpiresInSaysExpired(t *testing.T) {
	col := slices.Index(rmAgentColumns, "Expires in")
	for _, tc := range []struct {
		hours *int
		want  string
	}{
		{new(336), "336 h"}, {new(1), "1 h"}, {new(0), "Expired"}, {new(-1822), "Expired"}, {nil, ""},
	} {
		r := rmAgentRow{sub: &gosmo.MonitorSubscription{TimeToExpiration: tc.hours}}
		if got := r.cells()[col]; got != tc.want {
			t.Errorf("Expires in = %q, want %q", got, tc.want)
		}
	}
}

func TestReplicationSnapshotSaysWhyItIsEmpty(t *testing.T) {
	cases := []struct {
		name      string
		responses []fakeResponse
		want      string
	}{
		{"no distributor", replInfo(nil), replicationNotConfiguredLabel},
		{"remote distributor", replInfo("DISTSRV", []driver.Value{"salesdb", true, false, false, true}),
			"This instance is not a distributor: its publications are distributed by DISTSRV."},
		{"no right to monitor", slices.Concat(rmInfo(), []fakeResponse{
			{match: "HAS_DBACCESS(@p1)", cols: 2, rows: [][]driver.Value{{true, false}}},
			{match: "IS_MEMBER(N'replmonitor')", cols: 1, rows: [][]driver.Value{{false}}},
		}), "membership of db_owner or replmonitor in the distribution database (distribution)"},
		{"nothing published", slices.Concat(rmInfo(), []fakeResponse{rmCanMonitor(),
			{match: "sp_replmonitorhelppublication", cols: len(rmPubCols), colNames: rmPubCols},
			{match: "sp_replmonitorhelpsubscription", cols: len(rmSubCols), colNames: rmSubCols},
			{match: "sp_MSenum_", cols: len(rmAgentCols), colNames: rmAgentCols},
		}), rmNothingNote},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sc, inst := newGConn(t, tc.responses...)
			snap, err := readReplicationSnapshot(context.Background(), sc.Server)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(snap.note, tc.want) || len(snap.pubs) != 0 {
				t.Errorf("note = %q, %d publications; want %q", snap.note, len(snap.pubs), tc.want)
			}
			if tc.name == "no right to monitor" && len(inst.Reads("sp_replmonitor")) != 0 {
				t.Error("the monitor procedures were called for a login refused them")
			}
		})
	}
}

// A refresh keeps the user on the publication they had even when it moves —
// the procedures list worst first, and an agent failing reorders them.
func TestReplicationMonitorKeepsThePublicationAcrossARefresh(t *testing.T) {
	a := newTestApp()
	p := NewReplicationMonitorPanel(a, nil)
	p.SetBounds(0, 0, 160, 48)
	pub := func(name string) rmPub {
		return rmPub{mon: gosmo.MonitorPublication{Publisher: "S", PublisherDB: "db", Publication: name}}
	}
	p.applySnapshot(rmSnapshot{pubs: []rmPub{pub("a"), pub("b"), pub("c")}}, nil)
	p.pubsGrid.SetSelectedRow(1)
	p.applySnapshot(rmSnapshot{pubs: []rmPub{pub("x"), pub("b"), pub("a"), pub("c")}}, nil)
	// Re-sorted by key the order is a, b, c, x: b is row 1 again only by
	// accident, so move it.
	p.applySnapshot(rmSnapshot{pubs: []rmPub{pub("b2"), pub("c"), pub("b")}}, nil)
	if got := p.selectedPub(); got == nil || got.mon.Publication != "b" {
		t.Errorf("after the refresh the cursor is on %v, want b", got)
	}

	// The publication a Launch Replication Monitor named wins over the cursor,
	// once.
	p.wantPubDB, p.wantPub = "DB", "C"
	p.applySnapshot(rmSnapshot{pubs: []rmPub{pub("b2"), pub("c"), pub("b")}}, nil)
	if got := p.selectedPub(); got == nil || got.mon.Publication != "c" || p.wantPub != "" {
		t.Errorf("opened for c, the cursor is on %v (want still pending %q)", got, p.wantPub)
	}

	// A note replaces the rows and leaves nothing selected below.
	p.applySnapshot(rmSnapshot{note: rmNothingNote}, nil)
	if p.selectedPub() != nil || len(p.agentRows) != 0 {
		t.Error("a note left a publication or agent rows selected")
	}
}

// A failed read empties the grid; the next good one returns to the publication
// the user had, however many failed in between.
func TestReplicationMonitorKeepsThePublicationAcrossAFailedRead(t *testing.T) {
	p := NewReplicationMonitorPanel(newTestApp(), nil)
	p.SetBounds(0, 0, 160, 48)
	pub := func(name string) rmPub {
		return rmPub{mon: gosmo.MonitorPublication{Publisher: "S", PublisherDB: "db", Publication: name}}
	}
	p.applySnapshot(rmSnapshot{pubs: []rmPub{pub("a"), pub("b"), pub("c")}}, nil)
	p.pubsGrid.SetSelectedRow(1)
	for range 2 {
		p.applySnapshot(rmSnapshot{}, errors.New("read failed"))
		if p.selectedPub() != nil {
			t.Fatal("a failed read left a publication selected")
		}
	}
	p.applySnapshot(rmSnapshot{pubs: []rmPub{pub("a"), pub("a2"), pub("b"), pub("c")}}, nil)
	if got := p.selectedPub(); got == nil || got.mon.Publication != "b" {
		t.Errorf("after the failed reads the cursor is on %v, want b", got)
	}
}

// A running session adds its actions on top: the cursor stays on the action, not
// on the row number.
func TestReplicationMonitorKeepsTheActionAcrossARefresh(t *testing.T) {
	at := time.Date(2026, 10, 7, 20, 0, 0, 0, time.UTC)
	act := func(sec int, msg string) rmActionRow {
		return rmActionRow{a: gosmo.ReplAgentAction{Time: at.Add(time.Duration(sec) * time.Second), Message: msg}}
	}
	old := []rmActionRow{act(3, "c"), act(2, "b"), act(2, "b"), act(1, "b")}
	for _, tc := range []struct {
		name      string
		sel, want int
		rows      []rmActionRow
		keep      bool
	}{
		{"one added", 0, 1, slices.Insert(slices.Clone(old), 0, act(4, "c")), true},
		{"the first of two alike", 1, 2, slices.Insert(slices.Clone(old), 0, act(4, "b")), true},
		{"the second of two alike", 2, 3, slices.Insert(slices.Clone(old), 0, act(4, "b")), true},
		{"gone", 3, 0, slices.Clone(old[:3]), true},
		{"another session", 1, 0, slices.Clone(old), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewReplicationMonitorPanel(newTestApp(), nil)
			p.SetBounds(0, 0, 160, 48)
			p.applyActions(old, nil, false)
			p.actionsGrid.SetSelectedRow(tc.sel)
			p.applyActions(tc.rows, nil, tc.keep)
			if got := p.actionsGrid.SelectedRow(); got != tc.want {
				t.Errorf("cursor on row %d, want %d", got, tc.want)
			}
		})
	}
}

// Two publishers on one distributor may publish the same database and
// publication name: a node's Launch Replication Monitor means its own server's.
func TestReplicationMonitorOpensOnTheNodesOwnPublisher(t *testing.T) {
	sc, _ := newGConn(t)
	pub := func(publisher string) rmPub {
		return rmPub{mon: gosmo.MonitorPublication{Publisher: publisher, PublisherDB: "db", Publication: "p"}}
	}
	own := strings.ToLower(sc.Server.Name())
	for _, tc := range []struct {
		name string
		pubs []rmPub
		want string
	}{
		{"another publisher listed first", []rmPub{pub("A"), pub(own)}, own},
		{"own server not a publisher", []rmPub{pub("A"), pub("B")}, "A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewReplicationMonitorPanel(newTestApp(), sc)
			p.SetBounds(0, 0, 160, 48)
			p.wantPubDB, p.wantPub = "db", "p"
			p.applySnapshot(rmSnapshot{pubs: tc.pubs}, nil)
			if got := p.selectedPub(); got == nil || got.mon.Publisher != tc.want {
				t.Errorf("opened on %v, want publisher %q", got, tc.want)
			}
			// The same on a panel already open, with the cursor elsewhere.
			p.pubsGrid.SetSelectedRow(1)
			p.selectPublication("db", "p")
			if got := p.selectedPub(); got == nil || got.mon.Publisher != tc.want {
				t.Errorf("selected %v on an open panel, want publisher %q", got, tc.want)
			}
		})
	}
}

// Each error id an action names is read once and its rows joined, oldest
// first, onto every action naming it.
func TestReplicationSessionActionsCarryTheirErrorDetail(t *testing.T) {
	actCols := []string{"runstatus", "time", "comments", "error_id"}
	base := rmMonitorResponses()[3:] // snapshot, log reader, distribution, merge
	// sp_MSenum_distribution_sd is listed before sp_MSenum_distribution: first match wins.
	sc, inst := newGConn(t, slices.Concat(base[:2], []fakeResponse{
		{match: "sp_MSenum_distribution_sd", cols: len(actCols), colNames: actCols, rows: [][]driver.Value{
			{int64(6), "20261007 20:47:12.140", "Invalid object name 'dbo.OrderLine'.", int64(9)},
			{int64(5), "20261007 20:46:12.050", "Retrying", int64(9)},
			{int64(3), "20261007 20:45:57.000", "Initializing", int64(0)},
		}},
		{match: "sp_MSget_repl_error", arg: "9", cols: 9, rows: [][]driver.Value{
			{int64(1), "MSSQL_ENG", "14151", "agent failed.", "20261007 20:47:12.193", int64(1), false, nil, int64(0)},
			{int64(2), "MSSQL_ENG", "208", "Invalid object name 'dbo.OrderLine'.", "20261007 20:47:12.210", int64(2), true, []byte{0x3b, 0x01}, int64(1)},
		}},
	}, base[2:])...)

	agents, err := sc.Server.DistributionDatabaseRef("distribution").Agents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(agents, func(a *gosmo.ReplicationAgent) bool { return a.Kind == gosmo.ReplDistributionAgent })
	if i < 0 {
		t.Fatalf("no Distribution Agent among %v", agents)
	}
	rows, err := readActions(context.Background(), agents[i], gosmo.ReplAgentSession{Start: agents[i].LastStart})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("%d actions, want 3", len(rows))
	}
	want := "14151: agent failed. (MSSQL_ENG) | 208: Invalid object name 'dbo.OrderLine'. (MSSQL_ENG)"
	if rows[0].errText != want || rows[1].errText != want || rows[2].errText != "" {
		t.Errorf("error details = %q, %q, %q; want the error on the two actions naming it", rows[0].errText, rows[1].errText, rows[2].errText)
	}
	if n := len(inst.Reads("sp_MSget_repl_error")); n != 1 {
		t.Errorf("error 9 read %d times, want once", n)
	}
}

// The timer refreshes only while nothing would be lost by it: a refresh
// rebuilds the grids, which closes a value popup or cell menu — the error a
// user opened to read vanished at the next tick.
func TestReplicationMonitorTickWaitsForAnOpenPopup(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t, replInfo(nil)...)
	p := NewReplicationMonitorPanel(a, sc)
	p.SetBounds(0, 0, 160, 48)
	p.actions = []rmActionRow{{a: gosmo.ReplAgentAction{Message: "Invalid object name"}, errText: "208: Invalid object name"}}
	p.actionsGrid.SetData(rmActionColumns, [][]string{p.actions[0].cells()})
	r := p.actionsGrid.Bounds()
	p.actionsGrid.HandleMouse(tcell.NewEventMouse(r.X+3, r.Y+2, tcell.Button2, 0))
	if !p.actionsGrid.OverlayActive() {
		t.Fatal("setup: the right-click opened no cell menu")
	}

	_, tok := p.ticker.Begin(context.Background())
	p.onTick(tok)
	if p.busy {
		t.Fatal("a tick refreshed under an open cell menu")
	}
	p.actionsGrid.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	if p.actionsGrid.OverlayActive() {
		t.Fatal("setup: Escape left the menu open")
	}
	p.onTick(tok - 1)
	if p.busy {
		t.Error("a superseded timer's tick refreshed")
	}
	p.onTick(tok)
	if !p.busy {
		t.Error("a tick with nothing open did not refresh")
	}
	drainUntil(t, a, func() bool { return !p.busy }, "the refresh")

	// Closing the panel stops the timer: a tick already posted does nothing.
	_, tok = p.ticker.Begin(context.Background())
	p.Close()
	p.onTick(tok)
	if p.busy {
		t.Error("a tick after Close refreshed a panel no longer hosted")
	}
}

// The note's column is widened to fit the sentence; publications arriving
// after it must not inherit that width in their Status column.
func TestReplicationMonitorNoteWidthDoesNotOutliveTheNote(t *testing.T) {
	p := NewReplicationMonitorPanel(newTestApp(), nil)
	p.SetBounds(0, 0, 160, 48)
	p.applySnapshot(rmSnapshot{note: fmtNoAccess("distribution")}, nil)
	if w := p.pubsGrid.ColumnWidth(0); w < len(fmtNoAccess("distribution")) {
		t.Fatalf("the note's column is %d wide, clipping it", w)
	}
	p.applySnapshot(rmSnapshot{pubs: []rmPub{{mon: gosmo.MonitorPublication{Publication: "p"}}}}, nil)
	if w := p.pubsGrid.ColumnWidth(0); w > 20 {
		t.Errorf("Status column is %d wide after the note went: it kept the note's width", w)
	}
}

func fmtNoAccess(db string) string { return strings.Replace(rmNoAccessNote, "%s", db, 1) }

func TestReplicationMonitorRefreshRereadsProceduresAndAdvancesTime(t *testing.T) {
	a := newTestApp()
	sc, inst := newGConn(t)
	p := NewReplicationMonitorPanel(a, sc)
	defer p.Close()
	p.SetBounds(3, 2, 160, 48)
	p.wantPubDB, p.wantPub = "salesdb", "zeta_pub"
	p.updated = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	procedures := []string{
		"sp_replmonitorhelppublication", "sp_replmonitorhelpsubscription",
		"sp_MSenum_snapshot", "sp_MSenum_logreader", "sp_MSenum_distribution", "sp_MSenum_merge",
		"sp_MSenum_distribution_s ", "sp_MSenum_distribution_sd ", "sp_MSget_repl_error",
	}
	for _, trigger := range []string{"mouse", "F5", "timer"} {
		message := "fresh actions from " + trigger
		sessionCols := []string{"runstatus", "start_time", "time", "comments", "action_count"}
		actionCols := []string{"runstatus", "time", "comments", "error_id"}
		inst.Rescript(slices.Concat(rmInfo(), []fakeResponse{rmCanMonitor(),
			{match: "sp_MSenum_distribution_s ", cols: len(sessionCols), colNames: sessionCols,
				rows: [][]driver.Value{{int64(6), "20261007 20:45:56.920", "20261007 20:47:12.140", message, int64(1)}}},
			{match: "sp_MSenum_distribution_sd ", cols: len(actionCols), colNames: actionCols,
				rows: [][]driver.Value{{int64(6), "20261007 20:47:12.140", message, int64(9)}}},
			{match: "sp_MSget_repl_error", arg: "9", cols: 9, rows: [][]driver.Value{
				{int64(1), "MSSQL_ENG", "208", message, "20261007 20:47:12.193", int64(1), false, nil, int64(0)},
			}},
		}, rmMonitorResponses()))
		before := make([]int, len(procedures))
		for i, proc := range procedures {
			before[i] = len(inst.Reads(proc))
		}
		previous, started := p.updated, time.Now()
		switch trigger {
		case "mouse":
			r := p.refreshButton()
			p.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.Button1, 0))
			p.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.Button1, 0))
			p.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.ButtonNone, 0))
		case "F5":
			p.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
		case "timer":
			_, tok := p.ticker.Begin(context.Background())
			p.onTick(tok)
		}
		if !p.busy || !p.updated.Equal(previous) {
			t.Fatalf("%s: Refresh must start a read without advancing time before its result", trigger)
		}
		r := p.refreshButton()
		p.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.Button1, 0))
		p.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.ButtonNone, 0))
		p.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0)) // refused while busy
		drainUntil(t, a, func() bool {
			return !p.busy && len(p.actions) == 1 && p.actions[0].a.Message == message
		}, "refreshed replication actions")
		if p.updated.Before(started) || !p.updated.After(previous) {
			t.Fatalf("%s: successful snapshot did not advance Refresh time", trigger)
		}
		if len(p.sessions) != 1 || p.sessions[0].s.LastAction != message ||
			!strings.Contains(p.actions[0].errText, message) {
			t.Fatalf("%s: sessions or error details retained old data", trigger)
		}
		for i, proc := range procedures {
			if len(inst.Reads(proc)) <= before[i] {
				t.Errorf("%s did not reread %s", trigger, proc)
			}
		}
		if n := len(inst.Reads(procedures[0])) - before[0]; n != 1 {
			t.Fatalf("%s: snapshot ran %d times, want exactly once", trigger, n)
		}
	}
}

func TestReplicationMonitorRefreshTimeRequiresSuccessfulRead(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t, fakeResponse{match: replDistributorRead, err: errors.New("read failed")})
	p := NewReplicationMonitorPanel(a, sc)
	defer p.Close()
	p.SetBounds(0, 0, 160, 48)
	previous := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p.updated = previous
	p.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	drainUntil(t, a, func() bool { return !p.busy }, "failed replication read")
	if !p.updated.Equal(previous) {
		t.Fatal("a failed SQL read advanced Refresh time")
	}
	p.conn = nil
	p.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	if !p.updated.Equal(previous) || p.snap.note != "Not connected" {
		t.Fatal("a disconnected Refresh advanced time without reading any procedures")
	}
}

func TestReplicationMonitorSessionReloadRetiresOldActions(t *testing.T) {
	for _, changeAgent := range []bool{false, true} {
		name := "refresh"
		if changeAgent {
			name = "agent change"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gate := make(chan struct{})
				actionGate := make(chan struct{})
				defer func() {
					if gate != nil {
						close(gate)
					}
					if actionGate != nil {
						close(actionGate)
					}
				}()
				sessions := fakeResponse{match: "sp_MSenum_distribution_s ", cols: 3,
					colNames: []string{"runstatus", "start_time", "time"}, rows: [][]driver.Value{
						{int64(6), "20261007 20:45:56.920", "20261007 20:47:12.140"},
						{int64(2), "20261006 20:45:56.920", "20261006 20:47:12.140"},
					}}
				actions := fakeResponse{match: "sp_MSenum_distribution_sd ", cols: 3, block: actionGate,
					colNames: []string{"runstatus", "time", "comments"},
					rows:     [][]driver.Value{{int64(6), "20261007 20:47:12.140", "obsolete action"}}}
				responses := slices.Concat(rmInfo(), []fakeResponse{rmCanMonitor(), sessions, actions}, rmMonitorResponses())
				sc, inst := newGConn(t, responses...)
				a := newTestApp()
				p := NewReplicationMonitorPanel(a, sc)
				defer p.Close()
				p.SetBounds(0, 0, 160, 48)
				p.wantPubDB, p.wantPub = "salesdb", "zeta_pub"
				snap, err := readReplicationSnapshot(sc.Server.Context(), sc.Server)
				if err != nil {
					t.Fatal(err)
				}
				p.applySnapshot(snap, nil)
				synctest.Wait()
				a.drainPending()
				synctest.Wait()
				close(actionGate)
				actionGate = nil
				synctest.Wait()
				if len(p.sessions) != 2 || a.wake.Pending() == 0 || p.actionRead.Idle() {
					t.Fatal("setup did not queue the old agent's actual action read")
				}
				secondStart := p.sessions[1].s.Start

				sessions.block = gate
				actions.block = nil
				actions.rows = [][]driver.Value{{int64(2), "20261007 20:47:12.140", "current action"}}
				if changeAgent {
					sessions.match = "sp_MSenum_snapshot_s "
					actions.match = "sp_MSenum_snapshot_sd "
				}
				inst.Rescript([]fakeResponse{sessions, actions})
				if changeAgent {
					p.regions.Select(rmFocusAgents)
					p.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
					if row := p.selectedAgentRow(); row == nil || row.kind != gosmo.ReplSnapshotAgent {
						t.Fatal("the actual agent-grid key did not select the new agent")
					}
				} else {
					p.loadSessions(true)
				}
				synctest.Wait()
				if p.sessionRead.Idle() {
					t.Fatal("replacement session read was not held in flight")
				}
				a.drainPending()
				if len(p.actions) != 0 {
					t.Error("queued obsolete actions populated a reloading session target")
				}
				if changeAgent && len(p.sessions) != 0 {
					t.Error("another agent's sessions remained selectable")
				}
				before := len(inst.Reads("_sd "))
				p.regions.Select(rmFocusSessions)
				p.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
				synctest.Wait()
				if len(inst.Reads("_sd ")) != before {
					t.Error("a pending session reload allowed an action query with obsolete session identity")
				}
				close(gate)
				gate = nil
				synctest.Wait()
				a.drainPending()
				synctest.Wait()
				a.drainPending()
				if len(p.actions) != 1 || p.actions[0].a.Message != "current action" {
					t.Fatal("the accepted replacement sessions did not load fresh actions")
				}
				if !changeAgent && (p.selectedSession() == nil || !p.selectedSession().s.Start.Equal(secondStart)) {
					t.Fatal("a same-agent refresh lost the session selected while it was pending")
				}
			})
		})
	}
}

func TestReplicationMonitorDisconnectedRefreshDropsQueuedSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestApp()
		sc, inst := newGConn(t, slices.Concat(rmInfo(), []fakeResponse{rmCanMonitor()}, rmMonitorResponses())...)
		p := NewReplicationMonitorPanel(a, sc)
		defer p.Close()
		p.SetBounds(0, 0, 160, 48)
		previous := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		p.updated = previous
		p.Refresh()
		synctest.Wait()
		if a.wake.Pending() == 0 || !p.busy || p.snapRead.Idle() {
			t.Fatal("setup did not queue the actual snapshot completion")
		}
		reads := inst.QueryCount()
		sc.Close()
		p.Refresh()
		a.drainPending()
		synctest.Wait()
		a.drainPending()
		if p.busy || !p.snapRead.Idle() || p.snap.note != "Not connected" ||
			!p.updated.Equal(previous) || len(p.snap.pubs) != 0 ||
			len(p.sessions) != 0 || len(p.actions) != 0 || inst.QueryCount() != reads {
			t.Fatalf("queued snapshot replaced disconnected target: busy=%v note=%q publications=%d updated=%v",
				p.busy, p.snap.note, len(p.snap.pubs), p.updated)
		}
	})
}

func TestReplicationMonitorCloseDropsQueuedRefresh(t *testing.T) {
	for phase, name := range []string{"snapshot", "sessions", "actions"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newTestApp()
				sc, inst := newGConn(t, slices.Concat(rmInfo(), []fakeResponse{rmCanMonitor(),
					{match: "sp_MSenum_distribution_s ", cols: 3, colNames: []string{"runstatus", "start_time", "time"},
						rows: [][]driver.Value{{int64(6), "20261007 20:45:56.920", "20261007 20:47:12.140"}}},
					{match: "sp_MSenum_distribution_sd ", cols: 3, colNames: []string{"runstatus", "time", "comments"},
						rows: [][]driver.Value{{int64(6), "20261007 20:47:12.140", "fresh action"}}},
				}, rmMonitorResponses())...)
				p := NewReplicationMonitorPanel(a, sc)
				p.SetBounds(0, 0, 160, 48)
				p.wantPubDB, p.wantPub = "salesdb", "zeta_pub"
				p.updated = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
				p.Refresh()
				synctest.Wait()
				for range phase {
					a.drainPending()
					synctest.Wait()
				}
				if a.wake.Pending() == 0 {
					t.Fatal("setup: no completed read queued")
				}
				previous, reads := p.updated, inst.QueryCount()
				sessions, actions := len(p.sessions), len(p.actions)
				p.Close()
				a.drainPending()
				synctest.Wait()
				a.drainPending()
				if !p.updated.Equal(previous) || inst.QueryCount() != reads ||
					len(p.sessions) != sessions || len(p.actions) != actions {
					t.Fatal("a queued result updated a closed panel or launched another SQL read")
				}
			})
		})
	}
}

// TestReplicationPaneReadPanicClearsReading: a session or action read that
// panicked left "Reading…" on its pane for good (safego, no repair). The
// repair replaces it, but only while that read still owns the pane.
func TestReplicationPaneReadPanicClearsReading(t *testing.T) {
	var l latest
	g := controls.NewDataGrid()

	_, seq := l.Begin(context.Background())
	g.SetStatus("Reading…")
	paneReadPanicked(&l, seq, g)
	if g.Status() != rmReadPanickedText {
		t.Errorf("status = %q after the read panicked, want %q", g.Status(), rmReadPanickedText)
	}

	// Superseded: the newer read's "Reading…" is left alone.
	_, old := l.Begin(context.Background())
	_, _ = l.Begin(context.Background())
	g.SetStatus("Reading…")
	paneReadPanicked(&l, old, g)
	if g.Status() != "Reading…" {
		t.Errorf("a superseded panic overwrote the newer read's status: %q", g.Status())
	}
}

// TestReplicationSnapshotKeepsTheDatabasesThatRead: one distribution database
// failing its read blanked every other's publications. It is reported beside
// them instead, and is the read's error only when no database could be read.
func TestReplicationSnapshotKeepsTheDatabasesThatRead(t *testing.T) {
	info := []fakeResponse{
		{match: replDistributorRead, cols: 6, rows: [][]driver.Value{{"WIN10CLI", true, true, true, false, false}}},
		{match: replDatabasesRead, cols: 5, rows: [][]driver.Value{
			{"distribution", false, false, true, true},
			{"dist2", false, false, true, true},
			{"salesdb", true, false, false, true},
		}},
	}
	broken := fakeResponse{match: "[dist2].dbo.sp_replmonitorhelppublication", err: errors.New("dist2 is suspect")}

	sc, _ := newGConn(t, slices.Concat(info, []fakeResponse{broken, rmCanMonitor()}, rmMonitorResponses())...)
	snap, err := readReplicationSnapshot(context.Background(), sc.Server)
	if err != nil {
		t.Fatalf("one failing distribution database failed the whole read: %v", err)
	}
	if len(snap.pubs) != 2 || len(snap.failed) != 1 || snap.failed[0].db != "dist2" {
		t.Fatalf("%d publications, failed %+v; want distribution's two and dist2 reported", len(snap.pubs), snap.failed)
	}
	a := newTestApp()
	p := NewReplicationMonitorPanel(a, nil)
	p.SetBounds(0, 0, 160, 48)
	p.applySnapshot(snap, nil)
	if st := p.pubsGrid.Status(); !strings.Contains(st, "could not read dist2") || !strings.Contains(st, "suspect") {
		t.Errorf("status = %q, want dist2's failure named", st)
	}

	// Nothing read at all: the failure is the read's.
	allBroken := fakeResponse{match: "sp_replmonitorhelppublication", err: errors.New("down")}
	sc, _ = newGConn(t, slices.Concat(info, []fakeResponse{allBroken, rmCanMonitor()})...)
	if _, err := readReplicationSnapshot(context.Background(), sc.Server); err == nil ||
		!strings.Contains(err.Error(), "distribution") || !strings.Contains(err.Error(), "dist2") {
		t.Errorf("err = %v, want both databases' failures", err)
	}
}
