package sqledit

import (
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/tuikit/controls/editor"
)

// CallNameAt is the name of the function called at rune col of line row, as in
// IIF( with col on IIF, or "" for anything else: a word not followed by "(" on
// its line, a member after ".", or text in a comment, literal or quoted name.
func CallNameAt(doc *editor.Document, row, col int) string {
	if row < 0 || row >= doc.Len() {
		return ""
	}
	line, st := doc.Line(row), LineState(doc, row)
	dot := false
	for i := 0; i < len(line); {
		fresh := st.Mode == sqltext.ModeNormal
		var t sqltext.Token
		t, st = sqltext.Next(line, i, len(line), st)
		if t.Kind == sqltext.KindEnd || t.Start > col {
			return ""
		}
		i = t.End
		if col < t.End {
			if !fresh || dot || t.Kind != sqltext.KindWord {
				return ""
			}
			next, _ := sqltext.Next(line, t.End, len(line), st)
			if next.Kind != sqltext.KindPunct || line[next.Start] != '(' {
				return ""
			}
			return string(line[t.Start:t.End])
		}
		if t.Kind != sqltext.KindComment {
			dot = t.Kind == sqltext.KindPunct && line[t.Start] == '.'
		}
	}
	return ""
}
