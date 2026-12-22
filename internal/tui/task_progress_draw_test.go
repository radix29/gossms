package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"

	"github.com/radix29/tuikit/tuikittest"
	"github.com/radix29/tuikit/widgets"
)

// progressScreenRows reads only the progress body, not the modal border.
func progressScreenRows(s *tuikittest.Screen, x, from, to, width int) []string {
	var out []string
	for y := from; y < to; y++ {
		out = append(out, strings.TrimRight(s.Text(x, y, width), " "))
	}
	return out
}

// doneTask is a finished task with a fixed 1h 2m 3s run, so the elapsed row
// is deterministic.
func doneTask(err error) *Task {
	start := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	return &Task{Progress: 40, Done: true, Err: err, Started: start,
		Finished: start.Add(time.Hour + 2*time.Minute + 3*time.Second)}
}

// progressBar is widgets.DrawProgressBar's text at width w and pct.
func progressBar(w, pct int) string {
	s := tuikittest.NewScreen(w+10, 1)
	widgets.DrawProgressBar(s, 0, 0, w, pct, tcell.StyleDefault)
	return progressScreenRows(s, 0, 0, 1, w)[0]
}

// The Backup and Restore progress views share dialogs.DrawTaskProgress; each
// keeps its own header rows and wording (taskProgressMessage), and the bar,
// times and message land on the rows they always did — Backup's one
// "Progress:" label row lower.
func TestBackupProgressView(t *testing.T) {
	s := tuikittest.NewScreen(100, 40)
	d := withScreen(NewBackupDialog(nil), s)
	d.FormDialog.Show()

	for _, tc := range []struct {
		err  error
		pct  int
		last string
	}{
		{nil, 100, "Backup completed successfully."},
		{errors.New("Operating system error 5(Access is denied.)"), 40, "Failed: Operating system error 5(Access is denied.)"},
	} {
		d.showProgress(doneTask(tc.err), "Sales", "Full", `C:\bak\Sales.bak`)
		d.Draw(s)
		inner := d.InnerRect()
		got := progressScreenRows(s, inner.X+1, inner.Y+1, inner.Y+13, inner.W-2)
		want := []string{
			"Database : Sales",
			"Type     : Full",
			`Target   : C:\bak\Sales.bak`,
			"",
			"Progress:",
			"",
			progressBar(inner.W-2, tc.pct),
			"",
			"Elapsed  : 01:02:03",
			"Remaining: --:--:--",
			"",
			tc.last,
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("backup progress view:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		if s.RowOf("[ Close ]") < 0 || s.RowOf("[ Start Backup ]") >= 0 {
			t.Fatal("backup progress did not replace the form's actual footer")
		}
	}
}

func TestRestoreProgressView(t *testing.T) {
	s := tuikittest.NewScreen(100, 40)
	d := withScreen(NewRestoreDialog(nil), s)
	d.FormDialog.Show()

	for _, tc := range []struct {
		err  error
		pct  int
		last string
	}{
		{nil, 100, "Restore completed successfully."},
		{errors.New("RESTORE DATABASE is terminating abnormally."), 40, "Failed: RESTORE DATABASE is terminating abnormally."},
	} {
		d.showProgress(doneTask(tc.err), "Sales_copy", `C:\bak\Sales.bak`)
		d.Draw(s)
		inner := d.InnerRect()
		got := progressScreenRows(s, inner.X+1, inner.Y+1, inner.Y+10, inner.W-2)
		want := []string{
			"Database : Sales_copy",
			`Source   : C:\bak\Sales.bak`,
			"",
			progressBar(inner.W-2, tc.pct),
			"",
			"Elapsed  : 01:02:03",
			"Remaining: --:--:--",
			"",
			tc.last,
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("restore progress view:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		if s.RowOf("[ Close ]") < 0 || s.RowOf("[ Start Restore ]") >= 0 {
			t.Fatal("restore progress did not replace the form's actual footer")
		}
	}
}
