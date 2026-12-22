package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/xevent"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/tuikittest"
)

// statusCellIndex is the footer cell (slot) of the action key, -1 when the
// context has none: blank slots sit ahead of Quit, so cells and actions differ.
func statusCellIndex(a *App, key string) int {
	actions := a.statusActions()
	i := slices.IndexFunc(actions, func(action statusAction) bool { return action.key == key })
	if i < 0 {
		return -1
	}
	return slices.Index(statusSlots(actions), i)
}

func runStatusTestAction(t *testing.T, a *App, key string) {
	t.Helper()
	i := statusCellIndex(a, key)
	if i < 0 {
		t.Fatalf("missing status action %q in %v", key, statusLabels(a))
	}
	a.statusMenuRect = core.Rect{W: 240, H: 1}
	a.drawStatusMenu(tuikittest.NewScreen(240, 1))
	a.statusMenu.RunCell(i)
}

func testStatusActionPaths(t *testing.T, test func(*testing.T, func(*testing.T, *App, string))) {
	t.Helper()
	for _, path := range []string{"bar", "more-enter", "more-click", "more-alt"} {
		t.Run(path, func(t *testing.T) {
			run := runStatusTestAction
			if path != "bar" {
				run = func(t *testing.T, a *App, key string) { runStatusTestMoreAction(t, a, key, path) }
			}
			test(t, run)
		})
	}
}

func runStatusTestMoreAction(t *testing.T, a *App, key, path string) {
	t.Helper()
	i := statusCellIndex(a, key)
	if i < 0 {
		t.Fatalf("missing status action %q", key)
	}
	// Force even Help and Up into a real More popup to exercise every callback.
	a.statusMenuRect = core.Rect{Y: 29, W: 10, H: 1}
	s := tuikittest.NewScreen(120, 32)
	a.drawStatusMenu(s)
	row := a.statusMenu
	if !row.RunPosition(1, a.contextMenu, a.statusMenuRect) || !a.contextMenu.OverlayActive() {
		t.Fatal("More did not open")
	}
	menuIndex := slices.Index(row.Hidden, i)
	if menuIndex < 0 {
		t.Fatalf("action %q did not overflow", key)
	}
	item := a.contextMenu.Items()[menuIndex]
	altDigit := strconv.Itoa((i + 1) % 10)
	if !strings.HasPrefix(strings.TrimLeft(item.Label, " "), strconv.Itoa(i+1)+" ") || item.Shortcut != "Alt+"+altDigit {
		t.Fatalf("action %q lost its original number/Alt shortcut: %+v", key, item)
	}
	switch path {
	case "more-alt":
		a.handleKey(tcell.NewEventKey(tcell.KeyRune, altDigit, tcell.ModAlt))
	case "more-enter":
		a.contextMenu.SetHover(menuIndex)
		a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	case "more-click":
		a.contextMenu.DrawOverlay(s)
		y := -1
		for row := range 32 {
			if strings.Contains(s.Row(row), item.Label) {
				y = row
				break
			}
		}
		if y < 0 {
			t.Fatalf("overflow did not draw action %q", item.Label)
		}
		x := core.DisplayWidth(s.Row(y)[:strings.Index(s.Row(y), item.Label)])
		a.contextMenu.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
		a.contextMenu.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	}
	a.contextMenu.Hide()
}

func TestStatusHelpIsFirstInEveryContextAndOpensMenuHelp(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		for _, contextName := range []string{"explorer", "details", "query", "report", "empty"} {
			for _, width := range []int{40, 80, 180} {
				t.Run(contextName+"/"+strconv.Itoa(width), func(t *testing.T) {
					a, s := newStatusTestApp(t, width, 30)
					switch contextName {
					case "explorer":
						a.focusExplorer()
					case "details":
						a.focusPanels()
					case "query":
						a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Query")))
						a.focusPanels()
					case "report":
						a.panels.SetActiveIndex(a.panels.AddPanel(NewXEventViewer(a, nil, "session", "", true)))
						a.focusPanels()
					case "empty":
						a.hideExplorer()
						a.panels.RemovePanel(0)
					}
					a.draw()
					if len(a.statusMenu.Cells) == 0 || a.statusMenu.Cells[0].Label != "Help" ||
						a.statusMenu.Cells[0].Rect.IsZero() || !strings.HasPrefix(strings.TrimLeft(s.Row(a.statusMenuRect.Y), " "), "1Help") {
						t.Fatalf("Help is not visibly first: %q", s.Row(a.statusMenuRect.Y))
					}
					a.handleKey(tcell.NewEventKey(tcell.KeyRune, "1", tcell.ModAlt))
					help := a.helpDialog()
					if !help.Visible() {
						t.Fatal("Alt+1 did not open Help")
					}
					help.Hide()
					item := findMenuItem(findMenu(t, a.buildMenus(), "Help").Items, "Help")
					item.Action()
					if a.helpDialog() != help || !help.Visible() {
						t.Fatal("footer Help did not reuse the menu's Help dialog")
					}
					help.Hide()
					runStatusTestAction(t, a, "help")
					if !help.Visible() {
						t.Fatal("clicking footer Help did not open the same dialog")
					}
				})
			}
		}
	})
}

func TestStatusAltNineUsesTheDisplayedNavigationAfterReconnect(t *testing.T) {
	a, s := newStatusTestApp(t, 180, 30)
	details := a.detailBrowser
	a.detailBrowser = nil
	addTestConn(a, "selected")
	a.detailBrowser = details
	details.currentNode = a.explorer.Selected()
	qp := NewQueryPanel(a, "Query")
	idx := a.panels.AddPanel(qp)
	a.panels.SetActiveIndex(idx)
	a.focusPanels()
	a.draw()
	if !a.statusMenu.More.Rect.IsZero() || !strings.Contains(s.Row(a.statusMenuRect.Y), "9OEDetails") ||
		!strings.Contains(s.Row(a.statusMenuRect.Y), "8Reconnect") ||
		!strings.Contains(s.Row(a.statusMenuRect.Y), "10Quit") {
		t.Fatal("wide footer hid fitting Details and Quit actions")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "9", tcell.ModAlt))
	if a.panels.ActivePanel() != details || !a.panels.Focused() {
		t.Fatal("Alt+9 did not open the displayed ObjectExplorerDetails action")
	}
	a.panels.SetActiveIndex(idx)
	a.hideExplorer()
	a.draw()
	if !a.statusMenu.More.Rect.IsZero() || !strings.Contains(s.Row(a.statusMenuRect.Y), "9ObjectExplorer") ||
		!strings.Contains(s.Row(a.statusMenuRect.Y), "8Reconnect") {
		t.Fatal("wide footer hid a fitting Explorer action")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "9", tcell.ModAlt))
	if a.explorerHidden() || a.panels.Focused() || a.panels.ActivePanel() != qp {
		t.Fatal("Alt+9 did not reveal Explorer while preserving the active query")
	}
}

func TestStatusPropertiesPreservesMenuGatesAndConditionalReasons(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		a := newTestApp()
		sc, _ := newGConn(t)
		addTestConnOf(a, sc)
		saved := nodeMenus[NodeServer]
		t.Cleanup(func() { nodeMenus[NodeServer] = saved })
		enabled, noteVisible, calls := false, false, 0
		nodeMenus[NodeServer] = func(*App, *db.ServerConn, *explorerNode, controls.MenuItem, controls.MenuItem) []controls.MenuItem {
			return []controls.MenuItem{{
				Label: "Properties...", Action: func() { calls++ },
				Enabled: func() bool { return enabled },
				Note:    "needs test permission", NoteWhen: func() bool { return noteVisible },
			}}
		}
		context := a.currentStatusContext()
		for _, visible := range []bool{false, true} {
			noteVisible = visible
			a.setStatus("unchanged")
			runStatusTestAction(t, a, "properties")
			i := slices.IndexFunc(a.statusActions(), func(action statusAction) bool { return action.key == "properties" })
			cell := a.statusMenu.Cells[i]
			if !cell.Disabled || (cell.Reason != "") != visible || calls != 0 {
				t.Fatal("footer did not preserve the menu's gate/conditional note")
			}
			a.setStatus("unchanged")
			a.runStatusAction(context, "properties")
			want := "unchanged"
			if visible {
				want = "Properties: needs test permission"
			}
			if a.statusText != want || calls != 0 {
				t.Fatal("direct activation did not retain the conditional refusal")
			}
		}
		enabled = true
		runStatusTestAction(t, a, "properties")
		if calls != 1 {
			t.Fatal("enabled Properties did not dispatch the existing menu callback")
		}
		a.focusPanels()
		a.runStatusAction(context, "properties")
		if calls != 1 {
			t.Fatal("a stale context dispatched Properties")
		}
	})
}

func TestStatusAltNumberActivatesVisibleActionsAndRespectsOverlays(t *testing.T) {
	a, _ := newStatusTestApp(t, 180, 30)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	a.draw()
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "5", tcell.ModAlt))
	if !a.actualPlanEnabled || qp.editor.Text() != "" {
		t.Fatal("Alt+4 did not activate the displayed Actual Plan action")
	}
	a.helpDialog().Show()
	a.modals.Sync()
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "5", tcell.ModAlt))
	if !a.actualPlanEnabled {
		t.Fatal("Alt+4 escaped the help modal into the footer")
	}
	a.helpDialog().Hide()
	a.modals.Sync()
	a.contextMenu.Show(1, 1, []controls.MenuItem{{Label: "held menu"}})
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "5", tcell.ModAlt))
	if !a.actualPlanEnabled {
		t.Fatal("Alt+4 escaped an open context menu")
	}
	a.contextMenu.Hide()
	a.menuBar.Open()
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "5", tcell.ModAlt))
	if !a.actualPlanEnabled {
		t.Fatal("Alt+4 escaped the open menu bar")
	}
	a.menuBar.Close()
	qp.conn = fabricConn(t)
	a.draw()
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "5", tcell.ModAlt))
	if !a.actualPlanEnabled {
		t.Fatal("Alt+4 bypassed the Actual Plan engine gate")
	}
	count := a.panels.Count()
	if a.helpDialog().Visible() {
		t.Fatal("fixture unexpectedly has Help open")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "1", tcell.ModAlt|tcell.ModShift))
	if a.panels.Count() != count || a.helpDialog().Visible() {
		t.Fatal("Alt+Shift+1 was incorrectly treated as Alt+1")
	}
}

func TestStatusAltNumbersDoNotEscapePanelOwnedMenus(t *testing.T) {
	for _, menu := range []string{"results", "tabs"} {
		for _, dirty := range []bool{false, true} {
			t.Run(menu+"/dirty="+strconv.FormatBool(dirty), func(t *testing.T) {
				a, _ := newStatusTestApp(t, 180, 30)
				qp := NewQueryPanel(a, "Query")
				a.panels.SetActiveIndex(a.panels.AddPanel(qp))
				a.focusPanels()
				if dirty {
					qp.editor.SetText("SELECT 1")
				}
				qp.setResult(&query.Result{Sets: []query.ResultSet{{
					Columns: []string{"Value"}, Rows: [][]string{{"one"}},
				}}}, false)
				a.draw()
				if menu == "results" {
					g := qp.results.Bounds()
					a.handleMouse(tcell.NewEventMouse(g.X+4, g.Y+2, tcell.Button2, tcell.ModNone))
					a.handleMouse(tcell.NewEventMouse(g.X+4, g.Y+2, tcell.ButtonNone, tcell.ModNone))
				} else {
					r := a.panels.Bounds()
					a.testClickAt(r.Right()-2, r.Y)
				}
				if !a.panels.OverlayActive() {
					t.Fatal("fixture did not open its panel-owned menu")
				}
				count := a.panels.Count()
				for _, number := range []string{"8", "5", "2", "1"} {
					a.handleKey(tcell.NewEventKey(tcell.KeyRune, number, tcell.ModAlt))
					if !a.panelHosted(qp) || a.panels.Count() != count || a.panels.ActivePanel() != qp ||
						!a.panels.OverlayActive() || a.confirmDialog().Visible() ||
						a.helpDialog().Visible() || a.actualPlanEnabled {
						t.Fatalf("Alt+%s escaped the panel-owned menu", number)
					}
				}
				a.panels.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
				a.draw()
				a.handleKey(tcell.NewEventKey(tcell.KeyRune, "5", tcell.ModAlt))
				if !a.actualPlanEnabled {
					t.Fatal("closing the panel menu did not restore footer shortcuts")
				}
			})
		}
	}
}

func TestStatusAltNumberTargetsRenderedOverflowNotOriginalIndexes(t *testing.T) {
	a, s := newStatusTestApp(t, 45, 25)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	a.draw()
	more := a.statusMenu.More.Rect
	if more.IsZero() {
		t.Fatal("fixture did not overflow")
	}
	text := strings.TrimLeft(s.Row(more.Y)[more.X:], " ")[:1]
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, text, tcell.ModAlt))
	if !a.contextMenu.OverlayActive() {
		t.Fatal("Alt+number on More did not open overflow")
	}
	a.contextMenu.Hide()
	a.draw()
	qp.executing = true
	cancelled := false
	qp.cancel = func() { cancelled = true }
	executeNumber := ""
	for _, c := range a.statusMenu.Cells {
		if (c.Label == "Execute" || c.Label == "Exec") && !c.Rect.IsZero() {
			text := strings.TrimLeft(s.Row(c.Rect.Y)[c.Rect.X:c.Rect.Right()], " ")[:1]
			executeNumber = text
			a.handleKey(tcell.NewEventKey(tcell.KeyRune, text, tcell.ModAlt))
		}
	}
	if executeNumber == "" {
		t.Fatal("fixture did not keep Execute visible")
	}
	if cancelled {
		t.Fatal("stale displayed Execute shortcut cancelled a newer execution")
	}
	qp.executing = false
	a.draw()
	a.focusExplorer()
	count := a.panels.Count()
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, executeNumber, tcell.ModAlt))
	if a.panels.Count() != count || a.contextMenu.OverlayActive() {
		t.Fatal("shortcut from a stale drawn context ran a different action")
	}
}

func TestStatusOverflowIsAlwaysLastAndContainsOnlyTheRemainingSuffix(t *testing.T) {
	for _, contextName := range []string{"explorer", "query", "details", "report"} {
		for _, hidden := range []bool{false, true} {
			t.Run(contextName+"/hidden="+strconv.FormatBool(hidden), func(t *testing.T) {
				a, s := newStatusTestApp(t, 180, 30)
				details := a.detailBrowser
				a.detailBrowser = nil
				sc, _ := newGConn(t)
				addTestConnOf(a, sc)
				a.detailBrowser = details
				details.currentNode = a.explorer.Selected()
				switch contextName {
				case "explorer", "query":
					a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Query")))
				case "report":
					a.panels.SetActiveIndex(a.panels.AddPanel(NewLogViewer(a, nil, gosmo.ErrorLogSQLServer, 0)))
				}
				a.focusPanels()
				if hidden {
					a.hideExplorer()
				}
				if contextName == "explorer" {
					a.panels.Focus(false)
				}
				for width := 40; width <= 180; width++ {
					s.SetSize(width, 30)
					a.layoutAll()
					a.drawStatusMenu(s)
					row := a.statusMenu
					if row.Uniformed() {
						checkUniformStatusRow(t, s, a.statusMenuRect, row)
						continue
					}
					// Blank slots are neither placed nor hidden, but every
					// action, shown or in More, keeps its slot number, and More
					// takes the number of the first action it holds.
					var cells []int
					for i, cell := range row.Cells {
						if cell.Label != "" {
							cells = append(cells, i)
						}
					}
					shown, end := 0, a.statusMenuRect.X
					for n, i := range cells {
						cell := row.Cells[i]
						if cell.Rect.IsZero() {
							continue
						}
						if n != shown || cell.Rect.X <= end || cell.Rect.Right() > a.statusMenuRect.Right() {
							t.Fatalf("width %d: visible actions are not an ordered prefix: %v", width, statusLabels(a))
						}
						text := strings.TrimLeft(s.Row(cell.Rect.Y)[cell.Rect.X:cell.Rect.Right()], " ")
						labels := append([]string{cell.Label}, cell.Shorts...)
						if !slices.ContainsFunc(labels, func(label string) bool {
							return strings.TrimSpace(text) == strconv.Itoa(i+1)+label
						}) {
							t.Fatalf("width %d: action %d has incorrect number or label: %q", width, n, text)
						}
						shown++
						end = cell.Rect.Right()
					}
					if shown == len(cells) {
						if !row.More.Rect.IsZero() || len(row.Hidden) != 0 {
							t.Fatalf("width %d: fitting actions still have overflow", width)
						}
						continue
					}
					if shown == 0 || row.More.Rect.IsZero() || row.More.Rect.X <= end ||
						row.More.Rect.Right() > a.statusMenuRect.Right() {
						t.Fatalf("width %d: More is not after all visible actions", width)
					}
					text := strings.TrimLeft(s.Row(row.More.Rect.Y)[row.More.Rect.X:], " ")
					if !strings.HasPrefix(text, strconv.Itoa(cells[shown]+1)+row.More.Label) {
						t.Fatalf("width %d: More = %q, want position %d before %q", width, text, cells[shown]+1, row.More.Label)
					}
					items := row.OverflowItems(nil, nil, row.RunCell)
					if len(items) != len(cells)-shown {
						t.Fatalf("width %d: overflow lost remaining actions", width)
					}
					// Numbers are right-aligned to the widest (the last).
					numberW := len(strconv.Itoa(row.Hidden[len(row.Hidden)-1] + 1))
					for n, item := range items {
						i := cells[shown+n]
						label := row.Cells[i].Label
						if row.Cells[i].Selected {
							label = controls.ChoiceMark + label
						}
						if row.Hidden[n] != i || item.Label != fmt.Sprintf("%*d %s", numberW, i+1, label) ||
							item.Shortcut != "Alt+"+strconv.Itoa((i+1)%10) {
							t.Fatalf("width %d: overflow reordered or skipped remaining actions", width)
						}
					}
					next := row.Cells[cells[shown]]
					if len(next.Shorts) > 0 {
						next.Label = next.Shorts[len(next.Shorts)-1]
					}
					nextEnd := end + controls.ToolRowGap + core.DisplayWidth(next.Label) +
						1 + len(strconv.Itoa(len(row.Cells)))
					if len(items) > 1 {
						nextEnd += controls.ToolRowGap + row.More.Rect.W
					}
					if nextEnd <= a.statusMenuRect.Right() {
						t.Fatalf("width %d: next action fits without losing More", width)
					}
				}
			})
		}
	}
}

// checkUniformStatusRow: ten equal slots fill the footer, each showing its
// slot number and the longest of its Label and Shorts that fits that slot
// (number, label, one space), nothing behind More. One shortening level for
// the whole row once drew Dtls in a slot that holds Details.
func checkUniformStatusRow(t *testing.T, s *tuikittest.Screen, r core.Rect, row *controls.ToolRow) {
	t.Helper()
	if len(row.Cells) != statusSlotCount || !row.More.Rect.IsZero() || len(row.Hidden) != 0 {
		t.Fatalf("width %d: uniform footer has %d slots, hidden %v", r.W, len(row.Cells), row.Hidden)
	}
	x := r.X
	for i, cell := range row.Cells {
		if cell.Rect.X != x || cell.Rect.W < r.W/statusSlotCount || cell.Rect.W > r.W/statusSlotCount+1 {
			t.Fatalf("width %d: slot %d = %+v", r.W, i, cell.Rect)
		}
		text := strings.TrimSpace(s.Row(cell.Rect.Y)[cell.Rect.X:cell.Rect.Right()])
		number := strconv.Itoa(i + 1)
		want := number
		if cell.Label != "" {
			labels := append([]string{cell.Label}, cell.Shorts...)
			k := slices.IndexFunc(labels, func(label string) bool {
				// Every number is right-aligned in the width of "10".
				return len(strconv.Itoa(len(row.Cells)))+core.DisplayWidth(label)+1 <= cell.Rect.W
			})
			if k < 0 {
				t.Fatalf("width %d: slot %d holds none of %q", r.W, i, labels)
			}
			want = number + labels[k]
		}
		if text != want {
			t.Fatalf("width %d: slot %d shows %q, want %q", r.W, i, text, want)
		}
		x = cell.Rect.Right()
	}
	if x != r.Right() {
		t.Fatalf("width %d: slots end at %d", r.W, x)
	}
}

func TestStatusMissingAltNumbersDoNothingInEveryContext(t *testing.T) {
	for _, contextName := range []string{"explorer", "details", "report", "narrow query", "empty hidden explorer"} {
		t.Run(contextName, func(t *testing.T) {
			width := 180
			if contextName == "narrow query" {
				width = 45
			}
			a, _ := newStatusTestApp(t, width, 30)
			var qp *QueryPanel
			switch contextName {
			case "explorer":
				a.focusExplorer()
			case "details":
				a.focusPanels()
			case "report":
				a.panels.SetActiveIndex(a.panels.AddPanel(NewXEventViewer(a, nil, "session", "", true)))
				a.focusPanels()
			case "narrow query":
				qp = NewQueryPanel(a, "Query")
				qp.editor.SetText("unchanged")
				a.panels.SetActiveIndex(a.panels.AddPanel(qp))
				a.focusPanels()
			case "empty hidden explorer":
				a.hideExplorer()
				a.panels.RemovePanel(0)
			}
			a.draw()
			// Absent: a blank slot of the uniform row, or past the last
			// position (More included) of the narrow one.
			var absent []int
			if a.statusMenu.Uniformed() {
				for i, c := range a.statusMenu.Cells {
					if c.Label == "" {
						absent = append(absent, i+1)
					}
				}
			} else {
				shown := 0
				for _, c := range a.statusMenu.Cells {
					if !c.Rect.IsZero() {
						shown++
					}
				}
				if !a.statusMenu.More.Rect.IsZero() {
					shown++
				}
				for n := shown + 1; n <= statusSlotCount; n++ {
					absent = append(absent, n)
				}
			}
			if len(absent) == 0 {
				t.Fatalf("fixture has no absent shortcut to test: %v", statusLabels(a))
			}
			count, active, focus, hidden := a.panels.Count(), a.panels.ActivePanel(), a.panels.Focused(), a.explorerHidden()
			for _, n := range absent {
				a.handleKey(tcell.NewEventKey(tcell.KeyRune, strconv.Itoa(n%10), tcell.ModAlt))
				if a.panels.Count() != count || a.panels.ActivePanel() != active || a.panels.Focused() != focus ||
					a.explorerHidden() != hidden || a.contextMenu.OverlayActive() || a.actualPlanEnabled ||
					a.connectDialog().Visible() || a.confirmDialog().Visible() || a.fileDialog().Visible() {
					t.Fatalf("absent Alt+%d changed the current context", n)
				}
				if qp != nil && qp.editor.Text() != "unchanged" {
					t.Fatalf("absent Alt+%d leaked a digit into the editor", n)
				}
			}
		})
	}
}

func TestStatusMoreAltNumbersAreLocalAndPreserveEditorInput(t *testing.T) {
	a, s := newStatusTestApp(t, 40, 30)
	qp := NewQueryPanel(a, "Query")
	qp.editor.SetText("unchanged")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	a.draw()
	more := a.statusMenu.More.Rect
	text := strings.TrimLeft(s.Row(more.Y)[more.X:], " ")[:1]
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, text, tcell.ModAlt))
	if !a.contextMenu.OverlayActive() || a.contextMenu.Items()[0].Label != " 4 EstPlan" {
		t.Fatal("More did not retain the first hidden action's original number")
	}
	count := a.panels.Count()
	for _, ev := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyRune, "1", tcell.ModAlt),
		tcell.NewEventKey(tcell.KeyRune, "2", tcell.ModAlt),
		tcell.NewEventKey(tcell.KeyRune, "3", tcell.ModAlt),
		tcell.NewEventKey(tcell.KeyRune, "7", tcell.ModNone),
		tcell.NewEventKey(tcell.KeyRune, "7", tcell.ModAlt|tcell.ModShift),
		tcell.NewEventKey(tcell.KeyRune, "7", tcell.ModAlt|tcell.ModCtrl),
	} {
		a.handleKey(ev)
		if !a.contextMenu.OverlayActive() || a.panels.Count() != count ||
			a.panels.ActivePanel() != qp || qp.editor.Text() != "unchanged" ||
			a.helpDialog().Visible() || a.connectDialog().Visible() || a.fileDialog().Visible() {
			t.Fatal("unbound More shortcut escaped into the footer or editor")
		}
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "5", tcell.ModAlt))
	if !a.actualPlanEnabled || a.contextMenu.OverlayActive() {
		t.Fatal("hidden 5 ActPlan did not execute and close More")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "7", tcell.ModNone))
	if !strings.Contains(qp.editor.Text(), "7") {
		t.Fatal("closed More continued consuming ordinary editor input")
	}
}

func TestStatusMoreAltCallbacksRetainTheirContextAndLiveGates(t *testing.T) {
	for _, change := range []string{"redraw", "focus", "query", "engine", "executing"} {
		t.Run(change, func(t *testing.T) {
			a, _ := newStatusTestApp(t, 40, 30)
			qp := NewQueryPanel(a, "Original")
			a.panels.SetActiveIndex(a.panels.AddPanel(qp))
			a.focusPanels()
			a.statusMenuRect = core.Rect{Y: 29, W: 10, H: 1}
			a.drawStatusMenu(tuikittest.NewScreen(40, 30))
			a.statusMenu.RunPosition(1, a.contextMenu, a.statusMenuRect)
			cancelled := false
			key := "5"
			switch change {
			case "focus":
				a.focusExplorer()
			case "query":
				a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Replacement")))
			case "engine":
				qp.conn = fabricConn(t)
			case "executing":
				key = "2"
				qp.executing = true
				qp.cancel = func() { cancelled = true }
			}
			a.draw()
			count := a.panels.Count()
			a.handleKey(tcell.NewEventKey(tcell.KeyRune, key, tcell.ModAlt))
			if change == "redraw" {
				if !a.actualPlanEnabled || a.contextMenu.OverlayActive() {
					t.Fatal("redraw lost a still-valid original More action")
				}
			} else if a.actualPlanEnabled || cancelled || a.connectDialog().Visible() ||
				a.panels.Count() != count || !a.contextMenu.OverlayActive() {
				t.Fatal("old More shortcut bypassed its context, engine or execution gate")
			}
			qp.executing = false
			a.contextMenu.Hide()
		})
	}
}

func TestStatusMorePropertiesRejectsAnAsynchronouslyReplacedInnerTarget(t *testing.T) {
	for _, path := range []string{"alt", "enter", "mouse"} {
		t.Run(path, func(t *testing.T) {
			a, s := newStatusTestApp(t, 40, 30)
			d := a.detailBrowser
			a.detailBrowser = nil
			sc, _ := newGConn(t)
			addTestConnOf(a, sc)
			table := &explorerNode{label: "Orders", data: nodeData{Type: NodeTable, DBName: "db", Schema: "dbo", Name: "Orders"}}
			indexes := &explorerNode{label: "Indexes", data: nodeData{Type: NodeIndexes, DBName: "db", Schema: "dbo", Name: "Orders"}}
			a.explorer.SetChildren(a.explorer.Selected(), []*explorerNode{table})
			a.explorer.SetChildren(table, []*explorerNode{indexes})
			child := a.newDetailBrowser()
			child.embedded, child.currentNode = true, indexes
			d.currentNode = table
			d.objectPane = &objectDetailPane{
				owner: d, child: child,
				summary: propsheet.NewForm(),
				split:   layout.NewStackSplitter(""),
				tabs:    controls.NewTabGroupWithPages([]controls.TabPage{{Label: "Indexes", Content: child}}, nil),
			}
			d.objectPane.tabs.ContentFocusOnly = true
			a.detailBrowser = d
			// Lay the pane out: focus() refuses a child zone with no drawn rows.
			d.objectPane.layout(d.bodyRect())
			a.focusPanels()
			if d.objectPane.focusGroup.Selected() != objectChild {
				t.Fatal("fixture did not focus the child grid")
			}
			calls := []NodeType{}
			for _, kind := range []NodeType{NodeTable, NodeIndex} {
				saved := nodeMenus[kind]
				t.Cleanup(func() { nodeMenus[kind] = saved })
				nodeMenus[kind] = func(_ *App, _ *db.ServerConn, n *explorerNode, _, _ controls.MenuItem) []controls.MenuItem {
					return []controls.MenuItem{{Label: "Properties...", Action: func() { calls = append(calls, n.data.Type) }}}
				}
			}
			_, token := child.run.begin(context.Background(), indexes)
			t.Cleanup(child.Close)
			a.draw()
			a.statusMenu.OverflowMenu(a.contextMenu, a.statusMenuRect)
			items := a.contextMenu.Items()
			i := slices.IndexFunc(items, func(item controls.MenuItem) bool { return strings.HasSuffix(item.Label, " Properties") })
			if i < 0 {
				t.Fatal("real-width More did not contain table Properties")
			}
			old := items[i]
			a.wake.SetScreen(nil) // The queued result is drained without a terminal event loop.
			child.postPartialObjects(a, token, []string{"Name"}, [][]string{{"IX_Orders"}}, []nodeData{{
				Type: NodeIndex, DBName: "db", Schema: "dbo", TableName: "Orders", Name: "IX_Orders",
			}})
			drainUntil(t, a, func() bool { return len(child.rowObjs) == 1 }, "posted child index result")
			a.draw()
			switch path {
			case "alt":
				a.handleKey(tcell.NewEventKey(tcell.KeyRune, string(old.AltKey), tcell.ModAlt))
			case "enter":
				a.contextMenu.SetHover(i)
				a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
			case "mouse":
				clicked := false
				for y := range 30 {
					if x := strings.Index(s.Row(y), old.Label); x >= 0 {
						a.testClickAt(core.DisplayWidth(s.Row(y)[:x]), y)
						clicked = true
						break
					}
				}
				if !clicked || a.contextMenu.OverlayActive() {
					t.Fatal("mouse did not dismiss the real disabled Properties item")
				}
			}
			old.Action()
			if len(calls) != 0 || old.Enabled() {
				t.Fatalf("old table Properties retargeted a loaded index: %v", calls)
			}
			a.contextMenu.Hide()
			runStatusTestAction(t, a, "properties")
			if !slices.Equal(calls, []NodeType{NodeIndex}) {
				t.Fatalf("fresh Properties did not retain the loaded index identity: %v", calls)
			}
		})
	}
}

func TestStatusNavigationShortcutsFollowVisiblePanes(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		for _, panel := range []string{"query", "report", "details"} {
			for _, explorerFocus := range []bool{false, true} {
				t.Run(panel+map[bool]string{false: "/panels", true: "/explorer"}[explorerFocus], func(t *testing.T) {
					a, _ := newStatusTestApp(t, 180, 30)
					details := a.detailBrowser
					a.detailBrowser = nil
					addTestConn(a, "selected")
					a.detailBrowser = details
					details.currentNode = a.explorer.Selected()
					var p layout.Panel = details
					switch panel {
					case "query":
						p = NewQueryPanel(a, "Query")
					case "report":
						p = NewXEventViewer(a, nil, "session", "", true)
					}
					if p != details {
						a.panels.SetActiveIndex(a.panels.AddPanel(p))
					}
					a.focusPanels()
					if explorerFocus {
						a.focusExplorer()
					}
					if got := slices.Contains(statusLabels(a), "ObjectExplorerDetails"); got != (panel != "details") {
						t.Fatalf("More details visible=%v while panel=%s", got, panel)
					}
					if panel != "details" {
						count := a.panels.Count()
						runStatusTestAction(t, a, "details")
						if a.panels.ActivePanel() != details || !a.panels.Focused() || a.panels.Count() != count {
							t.Fatal("More details did not focus the existing OED panel")
						}
						a.panels.SetActiveIndex(a.panels.FindIndex(func(candidate layout.Panel) bool { return candidate == p }))
					}
					a.hideExplorer()
					labels := statusLabels(a)
					if panel == "report" {
						if !slices.Equal(labels, []string{"Help", "Close", "NewQuery", "ObjectExplorerDetails", "Refresh", "Quit"}) {
							t.Fatalf("hiding Explorer changed the report footer: %v", labels)
						}
						runStatusTestAction(t, a, "details")
						if a.panels.ActivePanel() != details || !a.panels.Focused() ||
							details.currentNode != a.explorer.Selected() {
							t.Fatal("report OEDetails did not focus the same selected node")
						}
						return
					}
					if labels[len(labels)-2] != "ObjectExplorer" || labels[len(labels)-1] != "Quit" ||
						slices.Contains(labels, "ObjectExplorerDetails") {
						t.Fatalf("hidden Explorer actions = %v", labels)
					}
					runStatusTestAction(t, a, "explorer")
					if a.explorerHidden() || a.panels.Focused() || a.explorer.Selected() != details.currentNode {
						t.Fatal("Object Explorer did not reveal/focus the same selected node")
					}
				})
			}
		}
	})
}

func TestStatusConnectAndDisconnectInExplorer(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		a := newTestApp()
		sc := addTestConn(a, "owner")
		runStatusTestAction(t, a, "connect")
		if !a.connectDialog().Visible() {
			t.Fatal("Connect did not open the existing dialog")
		}
		a.connectDialog().Hide()
		runStatusTestAction(t, a, "disconnect")
		if sc.IsOpen() || len(a.connections) != 0 || a.explorer.Selected() != nil {
			t.Fatal("Disconnect did not close and remove its Explorer connection")
		}
	})
}

func TestStatusDetailsSecondActionEntersTheSelectedRow(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, run func(*testing.T, *App, string)) {
		for _, loaded := range []bool{false, true} {
			t.Run("loaded="+strconv.FormatBool(loaded), func(t *testing.T) {
				a, pane, folder := drillTree(t, drillObjs(), loaded)
				folder.Expanded = true
				a.panels.SetActiveIndex(a.panels.AddPanel(pane))
				a.focusPanels()
				pane.grid.SetSelectedCell(1, 0)
				if got := statusLabels(a); !slices.Equal(got[:5], []string{"Help", "Enter", "NewQuery", "Up", "Refresh"}) ||
					slices.Contains(got, "Connect") || slices.Contains(got, "Disconnect") {
					t.Fatalf("Details actions = %v", got)
				}
				run(t, a, "enter")
				if !loaded {
					if a.explorer.drill == nil {
						t.Fatal("footer Enter did not wait for the unloaded folder")
					}
					a.explorer.SetChildren(folder, drillChildren(drillObjs()))
				}
				if got := a.explorer.Selected(); got == nil || got.data.Name != "Beta" || got.data.Schema != "sales" {
					t.Fatal("footer Enter did not navigate to the typed selected row")
				}
			})
		}
	})
}

func TestStatusDetailsEnterAltTwoAndStaleUnloadedSelection(t *testing.T) {
	a, pane, folder := drillTree(t, drillObjs(), false)
	folder.Expanded = true
	a.menuBar = controls.NewMenuBar()
	a.panels.SetActiveIndex(a.panels.AddPanel(pane))
	a.focusPanels()
	a.statusMenuRect = core.Rect{W: 180, H: 1}
	s := tuikittest.NewScreen(180, 1)
	a.drawStatusMenu(s)
	if !strings.Contains(s.Row(0), "2Enter") {
		t.Fatal("second visible action is not Enter")
	}
	pane.grid.SetSelectedCell(1, 0)
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "2", tcell.ModAlt))
	if a.explorer.drill != nil {
		t.Fatal("stale footer Enter acted on a changed unloaded row")
	}
	a.drawStatusMenu(s)
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "2", tcell.ModAlt))
	a.explorer.SetChildren(folder, drillChildren(drillObjs()))
	if got := a.explorer.Selected(); got == nil || got.data.Name != "Beta" {
		t.Fatal("fresh Alt+2 did not enter the current row")
	}
}

func TestStatusQuitIsLastAndUsesUnsavedChangesConfirmation(t *testing.T) {
	for _, contextName := range []string{"explorer", "details", "query", "report"} {
		for _, path := range []string{"bar", "more-enter", "more-click"} {
			t.Run(contextName+"/"+path, func(t *testing.T) {
				a, _ := newStatusTestApp(t, 240, 30)
				qp := NewQueryPanel(a, "Unsaved")
				qp.editor.SetText("SELECT 1")
				queryIndex := a.panels.AddPanel(qp)
				switch contextName {
				case "explorer":
					a.focusExplorer()
				case "details":
					a.panels.SetActiveIndex(0)
					a.focusPanels()
				case "query":
					a.panels.SetActiveIndex(queryIndex)
					a.focusPanels()
				case "report":
					a.panels.SetActiveIndex(a.panels.AddPanel(NewXEventViewer(a, nil, "session", "", true)))
					a.focusPanels()
				}
				actions := a.statusActions()
				if actions[len(actions)-1].key != "quit" || actions[len(actions)-1].Label != "Quit" {
					t.Fatalf("Quit is not last: %v", statusLabels(a))
				}
				if path == "bar" {
					runStatusTestAction(t, a, "quit")
				} else {
					runStatusTestMoreAction(t, a, "quit", path)
				}
				if !a.confirmDialog().Visible() || qp.editor.Text() != "SELECT 1" {
					t.Fatal("Quit bypassed the existing unsaved-changes confirmation")
				}
			})
		}
	}
}

func TestStatusQuitWithoutPanelsClosesTheApplication(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, run func(*testing.T, *App, string)) {
		a := newTestApp()
		a.focusPanels()
		labels := statusLabels(a)
		if labels[len(labels)-1] != "Quit" {
			t.Fatal("empty context lost Quit")
		}
		run(t, a, "quit")
		if !a.wake.Closed() {
			t.Fatal("Quit did not close the empty application")
		}
	})
}

func TestStatusNewQueryInEveryApplicableContext(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		for _, contextName := range []string{"explorer", "query", "details", "disconnected details", "report", "refreshable report"} {
			t.Run(contextName, func(t *testing.T) {
				a := newTestApp()
				sc, _ := newGConn(t)
				// Reject before dialing; the test verifies the chosen target, not a network login.
				sc.Opts = config.Connection{Server: "selected", AuthMethod: config.AuthMethod(-1)}
				addTestConnOf(a, sc)
				selected := a.explorer.Selected()
				selected.data.DBName = "selected_db"
				switch contextName {
				case "query":
					a.panels.AddPanel(NewQueryPanel(a, "Existing query"))
					a.focusPanels()
				case "details", "disconnected details":
					d := a.newDetailBrowser()
					d.currentNode = selected
					selected.data.DBName = "displayed_db"
					a.panels.AddPanel(d)
					a.focusPanels()
					if contextName == "disconnected details" {
						d.currentNode = nil
					}
				case "report":
					a.panels.AddPanel(NewXEventViewer(a, nil, "session", "", true))
					a.focusPanels()
				case "refreshable report":
					a.panels.AddPanel(NewQueryStorePanel(a, nil, "selected_db", ""))
					a.focusPanels()
				}
				before := a.panels.Count()
				label := "NewQuery"
				if contextName == "query" {
					label = "New"
				}
				actions := a.statusActions()
				index := slices.IndexFunc(actions, func(action statusAction) bool {
					return action.key == "new"
				})
				if index != 2 {
					t.Fatalf("New Query button = %d in %s, want 3", index+1, contextName)
				}
				action := actions[index]
				if action.Label != label {
					t.Fatalf("new-query action = %q in %s, want %q", action.Label, contextName, label)
				}
				runStatusTestAction(t, a, "new")
				qp, ok := a.panels.ActivePanel().(*QueryPanel)
				if !ok || a.panels.Count() != before+1 || !a.panels.Focused() {
					t.Fatal("New Query did not create and focus one query panel")
				}
				if qp.editor.Text() != "" {
					t.Fatal("New Query copied content instead of opening a blank editor")
				}
				if contextName == "disconnected details" {
					if qp.conn != nil || qp.connectingTo != "" {
						t.Fatal("disconnected Details silently used an unrelated Explorer connection")
					}
				} else {
					if qp.connectingTo != "selected" || qp.connectingDB != selected.data.DBName {
						t.Fatalf("New Query target = %q/%q", qp.connectingTo, qp.connectingDB)
					}
					drainUntil(t, a, func() bool { return qp.connectingTo == "" }, "rejected test connection")
				}
				qp.Close()
			})
		}
	})
}

func TestStatusQueryExecuteSelectionPlanAndStop(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		for _, key := range []string{"execute", "execute-selection", "estimated", "stop"} {
			t.Run(key, func(t *testing.T) {
				a := newTestApp()
				result := fakeResponse{match: "SELECT 1", cols: 1, rows: [][]driver.Value{{int64(1)}}}
				if key == "estimated" {
					result.rows = [][]driver.Value{{testPlanXML}}
					result.colNames = []string{"Microsoft SQL Server 2005 XML Showplan"}
				}
				qp, inst := hostedSessionPanel(t, a, 0,
					fakeResponse{match: "SET SHOWPLAN_XML"}, result)
				defer qp.Close()
				a.focusPanels()
				qp.editor.SetText("SELECT 1")
				if key == "execute-selection" {
					qp.editor.SetText("SELECT 99\nSELECT 1\nSELECT 100")
					qp.editor.SelectRange(1, 0, 1, len("SELECT 1"))
				}
				if key == "stop" {
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					qp.executing, qp.cancel = true, cancel
					runStatusTestAction(t, a, key)
					if ctx.Err() != context.Canceled {
						t.Fatal("Stop did not cancel its query")
					}
					qp.executing = false
					return
				}
				runStatusTestAction(t, a, key)
				drainUntil(t, a, func() bool { return !qp.executing }, "query status action")
				if len(inst.Reads("SELECT 1")) != 1 {
					t.Fatal("query action did not execute on its query session")
				}
				if key == "execute-selection" && (len(inst.Reads("SELECT 99")) != 0 || len(inst.Reads("SELECT 100")) != 0) {
					t.Fatal("Execute Selection also executed unselected statements")
				}
				if key == "estimated" {
					if !qp.planTabActive() || qp.planView.Plan() == nil || !sentStatement(inst, "SET SHOWPLAN_XML ON") {
						t.Fatal("EstPlan did not install the requested execution plan")
					}
					if a.actualPlanEnabled || a.liveStatsEnabled || a.metaEnabled {
						t.Fatal("estimated-plan footer action changed persistent query toggles")
					}
				} else if qp.result == nil || qp.result.HasErrors() || len(qp.result.Sets) != 1 {
					t.Fatal("Execute did not deliver its result")
				}
			})
		}
	})
}

func TestStatusReconnectUsesCurrentDatabaseAndIdleGate(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		a := newTestApp()
		qp, _ := hostedSessionPanel(t, a, 0)
		defer qp.Close()
		a.focusPanels()
		qp.database = "current_db"
		qp.conn.Opts.AuthMethod = config.AuthMethod(-1)
		old := qp.conn
		for _, state := range []string{"executing", "connecting"} {
			qp.executing = state == "executing"
			if state == "connecting" {
				qp.connectingTo = "pending"
			}
			runStatusTestAction(t, a, "reconnect")
			if !old.IsOpen() {
				t.Fatal("disabled Reconnect closed the query session")
			}
		}
		qp.executing, qp.connectingTo = false, ""
		runStatusTestAction(t, a, "reconnect")
		if old.IsOpen() || qp.session != nil || qp.connectingTo != "fake" || qp.connectingDB != "current_db" {
			t.Fatal("Reconnect did not end the old session and redial the current database")
		}
		drainUntil(t, a, func() bool { return qp.connectingTo == "" }, "rejected reconnect")
	})
}

func TestStatusSaveAndCloseUseExistingFileAndUnsavedFlows(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		a := newTestApp()
		qp := NewQueryPanel(a, "Query")
		a.panels.AddPanel(qp)
		a.focusPanels()
		qp.editor.SetText("SELECT 1")
		runStatusTestAction(t, a, "close")
		if !a.confirmDialog().Visible() || !a.panelHosted(qp) {
			t.Fatal("Close discarded unsaved text without prompting")
		}
		answer(a, 2)
		if !a.panelHosted(qp) {
			t.Fatal("cancelling Close removed the query")
		}
		runStatusTestAction(t, a, "save")
		if !a.fileDialog().Visible() {
			t.Fatal("first Save did not ask for a path")
		}
		path := filepath.Join(t.TempDir(), "status.sql")
		a.fileDialog().OnChoose(path)
		a.fileDialog().Hide()
		for _, sql := range []string{"SELECT 1", "SELECT 2"} {
			qp.editor.SetText(sql)
			runStatusTestAction(t, a, "save")
			data, err := os.ReadFile(path)
			if err != nil || string(data) != sql || qp.Dirty() {
				t.Fatalf("Save contents=%q dirty=%v err=%v", data, qp.Dirty(), err)
			}
		}
		runStatusTestAction(t, a, "close")
		if a.panelHosted(qp) {
			t.Fatal("Close did not remove the clean query")
		}
	})
}

func TestStatusExplorerRefreshInvalidatesSelectedSubtree(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		st := newReloadTree(t)
		st.logins.Expanded = false
		details := st.a.detailBrowser
		st.a.detailBrowser = nil
		st.a.explorer.tree.Select(st.logins)
		st.a.detailBrowser = details
		st.a.detailBrowser.cache[st.logins] = &detailResult{}
		old := st.alice
		runStatusTestAction(t, st.a, "refresh")
		if !old.Retired() {
			t.Fatal("Explorer Refresh did not release its selected folder's old children")
		}
		if _, cached := st.a.detailBrowser.cache[st.logins]; cached {
			t.Fatal("Explorer Refresh retained stale Details")
		}
	})
}

func TestStatusDetailsRefreshTargetsDisplayedNode(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		a := newTestApp()
		sc, inst := newGConn(t)
		inst.Rescript([]fakeResponse{{match: "", err: errors.New("test read unavailable")}})
		addTestConnOf(a, sc)
		root := a.explorer.Selected()
		node := &explorerNode{label: "alice", data: nodeData{Type: NodeLogin, Name: "alice"}}
		a.explorer.SetChildren(root, []*explorerNode{node})
		d := a.newDetailBrowser()
		d.currentNode = node
		d.cache[node] = &detailResult{cols: []string{"Property", "Value"}, rows: [][]string{{"old", "old"}}}
		d.cache[root] = &detailResult{}
		a.detailBrowser = d
		a.panels.AddPanel(d)
		a.focusPanels()
		runStatusTestAction(t, a, "refresh")
		drainUntil(t, a, d.run.Idle, "Details refresh")
		if d.currentNode != node || len(inst.Queries()) == 0 {
			t.Fatal("Details Refresh did not read its displayed object")
		}
		if _, cached := d.cache[root]; !cached {
			t.Fatal("Details Refresh invalidated the unrelated Explorer selection")
		}
		d.Close()
	})
}

func TestStatusPropertiesOpensTheCorrectObjectDialog(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		for _, inDetails := range []bool{false, true} {
			t.Run(map[bool]string{false: "explorer", true: "details"}[inDetails], func(t *testing.T) {
				a := newTestApp()
				responses := append(tablePropertiesResponses(), fakeResponse{match: "", err: errors.New("optional metadata unavailable")})
				sc, inst := newGConn(t, tablePropertiesResponses()...)
				inst.Rescript(responses)
				addTestConnOf(a, sc)
				root := a.explorer.Selected()
				node := &explorerNode{label: idxTable, data: nodeData{
					Type: NodeTable, DBName: idxDatabase, Schema: idxSchema, Name: idxTable,
				}}
				a.explorer.SetChildren(root, []*explorerNode{node})
				root.Expanded = true
				a.explorer.rebuild()
				if inDetails {
					d := a.newDetailBrowser()
					d.currentNode = root
					a.panels.AddPanel(d)
					d.SetBounds(0, 0, 80, 20)
					d.showRows([]string{"Name"}, [][]string{{"display text is not an identity"}}, []nodeData{node.data})
					a.focusPanels()
				} else {
					a.explorer.tree.Select(node)
				}
				runStatusTestAction(t, a, "properties")
				dialog := a.propDialog()
				drainUntil(t, a, func() bool { return len(dialog.pageRuns) == 0 }, "Properties page")
				if !dialog.Visible() || dialog.sc != sc || dialog.database != idxDatabase ||
					len(inst.Reads("t.lock_escalation_desc")) == 0 {
					t.Fatal("Properties did not open/read the selected table's existing dialog")
				}
				dialog.Hide()
			})
		}
	})
}

func TestStatusExplorerActivityMonitorRaisesCorrectExistingMonitor(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		a := newTestApp()
		sc, _ := newGConn(t)
		addTestConnOf(a, sc)
		monitor := NewActivityMonitor(a, sc)
		defer monitor.Close()
		a.panels.AddPanel(monitor)
		a.focusExplorer()
		before := a.panels.Count()
		runStatusTestAction(t, a, "activity")
		if a.panels.ActivePanel() != monitor || a.panels.Count() != before || !a.panels.Focused() {
			t.Fatal("Activity Monitor did not raise the owning server's existing monitor")
		}
	})
}

func TestStatusEveryReportRefreshAndClose(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		for _, kind := range []string{"query store", "log", "policy history", "policy evaluation", "activity", "replication", "availability", "target", "live"} {
			t.Run(kind, func(t *testing.T) {
				a := newTestApp()
				var panel layout.Panel
				var refreshed func() bool
				switch kind {
				case "query store":
					p := NewQueryStorePanel(a, nil, "db", "")
					p.grid.SetData([]string{"old"}, [][]string{{"old"}})
					panel, refreshed = p, func() bool { return p.grid.Status() == "Not connected" }
				case "log":
					p := NewLogViewer(a, nil, gosmo.ErrorLogSQLServer, 0)
					p.entries = testLogEntries()
					panel, refreshed = p, func() bool { return len(p.entries) == 0 && p.Grid.Status() == "Not connected" }
				case "policy history":
					p := NewPolicyHistoryPanel(a, nil, "")
					p.entries = policyHistoryRows(testPolicyHistory(), nil, false)
					panel, refreshed = p, func() bool { return len(p.entries) == 0 && p.Grid.Status() == "Not connected" }
				case "policy evaluation":
					p := NewPolicyEvaluationPanel(a, nil)
					p.chosen, p.entries = []string{"p"}, []*policyEvaluationRow{{name: "p", outcome: policyNoTargets}}
					panel, refreshed = p, func() bool { return len(p.entries) == 0 && p.Grid.Status() == "Not connected" }
				case "activity":
					p := NewActivityMonitor(a, nil)
					runner := &fabricRunnerTest{}
					p.act.runner, p.act.started, p.act.collecting = runner, true, true
					p.act.status = "ready"
					panel, refreshed = p, func() bool { return runner.triggers == 1 }
				case "replication":
					p := NewReplicationMonitorPanel(a, nil)
					panel, refreshed = p, func() bool { return p.snap.note == "Not connected" }
				case "availability":
					p := &AGDashboard{
						app: a, kick: make(chan struct{}, 1),
						topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid(),
					}
					panel, refreshed = p, func() bool { return len(p.kick) == 1 }
				case "target", "live":
					p := NewXEventViewer(a, nil, "session", "ring_buffer", kind == "live")
					panel = p
					if kind == "target" {
						sc, inst := newGConn(t)
						inst.Rescript([]fakeResponse{{match: "", err: errors.New("target unavailable")}})
						p.conn = sc
						p.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("old", 1)}})
						refreshed = func() bool { return !p.feed.running && len(p.shown) == 0 && p.feed.err != nil }
					}
				}
				a.panels.AddPanel(panel)
				a.focusPanels()
				if got := statusLabels(a); !slices.Equal(got, []string{"Help", "Close", "NewQuery", "ObjectExplorerDetails", "Refresh", "Quit"}) {
					t.Fatalf("%s report footer = %v", kind, got)
				}
				if kind == "live" {
					refresh := a.statusActions()[4]
					if refresh.Enabled == nil || refresh.Enabled() || refresh.Action != nil {
						t.Fatal("live feed must keep the standard Refresh slot disabled")
					}
				} else {
					runStatusTestAction(t, a, "refresh")
					drainUntil(t, a, refreshed, kind+" refresh")
				}
				runStatusTestAction(t, a, "close")
				if a.panelHosted(panel) {
					t.Fatal("report Close did not remove its own panel")
				}
			})
		}
	})
}
