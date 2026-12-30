package tui

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
)

// ssis_operations_rows.go is the reads behind SSISOperationsPanel and what they
// become on screen.

// ssisRowText is one row of the grid with its text in the details pane. op is
// set on a row of the list, which opens.
type ssisRowText struct {
	key   string // what tells it from the others, for the details pane's cache
	op    *ssisOpRow
	cells []string
	text  *ssisDetailText
}

// same reports whether o is the same operation, whatever its state now, or the
// same row of one.
func (r ssisRowText) same(o ssisRowText) bool {
	if r.op != nil && o.op != nil {
		return r.op.id == o.op.id
	}
	return r.key == o.key
}

// ssisDetailText is label and value pairs over a body.
type ssisDetailText struct {
	pairs []string
	body  string
}

func (r ssisRowText) lines(w int) []string {
	// As LogViewer.detailLines: an indented body needs a column of its own.
	if w < 5 || r.text == nil {
		return nil
	}
	var out []string
	for i := 0; i+1 < len(r.text.pairs); i += 2 {
		if v := r.text.pairs[i+1]; v != "" {
			out = append(out, core.PadRight(r.text.pairs[i], 13)+flattenLogText(v))
		}
	}
	return append(out, policyDetailSection("Text", r.text.body, w)...)
}

// ssisOpsRead is one read's result. op is the open operation, nil for a list.
type ssisOpsRead struct {
	op        *ssisOpRow
	columns   []string
	rows      []ssisRowText
	truncated bool

	// messages is what the panel shows once it has these rows. more reports rows
	// that follow the ones shown, rather than replace them.
	messages ssisMessageSpan
	more     bool
}

// ssisMessageSpan is which of an operation's messages are shown: the ones after
// the id after, 0 for all of them, up to the id last, 0 for none.
type ssisMessageSpan struct{ after, last int64 }

var ssisOpsColumns = []string{"ID", "Type", "Object", "Status", "Started ▼", "Duration", "Caller"}

// readSSISOperations reads the list view is of.
func readSSISOperations(ctx context.Context, sc *db.ServerConn, view ssisOpsView, period time.Duration) (ssisOpsRead, error) {
	is := sc.Server.IntegrationServices()
	f := gosmo.SSISOperationFilter{Limit: ssisOpsLimit}
	if period > 0 && view.kind != ssisOpsActive {
		f.Since = time.Now().Add(-period)
	}
	var ops []*ssisOpRow
	switch view.kind {
	case ssisOpsExecutions:
		f.Folder, f.Project, f.Package = view.folder, view.project, view.pkg
		runs, err := is.Executions(ctx, f)
		if err != nil {
			return ssisOpsRead{}, err
		}
		ops = slicex.Map(runs, ssisExecutionRow)
	case ssisOpsValidations:
		f.Folder, f.Project, f.Package = view.folder, view.project, view.pkg
		vals, err := is.Validations(ctx, f)
		if err != nil {
			return ssisOpsRead{}, err
		}
		ops = slicex.Map(vals, func(v *gosmo.SSISValidation) *ssisOpRow {
			object := v.Folder + "\\" + v.Project
			if v.Type == gosmo.SSISOpValidatePackage {
				object += "\\" + v.Object
			}
			return &ssisOpRow{id: v.ValidationID, typ: v.Type, object: object, status: v.Status,
				start: v.StartTime, end: v.EndTime, caller: v.Caller, use32Bit: v.Use32Bit}
		})
	default:
		if view.kind == ssisOpsActive {
			f.Statuses = ssisActiveStatuses
		}
		all, err := is.Operations(ctx, f)
		if err != nil {
			return ssisOpsRead{}, err
		}
		ops = slicex.Map(all, ssisOperationRow)
	}
	now := time.Now()
	return ssisOpsRead{columns: ssisOpsColumns, truncated: len(ops) == ssisOpsLimit,
		rows: slicex.Map(ops, func(o *ssisOpRow) ssisRowText { return o.row(now) })}, nil
}

func ssisExecutionRow(e *gosmo.SSISExecution) *ssisOpRow {
	env := ""
	if e.Environment != "" {
		env = ssisReferenceText(e.EnvironmentFolder, e.Environment)
	}
	return &ssisOpRow{id: e.ExecutionID, typ: gosmo.SSISOpExecute, object: e.Folder + "\\" + e.Project + "\\" + e.Package,
		status: e.Status, created: e.CreatedTime, start: e.StartTime, end: e.EndTime, caller: e.Caller,
		stoppedBy: e.StoppedBy, environment: env, use32Bit: e.Use32Bit, processID: e.ProcessID, machine: e.Machine}
}

func ssisOperationRow(o *gosmo.SSISOperation) *ssisOpRow {
	return &ssisOpRow{id: o.OperationID, typ: o.Type, object: o.ObjectName, status: o.Status, created: o.CreatedTime,
		start: o.StartTime, end: o.EndTime, caller: o.Caller, stoppedBy: o.StoppedBy, processID: o.ProcessID, machine: o.Machine}
}

func (o *ssisOpRow) row(now time.Time) ssisRowText {
	id := strconv.FormatInt(o.id, 10)
	bits := ""
	if o.use32Bit {
		bits = "32-bit"
	}
	process := ""
	if o.processID != 0 {
		process = strconv.Itoa(o.processID)
	}
	return ssisRowText{
		key: "op" + id + o.status.String(), op: o,
		cells: []string{id, o.typ.String(), o.object, o.status.String(), ssisTimeText(cmp.Or(o.start, o.created)), o.duration(now), o.caller},
		text: &ssisDetailText{pairs: []string{"Operation", id + ", " + o.typ.String(), "Object", o.object, "Status", o.status.String(),
			"Created", ssisTimeText(o.created), "Started", ssisTimeText(o.start), "Ended", ssisTimeText(o.end), "Duration", o.duration(now),
			"Environment", o.environment, "Runtime", bits, "Caller", o.caller, "Stopped by", o.stoppedBy,
			"Process", process, "Machine", o.machine}},
	}
}

// ssisTimeText is a time as the grids show it, empty for none.
func ssisTimeText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return formatSQLDate(t)
}

// ssisProblemTypes are the messages Errors and warnings keeps.
var ssisProblemTypes = []gosmo.SSISMessageType{gosmo.SSISMessageError, gosmo.SSISMessageWarning, gosmo.SSISMessageTaskFailed}

// readSSISOperation reads one operation and what drill shows of it. An
// execution is read as one, for its package and environment. With no
// messages shown yet it reads the newest. While it runs, it then reads only the
// ones after those shown. Once it has ended it reads the shown ones again too:
// ids are not committed in order, so following can have passed one by.
func readSSISOperation(ctx context.Context, sc *db.ServerConn, id int64, drill ssisOpsDrill, shown ssisMessageSpan) (ssisOpsRead, error) {
	is := sc.Server.IntegrationServices()
	o, err := is.OperationByID(ctx, id)
	if err != nil {
		return ssisOpsRead{}, err
	}
	r := ssisOpsRead{op: ssisOperationRow(o)}
	var run *gosmo.SSISExecution
	if o.Type == gosmo.SSISOpExecute {
		if run, err = is.ExecutionByID(ctx, id); err != nil {
			return ssisOpsRead{}, err
		}
		r.op = ssisExecutionRow(run)
	}
	switch {
	case drill == ssisDrillExecutables && run != nil:
		stats, err := run.ExecutableStatistics(ctx)
		if err != nil {
			return ssisOpsRead{}, err
		}
		r.columns = []string{"Path", "Result", "Started", "Duration", "Package"}
		for i, s := range stats {
			r.rows = append(r.rows, ssisRowText{key: "exe" + strconv.Itoa(i),
				cells: []string{cmp.Or(s.Path, s.Name), s.Result.String(), ssisTimeText(s.StartTime), s.Duration.Round(time.Millisecond).String(), s.Package},
				text: &ssisDetailText{pairs: []string{"Executable", s.Name, "Path", s.Path, "Package", s.Package, "Result", s.Result.String(),
					"Started", ssisTimeText(s.StartTime), "Ended", ssisTimeText(s.EndTime), "Duration", s.Duration.Round(time.Millisecond).String()}}})
		}
	case drill == ssisDrillParameters && run != nil:
		params, err := run.Parameters(ctx)
		if err != nil {
			return ssisOpsRead{}, err
		}
		r.columns = []string{"Kind", "Name", "Type", "Value"}
		for i, q := range params {
			kind := map[int]string{20: "Project", 30: "Package", 50: "Execution"}[q.Kind]
			value := ssisValueText(q.Value, q.Sensitive)
			r.rows = append(r.rows, ssisRowText{key: "par" + strconv.Itoa(i), cells: []string{kind, q.Name, q.DataType, value},
				text: &ssisDetailText{pairs: []string{"Parameter", q.Name, "Kind", kind, "Type", q.DataType}, body: value}})
		}
	default:
		var types []gosmo.SSISMessageType
		if drill == ssisDrillErrors {
			types = ssisProblemTypes
		}
		var msgs []gosmo.SSISMessage
		r.messages = shown
		switch {
		case shown.last == 0:
			msgs, err = o.LatestMessages(ctx, ssisMessageLimit, types...)
			if r.truncated = len(msgs) == ssisMessageLimit; r.truncated {
				r.messages.after = max(msgs[0].ID-1, 0)
			}
		case o.Status.Active():
			r.more, r.truncated = true, shown.after > 0
			msgs, err = o.MessagesAfter(ctx, shown.last, types...)
		default:
			r.truncated = shown.after > 0
			msgs, err = o.MessagesAfter(ctx, shown.after, types...)
		}
		if err != nil {
			return ssisOpsRead{}, err
		}
		r.columns = []string{"Time", "Type", "Source", "Package", "Event", "Message"}
		for i, m := range msgs {
			r.messages.last = max(r.messages.last, m.ID)
			key := "msg" + strconv.FormatInt(m.ID, 10)
			if m.ID == 0 {
				key = "row" + strconv.Itoa(i)
			}
			text := strings.TrimSpace(m.Text)
			r.rows = append(r.rows, ssisRowText{key: key,
				cells: []string{ssisTimeText(m.Time), m.Type.String(), m.Source, m.Package, m.Event, flattenLogText(text)},
				text: &ssisDetailText{pairs: []string{"Time", ssisTimeText(m.Time), "Type", m.Type.String(), "Source", m.Source,
					"Package", m.Package, "Event", m.Event, "Path", m.ExecutionPath}, body: text}})
		}
	}
	return r, nil
}
