package showplan

import "strings"

// cut_short.go tells an operator that returned fewer rows than estimated
// because nothing asked it for more from one the optimizer overestimated. The
// plan XML does not say which: it is read off the operators above.

// CutShort is the operators a merge join above may have stopped reading
// before their end, so fewer rows than estimated say nothing of the estimate.
//
// Only a merge join: under a TOP or an EXISTS the optimizer sets a row goal,
// and the estimate already is for the rows asked for.
func (s *Statement) CutShort() map[*Node]bool {
	cut := map[*Node]bool{}
	var walk func(n *Node)
	walk = func(n *Node) {
		for i, c := range n.Children {
			if n.mayStop(i) || cut[n] && n.streams(i) {
				cut[c] = true
			}
			walk(c)
		}
	}
	if s.Root != nil {
		walk(s.Root)
	}
	return cut
}

// mayStop reports n may stop reading its i'th input before its end. A merge
// join ends with the input that ends first, unless it must return every row
// of the other. Which one that was the plan does not say, so either input of
// an inner join may be the short one. Its Concatenation and Union read both.
func (n *Node) mayStop(i int) bool {
	if n.PhysicalOp != "Merge Join" {
		return false
	}
	switch n.LogicalOp {
	case "Inner Join", "Left Semi Join", "Right Semi Join":
		return true
	case "Left Outer Join", "Left Anti Semi Join":
		return i == 1
	case "Right Outer Join", "Right Anti Semi Join":
		return i == 0
	}
	return false
}

// streams reports n hands on its i'th input's rows as it reads them, so that
// stopping n stops that input too. Not so an input read whole before the
// first row leaves (a Sort's, a hash table's), nor a Nested Loops' inner side
// run many times, whose total only the last run could lower.
func (n *Node) streams(i int) bool {
	switch n.PhysicalOp {
	case "Merge Join", "Compute Scalar", "Filter", "Stream Aggregate", "Concatenation", "Top", "Assert",
		"Segment", "Sequence Project", "Parallelism", "Bitmap":
		return true
	case "Hash Match":
		return i == 1 && strings.HasSuffix(n.LogicalOp, "Join") // the probe side
	case "Nested Loops":
		return i == 0 || n.Children[i].executions() <= 1
	case "Table Spool", "Index Spool", "Row Count Spool":
		return n.LogicalOp == "Lazy Spool"
	}
	return false
}

// executions is how often n ran. A Compute Scalar the server folded into its
// parent has no counters: it ran as often as the operator below it.
func (n *Node) executions() int64 {
	for n.Runtime == nil && n.PhysicalOp == "Compute Scalar" && len(n.Children) == 1 {
		n = n.Children[0]
	}
	if n.Runtime == nil {
		return 0
	}
	return n.Runtime.Executions
}
