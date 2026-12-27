package tui

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// securableListColumns heads the list of securables a principal can be
// granted on.
var securableListColumns = []string{"Securable", "Type"}

// securableColumnColumns heads the per-column permission editor.
var securableColumnColumns = []string{"Column", "State"}

// securable identifies one thing a database principal's Securables page can
// grant or deny permissions on — the page a user and a database role share:
// the database itself, or any securable below it gosmo has a class for.
type securable struct {
	Type   gosmo.SecurableClass
	Schema string // empty for a class that is not schema-scoped
	Name   string // empty for DATABASE
}

func (s securable) key() string { return string(s.Type) + "\x00" + s.Schema + "\x00" + s.Name }

func (s securable) label() string {
	if s.Type == gosmo.SecurableDatabase {
		return "(database)"
	}
	// gosmo owns which classes live in a schema: a class added there later
	// labels by its own rule, not as [].[name].
	if s.Type.SchemaScoped() {
		return gosmo.QualifiedName(s.Schema, s.Name)
	}
	return gosmo.QuoteName(s.Name)
}

// hasColumns reports whether this securable's columns can carry permissions of
// their own — tables, views and table-valued functions can.
func (s securable) hasColumns() bool { return s.Type.HasColumns() }

// catalog returns every permission name grantable on this securable's type.
// A view's differs from a table's: it has no VIEW CHANGE TRACKING.
func (s securable) catalog() []string { return s.Type.PermissionNames() }

// columnCatalog returns every permission name grantable on one of this
// securable's columns: a multi-statement table function's lacks UPDATE.
func (s securable) columnCatalog() []string { return s.Type.ColumnPermissionNames() }

// gosmo is the securable as ApplyPermission addresses it, narrowed to columns
// when they are given. The database's own name stays off it, since the
// receiver already names the database.
func (s securable) gosmo(columns []string) gosmo.Securable {
	sec := gosmo.Securable{Class: s.Type, Schema: s.Schema, Name: s.Name, Columns: columns}
	if sec.Class == gosmo.SecurableDatabase {
		sec.Name, sec.Schema = "", ""
	}
	return sec
}

// securableEdit tracks one (securable, permission) cell's pending state,
// same cycle as permEdit.
type securableEdit struct {
	sec        securable
	permission string
	orig       gosmo.PermissionState
	current    gosmo.PermissionState
}

// columnEdit tracks one (securable, permission, column) cell's pending state —
// the column-level grants behind SSMS's "Column Permissions..." button. Keyed on
// all three because the editor keeps edits made against one securable/permission
// pair while the user browses to another, and Apply writes them all.
type columnEdit struct {
	sec        securable
	permission string
	column     string
	orig       gosmo.PermissionState
	current    gosmo.PermissionState
}

func columnEditKey(sec securable, permission, column string) string {
	return sec.key() + "\x00" + permission + "\x00" + column
}

// pageDatabasePrincipalSecurables builds a "Securables" page for one database
// principal — a user or a database role, which hold explicit
// object/schema/database-scoped GRANT/DENY entries the same way, so both
// Properties dialogs use this page. principal is read through a pointer because
// a rename on the General page changes it while the dialog is open. Its
// server-level counterpart is pagePrincipalServerPermissions.
//
// d runs the page's own round trips: the Add picker's search and the
// column-permissions editor's column fetch.
func pageDatabasePrincipalSecurables(d *PropDialog, sc *db.ServerConn, dbName string, principal *string) propPage {
	return propPage{
		title: "Securables",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			database, err := sc.Server.DatabaseByName(ctx, dbName)
			if err != nil {
				return nil, nil, err
			}
			entries, err := database.PermissionsForPrincipal(ctx, *principal)
			if err != nil {
				return nil, nil, err
			}
			colEntries, err := database.ColumnPermissionsForPrincipal(ctx, *principal)
			if err != nil {
				return nil, nil, err
			}
			seen := make(map[string]bool)
			var initial []securable
			for _, e := range entries {
				s := securable{Type: e.SecurableType, Schema: e.Schema, Name: e.Name}
				if !seen[s.key()] {
					seen[s.key()] = true
					initial = append(initial, s)
				}
			}
			// A securable the principal holds only *column* grants on has no
			// object-level entry, so without this it isn't listed and its
			// column grants stay invisible until the user adds it back by
			// hand.
			for _, e := range colEntries {
				s := securable{Type: e.ObjectType, Schema: e.Schema, Name: e.Object}
				if !seen[s.key()] {
					seen[s.key()] = true
					initial = append(initial, s)
				}
			}

			// The Add picker's candidates come from a name search against the
			// server, not the whole catalog: loading every table into a
			// dropdown is slow to open and useless to pick from. One capped
			// search gives the picker something to show before the user
			// types.
			find := securableFinder(database)
			candidates, err := find(ctx, "")
			if err != nil {
				return nil, nil, err
			}

			f, apply := buildSecurablesMatrix(d, database,
				securablesSeed{initial: initial, entries: entries, colEntries: colEntries},
				candidates, find,
				func() (*gosmo.Database, string) { return database, *principal })
			return f, apply, nil
		},
	}
}

// securableFinder is the Add picker's search against database: securables whose
// name contains term, capped one past securableSearchLimit.
func securableFinder(database *gosmo.Database) securableFindFn {
	return func(ctx context.Context, term string) ([]securable, error) {
		refs, err := database.FindSecurables(ctx,
			gosmo.SecurableSearch{Name: term, Limit: securableSearchLimit + 1})
		if err != nil {
			return nil, err
		}
		out := slicex.Map(refs, func(r gosmo.Securable) securable { return securable{Type: r.Class, Schema: r.Schema, Name: r.Name} })
		return out, nil
	}
}

// pageActionRunner runs a page's own round trip off the UI goroutine and hands
// the result back on it, latched against a second one in flight — the search and
// column fetch of a Securables page. PropDialog and newObjectDialog both are one,
// so Role Properties and New Database Role share the page.
type pageActionRunner interface {
	runPageActionOnce(inFlight *bool, fn func(ctx context.Context) error, onDone func(err error))
}

// securablesTarget names, at apply time, the database the page's GRANTs address
// and the principal they are for. Properties returns the prefetched database
// and the loaded principal; a New dialog returns a DatabaseRef (the by-name
// read would not work under Script Changes) and the name typed so far.
type securablesTarget func() (*gosmo.Database, string)

// newPrincipalSecurablesTarget is a New Database Role / New Application Role
// dialog's target: the database by DatabaseRef, as the CREATE addresses it, and
// the principal by the name typed when the dialog applies.
func newPrincipalSecurablesTarget(sc *db.ServerConn, dbName string, name func() string) securablesTarget {
	return func() (*gosmo.Database, string) { return sc.Server.DatabaseRef(dbName), name() }
}

// securablesSeed is what a Securables page starts from: initial is every
// securable the principal already has an explicit grant or deny on, entries and
// colEntries the object- and column-level grants themselves. A create dialog
// passes the zero value — the principal does not exist yet.
type securablesSeed struct {
	initial    []securable
	entries    []*gosmo.PrincipalSecurable
	colEntries []*gosmo.ColumnPermissionEntry
}

// The Securables page's grid heights, in rows: securables, their permissions,
// and the column grid below them.
const (
	securablesGridHeight    = 8
	securablesPermsHeight   = 12
	securablesColumnsHeight = 8
)

// securableFindFn searches the server for addable securables whose name contains
// term, returning at most securableSearchLimit+1 — the extra row is how the page
// knows to say the list was truncated.
type securableFindFn func(ctx context.Context, term string) ([]securable, error)

// securableSearchLimit is how many candidates the Add picker lists. A dropdown
// is a keyboard list, not a catalogue browser, and past a few hundred entries
// scrolling to one is slower than typing its name — so the page says the list
// was truncated rather than silently showing a subset.
const securableSearchLimit = 200

// noSecurableCandidates is what the Add picker shows when the search returned
// nothing: an empty item list draws as a box the user opens to find nothing in,
// which reads as broken.
const noSecurableCandidates = "(no matches)"

// securableEntryKey addresses one explicit grant or deny the page was seeded
// with: a securable's key and a permission name.
type securableEntryKey struct{ secKey, permission string }

// securablesMatrix is one Securables page's state, shared by the three grids, the
// Add picker and the apply. Native filtered grids own selection; the full
// domain lists stay in securables and the edit maps.
type securablesMatrix struct {
	d        pageActionRunner
	database *gosmo.Database
	find     securableFindFn
	target   securablesTarget

	existing   map[securableEntryKey]gosmo.PermissionState
	securables []securable

	// editsBySecurable is built lazily, one securable at a time, as the user
	// browses the grid: a securable never selected has nothing to apply.
	editsBySecurable map[string][]*securableEdit

	// colEdits holds every column-level edit made this session, keyed by
	// securable+permission+column and seeded from the server. A column never
	// looked at is absent.
	colEdits map[string]*columnEdit

	securableList *propsheet.FilterGrid[securable]
	permissions   *propsheet.FilterGrid[*securableEdit]
	permSection   *propsheet.SectionRow

	colSection    *propsheet.SectionRow
	colPermSelect *propsheet.SelectRow
	colHint       *propsheet.HintRow
	colGrid       *controls.DataGrid
	// loadedCols is the column list the bottom grid is showing. Each entry
	// carries its own securable and permission, so a cycled cell writes back to
	// what the grid was loaded for rather than whatever is selected when the
	// click lands.
	loadedCols   []*columnEdit
	loadColsBusy bool

	addSelect *propsheet.SelectRow
	hint      *propsheet.HintRow
	// available is what the Add picker lists, in its order.
	available []securable

	// searchTerm is what the search box holds, searchedFor what the picker was
	// last populated from; see runSearch.
	searchTerm, searchedFor string
	searchRunning           bool
}

// buildSecurablesMatrix builds a Securables page: a securable-list grid on top,
// the selected securable's full permission catalog x state in the middle, and
// for a table or view the per-column grants for one permission below — the
// inverse of buildPermissionsMatrix, which is "one securable, every principal"
// to this one's "one principal, every securable".
//
// seed is what the principal already holds (zero for a create dialog);
// candidates seeds the Add picker and find repopulates it from the server as
// the user types. target is called at apply time for the database and principal
// the GRANTs address; applySecurable and applyColumnSecurable route to the right
// gosmo call for each securable's Type. database is only read, for a table's
// columns.
func buildSecurablesMatrix(
	d pageActionRunner, database *gosmo.Database, seed securablesSeed,
	candidates []securable, find securableFindFn, target securablesTarget,
) (*propsheet.Form, propApply) {
	entries, colEntries := seed.entries, seed.colEntries
	p := &securablesMatrix{
		d: d, database: database, find: find, target: target,
		existing:         make(map[securableEntryKey]gosmo.PermissionState, len(entries)),
		securables:       append([]securable(nil), seed.initial...),
		editsBySecurable: make(map[string][]*securableEdit),
		colEdits:         make(map[string]*columnEdit),
	}
	for _, e := range entries {
		k := securable{Type: e.SecurableType, Schema: e.Schema, Name: e.Name}
		p.existing[securableEntryKey{k.key(), e.Permission}] = e.State
	}
	for _, e := range colEntries {
		// e.ObjectType, not a hardcoded "TABLE": a view's column grants key under
		// VIEW, the Type the securable list gives them, and keying them as TABLE
		// makes columnEditKey miss so an existing grant shows as "(none)".
		sec := securable{Type: e.ObjectType, Schema: e.Schema, Name: e.Object}
		state := e.State
		p.colEdits[columnEditKey(sec, string(e.Permission), e.Column)] = &columnEdit{
			sec: sec, permission: string(e.Permission), column: e.Column,
			orig: state, current: state,
		}
	}

	p.permissions = propsheet.NewFilterGrid(propsheet.FilterGridSpec[*securableEdit]{
		Headers: permissionStateColumns, Height: securablesPermsHeight,
		FilterLabel: "Filter permissions", FilterWidth: 28,
		Match: func(e *securableEdit, term string) bool { return core.MatchesAny(term, e.permission) },
		Cells: func(e *securableEdit) []string {
			return []string{e.permission, displayPermState(e.current)}
		},
	})
	p.permissions.BindCellToggle(1, func(e *securableEdit) { e.current = nextPermState(e.current) })

	// -- column-permissions editor ------------------------------------
	p.colSection = propsheet.Section("Column permissions")
	p.colPermSelect = propsheet.Select("Column permission", gosmo.ColumnPermissionNames(), 0)
	p.colHint = propsheet.Hint()
	p.colGrid = controls.NewDataGrid()
	p.colGrid.SetCellCursor(true)
	p.colGrid.SetData(securableColumnColumns, nil)
	propsheet.BindCellToggle(p.colGrid, securableColumnColumns, 1, func() int { return len(p.loadedCols) },
		func(row int) { p.loadedCols[row].current = nextPermState(p.loadedCols[row].current) }, p.colRows)

	p.permSection = propsheet.Section("Permissions")
	p.securableList = propsheet.NewFilterGrid(propsheet.FilterGridSpec[securable]{
		Headers: securableListColumns, Height: securablesGridHeight,
		FilterLabel: "Filter securables", FilterWidth: 28,
		Match: func(s securable, term string) bool {
			return core.MatchesAny(term, s.label(), string(s.Type))
		},
		Cells: func(s securable) []string { return []string{s.label(), string(s.Type)} },
		Show:  p.loadSecurable,
	})
	p.securableList.SetItems(p.securables)

	loadColsBtn := widgets.NewButton("Load Columns", p.loadColumns)

	p.addSelect = propsheet.Select("Add securable", []string{noSecurableCandidates}, 0)
	p.addSelect.SetDirtyTracked(false)
	p.hint = propsheet.Hint()
	p.setCandidates(candidates, "")

	addBtn := widgets.NewButton("Add", p.addSelected)

	searchRow := propsheet.Text("Search to add", "", 28)
	searchRow.SetDirtyTracked(false)
	searchRow.SetOnChange(func(term string) {
		p.searchTerm = term
		p.runSearch()
	})

	permsRow := p.permissions.Row
	colsRow := propsheet.NewGridRow(p.colGrid, securablesColumnsHeight)

	// Both grids report the page's whole dirty state: the sheet asks each row,
	// and a column edit made while the middle grid is clean would otherwise
	// leave Apply disabled.
	permsRow.DirtyFn, permsRow.RevertFn = p.anyDirty, p.revertAll
	colsRow.DirtyFn, colsRow.RevertFn = p.anyDirty, p.revertAll

	f := propsheet.NewForm(
		propsheet.Section("Securables"),
		p.securableList.Filter,
		p.securableList.Row,
		searchRow,
		p.addSelect,
		propsheet.Buttons(addBtn),
		p.hint,
		p.permSection,
		p.permissions.Filter,
		permsRow,
		p.colSection,
		p.colPermSelect,
		propsheet.Buttons(loadColsBtn),
		p.colHint,
		colsRow,
		propsheet.Note(permStateCycleNote+" Tab switches between the grids, and the filter boxes narrow them as you type. \"Search to add\" looks names up on the server — type part of the name of a schema, object, type or certificate, then pick it from the dropdown and click Add to give it its own row. For a table, view or table-valued function, Load Columns fetches its columns so single-column grants can be edited below; a column DENY overrides an object-level GRANT."),
	)
	f.SetApplyConfirm(p.columnsTaken)
	return f, p.apply
}

// editsFor returns s's permission edits, building them from its catalog and the
// seeded grants the first time s is selected.
func (p *securablesMatrix) editsFor(s securable) []*securableEdit {
	if e, ok := p.editsBySecurable[s.key()]; ok {
		return e
	}
	catalog := s.catalog()
	edits := make([]*securableEdit, len(catalog))
	for i, perm := range catalog {
		state := p.existing[securableEntryKey{s.key(), perm}]
		edits[i] = &securableEdit{sec: s, permission: perm, orig: state, current: state}
	}
	p.editsBySecurable[s.key()] = edits
	return edits
}

func (p *securablesMatrix) colRows() [][]string {
	return slicex.Map(p.loadedCols, func(c *columnEdit) []string { return []string{c.column, displayPermState(c.current)} })
}

// clearSelection empties both lower grids. A filter matching nothing must
// reach this: leaving them on the previously selected securable means
// cycling a State there edits, and Apply writes, permissions on a securable
// the page no longer lists.
func (p *securablesMatrix) clearSelection() {
	p.permissions.SetItems(nil)
	p.loadedCols = nil
	resetGrid(p.colGrid, securableColumnColumns, nil, 0)
	p.permSection.SetTitle("Permissions")
	p.colSection.SetTitle("Column permissions")
	p.colHint.Set("No securable selected.")
}

// loadSecurable binds the selected typed securable's permission catalog.
func (p *securablesMatrix) loadSecurable(sec securable, present bool) {
	if !present {
		p.clearSelection()
		return
	}
	p.permissions.SetItems(p.editsFor(sec))
	p.permSection.SetTitle("Permissions for " + sec.label())
	if sec.hasColumns() {
		// The column permissions offered are the securable's own: a
		// multi-statement table function refuses UPDATE (col). The
		// permission picked last stays picked when this one has it too.
		names := sec.columnCatalog()
		picked := p.colPermSelect.Value()
		p.colPermSelect.SetItems(names)
		if i := slices.Index(names, picked); i >= 0 {
			p.colPermSelect.SetSelected(i)
		}
		p.colHint.Set("Click Load Columns to edit per-column grants on " + sec.label() + ".")
	} else {
		p.colHint.Set(string(sec.Type) + " securables have no columns.")
	}
}

// loadColumns is Load Columns: fetch the selected securable's columns and show
// the picked column permission's state on each.
func (p *securablesMatrix) loadColumns() {
	sec, present := p.securableList.Selected()
	if !present || !sec.hasColumns() {
		p.colHint.Set("Select a table, view or table-valued function above first — only those have columns.")
		return
	}
	perm := p.colPermSelect.Value()
	p.colHint.Set("Loading columns for " + sec.label() + "...")

	var cols []*gosmo.Column
	p.d.runPageActionOnce(&p.loadColsBusy, func(ctx context.Context) error {
		// ObjectColumns, not TableByName + Table.Columns: the latter reads
		// sys.tables and so fails on a view, which carries column
		// permissions exactly like a table.
		var err error
		cols, err = p.database.ObjectColumns(ctx, sec.Schema, sec.Name)
		return err
	}, func(err error) {
		if err != nil {
			p.colHint.Set("Error: " + err.Error())
			return
		}
		p.loadedCols = p.loadedCols[:0]
		for _, c := range cols {
			k := columnEditKey(sec, perm, c.Name)
			e, ok := p.colEdits[k]
			if !ok {
				// Absent means no explicit grant on that column: seed a
				// "(none)" edit so cycling it produces a real statement.
				e = &columnEdit{sec: sec, permission: perm, column: c.Name}
				p.colEdits[k] = e
			}
			p.loadedCols = append(p.loadedCols, e)
		}
		p.colSection.SetTitle(fmt.Sprintf("Column permissions — %s %s", perm, sec.label()))
		resetGrid(p.colGrid, securableColumnColumns, p.colRows(), 0)
		p.colHint.Set(fmt.Sprintf("%d columns. Cycling a State here grants on that column only.", len(p.loadedCols)))
	})
}

// setCandidates repopulates the Add picker from a search for term.
//
// The database itself is a securable but not an object, so no name search
// returns it. It is offered whenever the typed term matches its label, as
// the top grid's own filter does.
func (p *securablesMatrix) setCandidates(found []securable, term string) {
	p.available = p.available[:0]
	if dbSec := (securable{Type: gosmo.SecurableDatabase}); core.MatchesAny(term, dbSec.label(), string(dbSec.Type)) {
		p.available = append(p.available, dbSec)
	}
	truncated := len(found) > securableSearchLimit
	if truncated {
		found = found[:securableSearchLimit]
	}
	p.available = append(p.available, found...)

	labels := slicex.Map(p.available, func(s securable) string { return s.label() })
	if len(labels) == 0 {
		labels = []string{noSecurableCandidates}
	}
	p.addSelect.SetItems(labels)
	switch {
	case truncated:
		p.hint.Set(fmt.Sprintf("More than %d matches — type more to narrow the list.", securableSearchLimit))
	case len(p.available) == 0:
		p.hint.Set("Nothing on the server matches that name.")
	default:
		p.hint.Clear()
	}
}

// addSelected is Add: list the picked securable and select its row.
func (p *securablesMatrix) addSelected() {
	if len(p.available) == 0 {
		p.hint.Set("Nothing to add — search for a securable by name first.")
		return
	}
	s := p.available[p.addSelect.Selected()]
	if slices.ContainsFunc(p.securables, func(e securable) bool { return e.key() == s.key() }) {
		// Already present — say so and move to its row rather than leaving
		// the button looking broken.
		p.hint.Set(s.label() + " is already listed — edit its permissions below.")
	} else {
		p.hint.Clear()
		p.securables = append(p.securables, s)
	}
	p.securableList.SetItems(p.securables)
	if !p.securableList.Select(s) {
		// Present, but the filter box is hiding it — selecting row 0 would
		// point the grids at a different securable.
		p.hint.Set(s.label() + " is listed, but the filter above is hiding it.")
		return
	}
}

// runSearch re-queries the server as the user types, coalescing rather than
// queueing: at most one search is in flight, and if the term moved on while it
// was out the completion starts the next. A query per keystroke would put five
// round trips behind "Order" and let an early one land last, repopulating the
// picker from a term already backspaced away.
//
// runPageActionOnce owns the latch: a panicking search releases it, where a
// hand-cleared flag stayed set and killed search for the rest of the showing.
func (p *securablesMatrix) runSearch() {
	if p.searchRunning || p.searchTerm == p.searchedFor {
		return
	}
	want := p.searchTerm
	var found []securable
	p.d.runPageActionOnce(&p.searchRunning, func(ctx context.Context) error {
		var err error
		found, err = p.find(ctx, want)
		return err
	}, func(err error) {
		p.searchedFor = want
		if err != nil {
			p.hint.SetError("Search failed: " + err.Error())
		} else {
			p.setCandidates(found, want)
		}
		p.runSearch()
	})
}

func (p *securablesMatrix) anyDirty() bool {
	for _, edits := range p.editsBySecurable {
		for _, e := range edits {
			if e.current != e.orig {
				return true
			}
		}
	}
	for _, e := range p.colEdits {
		if e.current != e.orig {
			return true
		}
	}
	return false
}

func (p *securablesMatrix) revertAll() {
	for _, edits := range p.editsBySecurable {
		for _, e := range edits {
			e.current = e.orig
		}
	}
	for _, e := range p.colEdits {
		e.current = e.orig
	}
	p.permissions.Refresh()
	resetGrid(p.colGrid, securableColumnColumns, p.colRows(), 0)
}

// heldColumns is the column entries the principal holds on s as the page loaded
// them, in a stable order: what the server still has when apply reaches s,
// since it writes the objects before the columns.
func (p *securablesMatrix) heldColumns(s securable) []*gosmo.ColumnPermissionEntry {
	var held []*gosmo.ColumnPermissionEntry
	for _, k := range slices.Sorted(maps.Keys(p.colEdits)) {
		if e := p.colEdits[k]; e.sec == s && e.orig != permStateNone {
			held = append(held, &gosmo.ColumnPermissionEntry{
				Column: e.column, Permission: gosmo.ObjectPermission(e.permission), State: e.orig})
		}
	}
	return held
}

// columnsTaken is the page's Apply question: the principal's column entries the
// object-level edits take with them. An entry with an edit of its own is left
// out, since apply writes the columns after the objects and so has the last
// word — except Grant With Grant to Grant, which only takes the option off a
// grant that is by then gone.
func (p *securablesMatrix) columnsTaken() string {
	var taken []string
	for _, s := range p.securables {
		if !s.hasColumns() {
			continue
		}
		held := p.heldColumns(s)
		for _, e := range p.editsBySecurable[s.key()] {
			if e.current == e.orig {
				continue
			}
			verb, opts := permTransition(e.orig, e.current)
			opts = db.CascadeOverColumns(verb, opts, e.permission, held)
			lost := slices.DeleteFunc(db.ColumnEntriesTaken(verb, opts, e.permission, held), func(c *gosmo.ColumnPermissionEntry) bool {
				edit := p.colEdits[columnEditKey(s, e.permission, c.Column)]
				if edit.current == edit.orig {
					return false
				}
				_, o := permTransition(edit.orig, edit.current)
				return !o.GrantOptionOnly
			})
			if len(lost) > 0 {
				taken = append(taken, s.label()+": "+db.ColumnEntriesText(lost, opts, columnsTakenLimit))
			}
		}
	}
	return columnsTakenWarning(taken)
}

// apply writes every changed state. Both loops walk a stable order rather than
// ranging their map: map order changes every run, so which statements landed
// before a mid-apply failure isn't reproducible and Script Changes reorders its
// output between presses. editsFor is only called with a securable from the
// securables slice.
func (p *securablesMatrix) apply(ctx context.Context) error {
	database, principal := p.target()
	for _, s := range p.securables {
		for _, e := range p.editsBySecurable[s.key()] {
			if e.current == e.orig {
				continue
			}
			verb, opts := permTransition(e.orig, e.current)
			opts = db.CascadeOverColumns(verb, opts, e.permission, p.heldColumns(s))
			if err := applySecurable(ctx, database, verb, opts, e.sec, e.permission, principal); err != nil {
				return err
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(p.colEdits)) {
		e := p.colEdits[k]
		if e.current == e.orig {
			continue
		}
		verb, opts := permTransition(e.orig, e.current)
		if err := applyColumnSecurable(ctx, database, verb, opts, e.sec, e.permission, e.column, principal); err != nil {
			return err
		}
	}
	return nil
}

// applySecurable issues one object/schema/database-scoped state change.
func applySecurable(ctx context.Context, d *gosmo.Database, verb gosmo.PermissionVerb, opts gosmo.PermissionOptions, s securable, permission, principal string) error {
	return securablePermApply(d, s.gosmo(nil))(ctx, verb, opts, permission, principal)
}

// applyColumnSecurable issues one column-level state change. Only tables and
// views reach it — securable.hasColumns gates the editor that produces these
// edits.
func applyColumnSecurable(ctx context.Context, d *gosmo.Database, verb gosmo.PermissionVerb, opts gosmo.PermissionOptions, s securable, permission, column, principal string) error {
	return securablePermApply(d, s.gosmo([]string{column}))(ctx, verb, opts, permission, principal)
}
