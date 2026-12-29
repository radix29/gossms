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
func collectWaitingTasks(ctx context.Context, src Source) (WaitingTasks, error) {
	rows, err := src.WaitingTasks(ctx, MaxWaitingTasks+1)
	if err != nil {
		return WaitingTasks{}, err
	}
	w := WaitingTasks{At: time.Now(), Truncated: len(rows) > MaxWaitingTasks}
	if w.Truncated {
		rows = rows[:MaxWaitingTasks]
	}
	w.Rows = slices.DeleteFunc(rows, func(r gosmo.WaitingTaskGroup) bool { return IsBenignWait(r.WaitType) })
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
