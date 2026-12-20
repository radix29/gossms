package tui

import (
	"context"
	"errors"

	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/showplan"
)

// ShowEstimatedPlan fetches the estimated (compile-only) execution plan for the
// editor's selection, or the whole script if nothing is selected: the same rule
// as Execute, and like it closes the completion popup first.
func (p *QueryPanel) ShowEstimatedPlan() {
	p.editor.CloseCompletion()
	p.runEstimatedPlan(p.scriptToRun())
}

// runEstimatedPlan is runQuery's plan-fetching counterpart, through the same
// runRefused guards and launch, so Stop Execution and Cancel Executing Query
// cancel an in-flight plan fetch for free, and a panel closed mid-fetch still has
// its status line cleared. Uses query.Session.ExecuteEstimatedPlan rather than
// gosmo directly, so a script containing GO batch separators is split as Execute
// splits it: gosmo's own EstimatedPlan takes one statement at a time and would
// reject a multi-batch script with a syntax error on "GO" itself.
func (p *QueryPanel) runEstimatedPlan(queryText string, firstLine int) {
	if p.runRefused(queryText, func() { p.runEstimatedPlan(queryText, firstLine) }) {
		return
	}
	// No rows are scanned by an estimated plan, so the status line's row counter
	// stays off for this run.
	p.launch("the estimated execution plan", "Fetching estimated execution plan...", nil,
		func(ctx context.Context, sess *query.Session) *query.Result {
			return sess.ExecuteEstimatedPlan(ctx, queryText, query.WithLineOffset(firstLine))
		},
		p.setEstimatedPlan)
}

// setEstimatedPlan installs a finished plan fetch. On success, the plan replaces
// Results/Messages entirely: Estimated mode never runs the query, so p.result
// stays nil and there's nothing else to show (see planTabActive/resultTabs, which
// key off p.result == nil for this case). As in setResult's res/cancelled split, a
// plan that did come back is installed and shown even if cancelled is true: the
// fetch can race a cancel signal and still succeed.
//
// On any failure (a SQL error, an unparseable plan, or a genuine
// cancellation), res itself becomes p.result instead, with a Messages entry
// explaining why, which resultTabs reduces to a single "Messages" tab, the same
// fallback setResult gives a normal Execute failure. It also clears p.planView, so
// a previous run's plan can't stay browsable next to an unrelated new failure's
// Messages.
func (p *QueryPanel) setEstimatedPlan(res *query.Result, cancelled bool) {
	p.clearResultData()
	p.showResultsPane()

	fetchFailed := res.HasErrors()
	noPlan := !fetchFailed && len(res.PlanXML) == 0

	// showMessages installs res as the Messages-only fallback described above,
	// shared by the fetchFailed case and a parse failure below.
	showMessages := func() {
		if cancelled {
			res.Messages = []query.Message{{Text: "Query was cancelled by user.", IsError: true}}
		} else if noPlan {
			res.Messages = append(res.Messages, query.Message{Text: "No execution plan was returned."})
		}
		p.planView = nil
		p.result = res
		p.setMessages(res.Messages)
	}

	var parseErr error
	switch {
	case fetchFailed || noPlan:
		showMessages()
	default:
		plan, err := showplan.ParseAll(res.PlanXML)
		if errors.Is(err, showplan.ErrNoStatements) {
			noPlan = true
			showMessages()
		} else if err != nil {
			parseErr = err
			res.Messages = append(res.Messages, query.ErrorMessages(err)...)
			showMessages()
		} else {
			if p.planView == nil {
				p.planView = p.newPlanView()
			}
			p.planView.SetPlan(plan)
			p.setMessages(nil) // clear any stale Messages from an earlier failed run
		}
	}
	p.bindResultTabs(0)

	switch {
	case cancelled:
		p.app.setStatus("Query cancelled")
	case fetchFailed:
		p.app.setStatus("Could not display estimated execution plan — see Messages")
	case noPlan:
		p.app.setStatus("No estimated execution plan was returned")
	case parseErr != nil:
		p.app.setStatus("Could not parse execution plan — see Messages")
	default:
		p.app.setStatus("Estimated execution plan displayed")
	}
}
