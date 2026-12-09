// Package format is Edit > Format Document's engine: per-language
// pretty-printers for a query panel's text (SQL, XML, JSON).
//
// It owns the Language a panel's text is written in, the per-language Style
// registry and the SQL formatter (sql*.go). JSON and XML are gokit's
// formatters (github.com/radix29/gokit/format), whose Options, SyntaxError
// and ErrGuard this package re-exports, so every language reports and
// indents the same way.
//
// Pure text in, text out: the standard library, gokit and internal/sqltext
// only, no TUI or database imports, so it can be driven without the app.
package format
