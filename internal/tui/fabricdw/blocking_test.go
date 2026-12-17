package fabricdw

import (
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gosmo"
	fabricdata "github.com/radix29/gossms/internal/fabricdw"
)

func TestBlockingResultBuildsOnlyChainsAndBoundsCycles(t *testing.T) {
	session := func(id, blocker int) *gosmo.ActiveSession {
		return &gosmo.ActiveSession{SessionID: id, BlockingSessionID: blocker}
	}
	for _, tc := range []struct {
		name     string
		sessions []*gosmo.ActiveSession
		want     []string
		cycles   int
	}{
		{"no blocking", []*gosmo.ActiveSession{session(20, 0), session(30, 0)}, nil, 0},
		{"idle head and branch", []*gosmo.ActiveSession{session(40, 30), session(10, 0), session(30, 20), session(21, 20), session(20, 0)},
			[]string{"20", "├─ 21", "└─ 30", "   └─ 40"}, 0},
		{"three-level chain", []*gosmo.ActiveSession{session(195, 194), session(193, 0), session(194, 193)},
			[]string{"193", "└─ 194", "   └─ 195"}, 0},
		{"two children at each level", []*gosmo.ActiveSession{
			session(66, 0), session(87, 66), session(96, 66), session(97, 87),
			session(98, 87), session(99, 96), session(100, 96)},
			[]string{"66", "├─ 87", "│  ├─ 97", "│  └─ 98", "└─ 96", "   ├─ 99", "   └─ 100"}, 0},
		{"independent nested trees", []*gosmo.ActiveSession{
			session(20, 0), session(21, 20), session(22, 21), session(23, 20),
			session(50, 0), session(51, 50), session(52, 51)},
			[]string{"20", "├─ 21", "│  └─ 22", "└─ 23", "50", "└─ 51", "   └─ 52"}, 0},
		{"missing head", []*gosmo.ActiveSession{session(30, 20)}, []string{"30"}, 0},
		{"negative blocker", []*gosmo.ActiveSession{session(30, -2)}, []string{"30"}, 0},
		{"cycle with lower-id child", []*gosmo.ActiveSession{session(40, 30), session(30, 40), session(10, 40)},
			[]string{"30", "└─ 40", "   └─ 10"}, 2},
		{"cycle with nested and sibling waits", []*gosmo.ActiveSession{
			session(40, 30), session(30, 40), session(10, 40), session(50, 30)},
			[]string{"30", "├─ 40", "│  └─ 10", "└─ 50"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := BlockingResult(&fabricdata.BlockingSnapshot{Sessions: tc.sessions}).Sets[0]
			var tree []string
			cycles := 0
			for _, row := range set.Rows {
				tree = append(tree, row[0])
				if row[10] == "yes" {
					cycles++
				}
			}
			if !slices.Equal(tree, tc.want) || cycles != tc.cycles {
				t.Fatalf("tree = %v, cycle rows = %d; want %v, %d", tree, cycles, tc.want, tc.cycles)
			}
		})
	}
}

func TestBlockingResultUsesBlockedMARSRequestAndIdleText(t *testing.T) {
	snapshot := &fabricdata.BlockingSnapshot{Sessions: []*gosmo.ActiveSession{
		{SessionID: 99, Status: "sleeping", OpenTransactionCount: 1, RecentText: "last holder batch"},
		{SessionID: 100, CommandText: "unblocked MARS", WaitTimeMS: 100},
		{SessionID: 100, BlockingSessionID: 99, CommandText: "short wait", WaitTimeMS: 2},
		{SessionID: 100, BlockingSessionID: 99, CommandText: "blocked ALTER", WaitTimeMS: 28, Status: "running"},
	}}
	set := BlockingResult(snapshot).Sets[0]
	if len(set.Rows) != 2 || set.Rows[0][3] != "last holder batch" ||
		set.Rows[0][9] != "1" || set.Rows[1][3] != "blocked ALTER" ||
		set.Rows[1][6] != "28" || set.Rows[1][7] != "99" || set.Rows[1][8] != "running" {
		t.Fatalf("wrong representative request or lost head data: %v", set.Rows)
	}
	slices.Reverse(snapshot.Sessions)
	reversed := BlockingResult(snapshot).Sets[0]
	if strings.Join(reversed.Rows[1], "\t") != strings.Join(set.Rows[1], "\t") {
		t.Fatal("request selection changed with DMV row order")
	}
}

func TestBlockingResultPreservesIndependentMARSBlockers(t *testing.T) {
	for _, tc := range []struct {
		name     string
		sessions []*gosmo.ActiveSession
		want     []string
		cycles   []bool
	}{
		{
			name: "independent idle heads",
			sessions: []*gosmo.ActiveSession{
				{SessionID: 98},
				{SessionID: 99},
				{SessionID: 100, BlockingSessionID: 98, WaitTimeMS: 5, CommandText: "wait on 98"},
				{SessionID: 100, BlockingSessionID: 99, WaitTimeMS: 10, CommandText: "wait on 99"},
				{SessionID: 101, BlockingSessionID: 100},
			},
			want: []string{
				"98|0|", "└─ 100|98|wait on 98",
				"99|0|", "└─ 100|99|wait on 99", "   └─ 101|100|",
			},
			cycles: []bool{false, false, false, false, false},
		},
		{
			name: "secondary wait closes a cycle",
			sessions: []*gosmo.ActiveSession{
				{SessionID: 98},
				{SessionID: 99, BlockingSessionID: 98, WaitTimeMS: 10},
				{SessionID: 99, BlockingSessionID: 100, WaitTimeMS: 5},
				{SessionID: 100, BlockingSessionID: 99},
			},
			want: []string{
				"98|0|", "└─ 99|98|", "   └─ 100|99|", "      └─ 99|100|",
			},
			cycles: []bool{false, false, true, true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for order := range 2 {
				set := BlockingResult(&fabricdata.BlockingSnapshot{Sessions: tc.sessions}).Sets[0]
				var got []string
				var cycles []bool
				for _, row := range set.Rows {
					got = append(got, row[0]+"|"+row[7]+"|"+row[3])
					cycles = append(cycles, row[10] == "yes")
				}
				if !slices.Equal(got, tc.want) || !slices.Equal(cycles, tc.cycles) {
					t.Fatalf("order %d: rows = %v, cycles = %v; want %v, %v", order, got, cycles, tc.want, tc.cycles)
				}
				slices.Reverse(tc.sessions)
			}
		})
	}
}
