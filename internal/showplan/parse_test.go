package showplan

import (
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

func mustParseFile(t *testing.T, path string) *Plan {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	p, err := Parse(data)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return p
}

func findNode(root *Node, id int) *Node {
	if root == nil {
		return nil
	}
	if root.ID == id {
		return root
	}
	for _, c := range root.Children {
		if n := findNode(c, id); n != nil {
			return n
		}
	}
	return nil
}

func approx(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %v, want %v (±%v)", name, got, want, tol)
	}
}

func TestParseActualPlan_UTF16Fixture(t *testing.T) {
	plan := mustParseFile(t, "testdata/actual_plan.sqlplan")

	if !strings.HasPrefix(plan.XML, "<?xml") {
		t.Fatalf("plan.XML does not look decoded: %q", plan.XML[:min(40, len(plan.XML))])
	}
	if plan.Version != "1.599" {
		t.Errorf("Version = %q, want 1.599", plan.Version)
	}
	if len(plan.Statements) != 1 {
		t.Fatalf("len(Statements) = %d, want 1", len(plan.Statements))
	}
	st := plan.Statements[0]

	if !strings.Contains(st.Text, "vw_PatientHistory") {
		t.Errorf("StatementText missing expected content: %q", st.Text)
	}
	if st.Type != "SELECT" {
		t.Errorf("Type = %q, want SELECT", st.Type)
	}
	if st.QueryHash != "0x7D985C0758DBF8DB" {
		t.Errorf("QueryHash = %q", st.QueryHash)
	}
	approx(t, "SubTreeCost", st.SubTreeCost, 0.0188341, 1e-7)
	if st.DOP != 1 {
		t.Errorf("DOP = %d, want 1", st.DOP)
	}

	nodes := st.Nodes()
	if len(nodes) != 12 {
		t.Fatalf("len(Nodes()) = %d, want 12", len(nodes))
	}
	if !plan.HasActual() {
		t.Error("HasActual() = false, want true (fixture carries RunTimeInformation)")
	}

	if st.Root == nil || st.Root.PhysicalOp != "Top" || st.Root.ID != 0 {
		t.Fatalf("Root = %+v, want PhysicalOp=Top ID=0", st.Root)
	}
	if len(st.Root.Children) != 1 || st.Root.Children[0].ID != 1 {
		t.Fatalf("Root.Children = %+v, want single child ID=1", st.Root.Children)
	}

	n1 := st.Root.Children[0]
	if n1.PhysicalOp != "Nested Loops" || n1.LogicalOp != "Left Outer Join" {
		t.Errorf("node1 = %+v", n1)
	}
	wantChildIDs := []int{2, 11}
	if len(n1.Children) != 2 || n1.Children[0].ID != wantChildIDs[0] || n1.Children[1].ID != wantChildIDs[1] {
		t.Fatalf("node1.Children IDs = %v, want %v", ids(n1.Children), wantChildIDs)
	}

	n7 := findNode(st.Root, 7)
	if n7 == nil {
		t.Fatal("node 7 not found")
	}
	if n7.PhysicalOp != "Clustered Index Scan" {
		t.Errorf("node7.PhysicalOp = %q", n7.PhysicalOp)
	}
	if n7.Object.Table != "Appointments" || n7.Object.Alias != "a" || n7.Object.Index != "PK_Appointments" {
		t.Errorf("node7.Object = %+v", n7.Object)
	}
	if n7.Object.IndexKind != "Clustered" {
		t.Errorf("node7.Object.IndexKind = %q", n7.Object.IndexKind)
	}
	if n7.Runtime == nil {
		t.Fatal("node7.Runtime = nil, want populated")
	}
	if n7.Runtime.Rows != 5 || n7.Runtime.LogicalReads != 2 {
		t.Errorf("node7.Runtime = %+v, want Rows=5 LogicalReads=2", n7.Runtime)
	}
	if len(n7.Children) != 0 {
		t.Errorf("node7 should be a leaf, got %d children", len(n7.Children))
	}

	n8 := findNode(st.Root, 8)
	if n8 == nil {
		t.Fatal("node 8 not found")
	}
	if !strings.Contains(n8.SeekPredicate, "DoctorID") {
		t.Errorf("node8.SeekPredicate = %q, want it to mention DoctorID", n8.SeekPredicate)
	}

	// Leaf node7's own cost is its whole subtree cost, as a fraction of the
	// statement total.
	wantCost := n7.EstSubtreeCost / st.SubTreeCost
	approx(t, "node7.Cost", n7.Cost(st.SubTreeCost), wantCost, 1e-9)
	if n7.Cost(st.SubTreeCost) <= 0 || n7.Cost(st.SubTreeCost) >= 1 {
		t.Errorf("node7.Cost = %v, want in (0,1)", n7.Cost(st.SubTreeCost))
	}

	// Every node attribute reaches Props.
	found := false
	for _, kv := range st.Root.Props {
		if kv.Key == "PhysicalOp" && kv.Value == "Top" {
			found = true
		}
	}
	if !found {
		t.Error(`Root.Props missing {"PhysicalOp","Top"}`)
	}
}

func ids(nodes []*Node) []int {
	out := make([]int, len(nodes))
	for i, n := range nodes {
		out[i] = n.ID
	}
	return out
}

func TestParseEstimatedPlan(t *testing.T) {
	plan := mustParseFile(t, "testdata/estimated_plan.xml")

	if plan.HasActual() {
		t.Error("HasActual() = true, want false (no RunTimeInformation in this fixture)")
	}
	st := plan.Statements[0]
	if st.Root == nil {
		t.Fatal("Root = nil")
	}
	if st.Root.Runtime != nil {
		t.Error("Root.Runtime != nil on an estimated-only plan")
	}

	scan := findNode(st.Root, 1)
	if scan == nil {
		t.Fatal("node 1 (Clustered Index Scan) not found")
	}
	if scan.PhysicalOp != "Clustered Index Scan" {
		t.Errorf("node1.PhysicalOp = %q", scan.PhysicalOp)
	}
	if len(scan.Warnings) != 1 || scan.Warnings[0] != "ColumnsWithNoStatistics" {
		t.Errorf("node1.Warnings = %v, want [ColumnsWithNoStatistics]", scan.Warnings)
	}
	if scan.Object.Table != "Doctors" || scan.Object.Index != "PK_Doctors" {
		t.Errorf("node1.Object = %+v", scan.Object)
	}
}

func TestParseAllSkipsEmptyShowPlanDocuments(t *testing.T) {
	const empty = `<ShowPlanXML Version="1.599"><BatchSequence><Batch><Statements /></Batch></BatchSequence></ShowPlanXML>`
	const statement = `<ShowPlanXML Version="1.599"><BatchSequence><Batch><Statements><StmtSimple StatementText="SELECT 1" /></Statements></Batch></BatchSequence></ShowPlanXML>`
	for _, tc := range []struct {
		name string
		docs []string
		fail bool
	}{
		{"empty_then_statement", []string{empty, statement}, false},
		{"statement_then_empty", []string{statement, empty}, false},
		{"only_empty", []string{empty}, true},
		{"malformed_then_statement", []string{`<ShowPlanXML>`, statement}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := ParseAll(tc.docs)
			if tc.fail {
				if err == nil {
					t.Fatal("invalid or entirely empty input was accepted")
				}
				return
			}
			if err != nil || len(plan.Statements) != 1 || plan.Statements[0].Text != "SELECT 1" {
				t.Fatalf("comment-only batch hid the executable statement: plan=%+v err=%v", plan, err)
			}
		})
	}
}

// Boolean attributes accept "1"/"0": SQL Server 17.0.4055.5 emits
// NoJoinPredicate="1" and Parallel="0", and rejecting "1" loses a CROSS JOIN's
// warning silently.
func TestParse_BooleanAttrsAcceptXSDOneZeroForm(t *testing.T) {
	const xmlDoc = `<ShowPlanXML Version="1.599" Build="17.0.4055.5">
<BatchSequence><Batch><Statements>
<StmtSimple StatementText="x">
<QueryPlan><RelOp NodeId="0" PhysicalOp="Nested Loops" LogicalOp="Inner Join" Parallel="1">
<Warnings NoJoinPredicate="1"></Warnings>
</RelOp></QueryPlan>
</StmtSimple>
</Statements></Batch></BatchSequence></ShowPlanXML>`

	plan, err := Parse([]byte(xmlDoc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	root := plan.Statements[0].Root
	if root == nil {
		t.Fatal("Root = nil")
	}
	if !root.Parallel {
		t.Error("root.Parallel = false, want true for Parallel=\"1\"")
	}
	if len(root.Warnings) != 1 || root.Warnings[0] != "NoJoinPredicate" {
		t.Errorf("root.Warnings = %v, want [NoJoinPredicate]", root.Warnings)
	}
}

// A parallel operator's CPU is the sum over its threads and its elapsed time
// the slowest thread's. Thread figures from a DOP-4 Stream Aggregate on 17
// (2026-10-09), whose statement CpuTime was 117551: the max alone said 32250.
func TestParse_RuntimeSumsCPUAndTakesTheSlowestElapsed(t *testing.T) {
	const xmlDoc = `<ShowPlanXML Version="1.599" Build="17.0.4055.5">
<BatchSequence><Batch><Statements>
<StmtSimple StatementText="x">
<QueryPlan><RelOp NodeId="0" PhysicalOp="Stream Aggregate" LogicalOp="Aggregate" Parallel="1">
<RunTimeInformation>
<RunTimeCountersPerThread Thread="1" ActualRows="1" ActualExecutions="1" ActualElapsedms="33010" ActualCPUms="32250"/>
<RunTimeCountersPerThread Thread="2" ActualRows="1" ActualExecutions="1" ActualElapsedms="33400" ActualCPUms="27646"/>
<RunTimeCountersPerThread Thread="3" ActualRows="1" ActualExecutions="1" ActualElapsedms="33120" ActualCPUms="28583"/>
<RunTimeCountersPerThread Thread="4" ActualRows="1" ActualExecutions="1" ActualElapsedms="33050" ActualCPUms="29067"/>
</RunTimeInformation>
</RelOp></QueryPlan>
</StmtSimple>
</Statements></Batch></BatchSequence></ShowPlanXML>`

	plan, err := Parse([]byte(xmlDoc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	rt := plan.Statements[0].Root.Runtime
	if rt == nil {
		t.Fatal("Root.Runtime = nil")
	}
	if rt.CPUMS != 117546 {
		t.Errorf("CPUMS = %d, want 117546 (the four threads' sum)", rt.CPUMS)
	}
	if rt.ElapsedMS != 33400 {
		t.Errorf("ElapsedMS = %d, want 33400 (the slowest thread)", rt.ElapsedMS)
	}
	if rt.Threads != 4 || rt.Rows != 4 {
		t.Errorf("Threads, Rows = %d, %d, want 4, 4", rt.Threads, rt.Rows)
	}
	if rt.RowsPresence != MetricComplete || rt.CPUPresence != MetricComplete || rt.ElapsedPresence != MetricComplete {
		t.Errorf("runtime presence = %+v, want all complete", rt)
	}
}

func TestParse_RelOpAttributePrefixPreservesRepeatedKeys(t *testing.T) {
	const xmlDoc = `<ShowPlanXML xmlns:q="urn:ignored"><StmtSimple><QueryPlan>
<RelOp NodeId="7" PhysicalOp="Index Scan" Storage="ColumnStore" q:ignored="value">
<IndexScan PhysicalOp="operator" Ordered="false" Storage="RowStore">
<Object Table="[first]" Index="[first_index]"/>
<Object Table="[second]" Index="[second_index]"/>
<Object Table="[third]" Index="[third_index]"/>
<RelOp><ComputeScalar PhysicalOp="child"/></RelOp>
</IndexScan>
</RelOp></QueryPlan></StmtSimple></ShowPlanXML>`
	plan, err := Parse([]byte(xmlDoc))
	if err != nil {
		t.Fatal(err)
	}
	n := plan.Statements[0].Root
	if n.RelOpAttrCount != 3 {
		t.Fatalf("RelOpAttrCount = %d, want 3 non-namespace attributes", n.RelOpAttrCount)
	}
	wantPrefix := []KV{{"NodeId", "7"}, {"PhysicalOp", "Index Scan"}, {"Storage", "ColumnStore"}}
	wantSuffix := []KV{
		{"PhysicalOp", "operator"}, {"Ordered", "false"}, {"Storage", "RowStore"},
		{"Table", "[second]"}, {"Index", "[second_index]"},
		{"Table", "[third]"}, {"Index", "[third_index]"},
	}
	if !slices.Equal(n.Props[:n.RelOpAttrCount], wantPrefix) {
		t.Errorf("RelOp prefix = %v, want %v", n.Props[:n.RelOpAttrCount], wantPrefix)
	}
	if !slices.Equal(n.Props[n.RelOpAttrCount:], wantSuffix) {
		t.Errorf("operator suffix = %v, want %v", n.Props[n.RelOpAttrCount:], wantSuffix)
	}
	if n.Object.Table != "first" || n.Object.Index != "first_index" {
		t.Errorf("first Object = %+v, want first.first_index", n.Object)
	}
	if len(n.Children) != 1 {
		t.Fatalf("Children = %v, want one", n.Children)
	}
	child := n.Children[0]
	if child.RelOpAttrCount != 0 || !slices.Equal(child.Props, []KV{{"PhysicalOp", "child"}}) {
		t.Errorf("child prefix = %d, Props = %v, want no direct attributes and one operator attribute", child.RelOpAttrCount, child.Props)
	}
	if plan.XML != xmlDoc {
		t.Error("Parse changed source XML")
	}
}

func TestParse_RuntimeMetricPresence(t *testing.T) {
	tests := []struct {
		name string
		xml  string
		want *Runtime
	}{
		{name: "absent"},
		{name: "empty block", xml: `<RunTimeInformation/>`, want: &Runtime{}},
		{name: "missing counters", xml: `<RunTimeInformation><RunTimeCountersPerThread Thread="0"/></RunTimeInformation>`,
			want: &Runtime{Threads: 1}},
		{name: "invalid counters", xml: `<RunTimeInformation><RunTimeCountersPerThread ActualRows="bad" ActualCPUms="" ActualElapsedms="1.5"/></RunTimeInformation>`,
			want: &Runtime{Threads: 1}},
		{name: "complete zero", xml: `<RunTimeInformation>
<RunTimeCountersPerThread ActualRows="0" ActualCPUms="0" ActualElapsedms="0"/>
<RunTimeCountersPerThread ActualRows="0" ActualCPUms="0" ActualElapsedms="0"/>
</RunTimeInformation>`,
			want: &Runtime{Threads: 2, RowsPresence: MetricComplete, CPUPresence: MetricComplete, ElapsedPresence: MetricComplete}},
		{name: "independent mixed counters", xml: `<RunTimeInformation>
<RunTimeCountersPerThread ActualRows="2" ActualCPUms="0" ActualElapsedms="bad"/>
<RunTimeCountersPerThread ActualRows="3"/>
</RunTimeInformation>`,
			want: &Runtime{Threads: 2, Rows: 5, RowsPresence: MetricComplete, CPUPresence: MetricPartial}},
		{name: "missing before valid", xml: `<RunTimeInformation>
<RunTimeCountersPerThread/>
<RunTimeCountersPerThread ActualRows="0" ActualCPUms="7" ActualElapsedms="11"/>
<RunTimeCountersPerThread ActualRows="bad" ActualCPUms="bad" ActualElapsedms="bad"/>
</RunTimeInformation>`,
			want: &Runtime{Threads: 3, CPUMS: 7, ElapsedMS: 11,
				RowsPresence: MetricPartial, CPUPresence: MetricPartial, ElapsedPresence: MetricPartial}},
		{name: "overflow preserves numeric behavior", xml: `<RunTimeInformation>
<RunTimeCountersPerThread ActualRows="9223372036854775808" ActualCPUms="9223372036854775808" ActualElapsedms="9223372036854775808"/>
</RunTimeInformation>`,
			want: &Runtime{Threads: 1, Rows: math.MaxInt64, CPUMS: math.MaxInt64, ElapsedMS: math.MaxInt64}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := `<ShowPlanXML><StmtSimple><QueryPlan><RelOp>` + tt.xml +
				`</RelOp></QueryPlan></StmtSimple></ShowPlanXML>`
			plan, err := Parse([]byte(doc))
			if err != nil {
				t.Fatal(err)
			}
			got := plan.Statements[0].Root.Runtime
			if tt.want == nil {
				if got != nil {
					t.Errorf("Runtime = %+v, want nil", got)
				}
			} else if got == nil || *got != *tt.want {
				t.Errorf("Runtime = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParse_TimeStatsMetricPresence(t *testing.T) {
	tests := []struct {
		name string
		xml  string
		want *TimeStats
	}{
		{name: "absent"},
		{name: "missing counters", xml: `<QueryTimeStats/>`, want: &TimeStats{}},
		{name: "complete zero", xml: `<QueryTimeStats CpuTime="0" ElapsedTime="0"/>`,
			want: &TimeStats{CPUPresence: MetricComplete, ElapsedPresence: MetricComplete}},
		{name: "complete values", xml: `<QueryTimeStats CpuTime="7" ElapsedTime="11"/>`,
			want: &TimeStats{CPUMS: 7, ElapsedMS: 11, CPUPresence: MetricComplete, ElapsedPresence: MetricComplete}},
		{name: "missing elapsed", xml: `<QueryTimeStats CpuTime="0"/>`,
			want: &TimeStats{CPUPresence: MetricComplete}},
		{name: "invalid cpu", xml: `<QueryTimeStats CpuTime="bad" ElapsedTime="0"/>`,
			want: &TimeStats{ElapsedPresence: MetricComplete}},
		{name: "invalid values", xml: `<QueryTimeStats CpuTime="" ElapsedTime="1.5"/>`,
			want: &TimeStats{}},
		{name: "overflow preserves numeric behavior", xml: `<QueryTimeStats CpuTime="9223372036854775808" ElapsedTime="9223372036854775808"/>`,
			want: &TimeStats{CPUMS: math.MaxInt64, ElapsedMS: math.MaxInt64}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := `<ShowPlanXML><StmtSimple><QueryPlan>` + tt.xml +
				`</QueryPlan></StmtSimple></ShowPlanXML>`
			plan, err := Parse([]byte(doc))
			if err != nil {
				t.Fatal(err)
			}
			got := plan.Statements[0].TimeStats
			if tt.want == nil {
				if got != nil {
					t.Errorf("TimeStats = %+v, want nil", got)
				}
			} else if got == nil || *got != *tt.want {
				t.Errorf("TimeStats = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParse_InvalidDocument(t *testing.T) {
	if _, err := Parse([]byte("<NotAPlan/>")); err == nil {
		t.Error("Parse(garbage) returned nil error, want an error")
	}
	if _, err := Parse([]byte("not even xml")); err == nil {
		t.Error("Parse(non-xml) returned nil error, want an error")
	}
}

func TestIndent(t *testing.T) {
	single := `<a x="1"><b>text</b><c/></a>`
	got := Indent(single)
	want := "<a x=\"1\">\n  <b>\n    text\n  </b>\n  <c/>\n</a>"
	if got != want {
		t.Errorf("Indent(single-line) =\n%s\nwant\n%s", got, want)
	}

	already := "<a>\n  <b/>\n</a>"
	if got := Indent(already); got != already {
		t.Errorf("Indent(already multi-line) changed the input:\n%s", got)
	}
}

func TestIndent_RealPlanRoundTrips(t *testing.T) {
	plan := mustParseFile(t, "testdata/estimated_plan.xml")
	out := Indent(plan.XML)
	// The fixture ends with a newline, so check for a newline before it — one
	// actually inserted between tags.
	if !strings.Contains(strings.TrimRight(out, "\r\n"), "\n") {
		t.Fatal("Indent did not insert any newlines between tags — looks like a no-op")
	}
	if strings.Count(out, "<RelOp") != strings.Count(plan.XML, "<RelOp") {
		t.Error("Indent changed the number of <RelOp> occurrences")
	}
	if strings.Count(out, "\n") < 10 {
		t.Errorf("Indent produced only %d newlines for a %d-tag document, want roughly one per tag",
			strings.Count(out, "\n"), strings.Count(plan.XML, "<"))
	}
}

func TestIndent_TrailingNewlineAloneIsNotMultiLine(t *testing.T) {
	// A single-line document ending in a newline must still be indented.
	single := "<a x=\"1\"><b>text</b></a>\n"
	got := Indent(single)
	want := "<a x=\"1\">\n  <b>\n    text\n  </b>\n</a>"
	if got != want {
		t.Errorf("Indent(single-line with trailing EOF newline) =\n%q\nwant\n%q", got, want)
	}
}
