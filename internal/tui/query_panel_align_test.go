package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func TestQueryResultSeparatorsFollowLivePalette(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	p := NewQueryPanel(newTestApp(), "Results")
	p.resultsShown = true
	p.SetBounds(0, 0, 60, 20)
	p.results.SetData([]string{"first", "second", "last"}, [][]string{
		{"a", "b", "c"}, {"d", "e", ""},
	})
	custom := theme.MCRetro
	custom.ShowGridTrailingSeparator = true
	custom.GridHeaderJunctionRune = '+'
	for _, tc := range []struct {
		name     string
		p        theme.Palette
		sep      rune
		trailing bool
		junction rune
	}{
		{"Dark", theme.Default, '|', true, '┼'}, {"Light", theme.Light, '|', true, '┼'},
		{"MC", theme.MC, '|', true, '┼'}, {"MC Retro", theme.MCRetro, '│', false, '┼'},
		{"Classic", theme.Classic, '│', true, '┼'},
		{"custom junction", custom, '│', true, '+'}, {"back to Dark", theme.Default, '|', true, '┼'},
	} {
		t.Run(tc.name, func(t *testing.T) {
			theme.SetPalette(tc.p)
			s := tuikittest.NewScreen(60, 20)
			p.Draw(s)
			lines := strings.Split(s.Snapshot(), "\n")
			r := p.results.Bounds()
			first := strings.IndexRune(lines[r.Y], tc.sep)
			if first < 0 {
				t.Fatal("missing separator before the first column")
			}
			for x := r.X; x < r.Right(); x++ {
				want := "─"
				if header, _, _ := s.Get(x, r.Y); header == string(tc.sep) && tc.junction != 0 {
					want = string(tc.junction)
				}
				if got, _, _ := s.Get(x, r.Y+1); got != want {
					t.Errorf("header line at (%d,%d) = %q, want %q", x, r.Y+1, got, want)
				}
			}
			count := 3
			last := " "
			if tc.trailing {
				count++
				last = string(tc.sep)
			}
			for _, y := range []int{r.Y, r.Y + 2, r.Y + 3} {
				if got := strings.Count(lines[y], string(tc.sep)); got != count {
					t.Errorf("row %d has %d separators, want %d: %q", y, got, count, lines[y])
				}
				x := first
				for col := range 3 {
					if got, _, _ := s.Get(x, y); got != string(tc.sep) {
						t.Errorf("missing leading separator for column %d at (%d,%d)", col, x, y)
					}
					x += p.results.ColumnWidth(col)
				}
				if got, _, _ := s.Get(x, y); got != last {
					t.Errorf("trailing separator at (%d,%d) = %q, want %q", x, y, got, last)
				}
			}
		})
	}
	p.results.SetSelectedCell(0, 0)
	for _, key := range []tcell.Key{tcell.KeyRight, tcell.KeyRight, tcell.KeyDown} {
		p.results.HandleKey(tcell.NewEventKey(key, "", tcell.ModShift))
	}
	if got := p.results.SelectedCellsText(); got != "a\tb\tc\nd\te\t" {
		t.Errorf("grid decoration changed copied data: %q", got)
	}
}

// TestResultColumnAlignsRightAlignsNumbersOnly: every numeric SQL Server type
// right-aligns in the results grid; bit (left in SSMS), text, dates and binary
// stay left.
func TestResultColumnAlignsRightAlignsNumbersOnly(t *testing.T) {
	set := query.ResultSet{ColumnTypes: []string{
		"int", "bigint", "smallint", "tinyint", "decimal(10,2)", "numeric(5,0)",
		"money", "smallmoney", "float", "real",
		"bit", "nvarchar(50)", "datetime2(7)", "uniqueidentifier", "varbinary(max)",
	}}
	got := resultColumnAligns(set)
	for i, typ := range set.ColumnTypes {
		want := controls.AlignLeft
		if i < 10 {
			want = controls.AlignRight
		}
		if got[i] != want {
			t.Errorf("%s: align = %v, want %v", typ, got[i], want)
		}
	}
}

// TestResultsAsTextRightAlignsNumericColumns: Results to Text pads a numeric
// column's values on the left and a text column's on the right; headers and
// the dashed separator stay left.
func TestResultsAsTextRightAlignsNumericColumns(t *testing.T) {
	set := query.ResultSet{
		Columns:     []string{"amount", "name"},
		ColumnTypes: []string{"decimal(10,2)", "nvarchar(20)"},
		Rows:        [][]string{{"1.50", "a"}, {"1234.00", "bcd"}},
	}
	lines, err := formatResultsAsText(context.Background(), set, 256, 4)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.NewEditor(nil)
	e.SetLineBuffer(lines)
	want := "amount  name\n------- ----\n   1.50 a   \n1234.00 bcd "
	if got := e.Text(); got != want {
		t.Errorf("text =\n%q\nwant\n%q", got, want)
	}
}

// TestResultsAsTextKeepsPrependAligned: a cell ending in a Unicode Prepend
// character (U+06DD END OF AYAH) joins whatever follows (UAX #29 GB9b), so
// core.PadRight's first pad space vanished into its cluster and the next
// column started one to the left on that row.
func TestResultsAsTextKeepsPrependAligned(t *testing.T) {
	set := query.ResultSet{
		Columns:     []string{"a", "b"},
		ColumnTypes: []string{"nvarchar(5)", "int"},
		Rows:        [][]string{{"x\u06dd", "1"}, {"yy", "2"}, {"\u06dd", "3"}},
	}
	lines, err := formatResultsAsText(context.Background(), set, 256, 4)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.NewEditor(nil)
	e.SetLineBuffer(lines)
	for l := range strings.Lines(e.Text()) {
		l = strings.TrimSuffix(l, "\n")
		if w := core.DisplayWidth(l); w != 4 {
			t.Errorf("%q is %d columns, want 4 (b's column moved)", l, w)
		}
		if strings.HasPrefix(l, "--") {
			continue
		}
		if b := l[len(l)-1:]; core.DisplayWidth(strings.TrimSuffix(l, b)) != 3 {
			t.Errorf("%q: column b does not start at column 3", l)
		}
	}
}
