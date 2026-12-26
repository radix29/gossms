//go:build livedb

package query

import (
	"context"
	"database/sql"
	"net"
	"sync"
	"testing"
	"time"

	mssql "github.com/microsoft/go-mssqldb"
)

// cutDialer dials directly and remembers its TCP connections, to cut them.
type cutDialer struct {
	mu    sync.Mutex
	conns []*net.TCPConn
}

func (d *cutDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	c, err := new(net.Dialer).DialContext(ctx, network, addr)
	if tcp, ok := c.(*net.TCPConn); ok && err == nil { // SQL Browser is udp
		d.mu.Lock()
		d.conns = append(d.conns, tcp)
		d.mu.Unlock()
	}
	return c, err
}

// cut ends the reading side, so the driver sees the EOF of a peer gone away.
func (d *cutDialer) cut() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.conns {
		_ = c.CloseRead()
		_ = c.CloseWrite()
	}
}

// TestLiveLostLinkEndsTheRun: a run whose link is lost ends with the driver's
// error and a lost session, before the reply, between statements and inside a
// result set. KILL will not do: a killed session still answers. Run as
// live_drain_test.go says; creates nothing.
func TestLiveLostLinkEndsTheRun(t *testing.T) {
	if *liveDSN == "" {
		t.Skip("no -livedb DSN given")
	}
	for name, script := range map[string]string{
		"before the reply":  "WAITFOR DELAY '00:00:20'",
		"after a statement": "DECLARE @t table (i int); INSERT @t VALUES (1); INSERT @t VALUES (2); RAISERROR('sent', 0, 1) WITH NOWAIT; WAITFOR DELAY '00:00:20'",
		"after a set":       "SELECT 1 AS n; RAISERROR('sent', 0, 1) WITH NOWAIT; WAITFOR DELAY '00:00:20'",
		"inside a set":      "SELECT a.object_id FROM sys.all_columns a CROSS JOIN sys.all_columns b CROSS JOIN sys.all_columns c",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			connector, err := mssql.NewConnector(*liveDSN)
			if err != nil {
				t.Fatal(err)
			}
			link := &cutDialer{}
			connector.Dialer = link
			db := sql.OpenDB(connector)
			t.Cleanup(func() { db.Close() })
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			t.Cleanup(cancel)
			s, _, err := Open(ctx, db, "")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			time.AfterFunc(1500*time.Millisecond, link.cut)
			start := time.Now()
			// Rows go to a sink: the endless set must not be retained.
			res := s.ExecuteToSink(ctx, script, discardSink{})
			if took := time.Since(start); took > 6*time.Second || ctx.Err() != nil {
				t.Errorf("the run ended after %v", took)
			}
			if !res.HasErrors() || !res.SessionLost {
				t.Errorf("errors %v, session lost %v", res.HasErrors(), res.SessionLost)
			}
			t.Logf("after %v: %q", time.Since(start), messageTexts(res))
		})
	}
}

type discardSink struct{}

func (discardSink) BeginSet([]string) error    { return nil }
func (discardSink) Row([]string, []bool) error { return nil }
func (discardSink) EndSet(int) error           { return nil }
