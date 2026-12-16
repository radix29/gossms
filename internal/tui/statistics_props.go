package tui

import (
	"context"
	"fmt"
	"math"
	"strconv"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/scripting"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// statisticPropPages builds the page set for Statistics Properties. There's
// no Permissions page, for the same reason Index Properties has none:
// statistics aren't a SQL Server securable class. No recompute/Incremental
// are read-only (General and Details) rather than editable toggles: SQL
// Server has no ALTER STATISTICS to flip them in isolation, only UPDATE
// STATISTICS ... WITH NORECOMPUTE, so changing them is folded into the
// Details page's Update Statistics action instead of the Apply pipeline.
func statisticPropPages(d *PropDialog, sc *db.ServerConn, dbName, schema, table, name string, onView bool) []propPage {
	return []propPage{
		pageStatisticGeneral(sc, dbName, schema, table, name),
		pageStatisticColumns(sc, dbName, schema, table, name),
		pageStatisticFilter(d, sc, dbName, schema, table, name),
		pageStatisticDetails(d, sc, dbName, schema, table, name),
		pageStatisticHistogram(sc, dbName, schema, table, name),
		pageStatisticDensityVector(sc, dbName, schema, table, name),
		withRequiresOn(pageExtendedProperties(sc, dbName, func() gosmo.ExtendedPropertyLevel {
			return gosmo.ExtendedPropertyLevel{
				Level0Type: "SCHEMA", Level0Name: schema,
				Level1Type: extPropObjectLevel(onView), Level1Name: table,
				Level2Type: "STATISTICS", Level2Name: name,
			}
		}), dbName, schema, table, gate.ObjectWriteRights()...),
	}
}

// findStatistic resolves dbName/schema/table/name to the table or view it is
// on and its *gosmo.Statistic, mirroring findIndex.
func findStatistic(ctx context.Context, sc *db.ServerConn, dbName, schema, table, name string) (indexedObject, *gosmo.Statistic, error) {
	t, err := findIndexed(ctx, sc, dbName, schema, table)
	if err != nil {
		return nil, nil, err
	}
	st, err := t.StatisticByName(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	return t, st, nil
}

func pageStatisticGeneral(sc *db.ServerConn, dbName, schema, table, name string) propPage {
	return propPage{
		title: "General",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			t, st, err := findStatistic(ctx, sc, dbName, schema, table, name)
			if err != nil {
				return nil, nil, err
			}

			ownerSchema, ownerName, ownerKind := indexedIdentity(t)
			createdBy := "System"
			if st.IsUserCreated {
				createdBy = "User"
			}
			samplingRate := "n/a"
			if !sc.IsFabricDW() && st.TotalRows > 0 {
				samplingRate = fmt.Sprintf("%.1f %%", float64(st.RowsSampled)/float64(st.TotalRows)*100)
			}
			// n/a where the server cannot report it, so None never stands
			// for "unknown".
			persisted := "None"
			switch {
			case sc.IsFabricDW() || sc.Server != nil && !sc.Server.Info().SupportsPersistSamplePercent():
				persisted = "n/a"
			case st.PersistedSamplePercent > 0:
				persisted = strconv.FormatFloat(st.PersistedSamplePercent, 'f', -1, 64) + " %"
			}
			metadataCount := func(n int64) string {
				if sc.IsFabricDW() {
					return "n/a"
				}
				return strconv.FormatInt(n, 10)
			}

			f := propsheet.NewForm(
				propsheet.Section("Statistics identity"),
				propsheet.Static("Statistics name", st.Name),
				propsheet.Static("Created by", createdBy),
				propsheet.Static("Auto-created", boolStr(st.IsAutoCreated)),
				propsheet.Static("User-created", boolStr(st.IsUserCreated)),
				propsheet.Static("No recompute", boolStr(st.NoRecompute)),
				propsheet.Static("Incremental", boolStr(st.IsIncremental)),
				propsheet.Static("Auto drop", boolStr(st.AutoDrop)),
				propsheet.Static("Persisted sample", persisted),
				propsheet.Section("Parent object"),
				propsheet.Static("Schema", ownerSchema),
				propsheet.Static("Object", ownerName),
				propsheet.Static("Object type", ownerKind),
				propsheet.Section("Current statistics metadata"),
				propsheet.Static("Last updated", formatSQLDate(st.LastUpdated)),
				propsheet.Static("Rows", metadataCount(st.TotalRows)),
				propsheet.Static("Rows sampled", metadataCount(st.RowsSampled)),
				propsheet.Static("Sampling rate", samplingRate),
				propsheet.Static("Steps", metadataCount(int64(st.Steps))),
				propsheet.Static("Unfiltered rows", metadataCount(st.UnfilteredRows)),
				propsheet.Static("Modification counter", metadataCount(st.ModificationCounter)),
			)
			return f, nil, nil
		},
	}
}

// pageStatisticColumns is a read-only grid of this statistic's columns plus
// a "selected column" detail section — the same read-only-listing shape
// Table Properties' own Columns page uses. Sort order is always "Ascending"
// — SQL Server statistics have no per-column sort direction of their own
// (unlike an index's key columns), so nothing is queried for it.
func pageStatisticColumns(sc *db.ServerConn, dbName, schema, table, name string) propPage {
	return propPage{
		title: "Columns",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			t, st, err := findStatistic(ctx, sc, dbName, schema, table, name)
			if err != nil {
				return nil, nil, err
			}
			statCols, err := st.Columns(ctx)
			if err != nil {
				return nil, nil, err
			}
			tableCols, err := t.Columns(ctx)
			if err != nil {
				return nil, nil, err
			}
			colByName := make(map[string]*gosmo.Column, len(tableCols))
			for _, c := range tableCols {
				colByName[c.Name] = c
			}

			rows := make([][]string, len(statCols))
			for i, name := range statCols {
				rows[i] = []string{strconv.Itoa(i + 1), name, "Ascending"}
			}
			grid := controls.NewDataGrid()
			grid.SetData(indexKeyColumns, rows)
			grid.SetCellCursor(true)

			nameStatic := propsheet.Static("Selected column", "")
			dataTypeStatic := propsheet.Static("Data type", "")
			nullableStatic := propsheet.Static("Nullable", "")
			computedStatic := propsheet.Static("Computed", "")
			collationStatic := propsheet.Static("Collation", "")
			detail := propsheet.NewStaticBlock(nameStatic, dataTypeStatic, nullableStatic, computedStatic, collationStatic)
			syncFromSelection := func(row int) {
				if row < 0 || row >= len(statCols) {
					detail.Set()
					return
				}
				c, ok := colByName[statCols[row]]
				if !ok {
					detail.Set(statCols[row])
					return
				}
				detail.Set(statCols[row], c.TypeString(), boolStr(c.IsNullable),
					boolStr(c.IsComputed), orDefault(c.Collation, "n/a"))
			}
			grid.OnSelectRow = syncFromSelection
			if len(statCols) > 0 {
				syncFromSelection(0)
			}

			f := propsheet.NewForm(
				propsheet.Section("Statistics columns"),
				propsheet.NewGridRow(grid, 8),
				propsheet.Section("Column details"),
				nameStatic, dataTypeStatic, nullableStatic, computedStatic, collationStatic,
				propsheet.Note("The histogram is built on the leading column only. Additional columns contribute density information used by the optimizer."),
			)
			return f, nil, nil
		},
	}
}

// pageStatisticFilter is Statistics Properties' Filter page — shares
// buildFilterInfoForm with Index Properties' own Filter page.
func pageStatisticFilter(d *PropDialog, sc *db.ServerConn, dbName, schema, table, name string) propPage {
	return propPage{
		title: "Filter",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			_, st, err := findStatistic(ctx, sc, dbName, schema, table, name)
			if err != nil {
				return nil, nil, err
			}
			f := buildFilterInfoForm(d, whereTargetOf(st.Table()), st.HasFilter, st.FilterDef)
			return f, nil, nil
		},
	}
}

// statisticSamplingMethod describes how the last update actually sampled:
// rows sampled over rows in the header. Not PersistedSamplePercent, which is
// only the policy a future automatic update reuses — it once stood in here,
// so a 50-of-100-row sample read "Sample 0.0 %" (or the persisted policy).
// An empty header and a zero-row sample are named rather than shown as a
// rate, and a sample short of full never rounds up to 100 %.
func statisticSamplingMethod(hdr *gosmo.StatisticHeader) string {
	switch {
	case hdr.Updated == "":
		return "Not yet computed"
	case hdr.Rows <= 0:
		return "No rows"
	case hdr.RowsSampled >= hdr.Rows:
		return "Full scan"
	case hdr.RowsSampled <= 0:
		return "No rows sampled"
	}
	pct := math.Floor(float64(hdr.RowsSampled)/float64(hdr.Rows)*1000) / 10
	return fmt.Sprintf("Sample %.1f %%", pct)
}

// pageStatisticDetails is Statistics Properties' Details page:
// DBCC SHOW_STATISTICS ... WITH STAT_HEADER's fields, plus Update
// Statistics/Script actions that run immediately, independent of
// OK/Cancel/Apply.
func pageStatisticDetails(d *PropDialog, sc *db.ServerConn, dbName, schema, table, name string) propPage {
	return propPage{
		title: "Details",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			_, st, err := findStatistic(ctx, sc, dbName, schema, table, name)
			if err != nil {
				return nil, nil, err
			}
			hdr, err := st.Header(ctx)
			if err != nil {
				return nil, nil, err
			}

			samplingMethod := statisticSamplingMethod(hdr)

			source := nodeData{Type: NodeStatistic, DBName: dbName, Schema: schema, TableName: table, Name: st.Name}
			statusRow := propsheet.Static("Last action", "")
			updateBtn := d.asyncStatusButton("Update Statistics", statusRow, "Updating...", func(ctx context.Context) (string, error) {
				if err := st.Update(ctx, gosmo.StatisticsUpdateOptions{FullScan: true}); err != nil {
					return "", err
				}
				return "Statistics updated (full scan)", nil
			}, func() { d.app.staleMaintenanceDetails(sc, source, false) })
			// gosmo's Scripter, the same statement Object Explorer's Script
			// Statistics as ▸ CREATE To emits: a hand-built CREATE here once
			// dropped the filter, NORECOMPUTE and INCREMENTAL, so a filtered
			// statistic scripted as an unfiltered one.
			scriptCreateBtn := widgets.NewButton("Script as CREATE", func() {
				statusRow.SetValue("Scripting...")
				var text string
				d.runPageAction(func(ctx context.Context) error {
					var err error
					text, err = scriptVerbFor(scripting.Statistic, scripting.Create).gen(ctx, sc,
						nodeData{DBName: dbName, Schema: schema, TableName: table, Name: st.Name})
					return err
				}, func(err error) {
					if err != nil {
						statusRow.SetValue("Error: " + err.Error())
						return
					}
					statusRow.SetValue("")
					d.app.openQueryWithText(sc, dbName, text)
				})
			})
			// statisticUpdateVerb collects the statement Update Statistics
			// above runs, rather than formatting a second copy that would
			// drift from gosmo's.
			scriptUpdateBtn := widgets.NewButton("Script as UPDATE", func() {
				statusRow.SetValue("Scripting...")
				var text string
				d.runPageAction(func(ctx context.Context) error {
					var err error
					text, err = statisticUpdateVerb.gen(ctx, sc,
						nodeData{DBName: dbName, Schema: schema, TableName: table, Name: st.Name})
					return err
				}, func(err error) {
					if err != nil {
						statusRow.SetValue("Error: " + err.Error())
						return
					}
					statusRow.SetValue("")
					d.app.openQueryWithText(sc, dbName, text)
				})
			})

			f := propsheet.NewForm(
				propsheet.Section("Statistics details"),
				propsheet.Static("Last updated", orDefault(hdr.Updated, "Never")),
				propsheet.Static("Rows", strconv.FormatInt(hdr.Rows, 10)),
				propsheet.Static("Rows sampled", strconv.FormatInt(hdr.RowsSampled, 10)),
				propsheet.Static("Sampling method", samplingMethod),
				propsheet.Static("Steps", strconv.Itoa(hdr.Steps)),
				propsheet.Static("Density", fmt.Sprintf("%.8f", hdr.Density)),
				propsheet.Static("Average key length", fmt.Sprintf("%.1f", hdr.AverageKeyLength)),
				propsheet.Static("String index", orDefault(hdr.StringIndex, "n/a")),
				propsheet.Static("Unfiltered rows", strconv.FormatInt(hdr.UnfilteredRows, 10)),
				propsheet.Section("Update options"),
				propsheet.Static("No recompute", boolStr(st.NoRecompute)),
				propsheet.Static("Incremental", boolStr(st.IsIncremental)),
				propsheet.Section("Actions"),
				propsheet.Buttons(updateBtn, scriptCreateBtn, scriptUpdateBtn),
				statusRow,
				propsheet.Note("Update Statistics runs immediately (full scan), independent of OK/Cancel/Apply. Press F5 to refresh this page's numbers afterward."),
			)
			return f, nil, nil
		},
	}
}

func pageStatisticHistogram(sc *db.ServerConn, dbName, schema, table, name string) propPage {
	return propPage{
		title: "Histogram",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			_, st, err := findStatistic(ctx, sc, dbName, schema, table, name)
			if err != nil {
				return nil, nil, err
			}
			cols, err := st.Columns(ctx)
			if err != nil {
				return nil, nil, err
			}
			leadCol := "?"
			if len(cols) > 0 {
				leadCol = cols[0]
			}
			steps, err := st.Histogram(ctx)
			if err != nil {
				return nil, nil, err
			}

			rows := make([][]string, len(steps))
			for i, s := range steps {
				rows[i] = []string{strconv.Itoa(i + 1), s.RangeHighKey,
					fmt.Sprintf("%.0f", s.EqRows), fmt.Sprintf("%.0f", s.RangeRows)}
			}
			grid := controls.NewDataGrid()
			grid.SetData([]string{"Step", "Range high key", "Eq rows", "Range rows"}, rows)
			grid.SetCellCursor(true)

			rangeHiStatic := propsheet.Static("Range high key", "")
			eqStatic := propsheet.Static("Equal rows", "")
			rangeStatic := propsheet.Static("Range rows", "")
			distinctStatic := propsheet.Static("Distinct range rows", "")
			avgStatic := propsheet.Static("Average range rows", "")
			detail := propsheet.NewStaticBlock(rangeHiStatic, eqStatic, rangeStatic, distinctStatic, avgStatic)
			syncFromSelection := func(row int) {
				if row < 0 || row >= len(steps) {
					detail.Set()
					return
				}
				s := steps[row]
				detail.Set(s.RangeHighKey, fmt.Sprintf("%.0f", s.EqRows), fmt.Sprintf("%.0f", s.RangeRows),
					strconv.FormatInt(s.DistinctRangeRows, 10), fmt.Sprintf("%.4f", s.AvgRangeRows))
			}
			grid.OnSelectRow = syncFromSelection
			if len(steps) > 0 {
				syncFromSelection(0)
			}

			f := propsheet.NewForm(
				propsheet.Section("Histogram on leading key column: "+leadCol),
				propsheet.NewGridRow(grid, 10),
				propsheet.Section("Selected step"),
				rangeHiStatic, eqStatic, rangeStatic, distinctStatic, avgStatic,
				propsheet.Note("The histogram exists only for the statistic's leading (first) column."),
			)
			return f, nil, nil
		},
	}
}

func pageStatisticDensityVector(sc *db.ServerConn, dbName, schema, table, name string) propPage {
	return propPage{
		title: "Density Vector",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			_, st, err := findStatistic(ctx, sc, dbName, schema, table, name)
			if err != nil {
				return nil, nil, err
			}
			densities, err := st.DensityVector(ctx)
			if err != nil {
				return nil, nil, err
			}

			rows := make([][]string, len(densities))
			for i, dv := range densities {
				rows[i] = []string{dv.Columns, fmt.Sprintf("%.8f", dv.AllDensity), fmt.Sprintf("%.1f", dv.AverageLength)}
			}
			grid := controls.NewDataGrid()
			grid.SetData([]string{"Columns", "All density", "Average length"}, rows)
			grid.SetCellCursor(true)

			f := propsheet.NewForm(
				propsheet.Section("All density and average length"),
				propsheet.NewGridRow(grid, 8),
				propsheet.Note("Density values are used for predicates that can't be estimated directly from the histogram — one row per leading-column prefix of the statistic's columns."),
			)
			return f, nil, nil
		},
	}
}
