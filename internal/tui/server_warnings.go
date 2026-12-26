package tui

import (
	"context"

	"github.com/radix29/gosmo"
)

// maxApplyWarnings is how many of the server's warnings one run reports: the
// status bar has room for little more.
const maxApplyWarnings = 2

// noteWarnings is ctx with the server's warnings noted (noteApply) for the run's
// success report. A write can succeed with nothing but a warning that later
// inserts may fail, so "created" by itself would hide it.
func noteWarnings(ctx context.Context) context.Context {
	return gosmo.WithMessages(ctx, warningNotes(func(msg string) { noteApply(ctx, msg) }))
}

// warningNotes hands note the first warnings of a run, and once that there were
// more.
func warningNotes(note func(string)) func(gosmo.ServerMessage) {
	seen := 0
	return func(m gosmo.ServerMessage) {
		if !serverWarnings[m.Number] {
			return
		}
		seen++
		switch {
		case seen <= maxApplyWarnings:
			note(m.Message)
		case seen == maxApplyWarnings+1:
			note("There were more warnings.")
		}
	}
}

// serverWarnings are the informational messages worth reporting after a write
// that succeeded: it left a trap, did less than asked, or changed something
// else. They are listed because nothing else in a message tells them from
// chatter: severity 10 covers both, and the word "Warning" is in the login's
// language. Left out on purpose:
//   - 15477, sp_rename's caution, and 15457, sp_configure's "Run the
//     RECONFIGURE statement": sent every time, whatever happened;
//   - 5701 and 5703, a change of database or language;
//   - 14236, a job step naming one that does not exist: a job's steps are added
//     in order, so any "go to" a later step raises it.
var serverWarnings = map[int32]bool{
	1708: true, // the table's rows can exceed the maximum size
	1945: true, // the index's key can exceed the maximum length
	1981: true, // the index's row can exceed the maximum length

	1992:  true, // disabling an index disabled a foreign key
	1998:  true, // … an indexed view's index
	3750:  true, // … the table's other indexes
	13936: true, // … an edge constraint

	2007:  true, // the module depends on a missing object
	5076:  true, // the collation differs from the other replicated databases'
	5581:  true, // FILESTREAM is disabled once the instance restarts
	7636:  true, // full-text: population not started, one is running
	7640:  true, // full-text: the running population goes on
	7657:  true, // full-text: WRITETEXT and UPDATETEXT are not tracked
	7669:  true, // full-text: not populated, the database is single-user
	7709:  true, // the partition function's boundaries were sorted
	7710:  true, // the partition scheme has no next used filegroup
	9117:  true, // STREAMING_STATISTICS ignored
	11414: true, // the table option reaches only the nonclustered indexes
	15577: true, // the linked server refers to this server

	15596: true, // row-level security: a unique index can disclose rows
	15597: true, // … an IDENTITY column
	15598: true, // … an indexed view

	33091: true, // the certificate behind the encryption key has no backup
	33586: true, // an enclave-enabled key without Accelerated Database Recovery
	37449: true, // the certificate chain was not validated
	41349: true, // encryption leaves memory-optimized data unencrypted
	41350: true, // … and so does the new memory-optimized table
}
