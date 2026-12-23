package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/radix29/gokit/fileutil"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/core"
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
// whose bytes sniff as a picture in a picture panel.
func (a *App) openQueryFile() {
	a.fileDialog().ShowOpen("Open Query File", "", func(path string) { a.openPath(path) })
}

// openPath is File > Open's body once a path is chosen, and what a file named
// on the command line opens through (OpenAtStartup). It returns the query
// panel it opened, nil for a plan, a picture or a failed read.
func (a *App) openPath(path string) *QueryPanel {
	data, err := os.ReadFile(path)
	if err != nil {
		a.setStatus(fmt.Sprintf("Open failed: %v", err))
		return nil
	}
	if strings.EqualFold(filepath.Ext(path), sqlPlanExt) {
		a.openPlanFile(path, data)
		return nil
	}
	// By content, never by extension: a picture saved as .bin, or a
	// renamed .sql that is really a PNG, is still a picture.
	if _, ok := sniffPicture(data[:min(len(data), pictureSniffLen)]); ok {
		a.openPictureFile(path, data)
		return nil
	}
	qp := NewQueryPanel(a, a.nextQueryTitle())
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
	qp.filePath = path
	qp.fileEnc, qp.fileEOL = enc, eol
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	if lossy {
		a.setStatus("Opened " + path + " — not valid UTF-8; undecodable bytes shown as � and saving will replace them")
	} else {
		a.setStatus("Opened " + path)
	}
	if sc, database := a.selectedConnTarget(); sc != nil {
		a.connectForQueryPanel(qp, sc, database, nil)
	}
	return qp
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
// and parsed by parsePlanFile.
func (a *App) openPlanFile(path string, data []byte) {
	plan, err := parsePlanFile(data)
	if err != nil {
		a.setStatus(fmt.Sprintf("Could not parse %s: %v", filepath.Base(path), err))
		return
	}
	pp := NewPlanPanel(a, filepath.Base(path), plan)
	pp.filePath = path
	a.panels.SetActiveIndex(a.panels.AddPanel(pp))
	a.focusPanels()
	a.setStatus("Opened " + path)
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
	a.fileDialog().ShowSave("Save Execution Plan", initial, write)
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
	if detached {
		initial = pp.filePath
		if initial == "" {
			initial = "plan" + sqlPlanExt
		}
	}
	xml := from.plan.XML
	a.fileDialog().ShowSave("Save Execution Plan", initial, func(path string) {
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
