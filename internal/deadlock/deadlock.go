// Package deadlock reads the deadlocks SQL Server recorded for itself — the
// xml_deadlock_report events of the system_health event session — and sums a
// report up. The command line's monitor deadlocks and the Extended Events
// viewer's Deadlocks share it. gosmo and the standard library only.
package deadlock

import (
	"context"
	"errors"
	"slices"
	"strconv"

	gosmo "github.com/radix29/gosmo"
)

const (
	// Session is the event session every SQL Server runs from startup.
	Session = "system_health"
	// EventName is the event it records each deadlock as.
	EventName = "xml_deadlock_report"
	// ReportField is that event's field holding the <deadlock> graph.
	ReportField = "xml_report"
)

// SessionError is a system_health with nothing to read: Msg says why, Hint
// how to put it right.
type SessionError struct{ Msg, Hint string }

func (e *SessionError) Error() string { return e.Msg }

// Events is one read of system_health's deadlocks, in the target's order.
type Events struct {
	Events []gosmo.XEvent
	Source string // the target read: event_file or ring_buffer
	// Truncated is set when a ring_buffer came back cut, its oldest events
	// missing.
	Truncated bool
}

// Read reads system_health's deadlock events from its event_file target, the
// server filtering out every other event, or from its ring_buffer when it has
// no file. The server still parses every event in the files, so on a busy one
// it can take a minute or more. A session that is missing, stopped or without
// either target is a *SessionError.
func Read(ctx context.Context, s *gosmo.Server) (Events, error) {
	es, err := s.XEvents().SessionByName(ctx, Session)
	if errors.Is(err, gosmo.ErrNotFound) {
		return Events{}, &SessionError{"the system_health event session does not exist",
			"It is created with the server; it may have been dropped. It can be recreated from the server's " +
				"Install\\u_tables.sql script."}
	}
	if err != nil {
		return Events{}, err
	}
	if !es.IsRunning {
		return Events{}, &SessionError{"the system_health event session is not running",
			"Start it: ALTER EVENT SESSION system_health ON SERVER STATE = START."}
	}
	if _, ok := es.Target(gosmo.XETargetEventFile); ok {
		pattern, err := es.EventFilePattern()
		if err != nil {
			return Events{}, err
		}
		events, _, err := s.XEvents().ReadFileEvents(ctx, pattern, gosmo.EventFileCursor{}, 0, []string{EventName})
		if err != nil {
			return Events{}, err
		}
		return Events{Events: events, Source: gosmo.XETargetEventFile}, nil
	}
	if _, ok := es.Target(gosmo.XETargetRingBuffer); ok {
		data, err := es.ReadRingBuffer(ctx)
		if err != nil {
			return Events{}, err
		}
		out := Events{Source: gosmo.XETargetRingBuffer, Truncated: data.Truncated}
		for _, e := range data.Events {
			if e.Name == EventName {
				out.Events = append(out.Events, e)
			}
		}
		return out, nil
	}
	return Events{}, &SessionError{"the system_health event session has no event_file or ring_buffer target",
		"Its targets have been altered; add one: ALTER EVENT SESSION system_health ON SERVER ADD TARGET package0.ring_buffer."}
}

// ErrNoReport is a deadlock event carrying no graph.
var ErrNoReport = errors.New("the event has no xml_report")

// Decode decodes e's graph.
func Decode(e gosmo.XEvent) (*gosmo.DeadlockReport, error) {
	f, ok := e.Field(ReportField)
	if !ok || !f.IsXML {
		return nil, ErrNoReport
	}
	return gosmo.DecodeDeadlockReport([]byte(f.Value))
}

// DatabaseNames maps the database ids the processes name without a name —
// 2017 RTM writes none (gosmo.DeadlockProcess.Database) — to the catalog's
// names. It reads the catalog only when one is missing, and a failed read
// leaves the names out: the deadlocks still answer.
func DatabaseNames(ctx context.Context, s *gosmo.Server, reports []*gosmo.DeadlockReport) map[int]string {
	if !slices.ContainsFunc(reports, func(r *gosmo.DeadlockReport) bool {
		return slices.ContainsFunc(r.Processes, func(p gosmo.DeadlockProcess) bool {
			return p.Database == "" && p.DatabaseID > 0
		})
	}) {
		return nil
	}
	dbs, err := s.Databases(ctx)
	if err != nil {
		return nil
	}
	names := make(map[int]string, len(dbs))
	for _, db := range dbs {
		names[db.ID] = db.Name
	}
	return names
}

// Database is p's database name: the report's, else names' for its id.
func Database(p *gosmo.DeadlockProcess, names map[int]string) string {
	if p.Database != "" {
		return p.Database
	}
	return names[p.DatabaseID]
}

// Summary is a deadlock in one row: each list without repeats, in the
// report's order.
type Summary struct {
	Victims   []string // spids; none for an intra-query parallelism deadlock
	Databases []string
	Objects   []string
}

// Summarize sums r up, naming databases with names (DatabaseNames).
func Summarize(r *gosmo.DeadlockReport, names map[int]string) Summary {
	var s Summary
	for _, id := range r.Victims {
		if p, ok := r.Process(id); ok {
			s.Victims = appendNew(s.Victims, strconv.Itoa(p.SessionID))
		}
	}
	for i := range r.Processes {
		s.Databases = appendNew(s.Databases, Database(&r.Processes[i], names))
	}
	for _, res := range r.Resources {
		s.Objects = appendNew(s.Objects, res.ObjectName)
	}
	return s
}

// appendNew appends s to list unless it is empty or already there.
func appendNew(list []string, s string) []string {
	if s == "" || slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}
