package sqlparse

import (
	"slices"
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// setting.go reads the statements that set an option: SET, ALTER DATABASE ...
// SET and ALTER DATABASE SCOPED CONFIGURATION ... SET. Which options there are, and their values, is the caller's to know.

// Setting is a position in such a statement.
type Setting struct {
	// Database reports an ALTER DATABASE's option, not the session's; Scoped an
	// ALTER DATABASE SCOPED CONFIGURATION's, and Secondary its FOR SECONDARY.
	Database, Scoped, Secondary bool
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
	scoped := scopedSet(words)
	switch {
	case scoped > 0 && set == scoped:
		s.Scoped, s.Secondary = true, words[set-1] == "SECONDARY"
	case set < 0:
		return s, false
	case alter && set == 3:
		s.Database = true
	case set == 0, alter, scoped > 0: // ALTER DATABASE has one SET: this is the next statement's
	case words[set-1] != "AS": // CREATE PROCEDURE p AS SET
		return s, false
	}
	rest := words[set+1:]
	if len(rest) > 0 && strings.HasPrefix(rest[0], "@") {
		return Setting{}, false
	}
	s.Open = open
	s.Items = splitItems(withoutQualifierWords(rest))
	return s, true
}

// scopedSet is where the SET of ALTER DATABASE SCOPED CONFIGURATION [FOR
// SECONDARY] SET is in words, or 0.
func scopedSet(words []string) int {
	lead := []string{"ALTER", "DATABASE", "SCOPED", "CONFIGURATION"}
	if len(words) <= len(lead) || !slices.Equal(words[:len(lead)], lead) {
		return 0
	}
	at := len(lead)
	if len(words) > at+2 && words[at] == "FOR" && words[at+1] == "SECONDARY" {
		at += 2
	}
	if words[at] != "SET" {
		return 0
	}
	return at
}

// withoutQualifierWords is words without the "a.b." the name being typed may
// follow.
func withoutQualifierWords(words []string) []string {
	for n := len(words); n > 0 && words[n-1] == "."; n = len(words) {
		words = words[:max(0, n-2)]
	}
	return words
}

// splitItems cuts words at the commas: at least one item, the last may be empty.
func splitItems(words []string) (items [][]string) {
	for {
		comma := slices.Index(words, ",")
		if comma < 0 {
			return append(items, words)
		}
		items = append(items, words[:comma])
		words = words[comma+1:]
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
		word, ok := settingWord(buf, tok)
		switch {
		case !ok:
		case word == "(":
			if depth++; depth == 1 {
				words = append(words, SettingGroup)
			}
		case word == ")":
			depth = max(0, depth-1)
		case depth == 0:
			words = append(words, word)
		}
	}
	return words, depth > 0
}

// settingWord is tok as Setting.Items has it; ok is false for one that is no
// word, a comment or a line's end.
func settingWord(buf []rune, tok sqltext.Token) (word string, ok bool) {
	switch tok.Kind {
	case sqltext.KindNewline, sqltext.KindComment:
		return "", false
	case sqltext.KindNumber:
		return SettingNumber, true
	}
	return strings.ToUpper(string(buf[tok.Start:tok.End])), true
}
