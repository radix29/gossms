package tui

import (
	"fmt"
	"path/filepath"

	"github.com/radix29/gokit/fileutil"
	"github.com/radix29/gokit/textenc"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/showplan"
)

// app_query_actions.go is what the toolbar and the Query menu do to the active
// query panel: execute, plan, cancel, reconnect, and save its text to a file.
// Which panel is active is answered in app_panel_close.go.

// showEstimatedExecutionPlan runs the toolbar's "Show Estimated Execution
// Plan" button.
func (a *App) showEstimatedExecutionPlan() {
	a.withQueryPanel(func(qp *QueryPanel) { qp.ShowEstimatedPlan() })
}

// fabricActualPlanUnavailable is the status line for a refused toggle and the
// Messages note for a Fabric run that skipped the requested plan capture.
const fabricActualPlanUnavailable = "Actual execution plans and Live Query Statistics are not supported on Fabric DW (SET STATISTICS XML)."

// actualPlanAvailable reports whether the Actual Plan and Live Query Statistics
// controls apply: the active query window's connection decides, or, with none
// connected, the selected Object Explorer connection. Fabric DW refuses SET
// STATISTICS XML, so both are disabled there; the global toggles themselves are
// left alone so other connections keep them.
func (a *App) actualPlanAvailable() bool {
	if qp := a.activeQueryPanel(); qp != nil && qp.conn != nil {
		return qp.actualPlanSupported()
	}
	sc := a.activeServerConn()
	return sc == nil || !sc.IsFabricDW()
}

// toggleActualExecutionPlan flips whether Execute captures the actual
// (post-run) execution plan alongside a query's results. Turning it off turns Live Query Statistics off too,
// which needs the capture (see App.liveStatsEnabled).
func (a *App) toggleActualExecutionPlan() {
	if !a.actualPlanAvailable() {
		a.setStatus(fabricActualPlanUnavailable)
		return
	}
	a.actualPlanEnabled = !a.actualPlanEnabled
	status := "Include Actual Execution Plan: " + toggleStateWord(a.actualPlanEnabled)
	if !a.actualPlanEnabled && a.liveStatsEnabled {
		a.liveStatsEnabled = false
		status += " (Live Query Statistics: off)"
	}
	a.setStatus(status)
}

// toggleLiveQueryStatistics flips "Include Live Query Statistics": Execute
// shows the running statement's plan with operator counters polled while it
// runs, then the actual plan. Turning it on turns on the actual plan capture
// it rides on (see App.liveStatsEnabled).
func (a *App) toggleLiveQueryStatistics() {
	if !a.actualPlanAvailable() {
		a.setStatus(fabricActualPlanUnavailable)
		return
	}
	a.liveStatsEnabled = !a.liveStatsEnabled
	status := "Include Live Query Statistics: " + toggleStateWord(a.liveStatsEnabled)
	if a.liveStatsEnabled && !a.actualPlanEnabled {
		a.actualPlanEnabled = true
		status += " (Actual Execution Plan: on)"
	}
	a.setStatus(status)
}

// toggleStateWord is a toggle's state word for the status bar.
func toggleStateWord(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// toggleWordWrap flips Edit > Word Wrap (Alt+Z) for every open SQL editor —
// the setting is app-wide, so panels never disagree about it and a new one
// inherits it (NewQueryPanel). Display only: the text is not changed, and the
// gutter keeps numbering logical lines.
func (a *App) toggleWordWrap() {
	a.wordWrap = !a.wordWrap
	for i := range a.panels.Count() {
		if qp, ok := a.panels.PanelAt(i).(*QueryPanel); ok {
			qp.editor.SetWrapMode(a.wordWrap)
		}
	}
	if db := a.detailBrowser; db != nil && db.objectPane != nil && db.objectPane.definition != nil {
		db.objectPane.definition.SetWrapMode(a.wordWrap)
	}
	state := "off"
	if a.wordWrap {
		state = "on"
	}
	a.setStatus("Word Wrap: " + state)
}

// toggleOutputColumnMeta flips "Show Output Column Metadata", which lists each
// result set's columns and declared types in the Messages tab. Applies to the
// next execution; results on screen are not re-rendered.
func (a *App) toggleOutputColumnMeta() {
	a.metaEnabled = !a.metaEnabled
	state := "off"
	if a.metaEnabled {
		state = "on"
	}
	a.setStatus("Show Output Column Metadata: " + state)
}

// openPlanPanel opens a new detached panel showing plan — the Execution Plan
// tab's "[ Expand ]" action. Every call adds a new panel.
func (a *App) openPlanPanel(title string, plan *showplan.Plan) *PlanPanel {
	p := NewPlanPanel(a, title, plan)
	a.panels.SetActiveIndex(a.panels.AddPanel(p))
	a.focusPanels()
	return p
}

// openPlanComparePanel opens a plan comparison in its own panel, the way
// openPlanPanel opens a single plan.
func (a *App) openPlanComparePanel(title string, left, right *showplan.Plan) {
	a.panels.SetActiveIndex(a.panels.AddPanel(NewPlanComparePanel(a, title, left, right)))
	a.focusPanels()
}

// cancelExecutingQuery runs Query > Cancel Executing Query.
func (a *App) cancelExecutingQuery() {
	a.withQueryPanel(func(qp *QueryPanel) { qp.CancelExecution() })
}

// reconnectActiveQuery runs Query > Reconnect.
func (a *App) reconnectActiveQuery() {
	a.withQueryPanel(func(qp *QueryPanel) { qp.Reconnect() })
}

// refreshCompletionCache runs Query > Refresh IntelliSense Cache.
func (a *App) refreshCompletionCache() {
	a.withQueryPanel(func(qp *QueryPanel) { qp.refreshCompletionCache() })
}

// setResultsMode runs Query > Results To Grid/Text/File.
func (a *App) setResultsMode(mode ResultsMode) {
	a.withQueryPanel(func(qp *QueryPanel) { qp.SetResultsMode(mode) })
}

// saveQuery runs File > Save (saveAs=false) or File > Save As... (saveAs=true).
func (a *App) saveQuery(saveAs bool) {
	// A plan panel holds no editable text — its Save is the .sqlplan.
	if pp, ok := a.panels.ActivePanel().(*PlanPanel); ok {
		a.savePlanPanel(pp, saveAs)
		return
	}
	// Nor does a picture panel — its Save is the cell's original bytes.
	if pp, ok := a.panels.ActivePanel().(*PicturePanel); ok {
		a.savePicturePanel(pp, saveAs)
		return
	}
	qp := a.activeQueryPanel()
	if qp == nil {
		a.setStatus("No active query to save")
		return
	}
	a.saveQueryPanel(qp, saveAs, nil)
}

// saveQueryPanel saves qp — straight to qp.filePath when it has one and saveAs
// is false, otherwise via a path prompt — calling then only once the write
// succeeds, so requestClosePanel's panel closes only after the changes land.
//
// Writing over the panel's own file asks first, No focused, when another program
// changed it since the panel read or wrote it, and when it holds bytes that could
// not be decoded (fileLossy), which the save would replace with U+FFFD for good.
// A path from the prompt has had the file dialog's own overwrite question, and is
// refused when another panel shows that file.
func (a *App) saveQueryPanel(qp *QueryPanel, saveAs bool, then func()) {
	write := func(path string) {
		// Only a wide character added since needs asking: what was read as
		// Windows-1252 can be written as it.
		a.confirmStep(!textenc.CanEncode(qp.editor.Text(), qp.fileEnc), "Save as Unicode",
			qp.Title()+" now has characters Windows-1252 lacks. Save the file as UTF-8 instead?",
			func() {
				if a.writeQueryFile(qp, path) && then != nil {
					then()
				}
			})
	}
	confirmLossy := func(path string) {
		a.confirmStep(qp.fileLossy, "File Not Valid UTF-8",
			qp.Title()+" has bytes that could not be read as UTF-8, shown as \uFFFD. Saving over it replaces them for good. Save anyway?",
			func() { write(path) })
	}
	if !saveAs && qp.filePath != "" {
		a.confirmStep(qp.fileStamp.changedOnDisk(qp.filePath), "File Changed on Disk",
			qp.Title()+" was changed by another program since it was opened or last saved here. Overwrite it?",
			func() { confirmLossy(qp.filePath) })
		return
	}
	initial := qp.filePath
	if initial == "" {
		// The panel's own extension, not always .sql: a JSON cell value
		// offered as query.sql would turn SQL on the save (writeQueryFile).
		initial = filepath.Join(a.scriptFolder(), "query"+qp.lang.Ext())
	}
	title := "Save Query"
	if saveAs {
		title = "Save Query As"
	}
	a.fileDialog().ShowSave(title, initial, func(path string) {
		if a.refuseSaveOverOpenFile(path, qp) {
			return
		}
		if qp.filePath != "" && sameFileAs(path, fileStats{})(qp.filePath) {
			confirmLossy(path)
			return
		}
		write(path)
	})
}

// confirmStep runs next, after a question with No focused when ask is set.
func (a *App) confirmStep(ask bool, title, message string, next func()) {
	if !ask {
		next()
		return
	}
	a.confirmDialog().ShowConfirmDefaultNo(title, message, func(ok bool) {
		if ok {
			next()
		}
	})
}

// writeQueryFile writes qp's editor content to path, reporting whether it
// succeeded so callers can proceed only then.
//
// The bytes are re-encoded in whatever shape the panel's file was opened in; a
// panel never opened from a file writes LF-separated UTF-8, fileEnc/fileEOL's
// zero value. WriteAtomic for the same reason config.Save uses it: a plain
// os.WriteFile truncates first, so a full disk mid-write leaves the user with
// neither their script nor the file it replaced.
//
// Text the file's encoding lacks characters for is written as UTF-8 with a mark,
// which saveQueryPanel has asked about: a '?' in its place would lose it.
func (a *App) writeQueryFile(qp *QueryPanel, path string) bool {
	text, enc := qp.editor.Text(), qp.fileEnc
	if !textenc.CanEncode(text, enc) {
		enc = textenc.UTF8BOM
	}
	if err := fileutil.WriteAtomic(path, encodeTextFile(text, enc, qp.fileEOL), 0o644); err != nil {
		a.setStatus(fmt.Sprintf("Save failed: %v", err))
		return false
	}
	qp.filePath, qp.fileStamp = path, stampFile(path)
	qp.fileEnc, qp.fileLossy = enc, false
	// Saved under a known extension, the panel becomes that kind of file — a
	// script saved as plan.xml highlights (and formats) as XML from now on. Any
	// other extension leaves the language alone.
	if l, ok := format.LanguageForExt(filepath.Ext(path)); ok && l != qp.lang {
		qp.setLanguage(l)
	}
	qp.markSaved()
	a.setStatus("Saved to " + path)
	return true
}

// activeHasOpenTransaction enables Query > Commit and Rollback Transaction: the
// active query panel is idle and its session has, or may have, a transaction.
func (a *App) activeHasOpenTransaction() bool {
	qp := a.activeQueryPanel()
	return qp != nil && qp.connectingTo == "" && qp.hasOpenTransaction()
}

// commitActiveTransaction runs Query > Commit Transaction.
func (a *App) commitActiveTransaction() {
	a.withQueryPanel(func(qp *QueryPanel) { qp.settleTransactions(true) })
}

// rollbackActiveTransaction runs Query > Rollback Transaction, which asks first:
// the work cannot be had back.
func (a *App) rollbackActiveTransaction() {
	a.withQueryPanel(func(qp *QueryPanel) {
		if !qp.hasOpenTransaction() {
			a.setStatus("No open transaction in " + qp.Title())
			return
		}
		msg := fmt.Sprintf("Roll back the open transaction in %s? Its uncommitted changes are lost.", qp.Title())
		switch {
		case qp.tranUnknown:
			msg = fmt.Sprintf("The transaction state of %s could not be read after its last run. Roll back any open transaction? Its uncommitted changes are lost.", qp.Title())
		case qp.tranCount > 1:
			msg = fmt.Sprintf("Roll back all %d nested transactions in %s? Their uncommitted changes are lost.", qp.tranCount, qp.Title())
		}
		a.confirmDialog().ShowConfirmDefaultNo("Rollback Transaction", msg, func(confirmed bool) {
			if confirmed {
				qp.settleTransactions(false)
			}
		})
	})
}
