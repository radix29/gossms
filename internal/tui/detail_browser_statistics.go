package tui

import (
	"context"
	"fmt"
	"strconv"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
)

func statisticsFolderDetail(ctx context.Context, sc *db.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	owner, err := indexedFor(loaderCtx{ctx: ctx, sc: sc}, node)
	if err != nil {
		return nil, nil, err
	}
	stats, err := owner.Statistics(ctx)
	if err != nil {
		return nil, nil, err
	}
	n := node.data
	object := func(st *gosmo.Statistic) nodeData {
		return nodeData{
			Type: NodeStatistic, DBName: n.DBName, Schema: n.Schema,
			Name: st.Name, TableName: n.Name, OnView: n.OnView, IndexOwned: statisticIndexOwned(st),
		}
	}
	stats = filterObjects(n.Filter, stats, object)
	fabric := sc.IsFabricDW()
	headers := []string{"Name", "Rows", "Sampling Rate", "Last Updated"}
	if fabric {
		headers = []string{"Name", "Auto Created", "User Created", "Last Updated"}
	}
	rows := make([][]string, 0, len(stats))
	for _, st := range stats {
		second, third := "N/A", "N/A"
		// Missing DMV rows also scan as zero; only populated, available
		// metadata can report a real row count.
		if fabric {
			second, third = boolStr(st.IsAutoCreated), boolStr(st.IsUserCreated)
		} else if !st.LastUpdated.IsZero() {
			second = strconv.FormatInt(st.TotalRows, 10)
			if st.TotalRows > 0 {
				third = fmt.Sprintf("%.1f %%", float64(st.RowsSampled)/float64(st.TotalRows)*100)
			}
		}
		rows = append(rows, []string{
			st.Name, second, third, orDefault(formatSQLDate(st.LastUpdated), "N/A"),
		})
		*objs = append(*objs, object(st))
	}
	return headers, rows, nil
}

func statisticDetailRef(sc *db.ServerConn, n nodeData) *gosmo.Statistic {
	d := sc.Server.DatabaseRef(n.DBName)
	if n.OnView {
		return d.ViewRef(n.Schema, n.TableName).StatisticRef(n.Name)
	}
	return d.TableRef(n.Schema, n.TableName).StatisticRef(n.Name)
}

func statisticDetail(ctx context.Context, sc *db.ServerConn, node *explorerNode) ([]string, [][]string, error) {
	if !sc.IsFabricDW() {
		return []string{"Property", "Value"}, basicDetailRows(node), nil
	}

	n := node.data
	st := statisticDetailRef(sc, n)
	cols, rows := []string{"Property", "Value"}, basicDetailRows(node)
	rows = append(rows, []string{"Object", gosmo.QualifiedName(n.Schema, n.TableName)})
	hdr, err := st.Header(ctx)
	if err != nil {
		if se, ok := gosmo.AsSQLError(err); ok && se.Number == 16542 && n.Name == "ACE-Cardinality" {
			rows = append(rows, []string{"Note",
				"Fabric Warehouse does not expose a statistics header for ACE-Cardinality (error 16542)."})
			return cols, rows, nil
		}
		return nil, nil, err
	}

	samplingRate := "n/a"
	if hdr.Rows > 0 {
		samplingRate = fmt.Sprintf("%.1f %%", float64(hdr.RowsSampled)/float64(hdr.Rows)*100)
	}
	rows = append(rows,
		[]string{"Last updated", orDefault(hdr.Updated, "Never")},
		[]string{"Rows", strconv.FormatInt(hdr.Rows, 10)},
		[]string{"Rows sampled", strconv.FormatInt(hdr.RowsSampled, 10)},
		[]string{"Sampling rate", samplingRate},
		[]string{"Steps", strconv.Itoa(hdr.Steps)},
		[]string{"Density", fmt.Sprintf("%.8f", hdr.Density)},
		[]string{"Average key length", fmt.Sprintf("%.1f", hdr.AverageKeyLength)},
		[]string{"String index", orDefault(hdr.StringIndex, "n/a")},
		[]string{"Filter expression", orDefault(hdr.FilterExpression, "n/a")},
		[]string{"Unfiltered rows", strconv.FormatInt(hdr.UnfilteredRows, 10)},
	)
	return cols, rows, nil
}
