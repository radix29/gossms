package tui

import (
	"io"
	"log"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/tuikittest"
	"github.com/radix29/tuikit/widgets"
)

// A text-selection drag belongs to the field that claimed its press until
// the release, wherever the pointer goes — invariant 1 in ARCHITECTURE.md
// § The mouseDragging idiom. widgets.InputField honours this itself, but
// only if its host forwards the off-rect motion; these three dialogs used to
// hit-test every Button1 first, so the selection froze at the box edge.
//
// The tests drive the fields' own coordinates rather than counting layout
// rows, so they don't have to be updated when a row moves.

// quietLog discards log output for the rest of the test — for the async
// fetches these dialogs start on Show, which panic against a bare
// ServerConn and are recovered with a logged stack.
func quietLog(t *testing.T) {
	t.Helper()
	prev := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(prev) })
}

// dragOutOf presses inside f at offset +1 into its box, then drags to
// (dragX, dragY) — which the caller must have chosen outside f — and reports
// what ended up selected. host is the dialog whose HandleMouse is under test.
func dragOutOf(t *testing.T, host interface {
	HandleMouse(*tcell.EventMouse) bool
}, f *widgets.InputField, dragX, dragY int) string {
	t.Helper()
	ix, y := f.InputX(), f.Bounds().Y
	if !host.HandleMouse(tcell.NewEventMouse(ix+1, y, tcell.Button1, tcell.ModNone)) {
		t.Fatal("the press inside the field was refused — test premise is wrong")
	}
	if f.HitTest(dragX, dragY) {
		t.Fatal("the drag point is still inside the field — test premise is wrong")
	}
	if !host.HandleMouse(tcell.NewEventMouse(dragX, dragY, tcell.Button1, tcell.ModNone)) {
		t.Fatal("the dialog refused motion the field owns the gesture for")
	}
	return f.SelectedText()
}

func TestConnectDialogDragOutOfAFieldKeepsExtending(t *testing.T) {
	a := newTestApp()
	a.setScreen(tuikittest.NewScreen(100, 40))
	d := withScreen(NewConnectDialog(a), a.screen)
	d.Show()
	d.layoutFields()
	d.fServer.SetValue("abcdefgh")

	// Two rows below the server field: over the Authentication dropdown and
	// the User Name field, either of which would otherwise take the focus out
	// from under the drag.
	d.Draw(a.screen)
	ix, y := d.fServer.InputX(), d.fServer.Bounds().Y
	if got := dragOutOf(t, d, d.fServer, ix+6, y+2); got != "abcde" {
		t.Errorf("SelectedText() = %q, want %q — the drag stopped at the box edge", got, "abcde")
	}
	if d.focusedWidget() != d.fServer {
		t.Errorf("focus = %T — a widget below stole a gesture fServer owned", d.focusedWidget())
	}

	// The release ends it wherever it lands, including outside the dialog,
	// where ConsumeOutsideClick would otherwise swallow it and strand the
	// latch into the next press.
	d.HandleMouse(tcell.NewEventMouse(0, 0, tcell.ButtonNone, tcell.ModNone))
	if d.tabs.MouseCaptured() {
		t.Fatal("a release outside the dialog left the gesture latched")
	}
	if d.fServer.HandleMouse(tcell.NewEventMouse(ix+6, y+2, tcell.Button1, tcell.ModNone)) {
		t.Error("the field is still latched — its next off-rect press was accepted")
	}
}

// A latch must not survive into the next showing (tuikit invariant 4): a
// dialog dismissed mid-drag would reopen routing every click to that field.
func TestConnectDialogShowClearsTheDragLatch(t *testing.T) {
	a := newTestApp()
	a.setScreen(tuikittest.NewScreen(100, 40))
	d := withScreen(NewConnectDialog(a), a.screen)
	d.Show()
	d.layoutFields()
	d.Draw(a.screen)
	// Arm the latch the way a user does — a press inside the field — rather
	// than by assignment, so the test also pins that a press arms one at all.
	ix, y := d.fServer.InputX(), d.fServer.Bounds().Y
	d.HandleMouse(tcell.NewEventMouse(ix+1, y, tcell.Button1, tcell.ModNone))
	if !d.tabs.MouseCaptured() {
		t.Fatal("the press did not arm a latch — test premise is wrong")
	}

	d.Show()
	if d.tabs.MouseCaptured() {
		t.Error("Show left a drag latch armed from the previous showing")
	}
}

func TestBackupDialogDragOutOfDestKeepsExtending(t *testing.T) {
	a := newTestApp()
	s := tuikittest.NewScreen(100, 40)
	a.setScreen(s)
	d := withScreen(NewBackupDialog(a), a.screen)
	// show builds the widgets, and also kicks off the async database-list
	// fetch. Against a bare ServerConn that goroutine panics on the nil
	// gosmo.Server and reportPanic logs the stack — expected, and muted so
	// it can't be mistaken for this test failing. Dropping the app's screen
	// makes reportPanic's postAndWake a no-op rather than dereferencing the
	// fake's nil embedded tcell.Screen; the dialog kept its own reference
	// for its rect.
	quietLog(t)
	a.setScreen(nil)
	d.show(&db.ServerConn{}, "testdb")
	d.fDest.SetValue("abcdefgh")
	d.Draw(s)

	ix, y := d.fDest.InputX(), d.fDest.Bounds().Y
	if got := dragOutOf(t, d, d.fDest, ix+6, y+2); got != "abcde" {
		t.Errorf("SelectedText() = %q, want %q — the drag stopped at the box edge", got, "abcde")
	}

	d.SetSize(d.Rect().W-10, d.Rect().H)
	d.Draw(s)
	d.HandleMouse(tcell.NewEventMouse(d.fDest.InputX()+7, d.fDest.Bounds().Y, tcell.Button1, 0))
	if got := d.fDest.SelectedText(); got != "abcde" {
		t.Errorf("resize replayed the old destination drag: %q", got)
	}
	d.HandleMouse(tcell.NewEventMouse(0, 0, tcell.ButtonNone, tcell.ModNone))
	if d.fDest.HandleMouse(tcell.NewEventMouse(ix+6, y+2, tcell.Button1, tcell.ModNone)) {
		t.Error("the field is still latched — its next off-rect press was accepted")
	}
}

func TestRestoreDialogDragOutOfTargetKeepsExtending(t *testing.T) {
	a := newTestApp()
	s := tuikittest.NewScreen(100, 40)
	a.setScreen(s)
	d := withScreen(NewRestoreDialog(a), a.screen)
	a.setScreen(nil) // see the backup test above
	d.show(&db.ServerConn{}, "testdb")
	d.fTarget.SetValue("abcdefgh")
	d.Draw(s)

	ix, y := d.fTarget.InputX(), d.fTarget.Bounds().Y
	if got := dragOutOf(t, d, d.fTarget, ix+6, y+2); got != "abcde" {
		t.Errorf("SelectedText() = %q, want %q — the drag stopped at the box edge", got, "abcde")
	}

	d.SetSize(d.Rect().W-10, d.Rect().H)
	d.Draw(s)
	d.HandleMouse(tcell.NewEventMouse(d.fTarget.InputX()+7, d.fTarget.Bounds().Y, tcell.Button1, 0))
	if got := d.fTarget.SelectedText(); got != "abcde" {
		t.Errorf("resize replayed the old target drag: %q", got)
	}
	// The release path this dialog gets wrong most easily: it runs ahead of
	// both ConsumeOutsideClick and the mode switch, either of which returns
	// early and would strand the latch.
	d.HandleMouse(tcell.NewEventMouse(0, 0, tcell.ButtonNone, tcell.ModNone))
	if d.drag.Field() != nil {
		t.Fatal("a release outside the dialog left the gesture latched")
	}
	if d.fTarget.HandleMouse(tcell.NewEventMouse(ix+6, y+2, tcell.Button1, tcell.ModNone)) {
		t.Error("the field is still latched — its next off-rect press was accepted")
	}
}

func TestRestoreFilesDragRetiresOnReturnToForm(t *testing.T) {
	for _, outside := range []bool{false, true} {
		name := "release-on-form"
		if outside {
			name = "release-outside"
		}
		t.Run(name, func(t *testing.T) {
			s := tuikittest.NewScreen(100, 40)
			d := withScreen(NewRestoreDialog(newTestApp()), s)
			d.show(nil, "AppDB")
			d.enterFilesMode()
			d.relocationChoice.Select(gosmo.RelocateToFolders)
			d.syncRelocState()
			d.fDataDir.SetValue("abcdefgh")
			d.Draw(s)
			x, y := d.fDataDir.InputX(), d.fDataDir.Bounds().Y
			d.HandleMouse(tcell.NewEventMouse(x+1, y, tcell.Button1, 0))
			d.HandleMouse(tcell.NewEventMouse(x+4, y, tcell.Button1, 0))
			if d.drag.Field() != d.fDataDir || d.fDataDir.SelectedText() != "abc" {
				t.Fatal("the actual Files field did not capture a selection drag")
			}
			d.HandleKey(key(tcell.KeyEscape))
			d.Draw(s)
			if d.mode != restoreModeForm {
				t.Fatal("Escape did not return from Files to the native form")
			}
			check := d.cbReplace
			cx, cy := check.Bounds().X, check.Bounds().Y
			before := check.Checked()
			d.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.Button1, 0))
			if check.Checked() != before {
				t.Fatal("the retired Files drag toggled a native form checkbox")
			}
			d.enterFilesMode()
			d.Draw(s)
			d.HandleMouse(tcell.NewEventMouse(d.fDataDir.InputX()+7, d.fDataDir.Bounds().Y, tcell.Button1, 0))
			if d.fDataDir.SelectedText() != "abc" {
				t.Fatal("returning to Files revived its retired selection drag")
			}
			d.HandleKey(key(tcell.KeyEscape))
			d.Draw(s)
			rx, ry := cx, cy
			if outside {
				rx, ry = 0, 0
			}
			d.HandleMouse(tcell.NewEventMouse(rx, ry, tcell.ButtonNone, 0))
			if d.drag.Field() != nil {
				t.Fatal("release in form mode stranded the original Files capture")
			}
			d.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.Button1, 0))
			d.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.ButtonNone, 0))
			if check.Checked() == before {
				t.Fatal("the first fresh form click after Files retirement was lost")
			}
			d.enterFilesMode()
			d.Draw(s)
			x, y = d.fDataDir.InputX(), d.fDataDir.Bounds().Y
			d.HandleMouse(tcell.NewEventMouse(x+1, y, tcell.Button1, 0))
			d.HandleMouse(tcell.NewEventMouse(x+6, y, tcell.Button1, 0))
			if d.drag.Field() != d.fDataDir || d.fDataDir.SelectedText() != "abcde" {
				t.Fatal("the first fresh Files drag after reentry was lost")
			}
			d.HandleMouse(tcell.NewEventMouse(0, 0, tcell.ButtonNone, 0))
		})
	}
}

// A text-selection drag that reaches the button row must not fire the button
// under it: the press that started the gesture belongs to the field.
func TestOptionsDialogDragOverTheButtonRowDoesNotPressIt(t *testing.T) {
	d, s := showOptions(t, 100, 40)
	d.SelectPage(optionsPageResults)
	d.fMaxCellLen.Edit("2000")
	d.Draw(s)
	before := d.app.cfg.MaxCellLength

	x, y, ok := s.Find("Max default cell length")
	if !ok {
		t.Fatal("the cell length row is not on screen")
	}
	d.HandleMouse(tcell.NewEventMouse(x+propsheet.LabelWidth+2, y, tcell.Button1, tcell.ModNone))
	if d.ClipboardTargetToken() != any(d.fMaxCellLen) {
		t.Fatal("the press did not focus the field — test premise is wrong")
	}
	r, by := d.Rect(), d.ButtonRowY()
	for mx := r.X; mx < r.X+r.W; mx++ {
		d.HandleMouse(tcell.NewEventMouse(mx, by, tcell.Button1, tcell.ModNone))
		if !d.Visible() {
			t.Fatalf("a button at x=%d fired during a text-selection drag", mx)
		}
	}
	if d.app.cfg.MaxCellLength != before {
		t.Errorf("MaxCellLength = %d, want %d — a button applied mid-drag", d.app.cfg.MaxCellLength, before)
	}
}

// Search Log and Filter Settings delegate field capture to Form.
func TestLogSearchDialogDragOutOfAFieldKeepsExtending(t *testing.T) {
	a := newTestApp()
	a.setScreen(tuikittest.NewScreen(100, 40)) // before the dialog: withScreen hands it on
	d := withScreen(NewLogSearchDialog(a), a.screen)
	d.ShowLogSearch(gosmo.LogSearch{}, func(gosmo.LogSearch) {})
	d.fText1.SetValue("abcdefgh")
	d.Draw(a.screen)

	// Two rows down, over fFrom/fTo, which would take the focus out from
	// under the drag if the motion were hit-tested.
	ix, y := d.fText1.InputX(), d.fText1.Bounds().Y
	if got := dragOutOf(t, d, d.fText1, ix+6, y+2); got != "abcde" {
		t.Errorf("SelectedText() = %q, want %q — the drag stopped at the box edge", got, "abcde")
	}
	if d.FocusedClipboardTarget() != d.fText1 {
		t.Error("a field below stole a gesture fText1 owned")
	}

	d.HandleMouse(tcell.NewEventMouse(0, 0, tcell.ButtonNone, tcell.ModNone))
	if d.fText1.HandleMouse(tcell.NewEventMouse(ix+6, y+2, tcell.Button1, tcell.ModNone)) {
		t.Error("the field is still latched — its next off-rect press was accepted")
	}
}

func TestFilterDialogDragOutOfAValueFieldKeepsExtending(t *testing.T) {
	d := showTestFilterDialogOnScreen(t, 100, 40)
	f := d.rows[0].value
	f.SetValue("abcdefgh")

	// Two rows down, over another row's operator dropdown — a widget that
	// answers a press and would swallow the motion.
	ix, y := f.InputX(), f.Bounds().Y
	if got := dragOutOf(t, d, f, ix+6, y+2); got != "abcde" {
		t.Errorf("SelectedText() = %q, want %q — the drag stopped at the box edge", got, "abcde")
	}
	if filterFocusStop(d) != 1 {
		t.Errorf("focus stop = %d, want 1 (row 0's value field) — a widget below stole the gesture", filterFocusStop(d))
	}

	d.HandleMouse(tcell.NewEventMouse(0, 0, tcell.ButtonNone, tcell.ModNone))
	if f.HandleMouse(tcell.NewEventMouse(ix+6, y+2, tcell.Button1, tcell.ModNone)) {
		t.Error("the field is still latched — its next off-rect press was accepted")
	}
}

// A dialog dismissed mid-drag — Escape with the button still down — never sees
// the release, so both halves of the latch survive: the gesture and the
// field's own mouseDragging. Show clears the gesture; it must clear the
// field's too, because Connect builds its fields once in NewConnectDialog and
// keeps them across showings (Backup, Restore and Filter rebuild theirs, which
// is why the same hole does not open there). While it did not, the first press
// in fServer after the reopen took InputField.HandleMouse's continued-drag
// branch, which arms no anchor, and the drag that followed selected from
// wherever the old cursor sat.
func TestConnectDialogShowClearsTheFieldLatchTooNotJustTheGesture(t *testing.T) {
	a := newTestApp()
	a.setScreen(tuikittest.NewScreen(100, 40))
	d := withScreen(NewConnectDialog(a), a.screen)
	d.Show()
	d.layoutFields()
	d.Draw(a.screen)
	d.fServer.SetValue("abcdefgh")

	ix, y := d.fServer.InputX(), d.fServer.Bounds().Y
	// Pressed and never released: the dialog goes away with the button down.
	d.HandleMouse(tcell.NewEventMouse(ix+1, y, tcell.Button1, tcell.ModNone))
	if !d.tabs.MouseCaptured() {
		t.Fatal("the press did not arm a latch — test premise is wrong")
	}
	d.Hide()

	d.Show()
	d.layoutFields()
	if d.tabs.MouseCaptured() {
		t.Fatal("Show left the gesture armed from the previous showing")
	}
	if d.fServer.HandleMouse(tcell.NewEventMouse(ix+6, y+2, tcell.Button1, tcell.ModNone)) {
		t.Error("the field is still latched after the reopen — its next off-rect press " +
			"was accepted as a continued drag")
	}
}

// An open drop-down list sees every event ahead of ConsumeOutsideClick, so a
// pick in it was a press the dialog never saw. The pick closes the list, and
// its resends then reach the button row looking like a first press: pick an
// operator, drag onto Cancel, and the dialog closed. TrackPress at the top of
// HandleMouse sees the pick. Backup, Restore and Options route an open list
// the same way.
func TestFilterDialogDragFromADropDownPickDoesNotPressAButton(t *testing.T) {
	d := showTestFilterDialogOnScreen(t, 100, 40)
	op := d.rows[0].op
	opY := d.rows[0].value.Bounds().Y // DropDown has no RectY; the row's widgets share one
	ev := func(x, y int, b tcell.ButtonMask) { d.HandleMouse(tcell.NewEventMouse(x, y, b, tcell.ModNone)) }

	ev(op.Bounds().X+1, opY, tcell.Button1) // open the list
	ev(op.Bounds().X+1, opY, tcell.ButtonNone)
	if !op.OverlayActive() {
		t.Fatal("the press on the operator did not open its list — test premise is wrong")
	}
	ev(op.Bounds().X+1, opY+2, tcell.Button1) // pick the second operator
	if op.OverlayActive() || op.Selected() != 1 {
		t.Fatalf("the pick did not land (open=%v, selected=%d) — test premise is wrong", op.OverlayActive(), op.Selected())
	}
	cancelX, by := d.Rect().Right()-4, d.ButtonRowY()
	ev(cancelX, by, tcell.Button1) // still held, dragged onto Cancel
	if !d.Visible() {
		t.Fatal("a drag from a drop-down pick pressed Cancel when it reached the button row")
	}
	ev(cancelX, by, tcell.ButtonNone)
	ev(cancelX, by, tcell.Button1)
	if d.Visible() {
		t.Error("a fresh click on Cancel did not close the dialog — the test's button position is wrong")
	}
}
