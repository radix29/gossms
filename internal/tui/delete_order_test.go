package tui

import (
	"slices"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
)

// An index whose drop takes other indexes with it, or that others need, is
// dropped after them: the listing has it first, and the batch used to stop at
// the first index already gone. The script has the same order.
func TestDeletingIndexesDropsTheOneOthersHangOnLast(t *testing.T) {
	type index struct {
		name       string
		typ        gosmo.IndexType
		primaryXML string // a secondary XML index's primary
	}
	for _, c := range []struct {
		name    string
		onView  bool
		indexes []index
		want    []string
	}{
		{"an indexed view", true, []index{
			{"CX", gosmo.IndexTypeClustered, ""}, {"IX_a", gosmo.IndexTypeNonClustered, ""}, {"IX_b", gosmo.IndexTypeNonClustered, ""},
		}, []string{"IX_a", "IX_b", "CX"}},
		{"XML indexes", false, []index{
			{"CX", gosmo.IndexTypeClustered, ""}, {"PXML", gosmo.IndexTypeXML, ""}, {"XML_path", gosmo.IndexTypeXML, "PXML"}, {"IX_a", gosmo.IndexTypeNonClustered, ""},
		}, []string{"XML_path", "IX_a", "PXML", "CX"}},
		{"none", false, []index{
			{"IX_b", gosmo.IndexTypeNonClustered, ""}, {"IX_a", gosmo.IndexTypeNonClustered, ""},
		}, []string{"IX_b", "IX_a"}},
	} {
		for _, script := range []bool{false, true} {
			t.Run(c.name+map[bool]string{true: ", scripted"}[script], func(t *testing.T) {
				a := newTestApp()
				a.detailBrowser = NewDetailBrowser("Details")
				responses := []fakeResponse{dbByNameResp(idxDatabase, 5), idxTableResp(), idxColumnsResp()}
				for i, idx := range c.indexes {
					fx := plainIndex()
					fx.typeDesc = string(idx.typ)
					r := idxListResp(idx.name, int64(i+1), fx)
					r.arg = idx.name
					r.rows[0][24], r.rows[0][25] = idx.typ == gosmo.IndexTypeXML && idx.primaryXML == "", idx.primaryXML
					responses = append(responses, r)
				}
				sc, inst := newGConn(t, responses...)
				var objs []nodeData
				for _, idx := range c.indexes {
					n := opTestNode(sc, NodeIndex, idxSchema, idx.name, idxTable).data
					n.OnView, n.IndexType = c.onView, idx.typ
					objs = append(objs, n)
				}
				given := slices.Clone(objs)
				before := a.panels.Count()

				a.confirmDeleteObjects(sc, objs, func() {})
				var text string
				if script {
					answerScript(t, a, false)
					waitAndDrain(t, a)
					text = scriptedText(t, a, before)
				} else {
					answerDelete(t, a, false)
					waitAndDrain(t, a)
					text = strings.Join(inst.StatementsIn(idxDatabase), "\n")
				}

				var got []string
				for _, part := range strings.Split(text, "DROP INDEX [")[1:] {
					name, _, _ := strings.Cut(part, "]")
					got = append(got, name)
				}
				if !slices.Equal(got, c.want) {
					t.Errorf("dropped %q, want %q (status %q)\n%s", got, c.want, a.statusText, text)
				}
				if !slices.Equal(objs, given) {
					t.Error("the caller's selection was reordered")
				}
			})
		}
	}
}
