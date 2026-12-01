package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
)

// Cancel while an Apply is in flight stops the run and leaves the dialog open
// to say so: the page whose write was running sees its context cancelled, the
// pages after it never run, and the message counts the pages that had already
// been saved. Once the run has reported back, Cancel closes the dialog again.
func TestPropDialogCancelStopsTheApplyInFlight(t *testing.T) {
	a := &App{}
	pages := []propPage{{title: "General"}, {title: "Options"}, {title: "Files"}}
	started := make(chan struct{}, 1)
	var ranFiles bool
	applies := map[int]propApply{
		0: func(context.Context) error { return nil },
		1: func(ctx context.Context) error {
			started <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		},
		2: func(context.Context) error { ranFiles = true; return nil },
	}
	d := newSheetDialog(t, pages, applies, nil)
	d.app = a
	d.ctx = context.Background()
	closes := 0
	d.OnClose = func() { closes++ }
	d.OnCancelApply = d.run.cancel

	d.runApply(true)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("the Options page's apply never started")
	}
	escape := func() { d.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone)) }
	escape()
	drainUntil(t, a, func() bool { return !d.Applying() }, "the cancelled run to report back")

	if ranFiles {
		t.Error("the page after the cancelled one still ran")
	}
	if !d.Visible() || closes != 0 {
		t.Fatalf("visible=%v closes=%d after the cancel, want the dialog left open", d.Visible(), closes)
	}
	if msg := d.Message(); !strings.Contains(msg, "cancelled after 1 of 3 pages") {
		t.Errorf("message = %q, want it to count the one page saved", msg)
	}

	escape()
	if d.Visible() || closes != 1 {
		t.Errorf("visible=%v closes=%d after Escape on an idle dialog, want it closed", d.Visible(), closes)
	}
}

func TestPropDialogUnobservedCancellationRefreshesOnlyRealWrites(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cancelled bool
		scripted  bool
		refresh   bool
	}{
		{"cancelled real write", true, false, true},
		{"cancelled script", true, true, false},
		{"uncommitted failure", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.detailBrowser = NewDetailBrowser("Details")
			node := &explorerNode{label: "edited object"}
			a.detailBrowser.cache[node] = &detailResult{}
			d := newSheetDialog(t, []propPage{{title: "General"}}, nil, nil)
			d.app, d.detailNode = a, node
			d.run.cancelled = tc.cancelled
			saved := false
			d.onSaved = func() { saved = true }
			ctx := context.Background()
			if tc.scripted {
				ctx, _ = gosmo.WithScript(ctx)
			}
			d.applyFailed(ctx, context.Canceled, applyProgress{stopped: 0, scripted: tc.scripted}, []int{0})
			if saved != tc.refresh {
				t.Errorf("saved hook ran=%v, want %v", saved, tc.refresh)
			}
			if _, cached := a.detailBrowser.cache[node]; cached == tc.refresh {
				t.Errorf("edited Details cached=%v, want %v", cached, !tc.refresh)
			}
			if len(d.DirtyPages()) != 1 {
				t.Error("unobserved write failure discarded the user's pending edits")
			}
		})
	}
}

// A step that ignores its context still cannot carry the pipeline past a
// cancel: runApplySteps checks between steps.
func TestRunApplyStepsStopsBetweenStepsAfterACancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var ran []int
	fns := []propApply{
		func(context.Context) error { ran = append(ran, 0); cancel(); return nil },
		nil,
		func(context.Context) error { ran = append(ran, 2); return nil },
	}
	progress, err := runApplySteps(ctx, fns)
	if err == nil || progress.completed != 1 || progress.stopped != 2 || len(ran) != 1 {
		t.Errorf("completed=%d stopped=%d err=%v ran=%v, want 1, 2, context.Canceled, [0]",
			progress.completed, progress.stopped, err, ran)
	}
}
