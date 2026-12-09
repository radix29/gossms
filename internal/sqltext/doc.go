// Package sqltext holds the T-SQL text rules more than one package must agree
// on, as plain functions over runes and strings. It imports nothing but the
// standard library and gokit (itself standard-library only) — no tcell, no
// tuikit package — so the editor (controls), IntelliSense
// (internal/tui/sqlparse), the script executor (internal/query), Format
// Document (internal/format) and result export can all share it without any
// of them importing the others.
//
//   - lexer.go        — Next, the one T-SQL lexer: comments (nested), literals,
//     quoted identifiers, words with their #/@ sigils, numbers
//   - go_separator.go — the "GO" batch-separator line rule and its repeat count
//   - split.go        — SplitBatches, the executor's script → GO-batch splitter
//   - statement.go    — StatementAt, the editor's Ctrl+Enter statement bounds,
//     StatementCutter, its leader rule over a caller's tokens (Format
//     Document), and the statement-verb sets IntelliSense splits a batch with
//   - kind.go         — ExportKind, a SQL Server type's gokit export.Kind, for
//     the results grid's Export and the command line's json/jsonl/csv/tsv
package sqltext
