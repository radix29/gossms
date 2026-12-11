package tui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
)

type tableColumnsResult struct {
	columns []*gosmo.Column
	err     error
}

func tableSummaryRows(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([][]string, error) {
	return tableSummaryWithColumns(ctx, sc, node, nil)
}

func tableSummaryWithColumns(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, known *tableColumnsResult) ([][]string, error) {
	n := node.data
	rows := [][]string{{"Name", n.Name}, {"Schema", n.Schema}}
	if sc.IsFabricDW() {
		health, err := tableHealthRows(ctx, sc, n)
		if err != nil {
			return append(rows, []string{"Rows", unavailableValue},
				[]string{"Health status", displayError(err).Error()}), err
		}
		return append(rows, health...), nil
	}
	t, err := findTable(ctx, sc, n.DBName, n.Schema, n.Name)
	if err != nil {
		return append(rows, []string{"Status", displayError(err).Error()}), err
	}
	var readErr error
	columnsText := unavailableValue
	var columns int
	if sc.Server.Info().IsDatabaseScoped() {
		// The SDK selects the database's own pool where cross-database SQL is unavailable.
		if known == nil {
			known = &tableColumnsResult{}
			known.columns, known.err = t.Columns(ctx)
		}
		if known.err == nil {
			columnsText = strconv.Itoa(len(known.columns))
		} else {
			readErr = errors.Join(readErr, known.err)
		}
	} else if err := sc.Server.DB().QueryRowContext(ctx,
		"SELECT COUNT(*) FROM "+gosmo.QuoteName(n.DBName)+".sys.columns WHERE object_id = @p1",
		t.ObjectID).Scan(&columns); err == nil && columns > 0 {
		columnsText = strconv.Itoa(columns)
	} else {
		readErr = errors.Join(readErr, err)
	}
	rows = append(rows, []string{"Columns", columnsText})
	countText := unavailableValue
	if count, err := t.RowCount(ctx); err == nil {
		countText = core.FormatThousands(count)
	} else {
		readErr = errors.Join(readErr, err)
	}
	rows = append(rows, []string{"Rows (approx.)", countText})
	space, err := t.SpaceUsed(ctx)
	readErr = errors.Join(readErr, err)
	for _, label := range []string{"Data (MB)", "LOB (MB)", "Index (MB)", "Reserved (MB)", "Unused (MB)"} {
		value := unavailableValue
		if err == nil {
			kb := space.DataKB
			switch label {
			case "LOB (MB)":
				kb = space.LOBKB
			case "Index (MB)":
				kb = space.IndexKB
			case "Reserved (MB)":
				kb = space.ReservedKB
			case "Unused (MB)":
				kb = space.UnusedKB
			}
			value = formatMB(float64(kb) / 1024)
		}
		rows = append(rows, []string{label, value})
	}
	return rows, readErr
}

func tableHealthRows(ctx context.Context, sc *dbconn.ServerConn, n nodeData) ([][]string, error) {
	rows, err := readTableHealthRows(ctx, sc, n)
	if err == nil || ctx.Err() != nil || !gosmo.IsTransient(err) {
		return rows, err
	}
	timer := time.NewTimer(200 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return readTableHealthRows(ctx, sc, n)
	}
}

func readTableHealthRows(ctx context.Context, sc *dbconn.ServerConn, n nodeData) ([][]string, error) {
	pin, err := gosmo.AcquireConn(ctx, sc.Server.DB(), "")
	if err != nil {
		return nil, err
	}
	defer func() { _, _ = pin.Release(ctx) }()
	if n.DBName != "" && n.DBName != pin.Home() {
		if _, err := pin.Conn.ExecContext(ctx, "USE "+gosmo.QuoteName(n.DBName)); err != nil {
			return nil, err
		}
	}
	sqlRows, err := pin.Conn.QueryContext(ctx,
		"EXEC sys.sp_get_table_health_metrics @table_name = @p1", n.Schema+"."+n.Name)
	if err != nil {
		return nil, err
	}
	defer sqlRows.Close()
	names, err := sqlRows.Columns()
	if err != nil {
		return nil, err
	}
	if !sqlRows.Next() {
		if err := sqlRows.Err(); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("table health metrics returned no row")
	}
	values, dest := make([]any, len(names)), make([]any, len(names))
	for i := range values {
		dest[i] = &values[i]
	}
	if err := sqlRows.Scan(dest...); err != nil {
		return nil, err
	}
	if err := sqlRows.Close(); err != nil {
		return nil, err
	}
	if err := sqlRows.Err(); err != nil {
		return nil, err
	}
	fields := map[string]string{}
	for i, name := range names {
		value := unavailableValue
		if values[i] != nil {
			if b, ok := values[i].([]byte); ok {
				value = string(b)
			} else {
				value = fmt.Sprint(values[i])
			}
		}
		fields[strings.ToLower(name)] = value
	}
	var rows [][]string
	for _, field := range [][2]string{
		{"PhysicalRowCount", "Physical rows"},
		{"DeletedRowCount", "Deleted rows"},
		{"FileCount", "Files"},
		{"FileSizeInBytes", "Size (MB)"},
		{"SnapshotVersion", "Snapshot version"},
		{"CheckpointVersion", "Checkpoint version"},
		{"PotentialAnomalyDescription", "Health"},
	} {
		if value, ok := fields[strings.ToLower(field[0])]; ok {
			if field[0] == "FileSizeInBytes" {
				bytes, err := strconv.ParseInt(value, 10, 64)
				value = unavailableValue
				if err == nil && bytes >= 0 {
					value = fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
				}
			}
			rows = append(rows, []string{field[1], value})
		}
	}
	// Closing SQL rows can hide cancellation from Rows.Err; check the caller too.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("table health metrics returned no summary fields")
	}
	return rows, nil
}
