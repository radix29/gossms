// Package sqledit is what makes a tuikit editor.Editor a T-SQL editor: the
// syntax highlighter, the line-state cache behind it, Ctrl+Enter's
// select-the-statement-at-the-cursor, the smart-indent rule, the pairing of
// parentheses and BEGIN/CASE/END at the caret, the word rules completion uses
// and which tabs are data. Each is plugged into the Editor through its generic hooks
// (SetHighlighter, editor.LineStateAt, SelectRange, SetIndentRule,
// SetPairFinder, SetWordStart, SetWordRune, SetCompletionTrigger,
// SetTabExpansion), so tuikit knows no T-SQL.
//
// All of it lexes with internal/sqltext, gossms's one T-SQL lexer
// (docs/decisions.md § T-SQL lexing). Completion itself — what to offer — is
// sqlparse plus the app's provider; this package only says where a name starts.
package sqledit
