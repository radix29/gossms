package showplan

import "strings"

// KV is an ordered key/value pair, preserving document order.
type KV struct {
	Key, Value string
}

// Plan is a parsed ShowPlanXML document.
type Plan struct {
	Version    string
	Build      string
	Statements []*Statement
	XML        string // the source document, decoded to UTF-8
}

// HasActual reports whether any node has runtime counters, i.e. an actual plan.
func (p *Plan) HasActual() bool {
	for _, st := range p.Statements {
		for _, n := range st.Nodes() {
			if n.Runtime != nil {
				return true
			}
		}
	}
	return false
}

// Statement is one batch statement with its operator tree. Root is nil for
// statements without a plan (SET, USE, ...).
type Statement struct {
	Text        string  // StatementText
	Type        string  // StatementType: SELECT, UPDATE, ...
	SubTreeCost float64 // StatementSubTreeCost — denominator for node cost %
	EstRows     float64
	DOP         int // QueryPlan DegreeOfParallelism
	QueryHash   string

	TimeStats      *TimeStats   // nil on estimated plans
	MemoryGrant    *MemoryGrant // nil when absent
	MissingIndexes []MissingIndex
	Warnings       []string // statement-level warnings
	Root           *Node
	Props          []KV // all statement + QueryPlan attributes, in order
}

// Nodes returns every operator of the statement in preorder.
func (s *Statement) Nodes() []*Node {
	var out []*Node
	var walk func(n *Node)
	walk = func(n *Node) {
		if n == nil {
			return
		}
		out = append(out, n)
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(s.Root)
	return out
}

// MetricPresence describes how many contributing counters supplied a valid value.
type MetricPresence uint8

const (
	MetricUnavailable MetricPresence = iota // no valid values supplied
	MetricComplete                          // every contributor supplied a valid value
	MetricPartial                           // only some contributors supplied valid values
)

// TimeStats is the statement's QueryTimeStats, in milliseconds.
type TimeStats struct {
	CPUMS           int64
	ElapsedMS       int64
	CPUPresence     MetricPresence
	ElapsedPresence MetricPresence
}

// MemoryGrant is the statement's MemoryGrantInfo, in kilobytes.
type MemoryGrant struct {
	GrantedKB int64
	MaxUsedKB int64
}

// MissingIndex is one index the optimizer flagged as missing.
type MissingIndex struct {
	Impact   float64
	Database string
	Schema   string
	Table    string
	Equality []string // columns with EQUALITY usage
	// Inequality holds INEQUALITY columns separately, because the index must
	// list every equality column first to seek on them.
	Inequality []string
	Include    []string // columns with INCLUDE usage
}

// Object identifies the database object an operator touches. Names are stored
// without [brackets].
type Object struct {
	Database  string
	Schema    string
	Table     string
	Index     string
	Alias     string
	IndexKind string
}

// IsZero reports whether no object was recorded.
func (o Object) IsZero() bool { return o == Object{} }

// Short returns "schema.table [index]", omitting missing parts.
func (o Object) Short() string {
	var sb strings.Builder
	if o.Schema != "" {
		sb.WriteString(o.Schema)
		sb.WriteByte('.')
	}
	sb.WriteString(o.Table)
	if o.Index != "" {
		sb.WriteString(" [")
		sb.WriteString(o.Index)
		sb.WriteByte(']')
	}
	return sb.String()
}

// Node is one operator (RelOp) in a statement's plan tree.
type Node struct {
	ID             int // NodeId
	PhysicalOp     string
	LogicalOp      string
	Object         Object
	EstRows        float64 // per execution
	EstRebinds     float64
	EstRewinds     float64
	EstRowsRead    float64
	EstIO          float64
	EstCPU         float64
	EstSubtreeCost float64
	AvgRowSize     float64
	Parallel       bool
	ExecMode       string // EstimatedExecutionMode: Row / Batch

	Predicate      string // ScalarString of the operator's Predicate
	SeekPredicate  string // ScalarString of the first seek predicate
	OutputColumns  []string
	Warnings       []string
	Runtime        *Runtime // nil = estimated-only node
	Props          []KV     // all RelOp + operator-element attributes, in order
	RelOpAttrCount int      // Props[:RelOpAttrCount] contains the direct RelOp attributes
	Children       []*Node
}

// DisplayOp returns the operator name the Plan and Tree views show: PhysicalOp,
// except that a scan of a columnstore index (an Index Scan or Clustered Index
// Scan whose Storage is ColumnStore) reads "Columnstore Scan" — the plan XML
// names it like a rowstore scan. PhysicalOp itself stays the XML's value: plan
// comparison matches operators on it and the CLI prints it.
func (n *Node) DisplayOp() string {
	switch n.PhysicalOp {
	case "Clustered Index Scan", "Index Scan":
		for _, kv := range n.Props {
			if kv.Key == "Storage" && kv.Value == "ColumnStore" {
				return "Columnstore Scan"
			}
		}
	}
	return n.PhysicalOp
}

// Cost returns the node's own cost as a fraction of stmtTotal (SSMS's
// per-operator cost), 0 when stmtTotal is not positive.
func (n *Node) Cost(stmtTotal float64) float64 {
	if stmtTotal <= 0 {
		return 0
	}
	return n.OwnCost() / stmtTotal
}

// OwnCost returns the node's own estimated cost: subtree cost minus
// children's, clamped at zero.
func (n *Node) OwnCost() float64 {
	own := n.EstSubtreeCost
	for _, c := range n.Children {
		own -= c.EstSubtreeCost
	}
	return max(own, 0)
}

// Runtime aggregates RunTimeCountersPerThread: rows, reads and CPU summed,
// elapsed time from the slowest thread. Elapsed is wall clock, which parallel
// threads share; CPU is spent per thread and adds up (the busiest thread alone
// showed a DOP-4 operator at a quarter of its CPU).
type Runtime struct {
	Rows            int64
	RowsRead        int64
	Executions      int64
	ElapsedMS       int64
	CPUMS           int64
	LogicalReads    int64
	PhysicalReads   int64
	Threads         int
	RowsPresence    MetricPresence
	CPUPresence     MetricPresence
	ElapsedPresence MetricPresence
}
