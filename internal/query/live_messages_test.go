//go:build livedb

package query

import (
	"strings"
	"testing"
)

// TestLiveDBCCAfterAResultSetCompletes is the reported hang against the real
// driver: a result set, then a statement sending hundreds of messages, then
// another set. Run as live_drain_test.go says.
func TestLiveDBCCAfterAResultSetCompletes(t *testing.T) {
	conn, ctx, done := liveConn(t)
	defer done()

	r := newRun(nil)
	runBatch(ctx, conn, "SELECT 1 AS n; DBCC CHECKDB (master); SELECT 2 AS m;", 0, r, nil)

	if ctx.Err() != nil {
		t.Fatal("the batch hung until its context ended")
	}
	if len(r.res.Sets) != 2 {
		t.Errorf("got %d result sets, want 2", len(r.res.Sets))
	}
	if len(r.res.Messages) < 50 {
		t.Errorf("got %d messages, want DBCC's full output", len(r.res.Messages))
	}
	var finished bool
	for _, m := range r.res.Messages {
		finished = finished || strings.HasPrefix(m.Text, "DBCC execution completed")
	}
	if !finished {
		t.Errorf("DBCC's closing message is missing: %v", messageTexts(r.res))
	}
}
