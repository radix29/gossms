package tui

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/tuikittest"
)

// commitRename is the whole of the Script Changes fix: under
// gosmo.WithScript a rename is recorded rather than run, so the boxed name
// every other page resolves by must keep pointing at what the server still
// has.
func TestCommitRenameHeldBackWhileScripting(t *testing.T) {
	name := "old"
	commitRename(context.Background(), &name, "new")
	if name != "new" {
		t.Errorf("a real rename left the boxed name %q, want %q", name, "new")
	}

	scripted := "old"
	ctx, _ := gosmo.WithScript(context.Background())
	commitRename(ctx, &scripted, "new")
	if scripted != "old" {
		t.Errorf("a scripted rename advanced the boxed name to %q — the server still has %q, so every sibling page's lookup would miss", scripted, "old")
	}
}

// dirtyForm returns a one-row Form holding edited, reported as an edit
// away from an empty baseline so the form is Dirty. The value is pasted
// rather than SetValue'd — SetValue resets the dirty baseline along with
// the text, being the post-load/post-Apply setter — and pasted rather than
// typed, since InputField ignores keys until it is focused, and focus is
// only applied at Draw time.
func dirtyForm(t *testing.T, edited string) (*propsheet.Form, *propsheet.TextRow) {
	t.Helper()
	row := propsheet.Text("Name", "", 40)
	row.Paste(edited)
	f := propsheet.NewForm(row)
	if row.Value() != edited {
		t.Fatalf("setup: row holds %q, want %q", row.Value(), edited)
	}
	if !f.Dirty() {
		t.Fatal("setup: form did not become dirty after its row was edited")
	}
	return f, row
}

// newSheetDialog builds a PropDialog whose every page is loaded and dirty,
// without touching a server: forms are installed from OnLoadPage exactly
// as PropDialog.onLoadPage does, minus its goroutine. rowFor, if non-nil,
// receives each page's edited row.
func newSheetDialog(t *testing.T, pages []propPage, applies map[int]propApply, rowFor func(int, *propsheet.TextRow)) *PropDialog {
	t.Helper()
	sheet := withScreen(propsheet.NewPropertySheet("Test Properties"), tuikittest.NewScreen(120, 40))
	d := &PropDialog{PropertySheet: sheet, pages: pages, applyFn: applies}

	titles := make([]string, len(pages))
	for i, p := range pages {
		titles[i] = p.title
	}
	d.SetPages(titles)
	d.OnLoadPage = func(page, seq int) {
		f, row := dirtyForm(t, "edited-"+titles[page])
		d.SetPageForm(page, seq, f)
		if rowFor != nil {
			rowFor(page, row)
		}
	}
	d.Show()
	for i := range pages {
		d.SelectPage(i)
	}
	if got := len(d.DirtyPages()); got != len(pages) {
		t.Fatalf("setup: %d dirty pages, want %d", got, len(pages))
	}
	return d
}

func TestDiscardedRefreshPageIsExcludedFromApply(t *testing.T) {
	for _, state := range []string{"loading", "error"} {
		t.Run(state, func(t *testing.T) {
			var applied []int
			d := newSheetDialog(t, []propPage{{title: "General"}, {title: "Other"}},
				map[int]propApply{
					0: func(context.Context) error { applied = append(applied, 0); return nil },
					1: func(context.Context) error { applied = append(applied, 1); return nil },
				}, nil)
			d.SelectPage(0)
			pendingSeq := 0
			d.OnLoadPage = func(_ int, seq int) { pendingSeq = seq }
			var proceed func()
			d.ConfirmDiscard = func(_ int, next func()) { proceed = next }
			d.Refresh(0)
			if pages, _ := d.dirtyApplyFns(); proceed == nil || len(pages) != 2 {
				t.Fatal("refresh discarded edits before confirmation")
			}
			proceed()
			if pendingSeq == 0 || d.PageState(0) != propsheet.PageLoading {
				t.Fatal("confirmed refresh did not start loading")
			}
			if state == "error" {
				d.SetPageError(0, pendingSeq, errors.New("refresh failed"))
			}
			d.Commit()
			pages, fns := d.dirtyApplyFns()
			if len(pages) != 1 || pages[0] != 1 || len(fns) != 1 {
				t.Fatalf("preflight selected pages %v and %d closures; want only unrelated page [1]",
					pages, len(fns))
			}
			for _, fn := range fns {
				if err := fn(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			if len(applied) != 1 || applied[0] != 1 {
				t.Errorf("applied pages %v, want only unrelated page [1]", applied)
			}
		})
	}
}

func TestPropertiesDiscardPromptCannotRefreshReplacementPages(t *testing.T) {
	for _, target := range []int{0, 1} {
		t.Run(fmt.Sprintf("old-page=%d", target), func(t *testing.T) {
			a := newTestApp()
			s := tuikittest.NewScreen(120, 40)
			a.screen = s
			a.modals.SetScreen(s)
			d := newSheetDialog(t, []propPage{{title: "General"}, {title: "Other"}}, nil, nil)
			d.app = a
			d.ConfirmDiscard = d.onConfirmDiscard
			d.SelectPage(target)
			a.modals.Register(d)
			confirm := a.confirmDialog()
			a.modals.Register(confirm)
			a.modals.Sync()
			a.handleKey(tuikittest.Key(tcell.KeyF5))
			a.modals.Sync()
			a.modals.Draw(s)
			if a.modals.Top() != confirm {
				t.Fatal("Refresh did not open the actual nested discard prompt")
			}
			if _, _, found := s.Find("Discard Changes"); !found {
				t.Fatal("discard prompt was not rendered")
			}

			loads := 0
			fresh, row := dirtyForm(t, "replacement object's edit")
			d.OnLoadPage = func(page, seq int) {
				loads++
				d.SetPageForm(page, seq, fresh)
			}
			d.SetPages([]string{"Replacement object"})
			d.Show()
			a.modals.Sync()
			if a.modals.Top() != confirm || loads != 1 {
				t.Fatal("replacement setup lost the pending nested prompt")
			}
			a.handleKey(tuikittest.Key(tcell.KeyEnter))
			a.modals.Sync()
			a.modals.Draw(s)
			if confirm.Visible() || a.modals.Top() != d {
				t.Fatal("answering the prompt did not return to Properties")
			}
			if loads != 1 || d.PageForm(0) != fresh || !fresh.Dirty() || row.Value() != "replacement object's edit" {
				t.Fatal("the old prompt reloaded or discarded the replacement object's form")
			}
			if _, _, found := s.Find("replacement object's edit"); !found {
				t.Fatal("replacement object's edited value was not rendered")
			}
		})
	}
}

// The renaming page's apply has to run last. Every other page addresses
// the object by the boxed name, so a rename emitted before them leaves
// their statements naming something that no longer exists by the time the
// generated script runs.
func TestDirtyApplyFnsRunsRenamingPageLast(t *testing.T) {
	pages := []propPage{
		{title: "General", renames: new(string)},
		{title: "Server Roles"},
		{title: "Securables"},
	}
	var order []string
	applies := map[int]propApply{}
	for i, p := range pages {
		title := p.title
		applies[i] = func(context.Context) error {
			order = append(order, title)
			return nil
		}
	}

	d := newSheetDialog(t, pages, applies, nil)
	pageOf, fns := d.dirtyApplyFns()
	for _, fn := range fns {
		if err := fn(context.Background()); err != nil {
			t.Fatalf("apply: %v", err)
		}
	}

	want := []string{"Server Roles", "Securables", "General"}
	if fmt.Sprint(order) != fmt.Sprint(want) {
		t.Errorf("applies ran %v, want %v", order, want)
	}
	// A partly failed Apply reloads pages by these indices, so each must name
	// the page whose closure sits beside it — the rename moves both.
	titles := make([]string, len(pageOf))
	for i, page := range pageOf {
		titles[i] = pages[page].title
	}
	if fmt.Sprint(titles) != fmt.Sprint(want) {
		t.Errorf("pages = %v, want %v", titles, want)
	}
}

// Giving an object away ends the rights its owner had by owning it, so the
// page that does it runs after every other page: a database's, certificate's
// or key's old owner is refused the rest (Msg 5011, 15151; 13 and 17). A
// schema is the exception that stays first: its transfer drops the grants the
// Permissions page of the same run would have just made.
func TestOwnerChangeRunsAfterTheOtherPagesExceptForASchema(t *testing.T) {
	sc := &db.ServerConn{}
	for _, tc := range []struct {
		name  string
		pages []propPage
		last  bool
	}{
		{"Database", databasePropPages(sc, "appdb"), true},
		{"Certificate", certificatePropPages(sc, "appdb", "c"), true},
		{"Asymmetric Key", asymmetricKeyPropPages(sc, "appdb", "k"), true},
		{"Symmetric Key", symmetricKeyPropPages(sc, "appdb", "k"), true},
		{"Schema", schemaPropPages(sc, "appdb", "s"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			applies := map[int]propApply{}
			for i := range tc.pages {
				applies[i] = func(context.Context) error { return nil }
			}
			order, _ := newSheetDialog(t, tc.pages, applies, nil).dirtyApplyFns()
			if len(order) != len(tc.pages) || len(order) < 2 {
				t.Fatalf("%d of %d pages apply", len(order), len(tc.pages))
			}
			at := 0
			if tc.last {
				at = len(order) - 1
			}
			if got := tc.pages[order[at]].title; got != "General" {
				t.Errorf("position %d of the run is %q, want General (order %v)", at, got, order)
			}
		})
	}
}

// End-to-end over both halves together, in the shape the nine real dialogs
// have: a General page that renames, and a sibling that re-resolves the
// object by the boxed name on every apply. serverName stands in for what
// the server actually holds — under WithScript it never changes, because
// the rename was only recorded.
//
// Before the fix this run failed outright: General ran first and advanced
// the boxed name, so the sibling's lookup missed, runPipeline aborted on
// that error, and Script Changes produced nothing at all.
func TestScriptedRenameLeavesSiblingPagesResolvable(t *testing.T) {
	const serverName = "old_login"
	boxed := serverName

	var renameRow *propsheet.TextRow
	var statements []string
	// resolve stands in for findLogin and friends: a read, which WithScript
	// does not intercept, so it only ever succeeds for the name the server
	// really has.
	resolve := func() error {
		if boxed != serverName {
			return fmt.Errorf("gosmo: login %q not found", boxed)
		}
		return nil
	}

	pages := []propPage{
		{title: "General", renames: &boxed},
		{title: "Server Roles"},
	}
	applies := map[int]propApply{
		0: func(ctx context.Context) error {
			if err := resolve(); err != nil {
				return err
			}
			statements = append(statements, "ALTER LOGIN ["+boxed+"] WITH NAME = ["+renameRow.Value()+"]")
			commitRename(ctx, &boxed, renameRow.Value())
			return nil
		},
		1: func(ctx context.Context) error {
			if err := resolve(); err != nil {
				return err
			}
			statements = append(statements, "ALTER SERVER ROLE [dbcreator] ADD MEMBER ["+boxed+"]")
			return nil
		},
	}

	d := newSheetDialog(t, pages, applies, func(page int, row *propsheet.TextRow) {
		if page == 0 {
			renameRow = row
		}
	})
	// The General page's edited row is the new login name.
	if renameRow == nil {
		t.Fatal("setup: General page's row was never captured")
	}
	newName := renameRow.Value()

	ctx, _ := gosmo.WithScript(context.Background())
	_, fns := d.dirtyApplyFns()
	for _, fn := range fns {
		if err := fn(ctx); err != nil {
			t.Fatalf("scripted apply failed: %v", err)
		}
	}

	// The rename is last, so everything above it names the object the
	// server still has and the script is valid top to bottom.
	want := []string{
		"ALTER SERVER ROLE [dbcreator] ADD MEMBER [" + serverName + "]",
		"ALTER LOGIN [" + serverName + "] WITH NAME = [" + newName + "]",
	}
	if fmt.Sprint(statements) != fmt.Sprint(want) {
		t.Errorf("scripted statements:\n got %v\nwant %v", statements, want)
	}
	if boxed != serverName {
		t.Errorf("boxed name is %q after scripting — it must stay %q, or a following real Apply looks up an object that was never created", boxed, serverName)
	}
}
