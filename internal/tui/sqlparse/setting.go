package sqlparse

import (
	"slices"
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// setting.go reads the statements that set an option: SET, and ALTER DATABASE
// ... SET. Which options there are, and their values, is the caller's to know.

// Setting is a position in such a statement.
type Setting struct {
	// Database reports an ALTER DATABASE's option, not the session's.
	Database bool
	// Items are the comma-separated parts after SET, the last ending at the
	// cursor. Each is its words upper-cased, one per token: a number is
	// SettingNumber, a parenthesised group SettingGroup, a quoted name keeps its
	// quotes.
	Items [][]string
	// Open reports a position inside parentheses.
	Open bool
}

// Words of a Setting's item that stand for any number and any group.
const (
	SettingNumber = "#"
	SettingGroup  = "()"
)

// SettingAt reads buf[start:at], a statement up to the name being typed, whose
// qualifier it leaves out. ok is false for another statement, an assignment to
// a variable included.
func SettingAt(buf []rune, start, at int) (s Setting, ok bool) {
	words, open := settingWords(buf, start, at)
	set := -1
	for i, w := range words {
		if w == "SET" && (i == 0 || words[i-1] != ".") {
			set = i
		}
	}
	alter := len(words) > 3 && words[0] == "ALTER" && words[1] == "DATABASE" && words[3] == "SET"
	switch {
	case set < 0:
		return s, false
	case alter && set == 3:
		s.Database = true
	case set == 0, alter: // ALTER DATABASE has one SET: this is the next statement's
	case words[set-1] != "AS": // CREATE PROCEDURE p AS SET
		return s, false
	}
	rest := words[set+1:]
	if len(rest) > 0 && strings.HasPrefix(rest[0], "@") {
		return Setting{}, false
	}
	// The name being typed may follow "a.b.".
	for n := len(rest); n > 0 && rest[n-1] == "."; n = len(rest) {
		rest = rest[:max(0, n-2)]
	}
	s.Open = open
	for {
		comma := slices.Index(rest, ",")
		if comma < 0 {
			s.Items = append(s.Items, rest)
			return s, true
		}
		s.Items = append(s.Items, rest[:comma])
		rest = rest[comma+1:]
	}
}

// settingWords is the tokens of buf[start:at] as Setting.Items has them. open
// is true when at is inside a group, whose contents are left out as any
// other's are.
func settingWords(buf []rune, start, at int) (words []string, open bool) {
	depth := 0
	for pos := start; pos < at; {
		tok, _ := sqltext.Next(buf, pos, at, sqltext.State{})
		if tok.Kind == sqltext.KindEnd {
			break
		}
		pos = tok.End
		text := string(buf[tok.Start:tok.End])
		switch {
		case tok.Kind == sqltext.KindNewline || tok.Kind == sqltext.KindComment:
		case text == "(":
			if depth++; depth == 1 {
				words = append(words, SettingGroup)
			}
		case text == ")":
			depth = max(0, depth-1)
		case depth > 0:
		case tok.Kind == sqltext.KindNumber:
			words = append(words, SettingNumber)
		default:
			words = append(words, strings.ToUpper(text))
		}
	}
	return words, depth > 0
}
