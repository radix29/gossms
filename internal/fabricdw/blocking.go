package fabricdw

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"

	"github.com/radix29/gosmo"
)

//go:embed sql/blocking.sql
var blockingSQL string

//go:embed sql/blocking-text.sql
var blockingTextSQL string

// BlockingSnapshot is request-level blocking among the sessions visible to the
// caller. Recent text is optional: Fabric restricts the connections DMV to admins.
type BlockingSnapshot struct {
	Sessions            []*gosmo.ActiveSession
	IdleTextUnavailable bool
}

// ReadBlocking reads the selected warehouse without preparing any server objects.
// Idle sessions remain in the snapshot so an open transaction's head is not lost.
func ReadBlocking(ctx context.Context, server *gosmo.Server, warehouse string) (*BlockingSnapshot, error) {
	if server == nil || server.DB() == nil {
		return nil, errors.New("fabric blocking requires an open warehouse connection")
	}
	if warehouse == "" || strings.EqualFold(warehouse, "master") {
		return nil, errors.New("select a warehouse for Fabric blocking")
	}
	ctx, cancel := context.WithTimeout(ctx, fabricReadTimeout)
	defer cancel()
	unlink := context.AfterFunc(server.Context(), cancel)
	defer unlink()
	pin, err := gosmo.AcquireConn(ctx, server.DB(), "")
	if err != nil {
		return nil, fmt.Errorf("fabric blocking connection: %w", err)
	}
	defer releaseFabricConn(ctx, pin)
	var database string
	if err := pin.Conn.QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&database); err != nil {
		return nil, fmt.Errorf("fabric blocking context: %w", err)
	}
	collation := ""
	if info := server.Info(); info != nil {
		collation = info.Collation
	}
	if !gosmo.SameName(collation, database, warehouse) {
		return nil, fmt.Errorf("fabric warehouse scope: expected %q, connected to %q", warehouse, database)
	}
	rows, err := pin.Conn.QueryContext(ctx, blockingSQL)
	if err != nil {
		return nil, fmt.Errorf("fabric blocking: %w", err)
	}
	defer rows.Close()
	snapshot := new(BlockingSnapshot)
	idle := false
	for rows.Next() {
		s := new(gosmo.ActiveSession)
		if err := rows.Scan(&s.SessionID, &s.BlockingSessionID, &s.Status,
			&s.OpenTransactionCount, &s.HostName, &s.Command, &s.WaitType,
			&s.WaitTimeMS, &s.WaitResource, &s.CommandText); err != nil {
			return nil, fmt.Errorf("fabric blocking row: %w", err)
		}
		snapshot.Sessions = append(snapshot.Sessions, s)
		idle = idle || (s.OpenTransactionCount > 0 && s.Command == "")
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if idle {
		snapshot.IdleTextUnavailable = !readBlockingText(ctx, pin.Conn, snapshot.Sessions)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return snapshot, nil
}

func readBlockingText(ctx context.Context, conn *sql.Conn, sessions []*gosmo.ActiveSession) bool {
	rows, err := conn.QueryContext(ctx, blockingTextSQL)
	if err != nil {
		return false
	}
	defer rows.Close()
	texts := make(map[int]string)
	for rows.Next() {
		var id int
		var text sql.NullString
		if err := rows.Scan(&id, &text); err != nil {
			return false
		}
		// MARS can expose several connections; only the most recently read
		// connection represents the last batch, even when its text was evicted.
		if _, seen := texts[id]; !seen {
			texts[id] = text.String
		}
	}
	if rows.Err() != nil || rows.Close() != nil {
		return false
	}
	for _, s := range sessions {
		s.RecentText = texts[s.SessionID]
	}
	return true
}

// ReadSessionForKill reads the current identity in the selected warehouse before
// confirmation. Fabric has neither HOST_NAME() nor the native waiting-task DMV.
func ReadSessionForKill(ctx context.Context, server *gosmo.Server, warehouse string, sessionID int) (*gosmo.ActiveSession, error) {
	if server == nil || server.DB() == nil || warehouse == "" ||
		strings.EqualFold(warehouse, "master") || sessionID <= 0 {
		return nil, errors.New("session termination requires an open warehouse and positive session ID")
	}
	ctx, cancel := context.WithTimeout(ctx, fabricReadTimeout)
	defer cancel()
	unlink := context.AfterFunc(server.Context(), cancel)
	defer unlink()
	pin, err := gosmo.AcquireConn(ctx, server.DB(), "")
	if err != nil {
		return nil, err
	}
	defer releaseFabricConn(ctx, pin)
	var database string
	if err := pin.Conn.QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&database); err != nil {
		return nil, err
	}
	collation := ""
	if info := server.Info(); info != nil {
		collation = info.Collation
	}
	if !gosmo.SameName(collation, database, warehouse) {
		return nil, fmt.Errorf("fabric warehouse scope: expected %q, connected to %q", warehouse, database)
	}
	const statement = `SELECT s.session_id, ISNULL(s.login_name,N''), ISNULL(s.host_name,N''),
ISNULL(s.program_name,N''), DB_NAME(s.database_id), ISNULL(s.host_process_id,0),
CAST(CASE WHEN ISNULL(s.host_name,N'')=ISNULL(caller.host_name,N'') THEN 1 ELSE 0 END AS bit), s.is_user_process
FROM sys.dm_exec_sessions AS s CROSS JOIN sys.dm_exec_sessions AS caller
WHERE s.session_id=@session_id AND caller.session_id=@@SPID
AND s.database_id=DB_ID() AND s.is_user_process=1`
	session := new(gosmo.ActiveSession)
	var name sql.NullString
	err = pin.Conn.QueryRowContext(ctx, statement, sql.Named("session_id", sessionID)).Scan(
		&session.SessionID, &session.LoginName, &session.HostName, &session.ProgramName,
		&name, &session.HostProcessID, &session.FromCallerHost, &session.IsUserProcess)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("session %d: %w", sessionID, gosmo.ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	session.DatabaseName = name.String
	return session, nil
}
