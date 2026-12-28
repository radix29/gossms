package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/deadlock"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/gossms/internal/xevent"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/layout"
)

// xevent_deadlocks.go is the Extended Events viewer's deadlocks: the details
// pane's Deadlock section on any xml_deadlock_report event — who waited for
// which lock, held by whom, running what — and Deadlocks, the viewer on the
// ones system_health recorded (Extended Events folder, Tools menu). The read
// is internal/deadlock's, shared with the command line's monitor deadlocks.

// xeDeadlockTimeout bounds the Deadlocks read: the server parses every event
// in system_health's files to find them, over a minute on a busy one
// (docs/cli.md, monitor deadlocks), which xeReadTimeout would cut off.
const xeDeadlockTimeout = 10 * time.Minute

// xeDeadlockHeading is the section's heading in the details pane.
const xeDeadlockHeading = "Deadlock"

// deadlocksMenuItem is Deadlocks on sc, for the Extended Events folder.
func (a *App) deadlocksMenuItem(sc *db.ServerConn) controls.MenuItem {
	return gate.Item(controls.MenuItem{Label: "Deadlocks", Action: func() { a.showDeadlocks(sc) }},
		sc, "", gate.ViewServerState)
}

// deadlocksAvailable reports whether sc has a system_health to read and the
// login may read it. Azure SQL Database has no server-scoped sessions.
func deadlocksAvailable(sc *db.ServerConn) bool {
	return sc != nil && explorerSupport(sc).has(oeMonitorTools) && !databaseScopedXEvents(sc) &&
		gate.Allows(sc, "", gate.ViewServerState)
}

// showDeadlocks opens the viewer on system_health's deadlocks, or raises the
// one already open on sc and reads them again.
func (a *App) showDeadlocks(sc *db.ServerConn) {
	if !a.requireConn(sc) {
		return
	}
	idx := a.panels.FindIndex(func(p layout.Panel) bool {
		v, ok := p.(*XEventViewer)
		return ok && v.host == sc && v.deadlocks
	})
	if idx < 0 {
		v := newDeadlocksViewer(a, sc)
		idx = a.panels.AddPanel(v)
		a.connectXEventViewer(v)
	} else if v := a.panels.PanelAt(idx).(*XEventViewer); v.conn != nil {
		v.refreshTarget()
	}
	a.panels.SetActiveIndex(idx)
	a.focusPanels()
}

func newDeadlocksViewer(a *App, sc *db.ServerConn) *XEventViewer {
	v := NewXEventViewer(a, sc, deadlock.Session, "", false)
	v.deadlocks = true
	v.hiddenCols = loadXEHiddenColumns(a, v.columnsKey())
	v.updateStatus()
	return v
}

// readDeadlocks is the Deadlocks viewer's one read.
func (r *xeReader) readDeadlocks(ctx context.Context) (xeBatch, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, xeDeadlockTimeout)
	defer cancel()
	read, err := deadlock.Read(ctx, r.sc.Server)
	if e, ok := errors.AsType[*deadlock.SessionError](err); ok {
		return xeBatch{}, false, fmt.Errorf("%w. %s", e, e.Hint)
	}
	if err != nil {
		return xeBatch{}, false, err
	}
	b := xeBatch{source: read.Source, truncated: read.Truncated, events: convertXEvents(read.Events)}
	reports := make([]*gosmo.DeadlockReport, len(read.Events))
	var decoded []*gosmo.DeadlockReport
	for i, e := range read.Events {
		// One that does not decode stays listed; its details pane says why.
		if rep, err := deadlock.Decode(e); err == nil {
			reports[i], decoded = rep, append(decoded, rep)
		}
	}
	b.databaseNames = deadlock.DatabaseNames(ctx, r.sc.Server, decoded)
	for i, rep := range reports {
		if rep != nil {
			b.events[i].Fields = slices.Concat(deadlockFields(rep, b.databaseNames), b.events[i].Fields)
		}
	}
	b.events = newestByTime(b.events, len(b.events))
	return b, false, nil
}

// deadlockFields are the grid's columns for a deadlock: the event itself
// carries only its graph.
func deadlockFields(rep *gosmo.DeadlockReport, names map[int]string) []xevent.Value {
	sum := deadlock.Summarize(rep, names)
	return []xevent.Value{
		{Name: "victims", Value: strings.Join(sum.Victims, ", ")},
		{Name: "processes", Value: strconv.Itoa(len(rep.Processes))},
		{Name: "databases", Value: strings.Join(sum.Databases, ", ")},
		{Name: "objects", Value: strings.Join(sum.Objects, ", ")},
	}
}

// deadlockLines is e's Deadlock section in the details pane, nil for any
// other event. names maps the database ids a 2017 RTM report leaves unnamed;
// w is eventLines'.
func deadlockLines(e *xevent.Event, names map[int]string, w int) []string {
	if e.Name != deadlock.EventName {
		return nil
	}
	val, ok := e.Field(deadlock.ReportField)
	if !ok {
		return nil
	}
	lines := []string{"", xeDeadlockHeading}
	row := func(name, value string) {
		if value != "" {
			lines = append(lines, xeValueLines(xevent.Value{Name: name, Value: value}, len("Transaction"), w)...)
		}
	}
	rep, err := gosmo.DecodeDeadlockReport([]byte(val.Value))
	if err != nil {
		row("Unreadable", err.Error())
		return lines
	}
	if len(rep.Victims) == 0 {
		row("Victim", "none: the server resolved it without ending a session")
	}
	for i := range rep.Processes {
		p := &rep.Processes[i]
		who := deadlockProcessName(rep, p.ID)
		if p.Victim {
			who += " (victim: its transaction was rolled back)"
		}
		lines = append(lines, "", strings.ToUpper(who[:1])+who[1:])
		waits := deadlockWaits(rep, p)
		for _, wait := range waits {
			row("Waited for", wait.what)
			row("Held by", wait.holders)
			row("Behind", wait.ahead)
		}
		if len(waits) == 0 {
			row("Waited for", strings.TrimSpace(p.LockMode+" "+strings.TrimSpace(p.WaitResource)))
		}
		row("Module", deadlockModule(p))
		row("Running", p.Statement())
		row("Login", joinNonEmpty(", ", p.Login, prefixed("host ", p.Host), p.ClientApp))
		database := deadlock.Database(p, names)
		if database == "" && p.DatabaseID > 0 {
			database = "id " + strconv.Itoa(p.DatabaseID)
		}
		row("Database", database)
		row("Isolation", p.IsolationLevel)
		row("Transaction", joinNonEmpty(", ", p.TransactionName, fmt.Sprintf("%d bytes of log", p.LogUsed),
			fmt.Sprintf("deadlock priority %d", p.DeadlockPriority)))
		row("Wait time", fmt.Sprintf("%d ms", p.WaitTimeMS))
	}
	return lines
}

// deadlockWait is one resource a process waited for: what it is, who held it,
// and who was ahead in the queue for it without holding it.
type deadlockWait struct{ what, holders, ahead string }

func deadlockWaits(rep *gosmo.DeadlockReport, p *gosmo.DeadlockProcess) []deadlockWait {
	var out []deadlockWait
	for i := range rep.Resources {
		res := &rep.Resources[i]
		for _, wt := range res.Waiters {
			if wt.ProcessID != p.ID {
				continue
			}
			mode := wt.Mode
			if mode == "" && res.WaitType == "" {
				mode = p.LockMode
			}
			w := deadlockWait{what: deadlockResource(res)}
			if mode != "" {
				w.what = mode + " on " + w.what
			}
			if wt.RequestType == "convert" {
				w.what += " (converting a lock it held)"
			}
			var holders, ahead []string
			var own []string
			for _, o := range res.Owners {
				// A converting waiter owns the lock too, and blocked itself
				// only when nobody else is listed.
				if o.ProcessID == p.ID {
					if o.RequestType == "" {
						own = append(own, o.Mode)
					}
					continue
				}
				who := deadlockProcessName(rep, o.ProcessID)
				if o.Mode != "" {
					who += " (" + o.Mode + ")"
				}
				// The server lists a request queued ahead (wait, convert) as an
				// owner too, marked with its type: that mode is not held.
				if o.RequestType != "" {
					ahead = append(ahead, who)
				} else {
					holders = append(holders, who)
				}
			}
			if len(holders)+len(ahead) == 0 && len(own) > 0 {
				holders = []string{"itself (" + strings.Join(own, ", ") + ")"}
			}
			w.holders, w.ahead = strings.Join(holders, ", "), strings.Join(ahead, ", ")
			out = append(out, w)
		}
	}
	return out
}

// deadlockProcessName names the process id: its session, with its ecid when
// several of the session's tasks took part (a parallel plan's workers).
func deadlockProcessName(rep *gosmo.DeadlockReport, id string) string {
	p, ok := rep.Process(id)
	if !ok {
		return id
	}
	name := "session " + strconv.Itoa(p.SessionID)
	for i := range rep.Processes {
		if o := &rep.Processes[i]; o.ID != id && o.SessionID == p.SessionID {
			return name + " ecid " + strconv.Itoa(p.ExecutionContextID)
		}
	}
	return name
}

// deadlockResourceKinds names a report's resource elements.
var deadlockResourceKinds = map[string]string{
	"keylock":         "key",
	"ridlock":         "row",
	"pagelock":        "page",
	"objectlock":      "object",
	"hobtlock":        "heap or index",
	"databaselock":    "database",
	"filelock":        "file",
	"extentlock":      "extent",
	"metadatalock":    "metadata",
	"allocunitlock":   "allocation unit",
	"applicationlock": "application lock",
	"xactlock":        "transaction",
	"exchangeEvent":   "parallel exchange",
}

// deadlockResource describes res: its kind, then the object and index, or
// what the kind has instead.
func deadlockResource(res *gosmo.DeadlockResource) string {
	kind := deadlockResourceKinds[res.Kind]
	if kind == "" {
		kind = res.Kind
	}
	page := ""
	if f, ok := res.Attributes["fileid"]; ok {
		page = f + ":" + res.Attributes["pageid"]
	}
	what := joinNonEmpty(" ", kind, page, res.ObjectName, prefixed("index ", res.IndexName), res.WaitType)
	if res.ObjectName == "" && res.DatabaseID > 0 {
		what += " in database id " + strconv.Itoa(res.DatabaseID)
	}
	return what
}

// deadlockModule is the module and line p was in, empty for ad hoc SQL.
func deadlockModule(p *gosmo.DeadlockProcess) string {
	for _, f := range p.Frames {
		if f.ProcName != "" && f.ProcName != "adhoc" && f.ProcName != "unknown" {
			return fmt.Sprintf("%s line %d", f.ProcName, f.Line)
		}
	}
	return ""
}

// prefixed is prefix+s, or empty when s is.
func prefixed(prefix, s string) string {
	if s == "" {
		return ""
	}
	return prefix + s
}

func joinNonEmpty(sep string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), sep)
}
