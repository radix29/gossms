package tui

import (
	"database/sql/driver"
	"testing"
	"time"

	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

// Shared fixtures for the three Availability Group Properties pages.
//
// Pages go through the primary, and agOnPrimary treats an unreachable one as an
// error. IsLocalPrimary compares primary_replica with the server name from
// serverInfoResponse, so the fixture's primary is FAKE\SQL (plus two others);
// otherwise pages would open a peer connection the fake can't serve.
//
// AG writes are bare ALTER AVAILABILITY GROUP with no USE, so read them with
// Statements().

const (
	agFixtureName = "AAG1"
	agPrimary     = `FAKE\SQL`
	agSecondary   = "ubusql2"
	agAsyncPeer   = "ubusql3"
)

var agEpoch = time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC)

// agGroupResponse is the 19-column sys.availability_groups read; gosmo keeps
// the column count fixed across versions with typed literals, so one shape fits
// all tests. LocalServerName is "", so the connection's server name stands in.
func agGroupResponse() fakeResponse {
	return fakeResponse{match: "FROM sys.availability_groups ag", cols: 19, rows: [][]driver.Value{{
		"ag-0001", agFixtureName, "res-1", "resg-1",
		"WSFC", "SECONDARY",
		int64(3), int64(30000), int64(1),
		false, false, false, false,
		int64(0), false,
		agPrimary, "ONLINE", "HEALTHY", "",
	}}}
}

// agReplicaRow is one row of the 23-column replica read.
func agReplicaRow(id, name, availability, failover, secondaryRole, seeding, routingURL string, timeout, priority int64, role string) []driver.Value {
	return []driver.Value{
		"ag-0001", id, name, "TCP://" + name + ":5022",
		availability, failover, timeout,
		"ALL", secondaryRole,
		priority, routingURL, seeding,
		agEpoch, agEpoch,
		name == agPrimary, role, "ONLINE", "CONNECTED", "ONLINE", "HEALTHY",
		int64(0), "", nil,
	}
}

// agReplicasResponse scripts three replicas with all-different settings; tests
// never act on the first.
func agReplicasResponse() fakeResponse {
	return fakeResponse{match: "FROM sys.availability_replicas ar", cols: 23, rows: [][]driver.Value{
		agReplicaRow("rep-1", agPrimary, "SYNCHRONOUS_COMMIT", "AUTOMATIC", "NO", "AUTOMATIC", "", 10, 50, "PRIMARY"),
		agReplicaRow("rep-2", agSecondary, "SYNCHRONOUS_COMMIT", "AUTOMATIC", "READ_ONLY", "AUTOMATIC", "TCP://ubusql2:1433", 10, 50, "SECONDARY"),
		agReplicaRow("rep-3", agAsyncPeer, "ASYNCHRONOUS_COMMIT", "MANUAL", "NO", "MANUAL", "", 20, 30, "SECONDARY"),
	}}
}

// agDatabasesResponse feeds General's read-only grid: one database, one row per
// replica (the cross join's shape).
func agDatabasesResponse() fakeResponse {
	row := func(replicaID, replica, state string, primary bool) []driver.Value {
		return []driver.Value{
			"ag-0001", replicaID, replica, "appdb", "agdb-1",
			replica == agPrimary, primary,
			state, "HEALTHY", "ONLINE",
			false, "",
			int64(0), int64(0), int64(0), int64(0), int64(0),
			agEpoch, agEpoch, agEpoch, agEpoch, agEpoch,
		}
	}
	return fakeResponse{match: "FROM sys.availability_databases_cluster adc", cols: 22, rows: [][]driver.Value{
		row("rep-1", agPrimary, "SYNCHRONIZED", true),
		row("rep-2", agSecondary, "SYNCHRONIZED", false),
		row("rep-3", agAsyncPeer, "SYNCHRONIZING", false),
	}}
}

// agRoutingListResponses answer the per-replica routing-list read, scoped by
// replica id; unscoped, every replica would report the primary's list.
func agRoutingListResponses() []fakeResponse {
	return []fakeResponse{
		{match: "availability_read_only_routing_lists", arg: "rep-1", cols: 2, rows: [][]driver.Value{
			{int64(1), agSecondary},
			{int64(2), agAsyncPeer},
		}},
		{match: "availability_read_only_routing_lists", cols: 2, rows: nil},
	}
}

func agResponses() []fakeResponse {
	responses := []fakeResponse{agGroupResponse(), agReplicasResponse(), agDatabasesResponse()}
	return append(responses, agRoutingListResponses()...)
}

// loadAGPage opens a page over the fixture and requires the replica grid to
// fill, so half-scripted reads can't pass as "nothing written".
func loadAGPage(t *testing.T, page func(sc *db.ServerConn) propPage) (*gFake, propApply, *propsheet.Form, *controls.DataGrid) {
	t.Helper()
	sc, inst := newGConn(t, agResponses()...)
	form, apply := loadPageG(t, page(sc), inst)
	grid := agReplicaGrid(t, form)
	if grid.Row(2) == nil {
		t.Fatal("the replica grid has fewer than three rows — the fake is under-scripted, not the page wrong")
	}
	return inst, apply, form, grid
}

// agReplicaGrid returns the replica grid (the one with a cell cursor);
// General's first grid is the database list, so plainGrid won't do.
func agReplicaGrid(t *testing.T, f *propsheet.Form) *controls.DataGrid {
	t.Helper()
	var found *controls.DataGrid
	for _, r := range f.Rows() {
		gr, ok := r.(*propsheet.GridRow)
		if !ok || !gr.Grid.CellCursorEnabled() {
			continue
		}
		if found != nil {
			t.Fatal("this page has more than one cell-cursor grid; find it by hand")
		}
		found = gr.Grid
	}
	if found == nil {
		t.Fatal("no replica grid on this page")
	}
	return found
}

const agReplicaNameCol = 0
