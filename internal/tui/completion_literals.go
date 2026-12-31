package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// ---------------------------------------------------------------------------
// The string literals completion answers in: an option's value, NAME = '|'.
// A Lakehouse LOCATION (completion_lakehouse.go) and the external data source
// a BULK read names (dataSourceOption).
// ---------------------------------------------------------------------------

type literalKind int

const (
	literalNone literalKind = iota
	literalLakehouse
	literalDataSource
)

// stringLiteralAt classifies the string literal the cursor at upTo is in,
// with its start past the quote and the runes after the cursor up to its
// closing quote.
func stringLiteralAt(buf []rune, tokens []sqlparse.Token, upTo int) (kind literalKind, from, after int) {
	name, from, after, ok := optionLiteralAt(buf, tokens, upTo)
	switch {
	case !ok:
	case lakehouseLocation(tokens, name):
		return literalLakehouse, from, after
	case dataSourceOption(buf, tokens, name):
		return literalDataSource, from, after
	}
	return literalNone, 0, 0
}

// optionLiteralAt reports, for the cursor at upTo inside a string literal, the
// index in tokens of the option it is the value of (NAME = N?'…'), the
// literal's start past its quote, and the runes after the cursor up to its
// closing quote. tokens is the statement before the cursor, which omits '='
// and literals. A literal not closed on its row is answered only with the
// cursor at the row's end.
func optionLiteralAt(buf []rune, tokens []sqlparse.Token, upTo int) (name, from, after int, ok bool) {
	n := len(tokens)
	if n > 1 && keywordIs(tokens[n-1], "N") {
		n-- // N'…' lexes its N as a word
	}
	if n == 0 || tokens[n-1].Quoted || tokens[n-1].Kind != sqlparse.TokenIdent && tokens[n-1].Kind != sqlparse.TokenKeyword {
		return 0, 0, 0, false
	}
	i := tokens[n-1].Start + utf8.RuneCountInString(tokens[n-1].Text)
	skip := func() {
		for i < upTo && (buf[i] == ' ' || buf[i] == '\t') {
			i++
		}
	}
	skip()
	if i == upTo || buf[i] != '=' {
		return 0, 0, 0, false
	}
	i++
	skip()
	if i < upTo && (buf[i] == 'N' || buf[i] == 'n') {
		i++
	}
	if i == upTo || buf[i] != '\'' || strings.ContainsAny(string(buf[i+1:upTo]), "'\n") {
		return 0, 0, 0, false
	}
	k := upTo
	for k < len(buf) && buf[k] != '\'' && buf[k] != '\n' {
		k++
	}
	if k+1 < len(buf) && buf[k] == '\'' && buf[k+1] == '\'' {
		return 0, 0, 0, false // a doubled quote, not the closing one
	}
	if k == len(buf) || buf[k] == '\n' {
		k = upTo // not closed on the row: only at its end
		if upTo < len(buf) && buf[upTo] != '\n' {
			return 0, 0, 0, false
		}
	}
	return n - 1, i + 1, k - upTo, true
}

// enclosingParen is the index of the '(' left open at tokens[:end], or -1.
func enclosingParen(tokens []sqlparse.Token, end int) int {
	depth := 0
	for j := end - 1; j >= 0; j-- {
		switch tokens[j].Kind {
		case sqlparse.TokenParenClose:
			depth++
		case sqlparse.TokenParenOpen:
			if depth == 0 {
				return j
			}
			depth--
		}
	}
	return -1
}

// dataSourceOption reports whether tokens[name] is a DATA_SOURCE option of an
// OPENROWSET(BULK …) or a BULK INSERT's WITH list, whose value is the name of
// an external data source.
func dataSourceOption(buf []rune, tokens []sqlparse.Token, name int) bool {
	switch strings.ToUpper(tokens[name].Text) {
	case "DATA_SOURCE", "FORMATFILE_DATA_SOURCE", "ERRORFILE_DATA_SOURCE":
	default:
		return false
	}
	j := enclosingParen(tokens, name)
	if j < 1 {
		return false
	}
	if keywordIs(tokens[j-1], "OPENROWSET") {
		return !tokens[j-1].Quoted && (j < 2 || tokens[j-2].Kind != sqlparse.TokenDot) &&
			j+1 < name && keywordIs(tokens[j+1], "BULK")
	}
	from := j - 2
	if from >= 0 && keywordIs(tokens[from], "N") {
		from-- // FROM N'file' lexes its N as a word
	}
	if from < 0 || !keywordIs(tokens[j-1], "WITH") || !keywordIs(tokens[from], "FROM") {
		return false
	}
	// BULK INSERT name FROM 'file' WITH (: the statement is narrowed at INSERT,
	// so its BULK is read from the text.
	k := from - 1
	for k >= 0 && (tokens[k].Kind == sqlparse.TokenIdent || tokens[k].Kind == sqlparse.TokenDot) {
		k--
	}
	if k < 0 || !keywordIs(tokens[k], "INSERT") {
		return false
	}
	i := tokens[k].Start
	for i > 0 && strings.ContainsRune(" \t\r\n", buf[i-1]) {
		i--
	}
	return i >= 4 && strings.EqualFold(string(buf[i-4:i]), "BULK") && (i == 4 || !sqltext.IsWordContinue(buf[i-5]))
}

// dataSourceCandidates are the database's external data sources whose names
// start with what is typed in the literal.
func (p *QueryPanel) dataSourceCandidates(pos *completionPosition) []editor.CompletionItem {
	inv := p.app.ensureCompletionInventory(p.conn, p.database, p.openedAt)
	if inv.loading {
		return []editor.CompletionItem{loadingCompletionItem}
	}
	var items []editor.CompletionItem
	prefix := strings.ToLower(pos.prefix)
	for _, name := range inv.dataSources {
		if strings.HasPrefix(strings.ToLower(name), prefix) {
			items = append(items, editor.CompletionItem{Text: strings.ReplaceAll(name, "'", "''"), Label: name})
		}
	}
	return items
}
