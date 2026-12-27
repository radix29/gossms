package tui

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/radix29/gokit/fileutil"
	"github.com/radix29/gokit/textenc"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
)

// app_panel_actions.go opens what the File menu opens: a query panel, a query
// file, a .sqlplan, and the saving of a plan back out again. Closing and
// quitting are in app_panel_close.go, the query actions themselves in
// app_query_actions.go, the other panels in app_show_panels.go and the
// property dialogs in app_show_properties.go.

// nextQueryTitle numbers a new untitled query panel: Q1, Q2, … — short, so more
// tabs fit. A panel opened from a file is retitled with the file's name.
func (a *App) nextQueryTitle() string {
	a.queryPanelCnt++
	return fmt.Sprintf("Q%d", a.queryPanelCnt)
}

func (a *App) newQueryPanel() {
	qp := NewQueryPanel(a, a.nextQueryTitle())
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	if sc, database := a.selectedConnTarget(); sc != nil {
		a.connectForQueryPanel(qp, sc, database, nil)
	}
}

// newQueryPanelForConn opens a query panel with its own connection cloned from
// sc, in the given database context ("" = the connection's default).
func (a *App) newQueryPanelForConn(sc *db.ServerConn, database string) {
	qp := NewQueryPanel(a, a.nextQueryTitle())
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	if sc != nil {
		a.connectForQueryPanel(qp, sc, database, nil)
	}
}

func (a *App) openQueryWithText(sc *db.ServerConn, database, text string) {
	a.openQueryWithTextThen(sc, database, text, nil)
}

// openQueryWithTextAndExecute is openQueryWithText plus an immediate run, for
// actions like "View Backup History" that hand the user a live result set
// rather than a query to review. A nil sc opens the panel disconnected.
func (a *App) openQueryWithTextAndExecute(sc *db.ServerConn, database, text string) {
	var qp *QueryPanel
	qp = a.openQueryWithTextThen(sc, database, text, func() { qp.executeGenerated(text) })
	// SetText normalizes tabs before the asynchronous completion uses this snapshot.
	text = qp.editor.Text()
}

// openQueryWithTextThen is openQueryWithText running onConnected (if not nil)
// once the panel's connection is up. A status message meant to outlast the
// open goes there: set before, the connect's own "Connected to …" replaces it.
func (a *App) openQueryWithTextThen(sc *db.ServerConn, database, text string, onConnected func()) *QueryPanel {
	qp := NewQueryPanel(a, a.nextQueryTitle())
	qp.editor.SetText(text)
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	if sc != nil && sc.IsOpen() {
		a.connectForQueryPanel(qp, sc, database, onConnected)
	}
	return qp
}

// openQueryFile runs File > Open: prompts for a path and loads its content into
// a new query panel, never the active one, as SSMS does. The panel's title then
// tracks the file's name. A .sqlplan opens in a plan panel instead, and a file
// whose bytes sniff as a picture in a picture panel. Several files can be
// picked at once (Ctrl+click, Shift+click, Ctrl+A); each opens in its own
// panel or raises the panel already showing it, and the last one opened or
// raised is active. More than manyFilesToOpen ask first (openChosenFiles).
func (a *App) openQueryFile() {
	a.fileDialog().ShowOpenMulti("Open Query File", a.scriptFolder(), a.openChosenFiles)
}

// scriptFolder is where File > Open and a new query's first Save start: the
// Options setting, or "" (the working directory) when it is unset or no longer
// an existing directory.
func (a *App) scriptFolder() string {
	if dir, ok := scriptFolderPath(a.cfg.SQLScriptFolder); ok {
		return dir
	}
	return ""
}

// manyFilesToOpen is the most files File > Open opens without asking: each
// query panel holds its own server session, so a Ctrl+A in a big folder
// should not open hundreds of them on one Enter.
const manyFilesToOpen = 20

// openChosenFiles is File > Open's choice: openPaths, after a confirmation
// (No focused, so the Enter that chose them cannot also confirm) when there
// are more than manyFilesToOpen.
func (a *App) openChosenFiles(paths []string) {
	if len(paths) <= manyFilesToOpen {
		a.openPaths(paths)
		return
	}
	a.confirmDialog().ShowConfirmDefaultNo("Open Files",
		fmt.Sprintf("Open %d files? Each opens in its own panel, and each query panel holds its own server session.", len(paths)),
		func(ok bool) {
			if ok {
				a.openPaths(paths)
			}
		})
}

// openPaths opens every chosen file as openPath does. With more than one,
// the status line then counts them, the ones already open, the first
// failure and the files not valid UTF-8, whose warnings the next file's
// "Opened" would otherwise overwrite.
func (a *App) openPaths(paths []string) {
	if len(paths) == 1 {
		a.openPath(paths[0])
		return
	}
	var firstErr error
	var firstLossy string
	opened, already, lossy := 0, 0, 0
	stats := fileStats{}
	for _, p := range paths {
		if a.activateOpenFile(p, stats) {
			already++
			continue
		}
		data, stamp, err := readFileStamped(p)
		if err != nil {
			firstErr = cmp.Or(firstErr, err)
			continue
		}
		_, isLossy, err := a.openFileData(p, data, stamp)
		if err != nil {
			firstErr = cmp.Or(firstErr, err)
			continue
		}
		opened++
		if isLossy {
			lossy++
			firstLossy = cmp.Or(firstLossy, filepath.Base(p))
		}
	}
	msg := fmt.Sprintf("Opened %d of %d files", opened, len(paths))
	switch {
	case opened == len(paths):
		msg = fmt.Sprintf("Opened %d files", opened)
	case already == len(paths):
		msg, already = fmt.Sprintf("%d files already open", already), 0
	}
	if already > 0 {
		msg += fmt.Sprintf("; %d already open", already)
	}
	if firstErr != nil {
		msg += fmt.Sprintf("; open failed: %v", firstErr)
	}
	// The one warning a lossy decode gets is the status line openFileData
	// set, which this summary replaces: carry it over.
	if lossy > 0 {
		msg += fmt.Sprintf("; %d not valid UTF-8 (first %s): %s", lossy, firstLossy, lossyWarning)
	}
	a.setStatus(msg)
}

// activateOpenFile switches to the panel already showing path, if any, so
// opening a file twice never gives it a second editor (whose saves would
// overwrite each other). It reports whether there was one. stats is shared
// by one File > Open's files, so each file is stat'ed once per Open, not
// once per open panel per chosen file.
func (a *App) activateOpenFile(path string, stats fileStats) bool {
	i := a.panelShowingFile(path, stats, nil)
	if i < 0 {
		return false
	}
	a.panels.SetActiveIndex(i)
	a.focusPanels()
	return true
}

// panelShowingFile returns the index of the panel other than except that shows
// path, -1 for none.
func (a *App) panelShowingFile(path string, stats fileStats, except layout.Panel) int {
	same := sameFileAs(path, stats)
	return a.panels.FindIndex(func(p layout.Panel) bool {
		if p == except {
			return false
		}
		var open string
		switch p := p.(type) {
		case *QueryPanel:
			open = p.filePath
		case *PlanPanel:
			open = p.filePath
		case *PicturePanel:
			open = p.filePath
		}
		return open != "" && same(open)
	})
}

// refuseSaveOverOpenFile reports, with an alert, that path is open in a panel
// other than saving, whose next save would overwrite what is about to be written
// there. Every save to a path the user chose asks it first; saving is nil when
// the written text is not the panel's own document (a query panel's plan), so
// that panel's file is protected too.
func (a *App) refuseSaveOverOpenFile(path string, saving layout.Panel) bool {
	i := a.panelShowingFile(path, fileStats{}, saving)
	if i < 0 {
		return false
	}
	a.alertDialog().ShowAlert("File Is Open",
		fmt.Sprintf("Not saved: %s is open in the panel %q. Close that panel first, or save under another name.",
			path, a.panels.PanelAt(i).Title()))
	return true
}

// sameFileAs returns a test for whether another path names the same file as
// path: the same cleaned path, or (another spelling, a case-insensitive
// filesystem, a link) os.SameFile. This runs on the UI goroutine against
// every open panel's file, so a file is stat'ed only when needed and once
// (stats), and a panel's file only on path's own volume (mayBeSameFile): a
// panel opened from a share now unreachable must not stall every File >
// Open for the network timeout.
func sameFileAs(path string, stats fileStats) func(other string) bool {
	path = filepath.Clean(path)
	return func(other string) bool {
		other = filepath.Clean(other)
		if other == path {
			return true
		}
		if !mayBeSameFile(path, other) {
			return false
		}
		info := stats.stat(path)
		if info == nil {
			return false
		}
		oi := stats.stat(other)
		return oi != nil && os.SameFile(info, oi)
	}
}

// fileStats caches os.Stat by cleaned path, nil for a failed stat, for the
// length of one File > Open. On Windows the cached FileInfo also keeps the
// file ID os.SameFile opens the file to read.
type fileStats map[string]os.FileInfo

func (s fileStats) stat(path string) os.FileInfo {
	info, ok := s[path]
	if !ok {
		info, _ = os.Stat(path)
		s[path] = info
	}
	return info
}

// mayBeSameFile reports whether two different paths could still name one
// file: only when on one volume (drive or UNC share, compared ignoring
// case; on POSIX, where there are none, always).
func mayBeSameFile(a, b string) bool {
	return strings.EqualFold(filepath.VolumeName(a), filepath.VolumeName(b))
}

// openPath is File > Open's body once a path is chosen, and what a file named
// on the command line opens through (OpenAtStartup). It returns the query
// panel it opened, nil for a plan, a picture or a failed read. A file
// already open is not read again: its panel becomes the active one (and is
// returned when it is a query panel).
func (a *App) openPath(path string) *QueryPanel {
	if a.activateOpenFile(path, fileStats{}) {
		a.setStatus("Already open: " + path)
		qp, _ := a.panels.ActivePanel().(*QueryPanel)
		return qp
	}
	data, stamp, err := readFileStamped(path)
	if err != nil {
		a.setStatus(fmt.Sprintf("Open failed: %v", err))
		return nil
	}
	qp, _, _ := a.openFileData(path, data, stamp)
	return qp
}

// lossyWarning is what the status line adds for a file that is not valid
// UTF-8, opened alone or among several.
const lossyWarning = "unreadable bytes shown as � (File > Reopen as Windows-1252)"

// openFileData is openPath once the file is read: a plan, a picture or a
// query panel by its content. lossy reports text that is not valid UTF-8,
// which saving rewrites. stamp is the file's as it was read. The error is a plan that does not parse, which
// opens nothing.
func (a *App) openFileData(path string, data []byte, stamp fileStamp) (qp *QueryPanel, lossy bool, err error) {
	if strings.EqualFold(filepath.Ext(path), sqlPlanExt) {
		return nil, false, a.openPlanFile(path, data)
	}
	// By content, never by extension: a picture saved as .bin, or a
	// renamed .sql that is really a PNG, is still a picture.
	if _, ok := sniffPicture(data[:min(len(data), pictureSniffLen)]); ok {
		a.openPictureFile(path, data)
		return nil, false, nil
	}
	qp = NewQueryPanel(a, a.nextQueryTitle())
	text, enc, eol, lossy := decodeTextFile(data)
	// Before the text: only SQL has code tabs to expand.
	if l, ok := format.LanguageForExt(filepath.Ext(path)); ok && l != format.LangSQL {
		qp.setLanguage(l)
	}
	qp.editor.SetText(text)
	// Read back from the editor, never from text: SetText expands code tabs, so
	// seeding savedText from the source marks a file indented with tabs
	// dirty the moment it opens, and closing it then prompts to save,
	// rewriting a file the user never touched.
	qp.markSaved()
	qp.filePath, qp.fileStamp = path, stamp
	qp.fileEnc, qp.fileEOL, qp.fileLossy = enc, eol, lossy
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	if lossy {
		// The path last: the status bar cuts a long line's end.
		a.setStatus("Not valid UTF-8: " + lossyWarning + ". Opened " + path)
	} else {
		a.setStatus("Opened " + path)
	}
	if sc, database := a.selectedConnTarget(); sc != nil {
		a.connectForQueryPanel(qp, sc, database, nil)
	}
	return qp, lossy, nil
}

// canReopenAsWindows1252 gates File > Reopen as Windows-1252: a file read as
// UTF-8 without a byte-order mark, the one kind whose encoding is an assumption.
func (a *App) canReopenAsWindows1252() bool {
	qp := a.activeQueryPanel()
	return qp != nil && qp.filePath != "" && qp.fileEnc == textenc.UTF8
}

// reopenAsWindows1252 reads the active panel's file again as Windows-1252, which
// Save then writes it back in. The encoding is only ever the user's pick: a wrong
// guess would run or rewrite a script nobody wrote. Unsaved changes are asked
// about first (No focused).
func (a *App) reopenAsWindows1252() {
	if !a.canReopenAsWindows1252() {
		return
	}
	qp := a.activeQueryPanel()
	reopen := func() {
		path := qp.filePath
		data, stamp, err := readFileStamped(path)
		if err != nil {
			a.setStatus(fmt.Sprintf("Reopen failed: %v", err))
			return
		}
		if _, enc, _ := textenc.Decode(data); enc != textenc.UTF8 {
			a.setStatus("Not reopened: the file now has a byte-order mark, which says it is Unicode")
			return
		}
		text := textenc.DecodeWindows1252(data)
		qp.editor.SetText(text)
		qp.markSaved()
		qp.fileStamp = stamp
		qp.fileEnc, qp.fileEOL, qp.fileLossy = textenc.Windows1252, textenc.DetectEOL(text), false
		a.setStatus("Reopened as Windows-1252 (Save keeps it): " + path)
	}
	if !qp.Dirty() {
		reopen()
		return
	}
	a.confirmDialog().ShowConfirmDefaultNo("Reopen as Windows-1252",
		qp.Title()+" has unsaved changes. Discard them and read the file again?",
		func(ok bool) {
			if ok {
				reopen()
			}
		})
}

// OpenAtStartup names a file for Run to open before its first frame: what
// `gossms <file>.sql` and a double-clicked .sql (the MSIX package's file type
// association) start with. Call it before Run.
func (a *App) OpenAtStartup(path string) {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	a.startupPath = path
}

// openStartupFile is Run's half of OpenAtStartup. No server is connected yet,
// so the panel opens disconnected and waits in startupPanel for the Connect
// dialog Run shows next: the first connect made there connects it too, as
// SSMS connects a double-clicked script's window once the user signs in.
func (a *App) openStartupFile() {
	if a.startupPath == "" {
		return
	}
	a.startupPanel = a.openPath(a.startupPath)
}

// connectStartupPanel gives the panel openStartupFile opened its own
// connection cloned from sc, the first server connected, once. A panel closed
// or connected by hand in the meantime is left alone.
func (a *App) connectStartupPanel(sc *db.ServerConn) {
	qp := a.startupPanel
	if qp == nil {
		return
	}
	a.startupPanel = nil
	if !a.panelHosted(qp) || qp.conn != nil || qp.connectingTo != "" {
		return
	}
	a.connectForQueryPanel(qp, sc, "", nil)
}

// openPictureFile shows an already-read picture file in its own PicturePanel,
// titled with the file's name. Like a picture cell it has no connection, and
// Save writes back to the file it came from.
func (a *App) openPictureFile(path string, data []byte) {
	pp := NewPicturePanelBytes(a, filepath.Base(path), data)
	pp.filePath = path
	a.panels.SetActiveIndex(a.panels.AddPanel(pp))
	a.focusPanels()
	a.setStatus("Opened " + path)
}

// sqlPlanExt is the extension SSMS gives a saved execution plan, and what
// File > Open keys off to show one rather than treating it as a script.
const sqlPlanExt = ".sqlplan"

// openPlanFile shows an already-read .sqlplan in its own PlanPanel, decoded
// and parsed by parsePlanFile. A plan that does not parse opens nothing; the
// status line says why and the error is returned.
func (a *App) openPlanFile(path string, data []byte) error {
	plan, err := parsePlanFile(data)
	if err != nil {
		a.setStatus(fmt.Sprintf("Could not parse %s: %v", filepath.Base(path), err))
		return fmt.Errorf("could not parse %s: %w", filepath.Base(path), err)
	}
	pp := NewPlanPanel(a, filepath.Base(path), plan)
	pp.filePath = path
	a.panels.SetActiveIndex(a.panels.AddPanel(pp))
	a.focusPanels()
	a.setStatus("Opened " + path)
	return nil
}

// savePlanPanel runs File > Save / Save As... for a plan panel, writing the
// plan's source XML back out. A panel opened from a file saves straight back to
// it; anything else prompts.
//
// The decoded XML is written as UTF-8 rather than the UTF-16 SSMS emits;
// writePlanFile makes its declaration agree without rewriting the document.
func (a *App) savePlanPanel(pp *PlanPanel, saveAs bool) {
	xml := pp.PlanXML()
	if xml == "" {
		a.setStatus("No execution plan to save")
		return
	}
	write := func(path string) {
		if a.writePlanFile(path, xml) {
			pp.filePath = path
		}
	}
	if !saveAs && pp.filePath != "" {
		write(pp.filePath)
		return
	}
	initial := pp.filePath
	if initial == "" {
		initial = "plan" + sqlPlanExt
	}
	a.fileDialog().ShowSave("Save Execution Plan", initial, func(path string) {
		if !a.refuseSaveOverOpenFile(path, pp) {
			write(path)
		}
	})
}

// saveExecutionPlanAs runs File > Save Execution Plan As..., which works from a
// detached plan panel and from a query panel's Execution Plan tab alike —
// unlike Save, which in a query panel means the script.
func (a *App) saveExecutionPlanAs() {
	from, ok := panelPlan(a.panels.ActivePanel())
	if !ok {
		a.setStatus("No execution plan to save")
		return
	}
	a.saveExecutionPlanSource(from)
}

func (a *App) saveExecutionPlanSource(from openPlan) {
	initial := core.SafeFileName(from.panel.Title()) + sqlPlanExt
	pp, detached := from.panel.(*PlanPanel)
	var saving layout.Panel
	if detached {
		saving = pp
		initial = pp.filePath
		if initial == "" {
			initial = "plan" + sqlPlanExt
		}
	}
	xml := from.plan.XML
	a.fileDialog().ShowSave("Save Execution Plan", initial, func(path string) {
		if a.refuseSaveOverOpenFile(path, saving) {
			return
		}
		if a.writePlanFile(path, xml) && detached && pp.planView.Plan() == from.plan {
			pp.filePath = path
		}
	})
}

// activePlan returns the plan the active panel is showing — a detached plan
// panel's, or a query panel's Execution Plan tab — or nil when there is none.
func (a *App) activePlan() *showplan.Plan {
	switch p := a.panels.ActivePanel().(type) {
	case *PlanPanel:
		return p.planView.Plan()
	case *QueryPanel:
		if p.planView != nil {
			return p.planView.Plan()
		}
	}
	return nil
}

var planDeclarationEncoding = regexp.MustCompile(`\A(\x{FEFF}?<\?xml[ \t\r\n]+[^?]*?\bencoding[ \t\r\n]*=[ \t\r\n]*["'])[^"']*(["'])`)

// writePlanFile writes UTF-8 bytes without reserializing unknown plan elements.
func (a *App) writePlanFile(path, xml string) bool {
	xml = planDeclarationEncoding.ReplaceAllString(xml, "${1}utf-8${2}")
	if err := fileutil.WriteAtomic(path, []byte(xml), 0o644); err != nil {
		a.setStatus(fmt.Sprintf("Save failed: %v", err))
		return false
	}
	a.setStatus("Saved to " + path)
	return true
}
