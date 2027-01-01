package sqledit

import (
	"strings"
	"testing"

	"github.com/radix29/tuikit/controls/editor"
)

func TestCallNameAt(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"SELECT I|IF(a, b, c)", "IIF"},
		{"SELECT |iif (a, b, c)", "iif"},
		{"SELECT II|F", ""},
		{"SELECT IIF(a|, b, c)", ""},
		{"SELECT x.va|lue('a', 'int')", ""},
		{"SELECT 'II|F(a)'", ""},
		{"/*\nII|F(a)\n*/", ""},
		{"SELECT [II|F](a)", ""},
		{"SELECT a,\nTR|IM(b)", "TRIM"},
	} {
		before, after, _ := strings.Cut(c.in, "|")
		e := editor.NewEditor(nil)
		e.SetText(before + after)
		row := strings.Count(before, "\n")
		col := len([]rune(before[strings.LastIndex(before, "\n")+1:]))
		if got := CallNameAt(e.Document(), row, col); got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
}
