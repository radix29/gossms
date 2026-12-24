package tui

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/tuikittest"
)

// uiTimeout is how long a test waits for a goroutine's result before calling it
// lost. Only a failing test waits it out, so it is long: at 2 s the large-set text
// rendering failed on a loaded machine under -race, where it takes 3 s or more.
const uiTimeout = 30 * time.Second

// drainUntil runs the app's queued UI callbacks until cond holds, or fails.
// A page action reports back through postAndWake, and with no screen the
// wake half is a no-op — so a test plays the event loop's part itself.
func drainUntil(t *testing.T, a *App, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(uiTimeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		a.drainPending()
		time.Sleep(time.Millisecond)
	}
}

// A page action's button must ignore a second click while its round trip is
// still out: two goroutines both write the captured result variable and both
// fill the grid, so the picture that survives is whichever finished last —
// which can be the older request. The latch must also clear afterwards, or
// the button is dead for the rest of the dialog's life.
func TestPageActionLatchBlocksSecondClickAndClears(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &App{}
		d := &PropDialog{app: a, ctx: context.Background()}

		var busy bool
		started := make(chan struct{}, 4)
		release := make(chan struct{})
		dones := 0

		click := func() {
			d.runPageActionOnce(&busy, func(context.Context) error {
				started <- struct{}{}
				<-release
				return nil
			}, func(error) { dones++ })
		}

		click()
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("the first click never ran its action")
		}

		click()
		// The second click must not have launched anything. Wait returns once
		// every goroutine in the bubble is blocked: the first action on release,
		// and a second one, if it exists, there too with its send already made.
		synctest.Wait()
		select {
		case <-started:
			t.Fatal("a second click ran while the first was still in flight")
		default:
		}

		close(release)
		drainUntil(t, a, func() bool { return dones == 1 }, "the first action to report back")
		if busy {
			t.Fatal("the latch survived the action, so the button is now dead")
		}

		// A fresh gesture after the first completed must run.
		release = make(chan struct{})
		close(release)
		click()
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("a click after the first action completed did nothing")
		}
		drainUntil(t, a, func() bool { return dones == 2 }, "the second action to report back")
	})
}

// The latch has to clear on the failure path too — an action that errors
// leaves the page showing the error, and the user's next move is to press
// the button again.
func TestPageActionLatchClearsAfterAnError(t *testing.T) {
	a := &App{}
	d := &PropDialog{app: a, ctx: context.Background()}

	var busy bool
	var gotErr error
	d.runPageActionOnce(&busy, func(context.Context) error {
		return context.Canceled
	}, func(err error) { gotErr = err })

	drainUntil(t, a, func() bool { return gotErr != nil }, "the failing action to report back")
	if busy {
		t.Fatal("the latch survived a failed action")
	}
}

// The latch's release lives in onDone, which a panicking action never
// reaches. Without a repair step the button refuses every later click for the
// rest of the dialog's life — Check Syntax, Estimate Rows, Rebuild and the
// rest all go dead with no explanation.
func TestPageActionLatchClearsWhenTheActionPanics(t *testing.T) {
	a := newTestApp()
	d := &PropDialog{app: a, ctx: context.Background()}

	var busy bool
	doneRan := false
	d.runPageActionOnce(&busy, func(context.Context) error { panic("boom") },
		func(error) { doneRan = true })

	drainUntil(t, a, func() bool { return !busy }, "the in-flight latch to clear")
	if doneRan {
		t.Error("onDone ran for an action that panicked")
	}

	// The latch clearing is only worth anything if the button works again.
	ran := make(chan struct{})
	d.runPageActionOnce(&busy, func(context.Context) error { close(ran); return nil }, func(error) {})
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("the next click was refused — the latch never really cleared")
	}
}

// A single-flight action whose showing ended before it returned releases its
// latch but does not run onDone: the rows it would fill belong to the closed
// showing. Properties used to run onDone regardless while the create dialogs
// dropped it; both go through goPageActionOnce now.
func TestPageActionOnceDropsAResultForAClosedShowing(t *testing.T) {
	for _, name := range []string{"PropDialog", "newObjectDialog"} {
		t.Run(name, func(t *testing.T) {
			a := &App{}
			first := context.Background()
			pd := &PropDialog{app: a, ctx: first}
			nd := &newObjectDialog[testPrefetch]{}
			nd.app, nd.ctx = a, first
			run := pd.runPageActionOnce
			reshow := func() { pd.ctx = t.Context() }
			if name == "newObjectDialog" {
				run = nd.runPageActionOnce
				reshow = func() { nd.ctx = t.Context() }
			}

			var busy bool
			release := make(chan struct{})
			doneRan := false
			run(&busy, func(context.Context) error { <-release; return nil }, func(error) { doneRan = true })
			reshow()
			close(release)
			drainUntil(t, a, func() bool { return !busy }, "the latch to clear")
			if doneRan {
				t.Error("onDone ran for a showing that had ended")
			}
		})
	}
}

func TestImmediateWriteRefreshSkipsScriptsAndOrdinaryFailures(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cancelled bool
		scripted  bool
		refresh   bool
	}{
		{"failed", false, false, false},
		{"cancelled", true, false, true},
		{"scripted", false, true, false},
		{"cancelled script", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.detailBrowser = NewDetailBrowser("Details")
			sc := &db.ServerConn{}
			node := &explorerNode{data: nodeData{Type: NodeStatistics, DBName: "appdb", Schema: "dbo", Name: "T", conn: sc}}
			a.detailBrowser.cache[node] = &detailResult{}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.scripted {
				ctx, _ = gosmo.WithScript(ctx)
			}
			d := &PropDialog{app: a, ctx: ctx}
			status := propsheet.Static("Last action", "")
			button := d.asyncStatusButton("Update", status, "Updating...", func(ctx context.Context) (string, error) {
				if tc.cancelled {
					cancel()
					return "", ctx.Err()
				}
				if tc.scripted {
					return "scripted", nil
				}
				return "", errors.New("write refused")
			}, func() {
				a.staleMaintenanceDetails(sc, nodeData{DBName: "appdb", Schema: "dbo", TableName: "T", Name: "ST"}, false)
			})
			button.OnClick()
			waitAndDrain(t, a)
			if _, cached := a.detailBrowser.cache[node]; cached == tc.refresh {
				t.Errorf("Statistics cached=%v, want %v", cached, !tc.refresh)
			}
		})
	}
}

func TestAsyncStatusButtonPresentationAndRetry(t *testing.T) {
	for _, actionErr := range []error{nil, errors.New("write refused")} {
		name := "success"
		if actionErr != nil {
			name = "error"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := &App{}
				d := &PropDialog{app: a, ctx: t.Context()}
				status := propsheet.Static("Last action", "Ready")
				started := make(chan struct{}, 2)
				release := make(chan struct{})
				button := d.asyncStatusButton("Update", status, "Updating...", func(context.Context) (string, error) {
					started <- struct{}{}
					<-release
					return "Updated", actionErr
				})
				button.OnClick()
				<-started
				if status.Value() != "Updating..." {
					t.Fatalf("initial status=%q", status.Value())
				}
				status.SetValue("Progress")
				button.OnClick()
				synctest.Wait()
				select {
				case <-started:
					t.Fatal("busy button launched a second operation")
				default:
				}
				if status.Value() != "Progress" {
					t.Fatalf("duplicate press reset status to %q", status.Value())
				}
				close(release)
				synctest.Wait()
				a.drainPending()
				want := "Updated"
				if actionErr != nil {
					want = "Error: write refused"
				}
				if status.Value() != want {
					t.Fatalf("completion=%q, want %q", status.Value(), want)
				}
				button.OnClick()
				<-started
				synctest.Wait()
				a.drainPending()
				if status.Value() != want {
					t.Fatalf("retry completion=%q, want %q", status.Value(), want)
				}
			})
		})
	}
}

func TestAsyncStatusButtonRetiresFeedbackButKeepsWriteInvalidation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cancelled bool
		scripted  bool
		err       error
		writes    int
	}{
		{name: "success", writes: 1},
		{name: "failure", err: errors.New("refused")},
		{name: "uncertain cancellation", cancelled: true, err: context.Canceled, writes: 1},
		{name: "script", scripted: true},
		{name: "cancelled script", cancelled: true, scripted: true, err: context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := &App{}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc.scripted {
					ctx, _ = gosmo.WithScript(ctx)
				}
				d := &PropDialog{app: a, ctx: ctx}
				status := propsheet.Static("Last action", "Ready")
				release := make(chan struct{})
				writes := 0
				button := d.asyncStatusButton("Update", status, "Updating...", func(context.Context) (string, error) {
					<-release
					return "Updated", tc.err
				}, func() { writes++ })
				button.OnClick()
				d.ctx = context.Background()
				if tc.cancelled {
					cancel()
				}
				close(release)
				synctest.Wait()
				a.drainPending()
				if writes != tc.writes || status.Value() != "Updating..." {
					t.Fatalf("retired showing: invalidations=%d status=%q, want %d and untouched busy text",
						writes, status.Value(), tc.writes)
				}
			})
		})
	}
}

func TestAsyncStatusButtonCanRetryAfterPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestApp()
		d := &PropDialog{app: a, ctx: t.Context()}
		status := propsheet.Static("Last action", "Ready")
		attempts := 0
		button := d.asyncStatusButton("Update", status, "Updating...", func(context.Context) (string, error) {
			attempts++
			if attempts == 1 {
				panic("first attempt")
			}
			return "Recovered", nil
		})
		button.OnClick()
		synctest.Wait()
		a.drainPending()
		if status.Value() != "Updating..." {
			t.Fatalf("panic changed existing busy-text policy: %q", status.Value())
		}
		button.OnClick()
		synctest.Wait()
		a.drainPending()
		if status.Value() != "Recovered" {
			t.Fatalf("retry after panic left status=%q", status.Value())
		}
	})
}

// TestPropertiesOnAClosedConnectionNeverBuildsItsPages covers the guard that
// used to be copied into all twenty-three Properties entry points and now
// lives in PropDialog.show.
//
// Two halves, and the second is the reason `pages` is a builder: without the
// guard the dialog opens and every page reports its own connection error,
// which is what the copies existed to prevent; without the builder the page
// set is constructed at the call site, so the guard moving inwards would let
// it run against a closed connection.
func TestPropertiesOnAClosedConnectionNeverBuildsItsPages(t *testing.T) {
	a := newTestApp()
	installDialog(a, NewPropDialog(a))
	sc := addTestConn(a, "server-one")
	sc.Close()

	built := 0
	a.propDialog().show(sc, "master", "Database Properties", "Database: master", "Server: server-one",
		func() []propPage { built++; return []propPage{{title: "General"}} })

	if built != 0 {
		t.Errorf("the page builder ran %d times against a closed connection, want 0", built)
	}
	if a.propDialog().Visible() {
		t.Error("the dialog opened on a closed connection — every page would load into an error")
	}
	if a.statusText != notConnectedMessage {
		t.Errorf("status = %q, want %q", a.statusText, notConnectedMessage)
	}
}

// TestPropertiesOnAnOpenConnectionBuildsItsPages is the other half: the guard
// must not be so eager that it swallows the normal case. Without it the test
// above passes for a dialog that never opens at all.
func TestPropertiesOnAnOpenConnectionBuildsItsPages(t *testing.T) {
	a := newTestApp()
	installDialog(a, NewPropDialog(a))
	sc := addTestConn(a, "server-one")

	built := 0
	a.propDialog().show(sc, "master", "Database Properties", "Database: master", "Server: server-one",
		func() []propPage { built++; return []propPage{{title: "General"}, {title: "Files"}} })

	if built != 1 {
		t.Errorf("the page builder ran %d times, want exactly 1", built)
	}
	if !a.propDialog().Visible() {
		t.Error("the dialog did not open on a live connection")
	}
	if got := len(a.propDialog().pages); got != 2 {
		t.Errorf("the dialog holds %d pages, want the 2 the builder returned", got)
	}
}

// A page load's latch is PropertySheet.startLoad's PageLoading, and only the
// callback onLoadPage posts clears it. A panic in the loader unwinds past that
// callback, and SelectPage will not restart a page whose state is not
// PageNotLoaded — so without a repair step the page reads "Loading..." for the
// rest of the showing and F5 is the only way out of it.
func TestPropertiesPageLoadRecoversWhenTheLoaderPanics(t *testing.T) {
	a := newTestApp()
	installDialog(a, NewPropDialog(a))
	sc := addTestConn(a, "server-one")

	d := a.propDialog()
	d.show(sc, "master", "Database Properties", "Database: master", "Server: server-one",
		func() []propPage {
			return []propPage{{
				title: "General",
				load: func(context.Context) (*propsheet.Form, propApply, error) {
					panic("boom")
				},
			}}
		})

	drainUntil(t, a, func() bool { return d.PageState(0) != propsheet.PageLoading },
		"the panicking page to leave PageLoading")

	if got := d.PageState(0); got != propsheet.PageError {
		t.Fatalf("page state = %v, want PageError — a panicking load must report, not sit at Loading", got)
	}
}

// The repair is only worth anything if the page can be loaded again afterwards.
// PropertySheet.Refresh is F5's handler, and it is what a user reaches for when
// a page says it failed.
func TestPropertiesPageReloadsAfterALoaderPanic(t *testing.T) {
	a := newTestApp()
	installDialog(a, NewPropDialog(a))
	sc := addTestConn(a, "server-one")

	loads := 0
	d := a.propDialog()
	d.show(sc, "master", "Database Properties", "Database: master", "Server: server-one",
		func() []propPage {
			return []propPage{{
				title: "General",
				load: func(context.Context) (*propsheet.Form, propApply, error) {
					loads++
					if loads == 1 {
						panic("boom")
					}
					return propsheet.NewForm(), nil, nil
				},
			}}
		})

	drainUntil(t, a, func() bool { return d.PageState(0) == propsheet.PageError },
		"the panicking page to report")

	d.Refresh(0)
	drainUntil(t, a, func() bool { return d.PageState(0) == propsheet.PageReady },
		"the retried page to load")

	if loads != 2 {
		t.Errorf("the loader ran %d times, want 2 — the retry never reached it", loads)
	}
}

// applyDialog builds a one-page dirty dialog whose apply fails with err, and
// counts the reloads that follow. newSheetDialog's own OnLoadPage installs the
// dirty form; this only wraps it.
func applyDialog(t *testing.T, err error) (*PropDialog, *int) {
	t.Helper()
	pages := []propPage{{title: "General"}}
	applies := map[int]propApply{0: func(context.Context) error { return err }}
	d := newSheetDialog(t, pages, applies, nil)
	loads := 0
	base := d.OnLoadPage
	d.OnLoadPage = func(page, seq int) {
		loads++
		base(page, seq)
	}
	d.app = &App{}
	d.ctx = context.Background()
	return d, &loads
}

// A failed apply keeps every page as it was, so the user can correct the edit
// and try again — the write never landed.
func TestApplyKeepsThePagesAfterAnOrdinaryFailure(t *testing.T) {
	d, loads := applyDialog(t, errors.New("permission denied"))

	d.runApply(false)
	// A reload that should not happen needs time to fail in, not a single
	// drain: the apply reports back from its own goroutine.
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		d.app.drainPending()
		time.Sleep(time.Millisecond)
	}
	if *loads != 0 {
		t.Errorf("an ordinary failure reloaded the sheet %d times, discarding the edits", *loads)
	}
}

// A failure that changed the server anyway must reload: the page is otherwise
// left showing pre-apply values the server no longer has — Audit Properties'
// State row still reading Enabled for an audit its own apply switched off.
func TestApplyReloadsThePagesAfterACommittedFailure(t *testing.T) {
	d, loads := applyDialog(t, applyCommitted(errors.New("auditing is now stopped")))

	d.runApply(false)
	drainUntil(t, d.app, func() bool { return *loads > 0 }, "the sheet to reload")
}

// A rename shows in the header once Apply lands, not only in the tree and the
// pages: the header is set once per showing, and used to keep the old name
// until the dialog was reopened. Script Changes renames nothing, so there the
// header keeps the name the server still has.
func TestApplyRenameUpdatesTheHeader(t *testing.T) {
	a := newTestApp()
	installDialog(a, NewPropDialog(a))
	d := a.propDialog()
	sc := addTestConn(a, "server-one")

	name := "old_login"
	general := func(context.Context) (*propsheet.Form, propApply, error) {
		f, _ := dirtyForm(t, "new_login")
		return f, func(ctx context.Context) error {
			commitRename(ctx, &name, "new_login")
			return nil
		}, nil
	}
	d.show(sc, "", "Login Properties", "Login: "+name, "Server: server-one",
		func() []propPage { return []propPage{{title: "General", load: general, renames: &name}} })
	drainUntil(t, a, func() bool { return d.PageState(0) == propsheet.PageReady }, "the General page to load")

	d.runScript()
	drainUntil(t, a, func() bool { return d.Message() != "" && !d.Applying() }, "the script run to finish")
	if left, _ := d.Header(); left != "Login: old_login" {
		t.Errorf("after Script Changes the header reads %q, want the unrenamed %q", left, "Login: old_login")
	}

	d.runApply(false)
	drainUntil(t, a, func() bool { left, _ := d.Header(); return left == "Login: new_login" },
		"the header to name the renamed login")
	if _, right := d.Header(); right != "Server: server-one" {
		t.Errorf("the header's right end became %q", right)
	}
}

// A page whose pending edit is still in its editor fields — a grid-plus-detail
// page whose user never moved off the row — has it copied across by the form's
// commit hook, which the dialog runs on the UI goroutine before it asks which
// pages are dirty. The apply then runs with the edit; it no longer commits for
// itself, on the pipeline goroutine, while the UI goroutine draws the same
// widgets.
func TestPropDialogCommitsPagesBeforeApplyAndScript(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(d *PropDialog)
	}{
		{"Apply", func(d *PropDialog) { d.runApply(false) }},
		{"Script Changes", func(d *PropDialog) { d.runScript() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sheet := withScreen(propsheet.NewPropertySheet("Test Properties"), tuikittest.NewScreen(120, 40))
			d := &PropDialog{PropertySheet: sheet, app: newTestApp(), ctx: context.Background(), applyFn: map[int]propApply{}}
			d.SetPages([]string{"Files"})
			row := propsheet.Text("Name", "", 40)
			var sent string
			d.OnLoadPage = func(page, seq int) {
				f := propsheet.NewForm(row)
				f.SetCommit(func() { row.Edit("from the editor") })
				d.SetPageForm(page, seq, f)
				d.applyFn[page] = func(context.Context) error {
					sent = row.Value()
					return nil
				}
			}
			d.Show()
			d.SelectPage(0)
			if d.Dirty() {
				t.Fatal("setup: the page is dirty before the commit")
			}

			runAndWait(t, d, func() { tc.run(d) })

			if sent != "from the editor" {
				t.Errorf("the apply sent %q, want the editor's value — the commit hook did not run first", sent)
			}
		})
	}
}

// What an apply notes (a shrink that stopped above its target) reaches the
// status bar after "Properties saved" — the only place left once OK closes the
// dialog — and, on Apply, the dialog's own message after the reload.
func TestPropDialogReportsApplyNotes(t *testing.T) {
	const note = "f stopped shrinking at 2816 KB, not 0 MB: its data needs that much."
	for _, tc := range []struct {
		name        string
		run         func(d *PropDialog)
		wantStatus  string
		wantMessage string
	}{
		{"Apply", func(d *PropDialog) { d.runApply(false) }, "Properties saved. " + note, note},
		{"OK", func(d *PropDialog) { d.runApply(true) }, "Properties saved. " + note, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sheet := withScreen(propsheet.NewPropertySheet("Test Properties"), tuikittest.NewScreen(120, 40))
			d := &PropDialog{PropertySheet: sheet, app: newTestApp(), ctx: context.Background(), applyFn: map[int]propApply{}}
			d.SetPages([]string{"Files"})
			d.OnLoadPage = func(page, seq int) {
				row := propsheet.Text("Name", "", 40)
				f := propsheet.NewForm(row)
				f.SetCommit(func() { row.Edit("edited") })
				d.SetPageForm(page, seq, f)
				d.applyFn[page] = func(ctx context.Context) error {
					noteApply(ctx, note)
					return nil
				}
			}
			d.Show()
			d.SelectPage(0)

			runAndWait(t, d, func() { tc.run(d) })

			if got := d.app.statusText; got != tc.wantStatus {
				t.Errorf("status = %q, want %q", got, tc.wantStatus)
			}
			if tc.wantMessage != "" {
				if got := d.Message(); got != tc.wantMessage {
					t.Errorf("dialog message = %q, want %q", got, tc.wantMessage)
				}
			}
		})
	}
}

// newObjectDialog commits every page's form before preflight, so the request
// preflight builds on the UI goroutine sees what the editors hold.
func TestNewObjectDialogCommitsBeforePreflight(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	row := propsheet.Text("Path", "", 40)
	var built string
	d := &newObjectDialog[testPrefetch]{}
	d.init(a, newObjectConfig[testPrefetch]{
		title: "New Thing",
		noun:  "Thing",
		pages: []string{"General", "Files"},
		fetch: func(context.Context, *db.ServerConn) (*testPrefetch, error) { return &testPrefetch{}, nil },
		build: func(*testPrefetch) {
			files := propsheet.NewForm(row)
			files.SetCommit(func() { row.Edit(`D:\moved.ndf`) })
			d.forms = []*propsheet.Form{propsheet.NewForm(), files}
			d.applyFns = []propApply{func(context.Context) error { return nil }, nil}
			d.objectName = func() string { return "thing" }
			d.preflight = func() error {
				built = row.Value()
				return nil
			}
		},
		refresh: func(*db.ServerConn) {},
	})
	d.show(sc)
	waitAndDrain(t, a)
	if d.prefetch == nil {
		t.Fatal("setup: the prefetch never landed")
	}

	d.runApply(false)
	drainUntil(t, a, func() bool { return !d.Applying() }, "the pipeline to finish")

	if built != `D:\moved.ndf` {
		t.Errorf("preflight saw %q, want the editor's value — the Files page was never opened, but its form still commits", built)
	}
}

// A New dialog's step that notes something (noteApply) reaches the status bar
// after the "created" line. The create pipeline once attached no collector, so
// the note vanished.
func TestNewObjectDialogReportsApplyNotes(t *testing.T) {
	const note = "the file was created smaller than asked."
	a := newTestApp()
	sc, _ := newGConn(t)
	d := &newObjectDialog[testPrefetch]{}
	d.init(a, newObjectConfig[testPrefetch]{
		title: "New Thing",
		noun:  "Thing",
		pages: []string{"General"},
		fetch: func(context.Context, *db.ServerConn) (*testPrefetch, error) { return &testPrefetch{}, nil },
		build: func(*testPrefetch) {
			d.forms = []*propsheet.Form{propsheet.NewForm()}
			d.applyFns = []propApply{func(ctx context.Context) error {
				noteApply(ctx, note)
				return nil
			}}
			d.objectName = func() string { return "thing" }
			d.preflight = func() error { return nil }
		},
		refresh: func(*db.ServerConn) {},
	})
	d.show(sc)
	waitAndDrain(t, a)
	if d.prefetch == nil {
		t.Fatal("setup: the prefetch never landed")
	}

	d.runApply(false)
	drainUntil(t, a, func() bool { return !d.Applying() }, "the pipeline to finish")

	if want := `Thing "thing" created. ` + note; a.statusText != want {
		t.Errorf("status = %q, want %q", a.statusText, want)
	}
}
