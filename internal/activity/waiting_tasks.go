package activity

import (
	"context"
	"slices"
	"time"

	gosmo "github.com/radix29/gosmo"
)

// WaitingTasks is one reading of what sessions wait on now, longest first.
type WaitingTasks struct {
	At   time.Time
	Rows []gosmo.WaitingTaskGroup
}

// collectWaitingTasks reads the waiting tasks, minus the waits the wait
// statistics leave out too (IsBenignWait), so the two agree.
//
// All of them, however many: a read limited to the longest 500 hid the shorter
// wait types, and their time reached the rates only once their waits ended, all
// at once (addOngoing).
func collectWaitingTasks(ctx context.Context, src Source) (WaitingTasks, error) {
	rows, err := src.WaitingTasks(ctx, 0)
	if err != nil {
		return WaitingTasks{}, err
	}
	benign := func(r gosmo.WaitingTaskGroup) bool { return IsBenignWait(r.WaitType) }
	return WaitingTasks{At: time.Now(), Rows: slices.DeleteFunc(rows, benign)}, nil
}

// addOngoing gives each wait type in set the time its waiting tasks have waited
// so far. A type the statistics lack is added, for its next sample to count from.
func (set waitSet) addOngoing(w WaitingTasks) {
	for _, t := range w.Rows {
		r := set[t.WaitType]
		r.ongoingMs += t.TotalWaitMs
		set[t.WaitType] = r
	}
}
