package query

import (
	"context"
	"database/sql/driver"
	"fmt"
	"slices"
	"testing"
	"time"
)

// SELECT 1; DBCC CHECKDB hung until Cancel: the DBCC sends far more than the
// 15 messages the driver's queue holds while runBatch waits in NextResultSet.
// Every message must arrive, in order, and the sets on both sides survive.
func TestManyMessagesAfterAResultSetDoNotHang(t *testing.T) {
	first := set([]string{"n"}, []driver.Value{int64(1)})
	first.holdRest = true
	script := []fakeMsg{first}
	var want []string
	for i := range 200 {
		text := fmt.Sprintf("DBCC results for object %d.", i)
		script = append(script, fakeMsg{kind: msgNotice, text: text})
		want = append(want, text)
	}
	script = append(script, set([]string{"m"}, []driver.Value{int64(2)}))

	db := openFakeMsgDB(script)
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res := Execute(ctx, db, "SELECT 1; DBCC CHECKDB; SELECT 2")

	if ctx.Err() != nil {
		t.Fatal("the batch hung until its context ended")
	}
	if got := messageTexts(res); !slices.Equal(got, want) {
		t.Errorf("got %d messages, want the %d notices in order: %v", len(got), len(want), got)
	}
	if len(res.Sets) != 2 || res.Sets[0].Columns[0] != "n" || res.Sets[1].Columns[0] != "m" {
		t.Errorf("sets = %+v, want n and m", res.Sets)
	}
}

// A connection lost while a statement runs queues no message, so a batch waiting
// for one hung until the user cancelled it. It must end with the driver's error,
// keep what arrived before, and lose the session — wherever the link broke.
func TestLostLinkEndsTheBatch(t *testing.T) {
	cutSet := set([]string{"n"}, []driver.Value{int64(1)})
	cutSet.cut = true
	lost := fakeMsg{kind: msgLost}
	for _, tc := range []struct {
		name     string
		script   []fakeMsg
		messages []string
		sets     int
	}{
		{"before the reply", []fakeMsg{lost}, nil, 0},
		{"after a notice", []fakeMsg{{kind: msgNotice, text: "hello"}, lost}, []string{"hello"}, 0},
		{"after a statement", []fakeMsg{{kind: msgDone, count: 2}, lost}, []string{"(2 rows affected)"}, 0},
		{"in the stream too", []fakeMsg{{kind: msgError, err: errLinkLost}, lost}, nil, 0},
		{"after a set", []fakeMsg{set([]string{"n"}, []driver.Value{int64(1)}), lost}, nil, 1},
		{"inside a set", []fakeMsg{cutSet, lost}, nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := openFakeSession(t, tc.script)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			res := s.Execute(ctx, "WAITFOR DELAY '01:00'")
			if ctx.Err() != nil {
				t.Fatal("the batch hung until its context ended")
			}
			if want := append(tc.messages, errLinkLost.Error()); !slices.Equal(messageTexts(res), want) {
				t.Errorf("messages = %q, want %q", messageTexts(res), want)
			}
			if len(res.Sets) != tc.sets || !res.SessionLost || res.FailedBatches != 1 {
				t.Errorf("sets %d (want %d), session lost %v, failed batches %d", len(res.Sets), tc.sets, res.SessionLost, res.FailedBatches)
			}
		})
	}
}
