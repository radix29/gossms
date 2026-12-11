package fabricdw

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/radix29/gosmo"
	fabricdata "github.com/radix29/gossms/internal/fabricdw"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/core"
)

const BlockingCredit = "Fabric DW: request-level blocking; visibility depends on workspace role."

type blockingRequestKey struct {
	session, blocker int
}

func (k blockingRequestKey) compare(other blockingRequestKey) int {
	return cmp.Or(cmp.Compare(k.session, other.session), cmp.Compare(k.blocker, other.blocker))
}

// BlockingResult keeps only blocking chains, including idle heads. Traversal is
// bounded when a snapshot contains a cycle or its blocker is no longer visible.
func BlockingResult(snapshot *fabricdata.BlockingSnapshot) *query.Result {
	set := query.ResultSet{
		Columns: []string{"blktree", "type", "hostname", "sql text", "wait resource",
			"command", "waittime (ms)", "blocking_spid", "status", "open_transactions", "cycle"},
		ColumnTypes: []string{"nvarchar", "nvarchar", "nvarchar", "nvarchar(max)", "nvarchar",
			"nvarchar", "bigint", "int", "nvarchar", "int", "nvarchar"},
	}
	byID := make(map[int]*gosmo.ActiveSession)
	for _, s := range snapshot.Sessions {
		old := byID[s.SessionID]
		// This representative expands the session's children. Other blocker
		// edges remain visible without repeating whole subtrees.
		if old == nil || (s.BlockingSessionID != 0 && old.BlockingSessionID == 0) ||
			((s.BlockingSessionID != 0) == (old.BlockingSessionID != 0) &&
				(s.WaitTimeMS > old.WaitTimeMS ||
					(s.WaitTimeMS == old.WaitTimeMS && s.BlockingSessionID < old.BlockingSessionID))) {
			byID[s.SessionID] = s
		}
	}
	requests := make(map[blockingRequestKey]*gosmo.ActiveSession)
	for _, s := range snapshot.Sessions {
		if s.BlockingSessionID == 0 && byID[s.SessionID].BlockingSessionID != 0 {
			continue
		}
		key := blockingRequestKey{s.SessionID, s.BlockingSessionID}
		if old := requests[key]; old == nil || s.WaitTimeMS > old.WaitTimeMS {
			requests[key] = s
		}
	}
	keys := slices.SortedFunc(maps.Keys(requests), blockingRequestKey.compare)
	children := make(map[blockingRequestKey][]blockingRequestKey)
	parent := make(map[blockingRequestKey]blockingRequestKey)
	for _, key := range keys {
		if s := byID[key.blocker]; key.blocker != 0 && s != nil {
			p := blockingRequestKey{s.SessionID, s.BlockingSessionID}
			parent[key] = p
			children[p] = append(children[p], key)
		}
	}
	cycles := blockingRequestCycles(keys)
	visited := make(map[blockingRequestKey]bool)
	type entry struct {
		key          blockingRequestKey
		depth        int
		last         bool
		continuation []bool
	}
	walk := func(root blockingRequestKey) {
		stack := []entry{{key: root, last: true}}
		for len(stack) > 0 {
			e := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if visited[e.key] {
				continue
			}
			visited[e.key] = true
			s := requests[e.key]
			text := s.CommandText
			if text == "" {
				text = s.RecentText
			}
			loop := ""
			if cycles[e.key] {
				loop = "yes"
			}
			var tree strings.Builder
			core.AppendTreePrefix(&tree, core.TreePrefixRow{
				Depth: e.depth, LastSibling: e.last, Continuation: e.continuation,
			}, core.TreePrefixLayout{ChildLeaf: 3, LevelWidth: 3})
			tree.WriteString(strconv.Itoa(s.SessionID))
			set.Rows = append(set.Rows, []string{
				tree.String(),
				s.WaitType, s.HostName, text, s.WaitResource, s.Command,
				strconv.FormatInt(s.WaitTimeMS, 10), strconv.Itoa(s.BlockingSessionID),
				s.Status, strconv.Itoa(s.OpenTransactionCount), loop,
			})
			var next []blockingRequestKey
			for _, child := range children[e.key] {
				if !visited[child] {
					next = append(next, child)
				}
			}
			continuation := e.continuation
			if e.depth > 0 {
				continuation = append(slices.Clone(continuation), !e.last)
			}
			for i := len(next) - 1; i >= 0; i-- {
				stack = append(stack, entry{
					key: next[i], depth: e.depth + 1, last: i == len(next)-1,
					continuation: continuation,
				})
			}
		}
	}
	for _, key := range keys {
		if (key.blocker == 0 && len(children[key]) > 0) ||
			(key.blocker != 0 && byID[key.blocker] == nil) {
			walk(key)
		}
	}
	for _, key := range keys {
		if visited[key] || key.blocker == 0 {
			continue
		}
		seen := make(map[blockingRequestKey]bool)
		at := key
		for !seen[at] {
			seen[at] = true
			at = parent[at]
		}
		root := at
		for n := parent[at]; n != at; n = parent[n] {
			if n.compare(root) < 0 {
				root = n
			}
		}
		walk(root)
	}
	return &query.Result{Sets: []query.ResultSet{set}}
}

// Classify the complete session graph, including non-representative MARS waits.
func blockingRequestCycles(keys []blockingRequestKey) map[blockingRequestKey]bool {
	blockers := make(map[int][]int)
	for _, key := range keys {
		if key.blocker != 0 {
			blockers[key.session] = append(blockers[key.session], key.blocker)
		}
	}
	index, component := 0, 0
	indices, low, components := make(map[int]int), make(map[int]int), make(map[int]int)
	onStack := make(map[int]bool)
	var stack []int
	var visit func(int)
	visit = func(id int) {
		index++
		indices[id], low[id] = index, index
		stack = append(stack, id)
		onStack[id] = true
		for _, blocker := range blockers[id] {
			if indices[blocker] == 0 {
				visit(blocker)
				low[id] = min(low[id], low[blocker])
			} else if onStack[blocker] {
				low[id] = min(low[id], indices[blocker])
			}
		}
		if low[id] != indices[id] {
			return
		}
		component++
		for {
			last := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[last] = false
			components[last] = component
			if last == id {
				break
			}
		}
	}
	for _, key := range keys {
		if indices[key.session] == 0 {
			visit(key.session)
		}
	}
	cycles := make(map[blockingRequestKey]bool)
	for _, key := range keys {
		if key.blocker != 0 && components[key.session] == components[key.blocker] {
			cycles[key] = true
		}
	}
	return cycles
}
