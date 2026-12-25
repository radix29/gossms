package sqledit

import (
	"strings"
	"unicode"

	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/tuikit/controls/editor"
)

// LineComment is T-SQL's line-comment prefix, which Ctrl+/ inserts and strips
// (editor.Editor.SetLineComment).
const LineComment = "--"

// Configure gives e T-SQL's word rules for completion: where a name starts
// (sqltext.WordStart, so Price$ and t#1 are one name) and which keystrokes may
// open the popup (CompletionTrigger), its line-comment prefix (LineComment) and
// which tabs are data (TabData), has a double-click and Ctrl+F3 take @id, #tmp
// and Price$ whole (sqltext.IsWordContinue), and has it mark invisible characters, which SQL
// Server reports as a syntax error near nothing. The highlighter and the indent rule are
// separate, as not every SQL editor wants both: pass Highlighter to
// NewEditor/SetHighlighter and IndentRule(e) to SetIndentRule.
func Configure(e *editor.Editor) {
	e.SetWordStart(sqltext.WordStart)
	e.SetCompletionTrigger(CompletionTrigger)
	e.SetLineComment(LineComment)
	e.SetTabExpansion(TabData)
	e.SetWordRune(sqltext.IsWordContinue)
	e.SetMarkInvisibles(true)
}

// TabData is T-SQL's editor.DataSpans: the string literals and quoted
// identifiers on line row, where a tab is part of a value or a name and must
// reach the server and the saved file as typed. Anywhere else, comments
// included, a tab is layout, which the editor turns into spaces.
func TabData(doc *editor.Document, row int) []editor.LineSpan {
	var spans []editor.LineSpan
	line, st := doc.Line(row), LineState(doc, row)
	for i := 0; ; {
		var t sqltext.Token
		t, st = sqltext.Next(line, i, len(line), st)
		switch t.Kind {
		case sqltext.KindEnd:
			return spans
		case sqltext.KindString, sqltext.KindQuotedIdent:
			spans = append(spans, editor.LineSpan{Start: t.Start, Len: t.End - t.Start})
		}
		i = t.End
	}
}

// CompletionTrigger reports whether the text left of col begins a name being
// typed, so a typed character may open the completion popup. The fragment
// touching col must start with a letter or '_', or follow a sigil a name can open
// with: '[' for a quoted identifier, '#' or '@' for a name the provider may
// bind. Each sigil also opens the popup on its own, as a name has no other
// first keystroke. A space, '.', a digit starting a numeric literal or an
// empty line never does.
//
// What a sigil means is the provider's business; this only decides that a name
// may be starting.
func CompletionTrigger(line []rune, col int) bool {
	if col <= 0 || col > len(line) {
		return false
	}
	start := sqltext.WordStart(line, col)
	if start == col {
		return isNameSigil(line[col-1])
	}
	return !unicode.IsDigit(line[start]) || (start > 0 && isNameSigil(line[start-1]))
}

// isNameSigil reports whether r can introduce a name the provider might know: a
// bracket-quoted identifier, or T-SQL's '#'/'@'.
func isNameSigil(r rune) bool { return r == '[' || r == '#' || r == '@' }

// indentKeywords are the clause keywords that, as the last token on a line,
// open a block the next line belongs inside. Only these three, deliberately not
// BEGIN/END or JOIN: anything needing matching to a closer needs a parser, and a
// half-done one indents wrongly more often than not.
var indentKeywords = map[string]bool{"select": true, "from": true, "where": true}

// IndentRule returns T-SQL's smart indent for e, to pass to e.SetIndentRule: one
// extra level when the text left of the cursor ends with an open parenthesis or
// with one of indentKeywords as its last token. "Last token" keeps indentation
// from drifting right across a query: `SELECT` alone indents the column list
// that follows, `SELECT a, b` does not, so the next clause starts at the same
// column as the one above.
//
// Text ending in a comment, literal or quoted identifier adds nothing: it is not
// code, so "-- copied from" opens no block. The rule needs e because the cursor's
// line may begin inside one left open above, which left alone cannot show.
func IndentRule(e *editor.Editor) func(left string) int {
	return func(left string) int {
		row, _ := e.CursorPos()
		if !endsInCode([]rune(left), LineState(e.Document(), row)) {
			return 0
		}
		return indentLevels(left)
	}
}

// endsInCode reports whether the last token of line, which begins in st, is
// something other than a comment, string literal or quoted identifier.
func endsInCode(line []rune, st sqltext.State) bool {
	last := sqltext.KindEnd
	for i := 0; ; {
		var t sqltext.Token
		t, st = sqltext.Next(line, i, len(line), st)
		switch t.Kind {
		case sqltext.KindEnd:
			return last != sqltext.KindComment && last != sqltext.KindString && last != sqltext.KindQuotedIdent
		default:
			last = t.Kind
		}
		i = t.End
	}
}

// indentLevels is IndentRule for a left known to end in code.
func indentLevels(left string) int {
	if strings.HasSuffix(left, "(") {
		return 1
	}
	// The token is whatever follows the last separator; a leading "(" counts as one
	// so "VALUES (SELECT" reads as "SELECT".
	if i := strings.LastIndexAny(left, " \t("); indentKeywords[strings.ToLower(left[i+1:])] {
		return 1
	}
	return 0
}

// SelectStatementAtCursor selects the T-SQL statement containing e's cursor, by
// sqltext.StatementAt's rules — the selection is what the next F5 runs.
//
// No-ops (returns false, selection untouched) if the statement at the cursor is
// empty or all-whitespace — e.g. the cursor sits on a blank line between two GO
// separators.
func SelectStatementAtCursor(e *editor.Editor) bool {
	row, col := e.CursorPos()
	return selectStatement(e, sqltext.StatementAt, row, col)
}

// SelectStatementAt selects the statement on row picked by a mouse click at
// (row, col), by sqltext.ClickedStatementAt's rules: the query editor's gutter
// double-click and triple-click. It returns false, selection untouched, on a blank row.
func SelectStatementAt(e *editor.Editor, row, col int) bool {
	return selectStatement(e, sqltext.ClickedStatementAt, row, col)
}

func selectStatement(e *editor.Editor, at func([][]rune, int, int) (int, int, int, int, bool), row, col int) bool {
	sr, sc, er, ec, ok := at(e.Document().Lines(), row, col)
	if !ok {
		return false
	}
	e.SelectRange(sr, sc, er, ec)
	return true
}
