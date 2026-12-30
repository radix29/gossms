package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/core"
)

func treeKey(k tcell.Key) *tcell.EventKey { return tcell.NewEventKey(k, "", tcell.ModNone) }

// Show Value on JSON or XML opens the tree; Open in New Window closes it and
// opens the value's text panel.
func TestHierarchicalCellOpensTreeThenPanel(t *testing.T) {
	for _, tc := range []struct {
		sqlType, value, copied, title string
		lang                          format.Language
	}{
		{"json", `{"a":[1,2]}`, "[1,2]", "c.json", format.LangJSON},
		{"nvarchar(max)", `{"a":[1,2]}`, "[1,2]", "c.json", format.LangJSON},
		{"xml", `<r><a>1</a></r>`, "<a>1</a>", "c.xml", format.LangXML},
		{"nvarchar(max)", `<r a="1"/><r/>`, `<r a="1"/>`, "c.xml", format.LangXML},
	} {
		a := newTestApp()
		if !a.openCellValuePanel(tc.sqlType, "c", tc.value) {
			t.Fatalf("%s: not taken", tc.value)
		}
		d := a.valueTreeDialog()
		if !d.Visible() || a.activeQueryPanel() != nil || d.Title() != "c" {
			t.Fatalf("%s: visible=%v panel=%v title=%q", tc.value, d.Visible(), a.activeQueryPanel() != nil, d.Title())
		}
		d.HandleKey(treeKey(tcell.KeyDown))
		a.modals.Sync()
		if text, ok := core.ClipboardCopyText(a.activeClipboardTarget()); !ok || text != tc.copied {
			t.Fatalf("%s: copy = %q, %v", tc.value, text, ok)
		}
		d.HandleKey(treeKey(tcell.KeyTab))
		d.HandleKey(treeKey(tcell.KeyEnter))
		qp := a.activeQueryPanel()
		if d.Visible() || qp == nil || qp.lang != tc.lang || qp.Title() != tc.title || qp.editor.Text() != tc.value {
			t.Fatalf("%s: Open in New Window: visible=%v panel=%v", tc.value, d.Visible(), qp)
		}
	}
}

// Any chunk row of a top-level FOR JSON/XML result shows the whole document,
// titled by its language; Open in New Window opens that whole document. A
// joined value the tree won't take (plain text from FOR XML PATH with an empty
// element name) still opens whole, as its
// language's text; a blank one is left to the grid's popup.
func TestForClauseChunkShowsTheWholeValue(t *testing.T) {
	for _, tc := range []struct {
		column, whole, title, status string
		chunks                       []string
	}{
		{"JSON_F52E2B61-18A1-11d1-B105-00805F49916B", `[{"a":1}]`, "JSON", "", []string{`[{"a":`, `1}]`}},
		{"XML_F52E2B61-18A1-11d1-B105-00805F49916B", `<r><a>1</a></r>`, "XML", "", []string{`<r><a>1</`, `a></r>`}},
		{"XML_F52E2B61-18A1-11d1-B105-00805F49916B", `,a,b`, "", "Opened XML", []string{`,a`, `,b`}},
		{"XML_F52E2B61-18A1-11d1-B105-00805F49916B", ` `, "", "", []string{``, ` `}},
	} {
		a := newTestApp()
		qp := NewQueryPanel(a, "Query")
		qp.SetBounds(0, 0, 100, 30)
		rows := [][]string{{tc.chunks[0]}, {tc.chunks[1]}}
		qp.setResult(&query.Result{Sets: []query.ResultSet{{
			Columns: []string{tc.column}, ColumnTypes: []string{"nvarchar(max)"}, Rows: rows,
		}}}, false)
		taken := qp.results.OnShowValue(0, tc.column, tc.chunks[1])
		d := a.valueTreeDialog()
		if tc.title == "" && tc.status == "" {
			if taken || d.Visible() || a.activeQueryPanel() != nil {
				t.Fatalf("blank: taken=%v tree=%v, want the popup", taken, d.Visible())
			}
			continue
		}
		if !taken {
			t.Fatalf("%s: not taken", tc.whole)
		}
		if tc.status != "" {
			if p := a.activeQueryPanel(); d.Visible() || p == nil || p.editor.Text() != tc.whole || a.statusText != tc.status {
				t.Fatalf("%s: tree=%v panel=%v status=%q", tc.whole, d.Visible(), p, a.statusText)
			}
			continue
		}
		if !d.Visible() || d.Title() != tc.title {
			t.Fatalf("%s: visible=%v title=%q", tc.title, d.Visible(), d.Title())
		}
		d.HandleKey(treeKey(tcell.KeyTab))
		d.HandleKey(treeKey(tcell.KeyEnter))
		if p := a.activeQueryPanel(); p == nil || p.editor.Text() != tc.whole {
			t.Fatalf("%s: Open in New Window opened %v", tc.title, p)
		}
	}
}

// A FOR JSON/XML document cut at Max fetch rows says it is incomplete, even
// where the fragment is well-formed XML and opens as a tree.
func TestForClauseValueCutAtMaxFetchRowsSaysSo(t *testing.T) {
	for _, tc := range []struct {
		column, title, status string
		chunks                [2]string
	}{
		{"JSON_F52E2B61-18A1-11d1-B105-00805F49916B", "", "Incomplete JSON: the result was cut at Max fetch rows (2)", [2]string{`[{"a":1}`, `,{"b`}},
		{"XML_F52E2B61-18A1-11d1-B105-00805F49916B", "", "Incomplete XML: the result was cut at Max fetch rows (2)", [2]string{`<r>1</r>`, `<r>2</`}},
		{"XML_F52E2B61-18A1-11d1-B105-00805F49916B", "XML - incomplete, cut at Max fetch rows", "Incomplete XML: the result was cut at Max fetch rows (2)", [2]string{`<r><a>1</a></r>`, `<r><a>2</a></r>`}},
	} {
		a := newTestApp()
		qp := NewQueryPanel(a, "Query")
		qp.SetBounds(0, 0, 100, 30)
		qp.setResult(&query.Result{Sets: []query.ResultSet{{
			Columns: []string{tc.column}, ColumnTypes: []string{"nvarchar(max)"},
			Rows: [][]string{{tc.chunks[0]}, {tc.chunks[1]}}, Truncated: true,
		}}}, false)
		if !qp.results.OnShowValue(0, tc.column, tc.chunks[0]) {
			t.Fatalf("%q: not taken", tc.chunks)
		}
		d, p := a.valueTreeDialog(), a.activeQueryPanel()
		if a.statusText != tc.status {
			t.Errorf("%q: status %q, want %q", tc.chunks, a.statusText, tc.status)
		}
		if tc.title != "" {
			if !d.Visible() || d.Title() != tc.title {
				t.Errorf("%q: tree %v, title %q, want %q", tc.chunks, d.Visible(), d.Title(), tc.title)
			}
		} else if d.Visible() || p == nil || p.editor.Text() != tc.chunks[0]+tc.chunks[1] {
			t.Errorf("%q: tree %v, panel %v, want the joined text", tc.chunks, d.Visible(), p)
		}
	}
}

// A value the tree won't take opens as text, saying why; exactly the limit
// still opens the tree.
func TestHierarchicalCellFallsBackToPanel(t *testing.T) {
	big := func(n int) string { return `"` + strings.Repeat("x", n-2) + `"` }
	for _, tc := range []struct {
		sqlType, value, status string
	}{
		{"json", `{"broken": [1,2`, "Not valid JSON — opened as text"},
		{"xml", `<a><b></a>`, "Not valid XML — opened as text"},
		{"json", "[" + big(100<<10-1) + "]", "Value too large for the tree (> 100 KB) — opened as text"},
		{"json", "[" + big(100<<10-2) + "]", ""},
		// Nothing to expand: the text, with no complaint.
		{"xml", "<?query --\nSELECT 1\n--?>", "Opened c.xml"},
		{"json", `"s"`, "Opened c.json"},
	} {
		a := newTestApp()
		if !a.openCellValuePanel(tc.sqlType, "c", tc.value) {
			t.Errorf("%.20s: not taken, so the grid's popup opens too", tc.value)
		}
		tree := a.valueTreeDialog().Visible()
		if tc.status == "" {
			if !tree || a.activeQueryPanel() != nil {
				t.Errorf("%d bytes: tree=%v, want the tree", len(tc.value), tree)
			}
			continue
		}
		if tree || a.activeQueryPanel() == nil || a.statusText != tc.status {
			t.Errorf("%.20s: tree=%v status=%q, want the panel and %q", tc.value, tree, a.statusText, tc.status)
		}
	}
}

// F1 help's Value Tree block states the real limit and buttons.
func TestHelpDescribesTheValueTree(t *testing.T) {
	i := slices.IndexFunc(helpLines, func(l string) bool { return strings.HasPrefix(l, "Value Tree") })
	if i < 0 {
		t.Fatal("no Value Tree block in F1 help")
	}
	block := strings.Join(helpLines[i:i+7], "\n")
	for _, want := range []string{fmt.Sprintf("up to %d KB", maxValueTreeBytes>>10), "Open in New Window", "Close"} {
		if !strings.Contains(block, want) {
			t.Errorf("Value Tree help lacks %q", want)
		}
	}
}
