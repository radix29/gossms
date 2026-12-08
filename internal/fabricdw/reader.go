package fabricdw

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/radix29/gosmo"
)

const (
	fabricLoadTimeout = 2 * time.Minute
	fabricReadTimeout = 30 * time.Second
)

// FabricSourceErrors preserves each source's failure when no new data is usable.
type FabricSourceErrors struct {
	Pool, Request error
}

func (e *FabricSourceErrors) Error() string {
	return errors.Join(fmt.Errorf("pool insights: %w", e.Pool), fmt.Errorf("request history: %w", e.Request)).Error()
}

func (e *FabricSourceErrors) Unwrap() []error { return []error{e.Pool, e.Request} }

type fabricPoolRow struct {
	name            sql.NullString
	at, until       time.Time
	used, available sql.NullFloat64
	cache           sql.NullBool
}

type fabricRequestRow struct {
	database, pool                                                   sql.NullString
	at                                                               time.Time
	count, remoteCount, diskCount, memoryCount, cpuCount, cacheCount int64
	cpu, remote, disk, memory, cacheMemory, cacheTotal               sql.NullFloat64
}

// Read loads only the explicitly selected warehouse on this dedicated
// connection. Both sources share one server clock/window, but fail independently.
// One successful empty source is still a new snapshot; two failed reads return
// an error so callers retain their old snapshot and its original bucket times.
func Read(ctx context.Context, server *gosmo.Server, warehouse string, interval time.Duration, columns int) (*FabricSnapshot, error) {
	if server == nil || server.DB() == nil {
		return nil, errors.New("fabric activity requires an open warehouse connection")
	}
	if warehouse == "" {
		return nil, errors.New("select a warehouse for Fabric activity")
	}
	// Validate geometry before acquiring a connection; the real anchor is read below.
	if _, err := NewFabricWindow(time.Now(), interval, columns); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, fabricLoadTimeout)
	defer cancel()
	unlink := context.AfterFunc(server.Context(), cancel)
	defer unlink()
	acquireCtx, acquireCancel := context.WithTimeout(ctx, fabricReadTimeout)
	pin, err := gosmo.AcquireConn(acquireCtx, server.DB(), "")
	acquireCancel()
	if err != nil {
		return nil, fmt.Errorf("fabric connection: %w", err)
	}
	defer releaseFabricConn(ctx, pin)
	readCtx, readCancel := context.WithTimeout(ctx, fabricReadTimeout)
	var now time.Time
	var database sql.NullString
	err = pin.Conn.QueryRowContext(readCtx, "SELECT SYSUTCDATETIME(), DB_NAME()").Scan(&now, &database)
	readCancel()
	if err != nil {
		return nil, fmt.Errorf("fabric clock/context: %w", err)
	}
	collation := ""
	if info := server.Info(); info != nil {
		collation = info.Collation
	}
	if !database.Valid || database.String == "" || !gosmo.SameName(collation, database.String, warehouse) {
		return nil, fmt.Errorf("fabric warehouse scope: expected %q, connected to %q", warehouse, database.String)
	}
	window, err := NewFabricWindow(now, interval, columns)
	if err != nil {
		return nil, err
	}
	args := []any{
		sql.Named("from_bound", window.From.Format("2006-01-02T15:04:05.000000")),
		sql.Named("to_bound", window.To.Format("2006-01-02T15:04:05.000000")),
		sql.Named("interval_bound", int64(interval/time.Minute)),
	}
	pools, poolErr := readFabricPools(ctx, pin.Conn, args)
	requestArgs := append(args, sql.Named("database_bound", database.String))
	requests, requestErr := readFabricRequests(ctx, pin.Conn, requestArgs, database.String, collation)
	if errors.Is(requestErr, sql.ErrConnDone) || errors.Is(requestErr, driver.ErrBadConn) {
		requests, requestErr = retryFabricRequests(ctx, server, requestArgs, database.String, collation)
	}
	validBucket := func(at time.Time) bool {
		return !at.Before(window.From) && at.Before(window.To) && at.Sub(window.From)%interval == 0
	}
	if poolErr == nil {
		for _, r := range pools {
			if !r.at.Before(r.until) || !r.at.Before(window.To) ||
				!r.until.After(window.From) || r.until.After(window.To) {
				poolErr = errors.New("pool insights returned an invalid event period")
				break
			}
		}
	}
	if requestErr == nil {
		for _, r := range requests {
			if !validBucket(r.at) {
				requestErr = errors.New("request history returned an out-of-window or unaligned bucket")
				break
			}
		}
	}
	if poolErr != nil && requestErr != nil {
		return nil, &FabricSourceErrors{Pool: poolErr, Request: requestErr}
	}
	s := fabricSnapshot(window, now.UTC(), database.String, pools, requests, poolErr, requestErr)
	if poolErr == nil {
		s.WorkspaceCapacity = readFabricCapacity(ctx, pin.Conn)
		s.PoolMetadata = readFabricPoolMetadata(ctx, pin.Conn)
	}
	return s, nil
}

func readFabricCapacity(ctx context.Context, conn *sql.Conn) string {
	ctx, cancel := context.WithTimeout(ctx, fabricReadTimeout)
	defer cancel()
	var capacity sql.NullString
	if err := conn.QueryRowContext(ctx, fabricCapacitySQL).Scan(&capacity); err != nil {
		return ""
	}
	return strings.TrimSpace(capacity.String)
}

func readFabricPoolMetadata(ctx context.Context, conn *sql.Conn) map[string]FabricPoolMetadata {
	ctx, cancel := context.WithTimeout(ctx, fabricReadTimeout)
	defer cancel()
	rows, err := conn.QueryContext(ctx, fabricPoolMetadataSQL)
	if err != nil {
		return nil
	}
	defer rows.Close()
	result := make(map[string]FabricPoolMetadata)
	for rows.Next() {
		var name string
		var optimized sql.NullBool
		var maximum sql.NullFloat64
		if err := rows.Scan(&name, &optimized, &maximum); err != nil {
			return nil
		}
		var metadata FabricPoolMetadata
		if optimized.Valid {
			metadata.OptimizedForReads = &optimized.Bool
		}
		if maximum.Valid && maximum.Float64 >= 0 {
			metadata.MaxResourcePercentage = &maximum.Float64
		}
		result[name] = metadata
	}
	if rows.Err() != nil || rows.Close() != nil {
		return nil
	}
	return result
}

func releaseFabricConn(ctx context.Context, pin *gosmo.PinnedConn) {
	ctx, cancel := context.WithTimeout(ctx, fabricReadTimeout)
	defer cancel()
	_, _ = pin.Release(ctx)
}

func retryFabricRequests(ctx context.Context, server *gosmo.Server, args []any, database, collation string) ([]fabricRequestRow, error) {
	ctx, cancel := context.WithTimeout(ctx, fabricReadTimeout)
	defer cancel()
	pin, err := gosmo.AcquireConn(ctx, server.DB(), "")
	if err != nil {
		return nil, fmt.Errorf("request history connection: %w", err)
	}
	defer releaseFabricConn(ctx, pin)
	if !gosmo.SameName(collation, pin.Home(), database) {
		return nil, fmt.Errorf("fabric warehouse scope: expected %q, connected to %q", database, pin.Home())
	}
	return readFabricRequests(ctx, pin.Conn, args, database, collation)
}

func readFabricPools(ctx context.Context, conn *sql.Conn, args []any) ([]fabricPoolRow, error) {
	ctx, cancel := context.WithTimeout(ctx, fabricReadTimeout)
	defer cancel()
	rows, err := conn.QueryContext(ctx, fabricPoolSQL, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []fabricPoolRow
	for rows.Next() {
		var r fabricPoolRow
		if err := rows.Scan(&r.name, &r.at, &r.until, &r.used, &r.available, &r.cache); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return result, nil
}

func readFabricRequests(ctx context.Context, conn *sql.Conn, args []any, database, collation string) ([]fabricRequestRow, error) {
	ctx, cancel := context.WithTimeout(ctx, fabricReadTimeout)
	defer cancel()
	rows, err := conn.QueryContext(ctx, fabricRequestSQL, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []fabricRequestRow
	for rows.Next() {
		var r fabricRequestRow
		if err := rows.Scan(&r.database, &r.pool, &r.at, &r.count, &r.remoteCount, &r.diskCount,
			&r.memoryCount, &r.cpuCount, &r.cacheCount, &r.cpu, &r.remote, &r.disk, &r.memory, &r.cacheMemory, &r.cacheTotal); err != nil {
			return nil, err
		}
		if !r.database.Valid || r.database.String == "" || !gosmo.SameName(collation, r.database.String, database) {
			return nil, fmt.Errorf("request history scope: expected %q, received %q", database, r.database.String)
		}
		result = append(result, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return result, nil
}
