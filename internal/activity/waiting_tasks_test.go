package activity

import (
	"testing"

	gosmo "github.com/radix29/gosmo"
)

func TestCollectWaitingTasksLeavesOutIdleWaitsAndSaysWhenCut(t *testing.T) {
	w, err := collectWaitingTasks(t.Context(), &fakeSource{tasks: []gosmo.WaitingTaskGroup{{SessionID: 60, WaitType: "WAITFOR"}, {SessionID: 61, WaitType: "LCK_M_X"}}})
	if err != nil || len(w.Rows) != 1 || w.Rows[0].SessionID != 61 || w.Truncated {
		t.Fatalf("got %+v, %v; want only the lock wait", w, err)
	}
	many := make([]gosmo.WaitingTaskGroup, MaxWaitingTasks+1)
	for i := range many {
		many[i].WaitType = "LCK_M_X"
	}
	if w, _ = collectWaitingTasks(t.Context(), &fakeSource{tasks: many}); !w.Truncated || len(w.Rows) != MaxWaitingTasks {
		t.Errorf("%d rows, truncated %v; want %d and true", len(w.Rows), w.Truncated, MaxWaitingTasks)
	}
	if w, _ = collectWaitingTasks(t.Context(), &fakeSource{tasks: many[1:]}); w.Truncated {
		t.Error("exactly the limit reads as cut")
	}
}

// A 90 s block adds a second per second while it lasts and nothing extra when the
// statistics take it in, even when the wait ended between the two reads.
func TestWaitTypeRatesCountAWaitAsItAccrues(t *testing.T) {
	at := func(waited, ongoing int64) waitSet {
		return waitSet{"LCK_M_X": {waitMs: waited, ongoingMs: ongoing}}
	}
	for _, tc := range []struct {
		name string
		sets []waitSet
		want []float64
	}{
		{"ends", []waitSet{at(500, 88000), at(500, 90000), at(91500, 0), at(91500, 0)}, []float64{1000, 500, 0}},
		{"ends between the reads", []waitSet{at(500, 90000), at(500, 0), at(91500, 0), at(91500, 0)}, []float64{0, 500, 0}},
		{"never counted by the server", []waitSet{at(500, 90000), at(500, 0), at(600, 0), at(2600, 0)}, []float64{0, 0, 1000}},
		{"statistics cleared", []waitSet{at(50000, 0), at(10, 0), at(2010, 0)}, []float64{0, 1000}},
	} {
		for i, want := range tc.want {
			got := 0.0
			for _, r := range waitTypeRates(tc.sets[i], tc.sets[i+1], 2) {
				got += r.MsSec
			}
			if got != want {
				t.Errorf("%s: interval %d = %v ms/sec, want %v", tc.name, i+1, got, want)
			}
		}
	}
}

// Hundreds of idle listeners, which wait longest, filled the read and hid the
// one session that was blocked.
func TestCollectWaitingTasksFindsAWaitBehindIdleSessions(t *testing.T) {
	tasks := make([]gosmo.WaitingTaskGroup, MaxWaitingTasks+50)
	for i := range tasks {
		tasks[i].WaitType = "BROKER_RECEIVE_WAITFOR"
	}
	tasks = append(tasks, gosmo.WaitingTaskGroup{SessionID: 61, WaitType: "LCK_M_X"})
	w, err := collectWaitingTasks(t.Context(), &fakeSource{tasks: tasks})
	if err != nil || len(w.Rows) != 1 || w.Rows[0].SessionID != 61 || w.Truncated {
		t.Fatalf("%d rows, truncated %v, %v; want the lock wait alone", len(w.Rows), w.Truncated, err)
	}
}
