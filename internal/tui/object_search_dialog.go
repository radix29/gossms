package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/scripting"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/loop"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// object_search_dialog.go is View > Search Objects (Ctrl+P): find an object of
// one database or of all by its name, a column's name or its definition, then go
// to it in Object Explorer, script it, select from it or open its Properties. A
// definition search's results open at the text found.

const (
	objectSearchW = 100
	objectSearchH = 30

	// objectSearchLimit caps one database's results.
	objectSearchLimit = 500
	// objectSearchDebounce is how long typing must pause before a search.
	objectSearchDebounce = 300 * time.Millisecond
	// objectSearchTimeout bounds a whole search: a definition search reads
	// every module's text. Databases it cuts off are reported as failed.
	objectSearchTimeout = 2 * time.Minute
	// objectSearchWorkers is how many databases are searched at once: each
	// takes a connection, and a definition search a CPU on the server.
	objectSearchWorkers = 3
)

// objectSearchScopes are the Look in choices, in dropdown order.
var objectSearchScopes = []struct {
	label string
	scope gosmo.ObjectSearchScope
}{
	{"Name", gosmo.SearchObjectNames},
	{"Column", gosmo.SearchColumnNames},
	{"Definition", gosmo.SearchModuleText},
}

var objectSearchColumns = []string{"Object", "Type", "Column / On", "Database"}

const allDatabasesLabel = "All databases"

// objectSearchRequest is what the fields ask for. database is "" for all.
type objectSearchRequest struct {
	text     string
	scope    gosmo.ObjectSearchScope
	database string
}

// objectSearchFailure is a database that could not be searched.
type objectSearchFailure struct {
	database string
	err      error
}

type objectSearchResult struct {
	hits     []objectHit
	capped   bool // a database had more than objectSearchLimit
	searched int
	denied   int // databases skipped: the login cannot open them
	failed   []objectSearchFailure
}

// ObjectSearchDialog is the Search Objects dialog.
type ObjectSearchDialog struct {
	*propsheet.FormDialog
	app *App

	fText   *widgets.InputField
	ddScope *widgets.DropDown
	ddWhere *widgets.DropDown // the database, when there is one, then all
	grid    *controls.DataGrid

	sc       *db.ServerConn
	database string // the one ddWhere offers, "" for none

	run latest
	// pending is the search running (or waiting out the debounce) while run is
	// not idle; begun is set once it is past the debounce. shown is the search
	// hits came from, valid while hasShown.
	pending  objectSearchRequest
	begun    bool
	shown    objectSearchRequest
	hasShown bool
	hits     []objectHit

	status    string
	statusErr bool
}

// objectSearchAction is what a button does with the selected result.
type objectSearchAction int

const (
	searchGoTo objectSearchAction = iota
	searchOpen
	searchScriptCreate
	searchScriptAlter
	searchTop
	searchProperties
	searchClose
)

var objectSearchLabels = map[objectSearchAction]string{
	searchGoTo: "Go To", searchOpen: "Open Definition", searchScriptCreate: "Script CREATE",
	searchScriptAlter: "Script ALTER", searchTop: "Top 1000", searchProperties: "Properties", searchClose: "Close",
}

// objectSearchActions are a scope's buttons, Enter's and a double-click's
// first. What a definition search finds is always a module, so Open Definition
// takes the place of Script CREATE, whose script it is.
func objectSearchActions(scope gosmo.ObjectSearchScope) []objectSearchAction {
	if scope == gosmo.SearchModuleText {
		return []objectSearchAction{searchOpen, searchGoTo, searchScriptAlter, searchTop, searchProperties, searchClose}
	}
	return []objectSearchAction{searchGoTo, searchScriptCreate, searchScriptAlter, searchTop, searchProperties, searchClose}
}

// NewObjectSearchDialog creates the dialog.
func NewObjectSearchDialog(app *App) *ObjectSearchDialog {
	d := &ObjectSearchDialog{app: app}
	d.fText = widgets.NewInputField("Find:    ", 60, false)
	d.fText.OnChange = func(string) { d.criteriaChanged() }
	labels := make([]string, len(objectSearchScopes))
	for i, s := range objectSearchScopes {
		labels[i] = s.label
	}
	d.ddScope = widgets.NewDropDown("", labels, 12)
	d.ddScope.OnChange = func(int) { d.setButtons(); d.criteriaChanged() }
	d.ddWhere = widgets.NewDropDown("", []string{allDatabasesLabel}, 32)
	d.ddWhere.OnChange = func(int) { d.criteriaChanged() }

	d.grid = controls.NewDataGrid()
	d.grid.SetFillLastColumn(true)
	d.grid.OnRowDoubleClick = func(int) { d.act(d.actions()[0]) }
	d.grid.OnCopyRequest = app.copyWithStatus

	d.FormDialog = propsheet.NewFormDialog("Search Objects", objectSearchW, objectSearchH, propsheet.NewForm(
		propsheet.NewFieldRow(d.fText),
		propsheet.NewFieldsRow("Look in:", 9, d.ddScope, d.ddWhere),
		propsheet.NewGridRow(d.grid, objectSearchH-12),
	), nil)
	d.setButtons()
	d.StatusRows = 2
	d.StatusFrame = func() widgets.StateFrame {
		frame := widgets.StateFrame{Text: d.status}
		if d.statusErr {
			frame.Severity = widgets.StateError
		}
		return frame
	}
	d.OnButton, d.OnCancel = d.pressButton, d.close
	return d
}

// objectSearchTarget is the connection and database a search starts on: the
// active query's when a panel has the keyboard and Object Explorer holds the
// same connection, else the selected node's. database is "" outside one.
func (a *App) objectSearchTarget() (sc *db.ServerConn, database string) {
	if qp := a.activeQueryPanel(); a.panels.Focused() && qp != nil {
		for _, c := range a.connections {
			if c.IsOpen() && qp.onExplorerConnection(c) {
				return c, qp.database
			}
		}
	}
	sc = a.connOrFirst()
	if node := a.explorer.Selected(); sc != nil && node != nil && resolveConn(node) == sc {
		database = node.data.DBName
	}
	return sc, database
}

func (a *App) showObjectSearch() {
	sc, database := a.objectSearchTarget()
	if !a.requireConn(sc) {
		return
	}
	a.objectSearchDialog().show(sc, database)
}

// show opens the dialog. Reopened on the same database it still has the last
// search, for the next result; on another it starts empty.
func (d *ObjectSearchDialog) show(sc *db.ServerConn, database string) {
	if sc != d.sc || database != d.database {
		d.sc, d.database = sc, database
		where := []string{allDatabasesLabel}
		if database != "" {
			where = []string{database, allDatabasesLabel}
		}
		d.ddWhere.SetItems(where)
		d.ddWhere.SetSelected(0)
		d.ddScope.SetSelected(0)
		d.setButtons()
		d.fText.SetValue("")
		d.clearResults()
		d.setStatus("Type part of a name; Up/Down picks a result, Enter goes to it.", false)
	}
	d.SetTitle("Search Objects - " + sc.Opts.Server)
	d.fText.SelectAll()
	d.Show()
	// A search the last closing stopped.
	if req := d.request(); req.text != "" && (!d.hasShown || req != d.shown) {
		d.criteriaChanged()
	}
}

// close stops the search in flight and hides the dialog, keeping its results.
func (d *ObjectSearchDialog) close() {
	d.run.Abandon()
	d.Hide()
}

func (d *ObjectSearchDialog) setStatus(text string, isErr bool) { d.status, d.statusErr = text, isErr }

func (d *ObjectSearchDialog) clearResults() {
	d.hits, d.hasShown = nil, false
	d.grid.SetData(objectSearchColumns, nil)
}

func (d *ObjectSearchDialog) request() objectSearchRequest {
	req := objectSearchRequest{text: d.fText.Value(), scope: d.scope()}
	// Spaces around a name are a paste's; in a definition they are part of
	// what is looked for.
	if trimmed := strings.TrimSpace(req.text); trimmed == "" || req.scope != gosmo.SearchModuleText {
		req.text = trimmed
	}
	if d.database != "" && d.ddWhere.Selected() == 0 {
		req.database = d.database
	}
	return req
}

// criteriaChanged follows an edit: names and columns are searched once typing
// pauses, a definition only on Enter.
func (d *ObjectSearchDialog) criteriaChanged() {
	req := d.request()
	switch {
	case req.text == "":
		d.run.Abandon()
		d.clearResults()
		d.setStatus("", false)
	case !d.run.Idle() && req == d.pending:
	case d.hasShown && req == d.shown:
		d.run.Abandon() // typed back to what is listed
		d.setStatus("", false)
	case req.scope == gosmo.SearchModuleText:
		d.run.Abandon()
		d.clearResults()
		d.setStatus("Press Enter to search the definitions.", false)
	default:
		d.start(req, objectSearchDebounce)
	}
}

// start runs req after delay, replacing any search in flight.
func (d *ObjectSearchDialog) start(req objectSearchRequest, delay time.Duration) {
	sc := d.sc
	if !sc.IsOpen() {
		d.setStatus(notConnectedMessage, true)
		return
	}
	d.pending, d.begun = req, delay == 0
	d.setStatus("Searching...", false)
	var token int
	// Reported from the search's goroutines, so token is read on the UI's.
	report := func(text string) {
		d.app.postAndWake(func() {
			if d.run.Current(token) && !d.run.Idle() {
				d.begun = true
				d.setStatus(text, false)
			}
		})
	}
	token = loop.RunLatest(d.app.runner(), &d.run, sc.Server.Context(), "searching objects",
		loop.LatestRunOptions{Timeout: objectSearchTimeout, Repair: func() {
			d.setStatus("The search failed unexpectedly; see the log for details.", true)
		}}, func(ctx context.Context) (objectSearchResult, error) {
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return objectSearchResult{}, ctx.Err()
			}
			return d.app.searchObjects(ctx, sc, req, report)
		}, func(res objectSearchResult, err error) { d.finish(req, res, err) })
}

func (d *ObjectSearchDialog) finish(req objectSearchRequest, res objectSearchResult, err error) {
	if err != nil {
		d.clearResults()
		d.setStatus(displayError(err).Error(), true)
		return
	}
	d.hits, d.shown, d.hasShown = res.hits, req, true
	rows := make([][]string, len(res.hits))
	for i, h := range res.hits {
		rows[i] = objectHitRow(h)
	}
	d.grid.SetData(objectSearchColumns, rows)
	for _, f := range res.failed {
		d.app.logStatus("Search Objects: %s: %v", f.database, f.err)
	}
	d.setStatus(res.summary(req), len(res.failed) > 0)
}

// summary is the status line under a finished search.
func (r objectSearchResult) summary(req objectSearchRequest) string {
	var b strings.Builder
	switch len(r.hits) {
	case 0:
		b.WriteString("Nothing found")
	case 1:
		b.WriteString("1 match")
	default:
		fmt.Fprintf(&b, "%d matches", len(r.hits))
	}
	if req.database == "" {
		fmt.Fprintf(&b, " in %d database%s", r.searched, pluralSuffix(r.searched))
	}
	if r.capped {
		fmt.Fprintf(&b, "; only the first %d of a database are listed", objectSearchLimit)
	}
	b.WriteString(".")
	if r.denied > 0 {
		fmt.Fprintf(&b, " %d not accessible to this login.", r.denied)
	}
	if len(r.failed) > 0 {
		names := make([]string, len(r.failed))
		for i, f := range r.failed {
			names[i] = f.database
		}
		fmt.Fprintf(&b, " Failed (see Status History): %s.", strings.Join(names, ", "))
	}
	return b.String()
}

// objectHitLabel names h in a message.
func objectHitLabel(h objectHit) string {
	label := h.Schema + "." + h.Name
	if h.Column != "" {
		label += "." + h.Column
	}
	return label
}

func objectHitRow(h objectHit) []string {
	kind := h.TypeDesc
	if k, ok := objectKindOf(h.ObjectMatch); ok {
		kind = nodeTypeName(k.node)
	}
	detail := h.Column
	if h.ParentName != "" {
		detail = h.ParentSchema + "." + h.ParentName
	}
	return []string{h.Schema + "." + h.Name, kind, detail, h.database}
}

// searchObjects runs req: in its database, or in every online database the
// login can open, where one failing does not fail the rest. It runs on a
// background goroutine.
func (a *App) searchObjects(ctx context.Context, sc *db.ServerConn, req objectSearchRequest, report func(string)) (objectSearchResult, error) {
	report("Searching...")
	var res objectSearchResult
	if req.database != "" {
		d, err := sc.Server.DatabaseByName(ctx, req.database)
		if err != nil {
			return res, err
		}
		res.searched = 1
		res.hits, res.capped, err = searchDatabase(ctx, d, req)
		return res, err
	}

	all, err := sc.Server.Databases(ctx)
	if err != nil {
		return res, err
	}
	// Without the answer every database is tried, and says so itself. A
	// database-scoped engine answers only for the pool's own database.
	var access map[int]bool
	if !sc.Server.Info().IsDatabaseScoped() {
		access, _ = sc.Server.DatabaseAccess(ctx)
	}
	var dbs []*gosmo.Database
	for _, d := range onlineDatabases(all) {
		if ok, known := access[d.ID]; known && !ok {
			res.denied++
		} else if !d.IsSnapshot() { // a snapshot repeats its source's objects
			dbs = append(dbs, d)
		}
	}
	type outcome struct {
		hits   []objectHit
		capped bool
		err    error
	}
	outcomes := make([]outcome, len(dbs))
	done := make(chan struct{}, len(dbs))
	runner := a.runner()
	runner.Workers = objectSearchWorkers
	runner.FanOut(len(dbs), "searching a database", func(i int) {
		o := &outcomes[i]
		if o.err = ctx.Err(); o.err == nil {
			o.hits, o.capped, o.err = searchDatabase(ctx, dbs[i], req)
		}
		done <- struct{}{}
		report(fmt.Sprintf("Searching... %d of %d databases", len(done), len(dbs)))
	}, func(i int) { outcomes[i].err = errChildFetchPanicked })
	for i, o := range outcomes {
		if o.err != nil {
			res.failed = append(res.failed, objectSearchFailure{dbs[i].Name, o.err})
			continue
		}
		res.searched++
		res.hits = append(res.hits, o.hits...)
		res.capped = res.capped || o.capped
	}
	return res, nil
}

func searchDatabase(ctx context.Context, d *gosmo.Database, req objectSearchRequest) (hits []objectHit, capped bool, err error) {
	// One more than is listed, to know whether there are more.
	found, err := d.SearchObjects(ctx, gosmo.ObjectSearch{Text: req.text, In: req.scope, Limit: objectSearchLimit + 1})
	if err != nil {
		return nil, false, err
	}
	if capped = len(found) > objectSearchLimit; capped {
		found = found[:objectSearchLimit]
	}
	for _, m := range found {
		hits = append(hits, objectHit{ObjectMatch: m, database: d.Name, home: databaseHomeOf(d)})
	}
	return hits, capped, nil
}

// HandleKey lets Up, Down, PgUp and PgDn move through the results from the text
// field, so a search is type, pick, Enter.
func (d *ObjectSearchDialog) HandleKey(ev *tcell.EventKey) bool {
	keys := []tcell.Key{tcell.KeyUp, tcell.KeyDown, tcell.KeyPgUp, tcell.KeyPgDn}
	if d.Visible() && d.fText.Focused() && len(d.hits) > 0 && ev.Modifiers() == 0 && slices.Contains(keys, ev.Key()) {
		d.grid.HandleKey(ev)
		return true
	}
	return d.FormDialog.HandleKey(ev)
}

func (d *ObjectSearchDialog) scope() gosmo.ObjectSearchScope {
	return objectSearchScopes[max(0, d.ddScope.Selected())].scope
}

func (d *ObjectSearchDialog) actions() []objectSearchAction { return objectSearchActions(d.scope()) }

func (d *ObjectSearchDialog) setButtons() {
	d.Buttons = slicex.Map(d.actions(), func(a objectSearchAction) string { return objectSearchLabels[a] })
}

func (d *ObjectSearchDialog) pressButton(i int) {
	// Enter in the fields: search first when the results are not for what the
	// fields say.
	if req := d.request(); i == 0 && !d.grid.Focused() && (!d.hasShown || req != d.shown) {
		d.searchNow(req)
		return
	}
	d.act(d.actions()[i])
}

func (d *ObjectSearchDialog) act(a objectSearchAction) {
	switch a {
	case searchGoTo:
		d.goTo()
	case searchOpen, searchScriptCreate:
		d.script(scripting.Create)
	case searchScriptAlter:
		d.script(scripting.Alter)
	case searchTop:
		d.selectTop()
	case searchProperties:
		d.properties()
	default:
		d.close()
	}
}

func (d *ObjectSearchDialog) searchNow(req objectSearchRequest) {
	switch {
	case req.text == "":
		d.setStatus("Type what to search for.", true)
	case !d.run.Idle() && d.begun && req == d.pending:
		// Already running.
	default:
		d.start(req, 0)
	}
}

// selected is the result under the grid's cursor.
func (d *ObjectSearchDialog) selected() (objectHit, bool) {
	i := d.grid.SelectedRow()
	if i < 0 || i >= len(d.hits) {
		d.setStatus("Search for an object and select it first.", true)
		return objectHit{}, false
	}
	return d.hits[i], true
}

func (d *ObjectSearchDialog) goTo() {
	if h, ok := d.selected(); ok {
		d.close()
		d.app.goToObject(d.sc, h)
	}
}

// script opens the selected object's script at v in a query window; a column
// match scripts its table or view. A definition match opens at the text found.
func (d *ObjectSearchDialog) script(v scripting.Verb) {
	h, ok := d.selected()
	if !ok {
		return
	}
	sc, found := d.sc, d.shown
	n, ok := h.nodeData(sc)
	family := scriptFamilies[n.Type]
	if !ok || scripting.For(family.family, v) == nil || !scripting.Offered(family.family, n.IsSystem) {
		d.setStatus(fmt.Sprintf("%s cannot be scripted as %s.", objectHitLabel(h), strings.TrimSuffix(scriptVerbLabels[v], " To")), true)
		return
	}
	d.close()
	d.app.generateScript(sc, n, scriptVerbFor(family.family, v), func(text string) {
		if found.scope != gosmo.SearchModuleText {
			d.app.openQueryWithText(sc, n.DBName, text)
			return
		}
		var status string
		// Said again once connected, whose own message replaces it.
		qp := d.app.openQueryWithTextThen(sc, n.DBName, text, func() { d.app.setStatus(status) })
		status = d.app.selectDefinitionMatch(qp.editor, found.text)
		d.app.setStatus(status)
	})
}

// properties opens the selected object's Properties, the dialog its node's menu
// opens; a column match, its table's.
func (d *ObjectSearchDialog) properties() {
	h, ok := d.selected()
	if !ok {
		return
	}
	if !d.app.requireConn(d.sc) {
		d.setStatus(notConnectedMessage, true)
		return
	}
	n, ok := h.nodeData(d.sc)
	if ok {
		var item statusAction
		if item, ok = d.app.statusProperties(&explorerNode{label: objectHitLabel(h), data: n}); ok {
			d.close()
			item.Action()
			return
		}
	}
	d.setStatus(fmt.Sprintf("%s: a %s has no Properties dialog.", objectHitLabel(h), strings.ToLower(objectHitRow(h)[1])), true)
}

// selectDefinitionMatch selects the first match of text in the module ed holds
// the script of, and returns the status line for it. It becomes the editor's
// search, so F3 goes to the next. The USE and SET lines above the definition
// are not what the search looked in.
func (a *App) selectDefinitionMatch(ed *editor.Editor, text string) string {
	// Any case, as the search. No error is possible: the text is literal.
	opts := editor.SearchOptions{Query: text, Replace: a.findDialog().Fields().Replace}
	_ = ed.SetSearch(opts)
	a.findDialog().AdoptSearch(opts)
	row := definitionRow(ed.Text())
	ed.SelectRange(row, 0, row, 0)
	if !ed.FindNext(1) || ed.SearchWrapped() {
		ed.SelectRange(row, 0, row, 0)
		return fmt.Sprintf("%q is not in the definition as scripted", text)
	}
	return dialogs.MatchStatus(ed)
}

// definitionRow is the line a module's definition starts on in its script,
// under internal/scripting's USE and gosmo's SET batches.
func definitionRow(script string) int {
	row := 0
	for line := range strings.Lines(script) {
		switch word, _, _ := strings.Cut(strings.TrimSpace(line), " "); word {
		case "", "GO", "USE", "SET":
			row++
			continue
		}
		return row
	}
	return 0
}

func (d *ObjectSearchDialog) selectTop() {
	h, ok := d.selected()
	if !ok {
		return
	}
	if h.Type != "U" && h.Type != "V" {
		d.setStatus("Select Top 1000 needs a table or a view.", true)
		return
	}
	if !d.app.requireConn(d.sc) {
		d.setStatus(notConnectedMessage, true)
		return
	}
	d.close()
	d.app.openQueryWithTextAndExecute(d.sc, h.database, "SELECT TOP 1000 *\nFROM "+gosmo.QualifiedName(h.Schema, h.Name))
}
