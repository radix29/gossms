package activity

import (
	"context"
	"slices"
	"time"

	gosmo "github.com/radix29/gosmo"
)

// MaxWaitingTasks bounds one waiting-tasks read: with more, the server's state
// is the news, not the rows past them.
const MaxWaitingTasks = 500

// WaitingTasks is one reading of what sessions wait on now, longest first.
type WaitingTasks struct {
	At   time.Time
	Rows []gosmo.WaitingTaskGroup
	// Truncated says the server had more than MaxWaitingTasks.
	Truncated bool
}

// collectWaitingTasks reads the waiting tasks, minus the waits the wait
// statistics leave out too (IsBenignWait), so the two agree.
//
// Idle sessions wait the longest, so hundreds of them (WAITFOR, Service Broker
// listeners) can fill a limited read and hide every real wait: then all are read
// and the limit applies to what is left.
func collectWaitingTasks(ctx context.Context, src Source) (WaitingTasks, error) {
	rows, err := src.WaitingTasks(ctx, MaxWaitingTasks+1)
	if err != nil {
		return WaitingTasks{}, err
	}
	benign := func(r gosmo.WaitingTaskGroup) bool { return IsBenignWait(r.WaitType) }
	if len(rows) > MaxWaitingTasks && slices.ContainsFunc(rows, benign) {
		if rows, err = src.WaitingTasks(ctx, 0); err != nil {
			return WaitingTasks{}, err
		}
	}
	w := WaitingTasks{At: time.Now(), Rows: slices.DeleteFunc(rows, benign)}
	if len(w.Rows) > MaxWaitingTasks {
		w.Rows, w.Truncated = w.Rows[:MaxWaitingTasks], true
	}
	return w, nil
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
