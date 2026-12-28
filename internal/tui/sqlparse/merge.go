package sqlparse

import "math"

// mergeArm is one WHEN clause of a MERGE, from its WHEN to the next or to
// OUTPUT. Its condition and its action read the same rows: WHEN NOT MATCHED
// has no target row, its BY SOURCE no source row.
type mergeArm struct {
	start, end         int
	noTarget, noSource bool

	// colsStart and colsEnd bound an INSERT's column list, which names the
	// target's columns alone.
	colsStart, colsEnd int
}

// openArm is the end of an arm nothing has closed yet.
const openArm = math.MaxInt

// mergeArmAt reads the WHEN [NOT] MATCHED [BY TARGET | BY SOURCE] at toks[i].
// ok is false for a CASE's WHEN.
func mergeArmAt(toks []Token, i int) (arm mergeArm, ok bool) {
	arm = mergeArm{start: toks[i].Start, end: openArm}
	i++
	not := i < len(toks) && isKeyword(toks[i], "NOT")
	if not {
		i++
	}
	if i >= len(toks) || !identFold(toks[i], "MATCHED") {
		return arm, false
	}
	if not {
		arm.noSource = i+2 < len(toks) && isKeyword(toks[i+1], "BY") && identFold(toks[i+2], "SOURCE")
		arm.noTarget = !arm.noSource
	}
	return arm, true
}

// endsMergeArms reports whether toks[i] is the MERGE's OUTPUT clause, which
// reads both sides again. OUTPUT is a legal column name too ("SET output = 1"),
// so it is no clause where an action or a condition needs a name.
func endsMergeArms(toks []Token, i int) bool {
	if i == 0 || toks[i].Quoted || !identFold(toks[i], "OUTPUT") {
		return false
	}
	switch p := toks[i-1]; p.Kind {
	case TokenComma, TokenDot:
		return false
	case TokenKeyword:
		return p.Text != "SET" && p.Text != "AND" && p.Text != "OR" && p.Text != "NOT"
	}
	return true
}

// endArm ends the WHEN clause still open, if any, at off.
func (q *Query) endArm(off int) {
	if n := len(q.arms); n > 0 && q.arms[n-1].end == openArm {
		q.arms[n-1].end = off
	}
}

// parseInsertColumns walks the column list at p.i of the last arm's INSERT.
func (p *queryParser) parseInsertColumns(q *Query) {
	arm := &q.arms[len(q.arms)-1]
	arm.colsStart, arm.colsEnd = p.toks[p.i].Start+1, openArm
	p.skipParenGroup()
	if last := p.toks[p.i-1]; last.Kind == TokenParenClose {
		arm.colsEnd = last.Start
	}
}

// refsAt is the refs of q's From an expression at off, in q's own text or
// starting a subquery there, can read: all of them, but in a MERGE's WHEN
// clauses.
func (q *Query) refsAt(off int) []FromRef {
	for _, a := range q.arms {
		switch {
		case off <= a.start || off > a.end:
		case a.colsStart > 0 && off >= a.colsStart && off <= a.colsEnd, a.noSource:
			return q.From[:q.sourceAt:q.sourceAt]
		case a.noTarget:
			return q.From[q.sourceAt:]
		}
	}
	return q.From
}
