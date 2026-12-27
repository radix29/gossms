package showplan

import (
	"slices"
	"testing"
)

// The merge join (0) ended with its two-row input, at row 2 of an estimated
// 437 of the other: everything that streams into that one was left there.
// Captured live on 17.
func TestCutShortLivePlan(t *testing.T) {
	st := mustParseFile(t, "testdata/actual_merge_cut.sqlplan").Statements[0]
	cut := st.CutShort()
	var got []int
	for _, n := range st.Nodes() {
		if cut[n] {
			got = append(got, n.ID)
		}
	}
	// 1 is the Sort, an input too; 2 below it was read to its end.
	if want := []int{1, 3, 4, 5, 6, 7, 8, 9, 11}; !slices.Equal(got, want) {
		t.Errorf("cut short %v, want %v", got, want)
	}
}

// Which input a merge join may leave unread, by its logical operation (each
// outer and anti case seen live on 17), and what hands that on.
func TestCutShortRules(t *testing.T) {
	op := func(physical, logical string, children ...*Node) *Node {
		return new(Node{PhysicalOp: physical, LogicalOp: logical, Runtime: new(Runtime{Executions: 1}), Children: children})
	}
	leaf := func() *Node { return op("Index Scan", "Index Scan") }
	for _, c := range []struct {
		logical     string
		left, right bool
	}{
		{"Inner Join", true, true},
		{"Left Semi Join", true, true},
		{"Right Semi Join", true, true},
		{"Left Outer Join", false, true},
		{"Left Anti Semi Join", false, true},
		{"Right Outer Join", true, false},
		{"Right Anti Semi Join", true, false},
		{"Full Outer Join", false, false},
		{"Concatenation", false, false},
		{"Union", false, false},
	} {
		l, r := leaf(), leaf()
		cut := (&Statement{Root: op("Merge Join", c.logical, l, r)}).CutShort()
		if cut[l] != c.left || cut[r] != c.right {
			t.Errorf("%s: cut left %v right %v, want %v %v", c.logical, cut[l], cut[r], c.left, c.right)
		}
	}

	many := func(n *Node) *Node { n.Runtime.Executions = 50; return n }
	x := leaf()
	folded := new(Node{PhysicalOp: "Compute Scalar", LogicalOp: "Compute Scalar", Children: []*Node{many(leaf())}})
	for _, c := range []struct {
		name  string
		below *Node // the merge join's input, over x
		x     *Node
		want  bool
	}{
		{"filter", op("Filter", "Filter", x), x, true},
		{"sort", op("Sort", "Sort", x), x, false},
		{"hash aggregate", op("Hash Match", "Aggregate", x), x, false},
		{"hash join build", op("Hash Match", "Inner Join", x, leaf()), x, false},
		{"hash join probe", op("Hash Match", "Inner Join", leaf(), x), x, true},
		{"eager spool", op("Index Spool", "Eager Spool", x), x, false},
		{"lazy spool", op("Table Spool", "Lazy Spool", x), x, true},
		{"loop outer", op("Nested Loops", "Inner Join", x, leaf()), x, true},
		{"loop inner, run once", op("Nested Loops", "Inner Join", leaf(), x), x, true},
		{"loop inner, run many times", op("Nested Loops", "Inner Join", leaf(), folded), folded.Children[0], false},
	} {
		cut := (&Statement{Root: op("Merge Join", "Inner Join", c.below, leaf())}).CutShort()
		if cut[c.x] != c.want {
			t.Errorf("%s: cut %v, want %v", c.name, cut[c.x], c.want)
		}
	}

	if cut := (&Statement{}).CutShort(); len(cut) != 0 {
		t.Errorf("a statement without a plan: %v", cut)
	}
}
