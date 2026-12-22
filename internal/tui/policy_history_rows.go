package tui

import (
	"slices"
	"strings"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/core"
)

// policy_history_rows.go is what a policy history read becomes on screen: one
// row per target evaluated, and the details pane's text for it.

// policyHistoryColumns are the grid's columns. SSMS's Details column is the
// evaluated expression as XML; here it is the clauses that failed.
var (
	policyHistoryColumns       = []string{"Date ▼", "Result", "Policy", "Target", "Message", "Details"}
	policyHistoryExportColumns = []string{"Date", "Result", "Policy", "Target", "Message", "Details"}
)

// policyHistoryRow is one target's result, or an evaluation listed for itself
// when no target's was read: target is then nil. evaluation is nil when only the
// target was read.
type policyHistoryRow struct {
	evaluation *gosmo.PolicyExecution
	target     *gosmo.PolicyExecutionDetail
	// result is the evaluated expression, nil when none was recorded or it does
	// not parse.
	result *gosmo.PolicyResult
	cells  []string
}

// policyHistoryRows joins the two reads, newest first. With targetsCut, older
// target results exist than were read, so an evaluation older than all those
// read is left out rather than shown as having none.
func policyHistoryRows(evaluations []*gosmo.PolicyExecution, targets []*gosmo.PolicyExecutionDetail, targetsCut bool) []policyHistoryRow {
	byID := make(map[int64]*gosmo.PolicyExecution, len(evaluations))
	for _, e := range evaluations {
		byID[e.ID] = e
	}
	rows := make([]policyHistoryRow, 0, len(targets))
	has := make(map[int64]bool, len(evaluations))
	var oldest int64
	for i, d := range targets {
		has[d.ExecutionID] = true
		if i == 0 || d.ExecutionID < oldest {
			oldest = d.ExecutionID
		}
		r := policyHistoryRow{evaluation: byID[d.ExecutionID], target: d}
		if d.ResultDetail != "" {
			r.result, _ = d.ParseResult()
		}
		rows = append(rows, r)
	}
	for _, e := range evaluations {
		if !has[e.ID] && !(targetsCut && e.ID < oldest) {
			rows = append(rows, policyHistoryRow{evaluation: e})
		}
	}
	for i := range rows {
		rows[i].cells = rows[i].gridCells()
	}
	slices.SortStableFunc(rows, func(a, b policyHistoryRow) int { return b.date().Compare(a.date()) })
	return rows
}

// key identifies the row to the details pane's cache.
func (r policyHistoryRow) key() any {
	if r.target != nil {
		return r.target
	}
	return r.evaluation
}

func (r policyHistoryRow) date() time.Time {
	if r.target != nil {
		return r.target.ExecutionDate
	}
	return r.evaluation.StartDate
}

func (r policyHistoryRow) policy() string {
	name := ""
	if r.target != nil {
		name = r.target.PolicyName
	} else {
		name = r.evaluation.PolicyName
	}
	if name == "" {
		return "(deleted)"
	}
	return name
}

func (r policyHistoryRow) outcome() string {
	switch {
	case r.target != nil:
		return passedText(r.target.Succeeded)
	case r.evaluation.EndDate.IsZero():
		return "Not finished"
	}
	return passedText(r.evaluation.Succeeded)
}

func passedText(ok bool) string {
	if ok {
		return "Passed"
	}
	return "Failed"
}

// errorText is the error that stopped the evaluation, of the target or as a
// whole: its message and the full exception.
func (r policyHistoryRow) errorText() (message, exception string) {
	if r.target != nil && (r.target.ExceptionMessage != "" || r.target.Exception != "") {
		return r.target.ExceptionMessage, r.target.Exception
	}
	if r.evaluation != nil {
		return r.evaluation.ExceptionMessage, r.evaluation.Exception
	}
	return "", ""
}

func (r policyHistoryRow) gridCells() []string {
	target, failed := "", []string(nil)
	if r.target != nil {
		target = policyTargetText(r.target.Target)
	}
	if r.result != nil && !r.target.Succeeded {
		failed = policyFailedClauses(r.result)
	}
	message, _ := r.errorText()
	return []string{formatSQLDate(r.date()), r.outcome(), r.policy(), flattenLogText(target),
		flattenLogText(message), flattenLogText(strings.Join(failed, "; "))}
}

// policyTargetText is a target without the provider, host and instance, which
// are the same in every row: Databases\Sales. The instance itself, and a target
// recorded in any other form, is as recorded.
func policyTargetText(target string) string {
	parts := strings.SplitN(target, `\`, 5)
	if len(parts) == 5 && parts[0] == "SQLSERVER:" && parts[1] == "SQL" && parts[4] != "" {
		return parts[4]
	}
	return target
}

func policyValueText(v string) string {
	if v == "" {
		return "(empty)"
	}
	return v
}

// lines is the details pane, wrapped to w.
func (r policyHistoryRow) lines(w int) []string {
	// As LogViewer.detailLines: an indented body needs a column of its own.
	if w < 5 || r.target == nil && r.evaluation == nil {
		return nil
	}
	out := []string{
		"Date     " + formatSQLDate(r.date()),
		"Policy   " + r.policy(),
		"Result   " + r.outcome(),
	}
	if r.target != nil {
		out = append(out, "Target   "+flattenLogText(r.target.Target))
	}
	if e := r.evaluation; e != nil {
		run := formatSQLDate(e.StartDate) + " to "
		if e.EndDate.IsZero() {
			run += "(not finished)"
		} else {
			run += formatSQLDate(e.EndDate)
		}
		out = append(out, "Run      "+run)
	}
	section := func(title, text string) { out = append(out, policyDetailSection(title, text, w)...) }
	message, exception := r.errorText()
	section("Message", message)
	switch {
	case r.result != nil:
		section("Condition", r.result.Expr.Text())
		section("Clauses", policyClausesText(r.result))
	case r.target != nil:
		section("Recorded result", r.target.ResultDetail)
	}
	if exception != message {
		section("Exception", exception)
	}
	return out
}

// policyFailedClauses is each clause that failed, with its actual value.
func policyFailedClauses(r *gosmo.PolicyResult) []string {
	var failed []string
	for _, c := range r.Clauses {
		if c.Evaluated && !c.Passed {
			failed = append(failed, c.Expr.Text()+": is "+policyValueText(c.Actual))
		}
	}
	return failed
}

// policyClausesText is a line per clause, with the values it compared.
func policyClausesText(r *gosmo.PolicyResult) string {
	var b strings.Builder
	for _, c := range r.Clauses {
		if !c.Evaluated {
			b.WriteString("Not evaluated: " + c.Expr.Text() + "\n")
			continue
		}
		b.WriteString(passedText(c.Passed) + ": " + c.Expr.Text() + " — actual " +
			policyValueText(c.Actual) + ", compared with " + policyValueText(c.Expected) + "\n")
	}
	return b.String()
}

// policyDetailSection is a title over text indented and wrapped to w, or
// nothing for a blank text.
func policyDetailSection(title, text string, w int) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	out := []string{title}
	for _, para := range splitLogLines(text) {
		for _, line := range core.WrapText(para, w-2) {
			out = append(out, "  "+line)
		}
	}
	return out
}
