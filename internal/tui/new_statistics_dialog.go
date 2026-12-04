package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// new_statistics_dialog.go is the New Statistics dialog (a table's Statistics
// folder), built on newObjectDialog; it adds the table the statistic is created
// on, as New Column Master Key adds a database.
//
// The column list is ordered on purpose: the leading column is the one the
// histogram is built on, and only that one. The rest contribute to the density
// vector, so a statistic on (b, a) answers different estimates than one on
// (a, b); hence a grid with Move Up/Move Down rather than checkboxes.

// nstatSamplingItems is the sampling choice in the order the request reads it
// back: 0 leaves the server to pick, 1 is a full scan, 2 takes the percentage
// from the row below.
var nstatSamplingItems = []string{"Server default", "Full scan", "Sample percent"}

// nstatPrefetch is the one fetch this dialog needs: the table's columns for the
// picker, and its existing statistic names for the uniqueness preflight.
type nstatPrefetch struct {
	columns       []*gosmo.Column
	existingNames *nameSet
	// unindexedView is set for a view without its unique clustered index:
	// SQL Server creates statistics only on an indexed view (Msg 1940, or
	// 1939 for one that is not even schema-bound).
	unindexedView bool
}

// NewStatisticsDialog is the New Statistics creation dialog.
type NewStatisticsDialog struct {
	newObjectDialog[nstatPrefetch]

	dbName string
	schema string
	table  string
	node   *explorerNode
	// onView is whether table names a view (nodeData.OnView).
	onView bool

	name     *propsheet.TextRow
	sampling *propsheet.SelectRow
	samplePc *propsheet.TextRow
	filter   *propsheet.TextRow
	noRecomp *propsheet.CheckRow
	incr     *propsheet.CheckRow
	autoDrop *propsheet.CheckRow
	persist  *propsheet.CheckRow

	// columns is the ordered column list the grid edits.
	columns []string
}

// NewNewStatisticsDialog creates the dialog and wires its callbacks.
func NewNewStatisticsDialog(app *App) *NewStatisticsDialog {
	d := &NewStatisticsDialog{}
	d.init(app, newObjectConfig[nstatPrefetch]{
		title:   "New Statistics",
		noun:    "Statistics",
		pages:   []string{"General"},
		fetch:   d.fetchPrefetch,
		build:   d.buildPages,
		refresh: func(sc *db.ServerConn) { d.app.explorer.ReloadFolders(sc, sameNodeAs(d.node)) },
	})
	return d
}

// show opens the dialog for one table's or view's Statistics folder.
func (d *NewStatisticsDialog) show(sc *db.ServerConn, node *explorerNode) {
	d.node = node
	d.onView = node.data.OnView
	d.dbName, d.schema, d.table = node.data.DBName, node.data.Schema, node.data.Name
	// Script Changes opens its query window in the database the statement runs in,
	// not the connection's default.
	d.scriptDatabase = d.dbName
	d.columns = nil
	d.newObjectDialog.show(sc)
	d.SetHeader("Database: "+d.dbName, ownerHeader(d.onView)+gosmo.QualifiedName(d.schema, d.table))
}

func (d *NewStatisticsDialog) fetchPrefetch(ctx context.Context, sc *db.ServerConn) (*nstatPrefetch, error) {
	t, err := findIndexed(ctx, sc, d.dbName, d.schema, d.table)
	if err != nil {
		return nil, err
	}
	cols, err := t.Columns(ctx)
	if err != nil {
		return nil, err
	}
	stats, err := t.Statistics(ctx)
	if err != nil {
		return nil, err
	}
	existing := newNameSet(databaseCollation(t.Database()))
	for _, st := range stats {
		existing.Add(st.Name)
	}
	pf := &nstatPrefetch{columns: cols, existingNames: existing}
	if _, ok := t.(*gosmo.View); ok {
		indexes, err := t.Indexes(ctx)
		if err != nil {
			return nil, err
		}
		pf.unindexedView = !slices.ContainsFunc(indexes, func(i *gosmo.Index) bool { return i.IsClustered })
	}
	return pf, nil
}

func (d *NewStatisticsDialog) buildPages(pf *nstatPrefetch) {
	d.name = propsheet.Text("Name", "ST_"+d.table, 40)
	d.sampling = propsheet.Select("Sampling", nstatSamplingItems, 0)
	d.samplePc = propsheet.Int("Sample percent", 50, 1, 100, "%")
	d.filter = propsheet.Text("Filter predicate", "", 60)
	d.noRecomp = propsheet.Check("Do not recompute automatically", false)
	d.incr = propsheet.Check("Incremental (per partition)", false)
	d.autoDrop = propsheet.Check("Drop automatically on schema change", false)
	d.persist = propsheet.Check("Persist sample percent", false)

	// Each option is greyed where the server lacks it (gosmo refuses it there
	// too), and Persist also while Sampling has nothing to persist: it needs
	// a full scan or a sample percent (gosmo refuses that as well).
	var info *gosmo.ServerInfo
	if d.sc != nil && d.sc.Server != nil {
		info = d.sc.Server.Info()
	}
	autoDropOK, persistOK := info.SupportsStatisticsAutoDrop(), info.SupportsPersistSamplePercent()
	d.autoDrop.SetEnabled(autoDropOK)
	syncPersist := func() {
		on := persistOK && d.sampling.Selected() != 0
		d.persist.SetEnabled(on)
		if !on {
			d.persist.SetChecked(false)
		}
	}
	syncPersist()
	d.sampling.SetOnChange(func(string) { syncPersist() })

	rows := []propsheet.Row{
		propsheet.Section("Statistics"),
		d.name,
		propsheet.Static(ownerNoun(d.onView), gosmo.QualifiedName(d.schema, d.table)),
	}
	rows = append(rows, orderedColumnRows(&d.columns, nidxColumnNames(pf.columns),
		"Columns", "This table has no columns.")...)
	rows = append(rows,
		propsheet.Section("Sampling"),
		d.sampling, d.samplePc,
		propsheet.Section("Filter"),
		d.filter,
		propsheet.Section("Options"),
		d.noRecomp, d.incr, d.autoDrop, d.persist,
		propsheet.Note("The first column is the one the histogram is built on; the rest only contribute to the density vector, so the order matters. Sample percent applies only when Sampling is set to it."),
		propsheet.Note("Incremental builds the statistic per partition and requires a partitioned table. Do not recompute leaves the statistic unchanged until UPDATE STATISTICS is run against it."),
		propsheet.Note("Drop automatically (AUTO_DROP) lets a change to a column the statistic covers drop it instead of being blocked by it. Persist sample percent keeps a Full scan's or Sample percent's sample for later automatic updates."),
	)
	if !autoDropOK || !persistOK {
		rows = append(rows, propsheet.Note(nstatUnsupportedNote(autoDropOK, persistOK)))
	}

	d.forms[0] = propsheet.NewForm(rows...)
	// The request is built by preflight on the UI goroutine and captured by the
	// step, which runs on the pipeline's.
	var req gosmo.CreateStatisticRequest
	d.applyFns[0] = func(ctx context.Context) error { return d.createStatistic(ctx, req) }
	d.objectName = func() string { return strings.TrimSpace(d.name.Value()) }
	d.preflight = func() error {
		req = d.request()
		name := d.objectName()
		if name == "" {
			return fmt.Errorf("statistics name is required")
		}
		if pf.existingNames.Has(name) {
			return fmt.Errorf("a statistics object named %q already exists on %s", name, gosmo.QualifiedName(d.schema, d.table))
		}
		if len(d.columns) == 0 {
			return fmt.Errorf("add at least one column")
		}
		if pf.unindexedView {
			return fmt.Errorf("%s has no unique clustered index — statistics can be created only on an indexed view", gosmo.QualifiedName(d.schema, d.table))
		}
		return nil
	}
}

func (d *NewStatisticsDialog) createStatistic(ctx context.Context, req gosmo.CreateStatisticRequest) error {
	t, err := findIndexed(ctx, d.sc, d.dbName, d.schema, d.table)
	if err != nil {
		return err
	}
	_, err = t.CreateStatistic(ctx, req)
	return err
}

// request assembles the CreateStatisticRequest from the form.
func (d *NewStatisticsDialog) request() gosmo.CreateStatisticRequest {
	req := gosmo.CreateStatisticRequest{
		Name:             d.objectName(),
		Columns:          d.columns,
		FilterDefinition: strings.TrimSpace(d.filter.Value()),
		NoRecompute:      d.noRecomp.Checked(),
		Incremental:      d.incr.Checked(),
		AutoDrop:         d.autoDrop.Enabled() && d.autoDrop.Checked(),
		// Enabled only while Sampling is a full scan or a percent.
		PersistSamplePercent: d.persist.Enabled() && d.persist.Checked(),
	}
	switch d.sampling.Selected() {
	case 1:
		req.FullScan = true
	case 2:
		if n, err := d.samplePc.IntValue(); err == nil {
			req.SamplePercent = int(n)
		}
	}
	return req
}

// nstatUnsupportedNote says which options this server lacks, and so why
// they are greyed.
func nstatUnsupportedNote(autoDropOK, persistOK bool) string {
	switch {
	case !autoDropOK && !persistOK:
		return "This server supports neither option: Drop automatically needs SQL Server 2022 or later, and Persist sample percent SQL Server 2019, 2017 CU1 or 2016 SP1 CU4 or later."
	case !autoDropOK:
		return "Drop automatically needs SQL Server 2022 or later."
	}
	return "Persist sample percent needs SQL Server 2019, 2017 CU1 or 2016 SP1 CU4 or later."
}

// orderedColumnRows is an ordered column picker: a grid of what has been chosen,
// in order, plus Add/Remove/Move Up/Move Down over the available names. list is
// the model the buttons edit (the caller's own slice, so it reads the result back
// without a callback).
//
// The order is the point: a statistics object's leading column is the only one
// that gets a histogram, so a picker that lost the order would quietly build a
// different statistic from the one described.
func orderedColumnRows(list *[]string, available []string, section, emptyNote string) []propsheet.Row {
	headers := []string{"Ord", "Column name"}
	rowsFor := func() [][]string {
		out := make([][]string, len(*list))
		for i, name := range *list {
			out[i] = []string{strconv.Itoa(i + 1), name}
		}
		return out
	}
	grid := controls.NewDataGrid()
	grid.SetData(headers, rowsFor())
	grid.SetCellCursor(true)

	addRow := propsheet.Select("Column to add", available, 0)
	hint := propsheet.Hint()

	current := -1
	noCommit := func() {}
	sync := func() { current = grid.SelectedRow() }
	reload := propsheet.BindGridDetail(grid, headers, rowsFor, noCommit, sync)

	move := func(delta int) {
		to := current + delta
		if current < 0 || current >= len(*list) || to < 0 || to >= len(*list) {
			return
		}
		(*list)[current], (*list)[to] = (*list)[to], (*list)[current]
		reload()
		grid.SetSelectedCell(to, 0)
		sync()
	}

	addBtn := widgets.NewButton("Add", func() {
		name := addRow.Value()
		if name == "" {
			return
		}
		if slices.Contains(*list, name) {
			hint.SetError(name + " is already in the list.")
			return
		}
		hint.Clear()
		*list = append(*list, name)
		reload()
	})
	removeBtn := widgets.NewButton("Remove", func() {
		if current < 0 || current >= len(*list) {
			hint.Set("Select a column to remove.")
			return
		}
		hint.Clear()
		*list = slices.Delete(*list, current, current+1)
		current = -1
		reload()
	})

	gridRow := propsheet.NewGridRow(grid, 6)
	// The grid mirrors a list the buttons own, so its dirty state is that list's and
	// reverting restores the list rather than the rows.
	gridRow.DirtyFn = func() bool { return len(*list) > 0 }
	gridRow.RevertFn = func() {
		*list = nil
		current = -1
		reload()
	}

	rows := []propsheet.Row{
		propsheet.Section(section),
		gridRow,
		addRow,
		propsheet.Buttons(addBtn, removeBtn,
			widgets.NewButton("Move Up", func() { move(-1) }),
			widgets.NewButton("Move Down", func() { move(1) })),
		hint,
	}
	if len(available) == 0 {
		rows = append(rows, propsheet.Note(emptyNote))
	}
	return rows
}
