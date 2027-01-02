package tui

import (
	"regexp"
	"slices"
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
)

// completion_star_modifiers.go completes Fabric DW's star modifiers: a
// projection's * (or t.*) takes EXCLUDE(column, …), REPLACE(expression AS
// column, …), RENAME(column AS name, …), LIKE 'pattern' and NOT LIKE
// 'pattern', chained in any order and repeated. AS is required in both REPLACE
// and RENAME, and REPLACE's target must be a source column (Msg 16232).
// Checked on Fabric daily, 2026-12-30.

// starModifierChoices follow a star or one of its finished modifiers.
var starModifierChoices = []string{"EXCLUDE(", "REPLACE(", "RENAME(", "LIKE", "NOT LIKE"}

// starModifierTail reads a projection's last item: star when it is a star
// whose modifiers so far are whole, pending the word it still waits for —
// "NOT" (its LIKE) or "LIKE" (its pattern, a literal the tokens omit, so the
// caller checks the text).
func starModifierTail(projection []sqlparse.Token) (star bool, pending string) {
	item := projection[lastItemStart(projection):]
	j := 0
	for j+1 < len(item) && item[j].Kind == sqlparse.TokenIdent && item[j+1].Kind == sqlparse.TokenDot {
		j += 2
	}
	if j >= len(item) || item[j].Kind != sqlparse.TokenStar {
		return false, ""
	}
	for j++; j < len(item); {
		switch {
		case j+1 < len(item) && starModifierCallWord(item[j]) && item[j+1].Kind == sqlparse.TokenParenClose:
			j += 2
		case keywordIs(item[j], "LIKE"):
			j++
			if j < len(item) && nPrefix(item[j]) {
				j++ // N'pattern'
			}
		case keywordIs(item[j], "NOT") && j+1 < len(item) && keywordIs(item[j+1], "LIKE"):
			j += 2
		case keywordIs(item[j], "NOT") && j+1 == len(item):
			return true, "NOT"
		default:
			return false, ""
		}
	}
	if keywordIs(item[len(item)-1], "LIKE") {
		return true, "LIKE"
	}
	return true, ""
}

// nPrefix is the N of an N'…' literal, which the tokens keep as a name.
func nPrefix(tok sqlparse.Token) bool {
	return tok.Kind == sqlparse.TokenIdent && !tok.Quoted && strings.EqualFold(tok.Text, "N")
}

func starModifierCallWord(tok sqlparse.Token) bool {
	return keywordIs(tok, "EXCLUDE") || keywordIs(tok, "REPLACE") || keywordIs(tok, "RENAME")
}

// lastItemStart is where the list item after the last comma starts.
func lastItemStart(tokens []sqlparse.Token) int {
	i := len(tokens)
	for i > 0 && tokens[i-1].Kind != sqlparse.TokenComma {
		i--
	}
	return i
}

// starModifierCall is the star modifier (EXCLUDE, REPLACE, RENAME) whose
// parentheses hold the cursor, or "", and the star item it follows.
func starModifierCall(buf []rune, stack []completionFrame) (string, []sqlparse.Token) {
	parent := stack[len(stack)-2].tokens
	if len(parent) < 2 || !starModifierCallWord(parent[len(parent)-1]) {
		return "", nil
	}
	outer := completionContext{frame: stack[len(stack)-2], selectStart: -1}
	outer.clauseScan(buf)
	if outer.clause != "SELECT" || outer.selectStart < 0 || outer.selectStart > len(parent)-1 {
		return "", nil
	}
	projection := keywordProjection(parent[outer.selectStart : len(parent)-1])
	star, pending := starModifierTail(projection)
	if n := len(projection); n > 0 {
		like := projection[n-1]
		if n > 1 && nPrefix(like) {
			like = projection[n-2]
		}
		if _, ok := likePattern(buf, like); ok {
			pending = "" // LIKE's pattern is a literal the tokens omit
		}
	}
	if !star || pending != "" {
		return "", nil
	}
	return strings.ToUpper(parent[len(parent)-1].Text), projection[lastItemStart(projection):]
}

// starModifierArgument classifies the cursor inside modifier mod's
// parentheses, one comma-separated item at a time: EXCLUDE takes a column,
// bare or after its alias; REPLACE an expression, AS, then the source column
// it replaces; RENAME a column, AS, then a new name, which nothing completes.
// The columns are the star's own (t.* takes only t's: Msg 16232) less those an
// EXCLUDE or RENAME already names and its LIKE patterns leave out; REPLACE's
// expression may read any.
func starModifierArgument(buf []rune, mod string, star []sqlparse.Token, f completionFrame, from int, c *completionContext) {
	c.parenthesized = true
	k := lastItemStart(f.tokens)
	item := f.tokens[k:]
	as := slices.IndexFunc(item, func(t sqlparse.Token) bool { return keywordIs(t, "AS") })
	// Columns an EXCLUDE or RENAME took are gone for every later modifier.
	c.excluded = append(starNamed(buf, star, "EXCLUDE", excludedNames), starNamed(buf, star, "RENAME", renamedNames)...)
	c.starLikes = starLikePatterns(buf, star)
	c.renamed = starNamed(buf, star, "RENAME", newNames)
	column := func() {
		c.starColumn = true
		if i := slices.IndexFunc(star, func(t sqlparse.Token) bool { return t.Kind == sqlparse.TokenStar }); i >= 2 {
			c.starRef = star[i-2].Text
		}
		switch mod {
		case "EXCLUDE":
			c.excluded = append(c.excluded, excludedNames(f.tokens[:k])...)
		case "RENAME":
			// a column renamed once
			c.excluded = append(c.excluded, renamedNames(f.tokens[:k])...)
		}
	}
	switch {
	case len(item) == 0 && mod != "REPLACE":
		column()
	case mod == "EXCLUDE" && len(item) == 2 && item[0].Kind == sqlparse.TokenIdent && item[1].Kind == sqlparse.TokenDot:
		// a column qualified by its table or alias, which tells apart a JOIN's
		// same-named columns (bare: Msg 209); a two-part qualifier is Msg 16232.
		column()
	case mod == "EXCLUDE":
		c.only = true // after a column: a comma or the close
	case as < 0:
		// REPLACE's expression, or RENAME's column; either, once whole, takes AS.
		start := f.start
		if k > 0 {
			start = f.tokens[k-1].Start + 1
		}
		if complete, _ := keywordExpressionComplete(buf, start, from, "VALUE"); complete {
			c.choices, c.only = []string{"AS"}, true
			if mod == "REPLACE" && collateFollows(buf, start, from) {
				c.choices = append(c.choices, "COLLATE")
			}
		} else {
			c.scalar = true
			if mod == "REPLACE" {
				// The expression reads the source: excluded, renamed, filtered out
				// columns all (checked on Fabric).
				c.excluded, c.starLikes = nil, nil
			}
			if mod == "RENAME" {
				c.excluded = append(c.excluded, renamedNames(f.tokens[:k])...)
			}
		}
	case as == len(item)-1 && mod == "REPLACE":
		// the source column it replaces, never qualified (Msg 102)
		column()
		c.starBare = true
	default:
		c.only = true // RENAME's new name, or past the target
	}
}

// applyStarMods applies a star's modifiers to its columns in written order, as
// the server does (Fabric daily, 2027-01-02): EXCLUDE and LIKE drop, RENAME
// renames and keeps the type, REPLACE keeps the name but not the type, so the
// column goes untyped.
func applyStarMods(rc resolveCtx, cols []gosmo.CatalogColumn, mods []sqlparse.StarModifier) []gosmo.CatalogColumn {
	if len(mods) == 0 {
		return cols
	}
	cols = slices.Clone(cols)
	collation := rc.inv.collation
	named := func(name string) func(gosmo.CatalogColumn) bool {
		return func(c gosmo.CatalogColumn) bool { return gosmo.SameName(collation, c.Name, name) }
	}
	for _, m := range mods {
		if m.Kind == "LIKE" || m.Kind == "NOT LIKE" {
			if m.Like.Start >= len(rc.buf) {
				continue
			}
			pattern, ok := likePattern(rc.buf, m.Like)
			re := likeRegexp(pattern, collation)
			if ok && re != nil {
				cols = slices.DeleteFunc(cols, func(c gosmo.CatalogColumn) bool { return re.MatchString(c.Name) == (m.Kind == "NOT LIKE") })
			}
			continue
		}
		for _, arg := range starModArgs(m.Args) {
			before, after := lastName(arg[0]), lastName(arg[1])
			switch m.Kind {
			case "EXCLUDE":
				cols = slices.DeleteFunc(cols, named(before))
			case "RENAME":
				if i := slices.IndexFunc(cols, named(before)); i >= 0 && after != "" {
					cols[i].Name = after
				}
			case "REPLACE":
				if i := slices.IndexFunc(cols, named(after)); i >= 0 {
					cols[i] = gosmo.CatalogColumn{Name: cols[i].Name}
				}
			}
		}
	}
	return cols
}

// starModArgs splits a modifier's arguments at their top-level commas, each
// into the tokens before and after its last top-level AS (none after without).
func starModArgs(args []sqlparse.Token) [][2][]sqlparse.Token {
	var items [][2][]sqlparse.Token
	depth, start, as := 0, 0, -1
	for i := 0; i <= len(args); i++ {
		if i == len(args) || depth == 0 && args[i].Kind == sqlparse.TokenComma {
			if item := args[start:i]; len(item) > 0 {
				if as < start {
					items = append(items, [2][]sqlparse.Token{item, nil})
				} else {
					items = append(items, [2][]sqlparse.Token{args[start:as], args[as+1 : i]})
				}
			}
			start = i + 1
			continue
		}
		switch t := args[i]; {
		case t.Kind == sqlparse.TokenParenOpen:
			depth++
		case t.Kind == sqlparse.TokenParenClose:
			depth--
		case depth == 0 && keywordIs(t, "AS"):
			as = i
		}
	}
	return items
}

// lastName is the name tokens end with ("b" of "v.b"), or "".
func lastName(tokens []sqlparse.Token) string {
	if n := len(tokens); n > 0 && tokens[n-1].Kind == sqlparse.TokenIdent {
		return tokens[n-1].Text
	}
	return ""
}

// starNamed is the columns the star item's finished mod lists name (read by
// names), whose parentheses its tokens hold collapsed.
func starNamed(buf []rune, star []sqlparse.Token, mod string, names func([]sqlparse.Token) []string) []string {
	var named []string
	for j := 0; j+1 < len(star); j++ {
		if keywordIs(star[j], mod) && star[j+1].Kind == sqlparse.TokenParenClose {
			tokens, _, _, _ := sqlparse.TokenizeRange(buf, star[j].Start, star[j+1].Start, false)
			named = append(named, names(tokens)...)
		}
	}
	return named
}

// renamedNames is the column each comma-separated item renames: the name
// before its AS.
func renamedNames(tokens []sqlparse.Token) []string {
	var names []string
	for i, t := range tokens {
		if t.Kind == sqlparse.TokenIdent && i+1 < len(tokens) && keywordIs(tokens[i+1], "AS") {
			names = append(names, t.Text)
		}
	}
	return names
}

// newNames is the name each comma-separated item renames its column to: the
// name after its AS.
func newNames(tokens []sqlparse.Token) []string {
	var names []string
	for i, t := range tokens {
		if i > 0 && t.Kind == sqlparse.TokenIdent && keywordIs(tokens[i-1], "AS") {
			names = append(names, t.Text)
		}
	}
	return names
}

// excludedNames is the column each comma-separated item ends with.
func excludedNames(tokens []sqlparse.Token) []string {
	var names []string
	for i, t := range tokens {
		if t.Kind == sqlparse.TokenIdent && (i+1 == len(tokens) || tokens[i+1].Kind == sqlparse.TokenComma) {
			names = append(names, t.Text)
		}
	}
	return names
}

// starLike is a star's LIKE 'pattern' (NOT LIKE when not).
type starLike struct {
	pattern string
	not     bool
}

// starLikePatterns reads the star item's LIKE and NOT LIKE patterns: the
// string literal after each LIKE, which the tokens omit.
func starLikePatterns(buf []rune, star []sqlparse.Token) []starLike {
	var likes []starLike
	for j, tok := range star {
		if pattern, ok := likePattern(buf, tok); ok {
			likes = append(likes, starLike{pattern: pattern, not: j > 0 && keywordIs(star[j-1], "NOT")})
		}
	}
	return likes
}

// likePattern is the string literal after like, when like is LIKE and has one.
func likePattern(buf []rune, like sqlparse.Token) (string, bool) {
	if !keywordIs(like, "LIKE") {
		return "", false
	}
	for at := like.Start + len("LIKE"); ; {
		lit, _ := sqltext.Next(buf, at, len(buf), sqltext.State{})
		if lit.Kind == sqltext.KindNewline || lit.Kind == sqltext.KindComment ||
			lit.Kind == sqltext.KindWord && strings.EqualFold(string(buf[lit.Start:lit.End]), "N") {
			at = lit.End
			continue
		}
		if lit.Kind != sqltext.KindString {
			return "", false
		}
		text := strings.TrimLeft(string(buf[lit.Start:lit.End]), "Nn")
		return strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(text, "'"), "'"), "''", "'"), true
	}
}

// likeRegexp is pattern's T-SQL LIKE (%, _, [set], [^set]; no ESCAPE) as a
// regexp, folding case unless the collation is case-sensitive or binary.
func likeRegexp(pattern, collation string) *regexp.Regexp {
	var b strings.Builder
	if c := strings.ToUpper(collation); !strings.Contains(c, "_CS") && !strings.Contains(c, "_BIN") {
		b.WriteString("(?i)")
	}
	b.WriteString("(?s)^")
	set := strings.NewReplacer(`\`, `\\`, `[`, `\[`, `^`, `\^`)
	rs := []rune(pattern)
	for i := 0; i < len(rs); i++ {
		switch rs[i] {
		case '%':
			b.WriteString(".*")
		case '_':
			b.WriteString(".")
		case '[':
			if j := slices.Index(rs[i+1:], ']'); j > 0 {
				class := string(rs[i+1 : i+1+j])
				b.WriteString("[")
				if strings.HasPrefix(class, "^") {
					b.WriteString("^")
					class = class[1:]
				}
				b.WriteString(set.Replace(class) + "]")
				i += j + 1
				continue
			}
			b.WriteString(`\[`)
		default:
			b.WriteString(regexp.QuoteMeta(string(rs[i])))
		}
	}
	re, err := regexp.Compile(b.String() + "$")
	if err != nil {
		return nil
	}
	return re
}
