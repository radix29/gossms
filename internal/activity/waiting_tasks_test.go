package activity

import (
	"testing"

	gosmo "github.com/radix29/gosmo"
)

func TestCollectWaitingTasksLeavesOutIdleWaits(t *testing.T) {
	w, err := collectWaitingTasks(t.Context(), &fakeSource{tasks: []gosmo.WaitingTaskGroup{{SessionID: 60, WaitType: "WAITFOR"}, {SessionID: 61, WaitType: "LCK_M_X"}}})
	if err != nil || len(w.Rows) != 1 || w.Rows[0].SessionID != 61 {
		t.Fatalf("got %+v, %v; want only the lock wait", w, err)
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

// Read only as far as the longest 500, the rest of a pile-up counted for nothing
// while it lasted and then for its whole length in one sample, when the block
// ended; and a shorter wait type was not listed.
func TestAPileUpOfWaitsCountsInFull(t *testing.T) {
	const blocked = 700
	collect := func(ongoing, waited, threads int64) *Snapshot {
		src := &fakeSource{waits: []gosmo.WaitStat{{WaitType: "LCK_M_X", WaitTimeMs: waited}, {WaitType: "THREADPOOL"}}}
		if ongoing > 0 {
			for i := range blocked {
				src.tasks = append(src.tasks, gosmo.WaitingTaskGroup{SessionID: 100 + i, WaitType: "LCK_M_X", TotalWaitMs: ongoing})
			}
			src.tasks = append(src.tasks, gosmo.WaitingTaskGroup{WaitType: "THREADPOOL", TotalWaitMs: threads})
		}
		s, err := Collect(t.Context(), src)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	during, later, after := collect(60_000, 0, 1), collect(62_000, 0, 1), collect(0, blocked*62_000, 0)
	if last := later.Waiting.Rows[len(later.Waiting.Rows)-1]; last.WaitType != "THREADPOOL" {
		t.Errorf("the shortest wait listed is %s, want THREADPOOL", last.WaitType)
	}
	lock := func(a, b *Snapshot) (ms float64) {
		for _, r := range waitTypeRates(a.Waits, b.Waits, 2) {
			if r.Type == "LCK_M_X" {
				ms = r.MsSec
			}
		}
		return ms
	}
	if got := lock(during, later); got != blocked*1000 {
		t.Errorf("%v ms/sec while %d sessions are blocked, want a second each", got, blocked)
	}
	if got := lock(later, after); got != 0 {
		t.Errorf("%v ms/sec when the block ends, want none: it was counted", got)
	}
}
