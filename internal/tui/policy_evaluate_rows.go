package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
)

// policy_evaluate_rows.go is what evaluating a policy becomes on screen: a row
// per target, or one for the policy when it has none to show, and the details
// pane's text for it.

// policyOutcome is a row's Result. Only policyPassed is a pass: a policy that
// was not or could not be evaluated says so under a name of its own.
type policyOutcome string

const (
	policyFailed       policyOutcome = "Failed"
	policyError        policyOutcome = "Error"
	policyNotSupported policyOutcome = "Not supported"
	policyNotApplied   policyOutcome = "Does not apply"
	policyNoTargets    policyOutcome = "No targets"
	policyPassed       policyOutcome = "Passed"
)

// policyOutcomes is the order the status line counts them in and a policy's rows
// are listed in.
var policyOutcomes = []policyOutcome{policyFailed, policyError, policyNotSupported, policyNotApplied, policyNoTargets, policyPassed}

var policyEvaluationColumns = []string{"Policy", "Result", "Target", "Details"}

// policyEvaluationRow is one target's result, or a policy's own when target is
// nil.
type policyEvaluationRow struct {
	name    string
	policy  *gosmo.Policy // nil when it no longer exists
	target  *gosmo.PolicyTargetResult
	outcome policyOutcome
	// message is why there is no pass or fail.
	message string
}

// evaluatePolicyRows evaluates one policy, on the run's goroutine.
func evaluatePolicyRows(ctx context.Context, policies []*gosmo.Policy, name string) []*policyEvaluationRow {
	row := func(policy *gosmo.Policy, target *gosmo.PolicyTargetResult, outcome policyOutcome, message string) *policyEvaluationRow {
		return &policyEvaluationRow{name: name, policy: policy, target: target, outcome: outcome, message: message}
	}
	var policy *gosmo.Policy
	for _, p := range policies {
		if p.Name == name {
			policy = p
		}
	}
	if policy == nil {
		return []*policyEvaluationRow{row(nil, nil, policyError, "the policy no longer exists")}
	}
	ctx, cancel := context.WithTimeout(ctx, policyEvaluateTimeout)
	defer cancel()
	e, err := policy.Evaluate(ctx)
	// The row names the policy already.
	why := func(err error) string {
		return strings.TrimPrefix(displayError(err).Error(), fmt.Sprintf("gosmo: evaluate policy %q: ", name))
	}
	switch {
	case errors.Is(err, gosmo.ErrUnsupported):
		return []*policyEvaluationRow{row(policy, nil, policyNotSupported, why(err))}
	case err != nil:
		return []*policyEvaluationRow{row(policy, nil, policyError, why(err))}
	case e.ServerExcluded:
		return []*policyEvaluationRow{row(policy, nil, policyNotApplied, "the server restriction "+policy.RootConditionName+" leaves this server out")}
	case len(e.Targets) == 0:
		return []*policyEvaluationRow{row(policy, nil, policyNoTargets, "nothing on the server is a target of the policy")}
	}
	rows := make([]*policyEvaluationRow, 0, len(e.Targets))
	for _, t := range e.Targets {
		switch {
		case t.Err != nil:
			rows = append(rows, row(policy, t, policyError, displayError(t.Err).Error()))
		case t.Passed:
			rows = append(rows, row(policy, t, policyPassed, ""))
		default:
			rows = append(rows, row(policy, t, policyFailed, ""))
		}
	}
	// What did not pass comes first: a policy on names has thousands of targets.
	slices.SortStableFunc(rows, func(a, b *policyEvaluationRow) int {
		return cmp.Compare(slices.Index(policyOutcomes, a.outcome), slices.Index(policyOutcomes, b.outcome))
	})
	return rows
}

func (r *policyEvaluationRow) cells() []string {
	details := r.message
	if r.outcome == policyFailed && r.target.Result != nil {
		details = strings.Join(policyFailedClauses(r.target.Result), "; ")
	}
	return []string{flattenLogText(r.name), string(r.outcome), flattenLogText(r.targetText()), flattenLogText(details)}
}

// targetText names the target with its kind: Table Sales.dbo.Orders.
func (r *policyEvaluationRow) targetText() string {
	t := r.target
	if t == nil {
		return ""
	}
	name := t.Name
	if t.Schema != "" {
		name = t.Schema + "." + name
	}
	if t.Database != "" {
		name = t.Database + "." + name
	}
	return t.Object + " " + name
}

// lines is the details pane, wrapped to w.
func (r *policyEvaluationRow) lines(w int) []string {
	// As LogViewer.detailLines: an indented body needs a column of its own.
	if w < 5 || r == nil {
		return nil
	}
	out := []string{
		"Policy   " + flattenLogText(r.name),
		"Result   " + string(r.outcome),
	}
	if r.target != nil {
		out = append(out, "Target   "+flattenLogText(r.targetText()))
	}
	section := func(title, text string) { out = append(out, policyDetailSection(title, text, w)...) }
	section("Message", r.message)
	if r.target != nil && r.target.Result != nil {
		section("Condition", r.target.Result.Expr.Text())
		section("Clauses", policyClausesText(r.target.Result))
	}
	if r.policy != nil {
		section("Description", r.policy.Description)
		section("Help", strings.TrimSpace(r.policy.HelpText+"\n"+r.policy.HelpLink))
	}
	return out
}
