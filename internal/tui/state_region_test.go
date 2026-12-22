package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func TestDialogStateRegionsKeepWrappedErrorsAboveButtons(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	for paletteIndex, palette := range []theme.Palette{theme.Default, theme.MCRetro} {
		theme.SetPalette(palette)
		for _, budget := range []int{0, 1, 2, 4} {
			t.Run(fmt.Sprintf("palette=%d/rows=%d", paletteIndex, budget), func(t *testing.T) {
				for _, backup := range []bool{false, true} {
					s := tuikittest.NewScreen(100, 40)
					var form *propsheet.FormDialog
					var draw func(tcell.Screen)
					msg := strings.Repeat("server error details ", 30)
					if backup {
						d := withScreen(NewBackupDialog(nil), s)
						form, draw = d.FormDialog, d.Draw
						d.setStatusMsg(msg, true)
					} else {
						d := withScreen(NewRestoreDialog(nil), s)
						form, draw = d.FormDialog, d.Draw
						d.setStatusMsg(msg, true)
					}
					form.StatusRows = budget
					form.Show()
					draw(s)
					bottom, left, width := form.ButtonRowY()-1, form.InnerRect().X+1, form.InnerRect().W-2
					if budget == 0 {
						if s.RowOf("Status:") >= 0 {
							t.Fatal("zero-row status overwrote the form")
						}
						continue
					}
					if !strings.HasPrefix(s.Text(left, bottom-budget, width), "Status: server") ||
						!strings.HasSuffix(s.Text(left, bottom-1, width), "\u2026") {
						t.Fatalf("wrapped error was lost or truncated without a marker:\n%s", s.Snapshot())
					}
					if s.StyleAt(left, bottom-1) != theme.StyleDialogError() ||
						s.StyleAt(left, bottom) == theme.StyleDialogError() ||
						form.Form.Bounds().Bottom() != bottom-budget {
						t.Fatal("status escaped its budget or lost its live error style")
					}
				}
			})
		}
	}
}

func TestRestoreFilesStatusKeepsOneRow(t *testing.T) {
	s := tuikittest.NewScreen(100, 40)
	d := withScreen(NewRestoreDialog(newTestApp()), s)
	d.show(nil, "AppDB")
	d.enterFilesMode()
	d.setStatusMsg(strings.Repeat("Invalid location ", 20), true)
	d.Draw(s)
	y := d.ButtonRowY() - 2
	left := d.InnerRect().X + 1
	if s.RowOf("Status: Invalid location") != y ||
		!strings.Contains(s.Text(left, y, d.InnerRect().W-2), "\u2026") ||
		s.StyleAt(left, y-1) == theme.StyleDialogError() ||
		s.RowOf("[ Back ]") != d.ButtonRowY() {
		t.Fatalf("Files status did not fit above its own action row:\n%s", s.Snapshot())
	}
}

func TestConnectStateRegionDoesNotOverwriteSplitButtons(t *testing.T) {
	for _, width := range []int{120, 80, 45} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			d := twoPaneConnectDialog(t)
			s := tuikittest.NewScreen(width, 40)
			d.app.setScreen(s)
			withScreen(d, s)
			d.Relayout()
			d.Draw(s)
			layout := d.ButtonGroup().Layout()
			before := make([]rune, width)
			for x := range width {
				before[x] = s.RuneAt(x, layout.RightY)
			}
			d.connecting = true
			d.connectStarted = time.Now()
			d.connectLabel = strings.Repeat("Signing in ", 30)
			d.Draw(s)
			for x, want := range before {
				if x >= layout.GapX && x < layout.GapX+layout.GapW {
					continue
				}
				if got := s.RuneAt(x, layout.RightY); got != want {
					t.Fatalf("status changed a button/outside-gap cell at %d: %q -> %q", x, want, got)
				}
			}
			if layout.GapW > 10 && !strings.Contains(s.Text(layout.GapX, layout.RightY, layout.GapW), "Signing") {
				t.Fatal("status did not appear in the actual free gap")
			}
		})
	}
}

func TestRestoreInspectEmptyKeepsItsBackButtonVisible(t *testing.T) {
	d, _ := restoreDialogOnScreen(t)
	s := tuikittest.NewScreen(100, 40)
	withScreen(d, s)
	d.mode = restoreModeInspect
	d.headers = nil
	d.setModeButtons()
	d.Draw(s)
	if !strings.Contains(s.Snapshot(), "No backup sets on this device.") ||
		!strings.Contains(s.Snapshot(), "[ Back ]") {
		t.Fatalf("empty inspection stranded the dialog without its footer:\n%s", s.Snapshot())
	}

}

func TestRestoreInspectCountsOmittedFilesAndShowsTheExactFit(t *testing.T) {
	d, _ := restoreDialogOnScreen(t)
	s := tuikittest.NewScreen(100, 40)
	withScreen(d, s)
	d.mode = restoreModeInspect
	d.headers = []*gosmo.BackupHeader{hdr(1, "P20_metadata")}
	d.setModeButtons()
	for i := range 30 {
		file := bfile(fmt.Sprintf("P20_file_%02d", i), "", "D")
		file.FileGroupName = "PRIMARY"
		d.files = append(d.files, file)
	}
	d.Draw(s)
	fileTop := -1
	for y := range 40 {
		if strings.Contains(s.Row(y), "Files Included") {
			fileTop = y + 2
			break
		}
	}
	if fileTop < 0 || !strings.Contains(s.Snapshot(), "Database      : P20_metadata") ||
		!strings.Contains(s.Snapshot(), "[ Back ]") {
		t.Fatalf("inspection lost metadata, file heading or footer:\n%s", s.Snapshot())
	}
	available := d.ButtonRowY() - 2 - fileTop
	if available < 2 || available >= len(d.files) {
		t.Fatalf("fixture no longer exercises visible and omitted files: %d rows", available)
	}
	left := d.InnerRect().X + 1
	for row := range available - 1 {
		if !strings.HasPrefix(s.Text(left, fileTop+row, 28), d.files[row].LogicalName) {
			t.Fatalf("visible file %d was lost or reordered:\n%s", row, s.Snapshot())
		}
	}
	want := fmt.Sprintf("... and %d more", len(d.files)-(available-1))
	if !strings.Contains(s.Row(fileTop+available-1), want) ||
		s.StyleAt(left, fileTop+available-1) != theme.StyleDialogDim() {
		t.Fatalf("omitted count excluded the displaced final record:\n%s", s.Snapshot())
	}
	d.files = d.files[:available]
	s.Clear()
	d.Draw(s)
	if strings.Contains(s.Snapshot(), "... and") ||
		!strings.HasPrefix(s.Text(left, fileTop+available-1, 28), d.files[available-1].LogicalName) ||
		!strings.Contains(s.Snapshot(), "[ Back ]") {
		t.Fatalf("exact-fit file list lost its final record or footer:\n%s", s.Snapshot())
	}
}

func TestAGStateRegionsKeepPausedErrorAndInstalledTimestamp(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	at := time.Date(2026, 12, 18, 12, 34, 56, 0, time.Local)
	for _, all := range []bool{false, true} {
		d := &AGDashboard{
			agName: "AAG1", conn: &db.ServerConn{},
			snap:     agSnapshot{group: &gosmo.AvailabilityGroup{Name: "AAG1"}, at: at},
			err:      errors.New("refresh denied"),
			deferred: &agReading{snap: agSnapshot{at: at.Add(time.Hour)}},
		}

		if all {
			d.agName, d.snap.allGroup = "", true
		}
		d.paused.Store(true)
		d.rect.X, d.rect.Y, d.rect.W, d.rect.H = 1, 1, 180, 8
		for _, palette := range []theme.Palette{theme.Default, theme.Light, theme.MCRetro, theme.Classic, theme.Norton} {
			theme.SetPalette(palette)
			s := tuikittest.NewScreen(185, 12)
			d.drawHeader(s)
			if !strings.Contains(s.Row(1), "Refreshed 12:34:56   PAUSED") ||
				strings.Contains(s.Row(1), "13:34:56") ||
				!strings.Contains(s.Row(3), "Last refresh failed, showing the previous reading: refresh denied") {
				t.Fatalf("pause/error/deferred data hid the accepted reading:\n%s", s.Snapshot())
			}
			if s.StyleAt(2, 3) != theme.StylePanel().Foreground(theme.Active().Error) {
				t.Fatal("AG warning lost its live error style")
			}
			if d.snap.at != at {
				t.Fatal("presentation advanced the installed success timestamp")
			}
		}
	}
}
