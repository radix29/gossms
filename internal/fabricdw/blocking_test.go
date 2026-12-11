package fabricdw

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
)

func TestReadBlockingAndKillIdentityShareWarehouseMembership(t *testing.T) {
	server, fake := fabricTestConn(t, gosmotest.Rows(), gosmotest.Rows())
	inWarehouse := [][]any{
		{99, 0, "running", 1, "host", "UPDATE", "", int64(0), "", "holder A"},
		{100, 99, "running", 1, "host", "UPDATE", "LCK_M_X", int64(28), "KEY: 5:1", "waiter A"},
		{101, 199, "running", 1, "host", "UPDATE", "LCK_M_X", int64(28), "KEY: 6:1", "external blocker"},
	}
	workspace := append([][]any{
		{199, 0, "running", 1, "host", "UPDATE", "", int64(0), "", "holder B"},
		{200, 199, "running", 1, "host", "UPDATE", "LCK_M_X", int64(28), "KEY: 6:1", "waiter B"},
	}, inWarehouse...)
	membership := map[int]bool{99: true, 100: true, 101: true}
	identities := map[int][]any{
		99:  {99, "holderA", "host", "SSMS", "dw", 4242, true, true},
		100: {100, "waiterA", "host", "SSMS", "dw", 4243, true, true},
		101: {101, "externalWaiterA", "host", "SSMS", "dw", 4244, true, true},
		199: {199, "holderB", "other host", "SSMS", "other warehouse", 4245, false, true},
	}
	fake.OnFunc(func(q gosmotest.Query) bool {
		return strings.Contains(q.Text, "FROM sys.dm_exec_sessions AS s")
	}, func(q gosmotest.Query) gosmotest.Result {
		if strings.Contains(q.Text, "CROSS JOIN sys.dm_exec_sessions AS caller") {
			compact := strings.Join(strings.Fields(q.Text), "")
			if !strings.Contains(compact, "WHEREs.session_id=@session_idAND") ||
				!strings.Contains(compact, "ANDs.database_id=DB_ID()") || len(q.Args) != 1 {
				t.Error("identity lookup must filter the requested SPID and current warehouse together")
				return gosmotest.Fail(errors.New("invalid session identity predicate"))(q)
			}
			id := int(q.Arg(0).(int64))
			if membership[id] {
				return gosmotest.Rows(identities[id])(q)
			}
			return gosmotest.Rows()(q)
		}
		rows := workspace
		if strings.Contains(strings.Join(strings.Fields(q.Text), ""), "ANDs.database_id=DB_ID()") {
			rows = inWarehouse
		}
		return gosmotest.Rows(rows...)(q)
	})
	snapshot, err := ReadBlocking(t.Context(), server, "dw")
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Sessions) != len(inWarehouse) {
		t.Fatalf("snapshot included unrelated workspace sessions: %+v", snapshot.Sessions)
	}
	seen := make(map[int]bool)
	for _, s := range snapshot.Sessions {
		if !membership[s.SessionID] {
			t.Fatalf("out-of-warehouse session %d was displayed", s.SessionID)
		}
		seen[s.SessionID] = true
		current, err := ReadSessionForKill(t.Context(), server, "dw", s.SessionID)
		if err != nil || current == nil || current.SessionID != s.SessionID {
			t.Fatalf("displayed in-scope session %d is not discoverable: %+v, %v", s.SessionID, current, err)
		}
		if s.SessionID == 101 && s.BlockingSessionID != 199 {
			t.Fatal("filtering session membership lost an out-of-warehouse blocker ID")
		}
	}
	for id := range membership {
		if !seen[id] {
			t.Fatalf("in-scope session %d was lost", id)
		}
	}
	if session, err := ReadSessionForKill(t.Context(), server, "dw", 199); session != nil || !errors.Is(err, gosmo.ErrNotFound) {
		t.Fatalf("out-of-warehouse session became a termination target: %+v, %v", session, err)
	}
}

func TestReadSessionForKillUsesFabricIdentityAndWarehouseScope(t *testing.T) {
	for _, present := range []bool{false, true} {
		t.Run(map[bool]string{false: "ended", true: "live"}[present], func(t *testing.T) {
			server, fake := fabricTestConn(t, gosmotest.Rows(), gosmotest.Rows())
			response := gosmotest.Rows()
			if present {
				response = gosmotest.Rows([]any{57, "appuser", "host", "SSMS", "dw", 4242, true, true})
			}
			fake.On("CROSS JOIN sys.dm_exec_sessions AS caller", response)
			session, err := ReadSessionForKill(t.Context(), server, "dw", 57)
			if !present {
				if !errors.Is(err, gosmo.ErrNotFound) || session != nil {
					t.Fatalf("ended session = %+v, %v", session, err)
				}
				return
			}
			if err != nil || session.SessionID != 57 || session.LoginName != "appuser" ||
				session.DatabaseName != "dw" || !session.FromCallerHost || session.HostProcessID != 4242 {
				t.Fatalf("fresh Fabric identity = %+v, %v", session, err)
			}
			for _, q := range fake.Queries() {
				if strings.Contains(q.Text, "CROSS JOIN sys.dm_exec_sessions AS caller") {
					compact := strings.Join(strings.Fields(q.Text), "")
					if !strings.Contains(compact, "WHEREs.session_id=@session_idAND") ||
						!strings.Contains(compact, "ANDs.database_id=DB_ID()") ||
						len(q.Args) != 1 || q.Arg(0) != int64(57) {
						t.Fatal("kill identity did not filter the requested SPID in the selected warehouse")
					}
				}
			}
			if _, err := ReadSessionForKill(t.Context(), server, "another warehouse", 57); err == nil {
				t.Fatal("a different warehouse was accepted for termination")
			}
		})
	}
}

func TestReadBlockingCancelsWithCallerOrServer(t *testing.T) {
	for _, closeServer := range []bool{false, true} {
		t.Run(map[bool]string{false: "caller", true: "disconnect"}[closeServer], func(t *testing.T) {
			server, fake := fabricTestConn(t, gosmotest.Rows(), gosmotest.Rows())
			started := make(chan struct{})
			fake.OnFunc(func(q gosmotest.Query) bool {
				return strings.Contains(q.Text, "FROM sys.dm_exec_sessions AS s")
			}, func(q gosmotest.Query) gosmotest.Result {
				close(started)
				<-q.Ctx.Done()
				return gosmotest.Fail(q.Ctx.Err())(q)
			})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := ReadBlocking(ctx, server, "dw")
				done <- err
			}()
			<-started
			if closeServer {
				server.Close()
			} else {
				cancel()
			}
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled blocking read returned %v", err)
			}
		})
	}
}

func TestReadBlockingPreservesIdleHeadAndOptionalText(t *testing.T) {
	for _, denied := range []bool{false, true} {
		t.Run(map[bool]string{false: "admin text", true: "text denied"}[denied], func(t *testing.T) {
			server, fake := fabricTestConn(t, gosmotest.Rows(), gosmotest.Rows())
			fake.On("FROM sys.dm_exec_sessions AS s", gosmotest.Rows(
				[]any{int64(99), int64(0), "sleeping", int64(1), "host", "", "", int64(0), "", ""},
				[]any{int64(100), int64(99), "running", int64(0), "host", "ALTER TABLE", "LCK_M_SCH_S", int64(28), "OBJECT: 5:1:0", "ALTER TABLE probe ADD waiter int"},
			))
			text := gosmotest.Rows([]any{int64(99), "ALTER TABLE probe ADD holder int"},
				[]any{int64(99), "older MARS batch"})
			if denied {
				text = gosmotest.Fail(errors.New("connections DMV denied"))
			}
			fake.On("FROM sys.dm_exec_connections AS c", text)
			before := len(fake.Queries())
			got, err := ReadBlocking(t.Context(), server, "dw")
			if err != nil || len(got.Sessions) != 2 || got.IdleTextUnavailable != denied {
				t.Fatalf("snapshot = %+v, error = %v", got, err)
			}
			head, waiter := got.Sessions[0], got.Sessions[1]
			if head.SessionID != 99 || head.OpenTransactionCount != 1 || head.Command != "" ||
				waiter.BlockingSessionID != 99 || waiter.WaitTimeMS != 28 || waiter.Status != "running" {
				t.Fatalf("lost idle head or running-but-blocked request: %+v, %+v", head, waiter)
			}
			want := "ALTER TABLE probe ADD holder int"
			if denied {
				want = ""
			}
			if head.RecentText != want {
				t.Fatalf("idle text = %q, want %q", head.RecentText, want)
			}
			for _, q := range fake.Queries()[before:] {
				lower := strings.ToLower(q.Text)
				if q.Exec || strings.Contains(lower, "master.") || strings.Contains(lower, "tempdb.") ||
					strings.Contains(lower, "dm_os_waiting_tasks") {
					t.Fatalf("Fabric blocking performed a native/procedure operation: %s", q.Text)
				}
			}
		})
	}
}

func TestReadBlockingRejectsWrongWarehouseAndDoesNotMaskDenial(t *testing.T) {
	denied := errors.New("sessions DMV denied")
	for _, tc := range []struct {
		name, warehouse string
		wantRead        bool
	}{
		{"unselected", "", false},
		{"master", "master", false},
		{"wrong database", "other", false},
		{"denied", "dw", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, fake := fabricTestConn(t, gosmotest.Rows(), gosmotest.Rows())
			fake.On("FROM sys.dm_exec_sessions AS s", gosmotest.Fail(denied))
			snapshot, err := ReadBlocking(t.Context(), server, tc.warehouse)
			if err == nil || snapshot != nil {
				t.Fatalf("invalid scope or denial became a successful empty snapshot: %+v, %v", snapshot, err)
			}
			read := false
			for _, q := range fake.Queries() {
				read = read || strings.Contains(q.Text, "FROM sys.dm_exec_sessions AS s")
			}
			if read != tc.wantRead || (tc.wantRead && !errors.Is(err, denied)) {
				t.Fatalf("read = %v, error = %v", read, err)
			}
		})
	}
}
