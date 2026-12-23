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
