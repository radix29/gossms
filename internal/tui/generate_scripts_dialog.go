package tui

import (
	"context"
	"errors"
	"fmt"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/scripting"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// generate_scripts_dialog.go is a database's "Generate Scripts...": its
// objects, its tables' rows, or both, as one script that replays into an
// empty database (scripting.WriteDatabase). A script-only sheet of two pages:
// General holds the choices, Objects a checklist. Everything is ticked, and
// the Objects page is not read unless opened, so Script at once is the whole
// schema. The script is opened or written, never executed;
// generate_scripts_run.go runs it.

// Content choices of the Content row, in row order.
const (
	genScriptsSchema = iota
	genScriptsData
	genScriptsBoth
)

// Output choices of the Output row, in row order.
const (
	genScriptsToQuery = iota
	genScriptsToFile
)

// The sheet's pages.
const (
	genScriptsGeneralPage = iota
	genScriptsObjectsPage
)

// GenerateScriptsDialog is the Generate Scripts dialog.
type GenerateScriptsDialog struct {
	*propsheet.PropertySheet

	app    *App
	sc     *db.ServerConn
	dbName string

	// content, perms and output are the General page's rows; nil until it has
	// built.
	content *propsheet.RadioRow
	perms   *propsheet.CheckRow
	output  *propsheet.RadioRow

	// objects is the Objects page; nil until it has loaded.
	objects *genScriptsObjects
	// cancelLoad stops the Objects page's read when the sheet closes; nil when
	// none is running.
	cancelLoad context.CancelFunc
	loadSeq    int
}

// NewGenerateScriptsDialog creates the dialog and wires its callbacks.
func NewGenerateScriptsDialog(app *App) *GenerateScriptsDialog {
	d := &GenerateScriptsDialog{app: app}
	d.PropertySheet = propsheet.NewPropertySheet("Generate Scripts")
	d.SetScriptOnly(true)
	d.OnLoadPage = d.onLoadPage
	d.OnScript = d.script
	d.OnClose = d.stopLoad
	return d
}

// showGenerateScriptsFor opens Generate Scripts on one database.
func (a *App) showGenerateScriptsFor(sc *db.ServerConn, dbName string) {
	if !a.requireConn(sc) {
		return
	}
	a.generateScriptsDialog().show(sc, dbName)
}

func (d *GenerateScriptsDialog) show(sc *db.ServerConn, dbName string) {
	d.stopLoad()
	d.sc, d.dbName = sc, dbName
	d.content, d.perms, d.output, d.objects = nil, nil, nil, nil
	d.SetHeader("Database: "+dbName, "Server: "+sc.Opts.Server)
	d.SetPages([]string{"General", "Objects"})
	d.Show()
}

func (d *GenerateScriptsDialog) stopLoad() {
	if d.cancelLoad != nil {
		d.cancelLoad()
		d.cancelLoad = nil
	}
}

func (d *GenerateScriptsDialog) onLoadPage(page, seq int) {
	if page == genScriptsObjectsPage {
		d.loadObjects(seq)
		return
	}
	d.content = propsheet.Radio("Content", []string{"Schema", "Data", "Schema and data"}, genScriptsSchema)
	d.perms = propsheet.Check("Include permissions", false)
	d.output = propsheet.Radio("Output", []string{"New query window", "File"}, genScriptsToQuery)
	if d.sc.IsFabricDW() { // gosmo has no data script for a warehouse
		d.content.SetOptionEnabled(genScriptsData, false)
		d.content.SetOptionEnabled(genScriptsBoth, false)
	}
	// Data goes to a file unless the user says otherwise, before or after.
	chosen := false
	d.output.SetOnChange(func(int) { chosen = true })
	d.content.SetOnChange(func(i int) {
		d.perms.SetEnabled(i != genScriptsData)
		if chosen {
			return
		}
		if i == genScriptsSchema {
			d.output.SetSelected(genScriptsToQuery)
		} else {
			d.output.SetSelected(genScriptsToFile)
		}
	})
	d.SetPageForm(page, seq, propsheet.NewForm(
		propsheet.Section("Script"),
		propsheet.Static("Database", d.dbName),
		d.content,
		d.perms,
		propsheet.Section("Destination"),
		d.output,
		propsheet.Note(fmt.Sprintf("A script with data opens in a query window up to %d MB.", maxQueryScriptMB)),
		propsheet.Section("Notes"),
		propsheet.Note("Schema: every user object, or those ticked under Objects, in an order a replay into an "+
			"empty database accepts. Permissions add the owner, users, roles, memberships and every GRANT/DENY."),
		propsheet.Note("Data: INSERT statements. Tables are read one after another, so a busy database can give "+
			"rows that disagree between tables. Data alone expects the tables to exist."),
		propsheet.Note("Not scripted: server-level objects, system objects, "+
			"CLR assemblies, full-text and Service Broker objects, external objects, credentials, "+
			"certificates and keys, and dependencies across databases."),
	))
}

// loadObjects reads the checklist in the background.
func (d *GenerateScriptsDialog) loadObjects(seq int) {
	d.stopLoad()
	sc, dbName := d.sc, d.dbName
	ctx, cancel := context.WithTimeout(sc.Server.Context(), childFetchTimeout)
	d.objects, d.cancelLoad = nil, cancel
	d.loadSeq = seq
	done := func() {
		if d.loadSeq == seq { // not a newer read's
			d.stopLoad()
		}
	}
	d.app.safegoRepair("listing objects to script", func() {
		done()
		d.SetPageError(genScriptsObjectsPage, seq, errors.New("the object list could not be read"))
	}, func() {
		list, err := scripting.SelectableObjects(ctx, sc.Server, dbName)
		d.app.postAndWake(func() {
			done()
			if err != nil {
				d.SetPageError(genScriptsObjectsPage, seq, err)
				return
			}
			p := newGenScriptsObjects(list)
			if d.SetPageForm(genScriptsObjectsPage, seq, p.form()) {
				d.objects = p
			}
		})
	})
}

// request is the script the pages describe, or a message for what is missing.
func (d *GenerateScriptsDialog) request() (scripting.DatabaseScript, string) {
	content := d.content.Selected()
	req := scripting.DatabaseScript{
		Schema:      content != genScriptsData,
		Data:        content != genScriptsSchema,
		Permissions: content != genScriptsData && d.perms.Checked(),
	}
	if d.objects == nil {
		return req, ""
	}
	picked, all := d.objects.picked()
	if all {
		return req, "" // nil: also what was created since the list was read
	}
	need := "an object"
	if !req.Schema {
		need = "a table"
	}
	for _, o := range picked {
		if req.Schema || o.Kind == gosmo.ScriptedTable {
			req.Select = scripting.Selection(picked)
			return req, ""
		}
	}
	return req, "Tick " + need + " under Objects."
}

// readyRequest is request once the pages can answer it. It says on the sheet
// why they can't, and reports false.
func (d *GenerateScriptsDialog) readyRequest() (scripting.DatabaseScript, bool) {
	// A list being read again would lose the ticks made in the last one.
	if d.content == nil || d.cancelLoad != nil {
		d.SetMessage("Still loading — try again in a moment.", true)
		return scripting.DatabaseScript{}, false
	}
	req, missing := d.request()
	if missing != "" {
		d.SetMessage(missing, true)
		return req, false
	}
	return req, true
}

// script is the Script button: ask for the file, if one is wanted, over the
// sheet, so that Cancel there returns to the choices; then close and run.
func (d *GenerateScriptsDialog) script() {
	if _, ok := d.readyRequest(); !ok {
		return // no file is worth asking for yet
	}
	a, sc, dbName := d.app, d.sc, d.dbName
	run := func(path string) {
		// Read here, not before the prompt: a desktop picker leaves the sheet
		// usable, and what it shows now is what the user expects scripted.
		req, ok := d.readyRequest()
		if !ok {
			return
		}
		d.Dismiss()
		if a.requireConn(sc) {
			a.runDatabaseScript(sc, dbName, req, path)
		}
	}
	if d.output.Selected() == genScriptsToFile {
		content := d.content // this showing's: a sheet reopened under the picker has its own
		a.chooseSaveFile("Script To File", scriptFileName(nodeData{Type: NodeDatabase, Name: dbName}), run,
			func() bool { return d.Visible() && d.content == content })
		return
	}
	run("")
}

// genScriptsObjects is the Objects page: every object that can be picked, a
// filter, and all or none of what the filter shows.
type genScriptsObjects struct {
	items []*genScriptsObject
	grid  *propsheet.FilterGrid[*genScriptsObject]
	kinds *propsheet.SelectRow
	count *propsheet.HintRow
}

type genScriptsObject struct {
	obj    gosmo.ScriptedObject
	ticked bool
}

func (o *genScriptsObject) label() string {
	if o.obj.Schema == "" {
		return o.obj.Name
	}
	return o.obj.Schema + "." + o.obj.Name
}

const genScriptsAllKinds = "All kinds"

func newGenScriptsObjects(list []gosmo.ScriptedObject) *genScriptsObjects {
	p := &genScriptsObjects{count: propsheet.Hint()}
	kinds := []string{genScriptsAllKinds}
	for _, o := range list {
		p.items = append(p.items, &genScriptsObject{obj: o, ticked: true})
		// The list is grouped by kind.
		if k := string(o.Kind); kinds[len(kinds)-1] != k {
			kinds = append(kinds, k)
		}
	}
	p.kinds = propsheet.Select("Kind", kinds, 0)
	p.kinds.SetDirtyTracked(false)
	p.kinds.SetOnChange(func(string) { p.grid.SetItems(p.items) })
	p.grid = propsheet.NewFilterGrid(propsheet.FilterGridSpec[*genScriptsObject]{
		Headers: []string{"Script", "Kind", "Object"}, Height: 14,
		FilterLabel: "Filter", FilterWidth: 28,
		Match: p.shows,
		Cells: func(o *genScriptsObject) []string {
			return []string{mapCell(o.ticked), string(o.obj.Kind), o.label()}
		},
	})
	p.grid.BindCellToggle(0, func(o *genScriptsObject) {
		o.ticked = !o.ticked
		p.showCount()
	})
	p.grid.SetItems(p.items)
	p.showCount()
	return p
}

func (p *genScriptsObjects) form() *propsheet.Form {
	return propsheet.NewForm(
		p.kinds,
		p.grid.Filter,
		propsheet.Buttons(
			widgets.NewButton("Tick Shown", func() { p.tickShown(true) }),
			widgets.NewButton("Untick Shown", func() { p.tickShown(false) })),
		p.grid.Row,
		p.count,
		propsheet.Note("Foreign keys and triggers follow their table, and a schema follows what is ticked in it. "+
			"The script's header warns of each ticked object that needs an unticked one. Data uses the ticked tables."),
	)
}

// shows reports whether the Kind row and the filter term let o through.
func (p *genScriptsObjects) shows(o *genScriptsObject, term string) bool {
	k := p.kinds.Value()
	return (k == genScriptsAllKinds || k == string(o.obj.Kind)) && core.MatchesAny(term, o.label())
}

func (p *genScriptsObjects) tickShown(v bool) {
	for _, o := range p.items {
		if p.shows(o, p.grid.Filter.Value()) {
			o.ticked = v
		}
	}
	p.grid.Refresh()
	p.showCount()
}

func (p *genScriptsObjects) showCount() {
	picked, _ := p.picked()
	p.count.Set(fmt.Sprintf("%d of %d objects ticked", len(picked), len(p.items)))
}

// picked is the ticked objects, and whether that is all of them.
func (p *genScriptsObjects) picked() (out []gosmo.ScriptedObject, all bool) {
	for _, o := range p.items {
		if o.ticked {
			out = append(out, o.obj)
		}
	}
	return out, len(out) == len(p.items)
}
