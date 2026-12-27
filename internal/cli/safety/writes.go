package safety

import (
	"slices"
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// Write is one table write of a statement — an INSERT, UPDATE, DELETE or
// MERGE, nested behind IF, ELSE, WHILE or BEGIN too — as --max-rows-affected
// reads it. The server's row count covers the target's own rows only: what a
// trigger on it does under SET NOCOUNT ON, and what a foreign key's ON DELETE
// or ON UPDATE action does to another table, is never counted. So the run
// checks each target on the server for both before the script is sent
// (docs/cli.md § Transactions), and refuses a target it cannot name.
type Write struct {
	// Verb is INSERT, UPDATE, DELETE or MERGE.
	Verb string
	// Target is the written name as the statement has it ("dbo.t", "#t",
	// "@t"), an alias resolved to the table it stands for; "" when no name
	// could be read.
	Target string
	// Parts is Target's parts, each unquoted, as written (case kept): one to
	// four. Nil when Unresolvable is set.
	Parts []string
	// Line is the verb's script line.
	Line int
	// Unresolvable says why the classifier cannot name the table the write
	// lands in — a CTE, a derived table, a linked server, no name at all;
	// "" when Parts names it.
	Unresolvable string
}

// Local reports whether w writes a table variable or a temporary table, which
// SQL Server lets carry neither a trigger nor an enforced foreign key, so the
// server's count is the whole change.
func (w Write) Local() bool {
	if len(w.Parts) == 0 {
		return false
	}
	last := w.Parts[len(w.Parts)-1]
	return strings.HasPrefix(last, "@") || strings.HasPrefix(last, "#")
}

// Describe is w as a refusal names it: "UPDATE dbo.t (line 3): why".
func (w Write) Describe(why string) Statement {
	return Statement{Leader: w.Verb, Object: w.Target, Line: w.Line, Reason: why}
}

// Writes is every table write in sc, in script order.
func (sc *Script) Writes() []Write {
	var out []Write
	for _, st := range sc.Statements {
		out = append(out, st.Writes...)
	}
	return out
}

// writeVerbs are the verbs a Write is read from.
var writeVerbs = map[string]bool{"INSERT": true, "UPDATE": true, "DELETE": true, "MERGE": true}

// notATarget are the words that, after a write verb, show it is not a
// statement's: a permission (GRANT UPDATE ON t, GRANT INSERT, UPDATE),
// an audit or security-policy action (ADD (INSERT ON t), AFTER UPDATE ON t)
// or a column list (GRANT UPDATE (c) ON t).
var notATarget = map[string]bool{",": true, "ON": true, ")": true, "(": true, "TO": true}

// readWrite reads the write whose verb is toks[i], ok false when the verb is
// not a statement's own: a MERGE action (THEN UPDATE SET …), a foreign key's
// ON DELETE/ON UPDATE, a trigger or policy event (AFTER/BEFORE/FOR …), or a
// verb followed by a permission's or column list's punctuation. toks is the
// whole statement, for its WITH clause and its aliases.
func readWrite(toks []token, i int) (Write, bool) {
	w := Write{Verb: toks[i].word, Line: toks[i].line}
	if i > 0 {
		if p := toks[i-1]; p.is("THEN") || p.is("ON") || p.is("AFTER") || p.is("BEFORE") || p.is("FOR") {
			return w, false
		}
	}
	if i+1 >= len(toks) {
		return w, false
	}
	if n := toks[i+1]; n.kind == sqltext.KindPunct && notATarget[n.word] || n.is("ON") || n.is("TO") {
		return w, false
	}
	sub := toks[i:]
	at := dmlTargetIndex(sub)
	n, _, ok := readName(sub, at)
	parts := n.parts
	w.Target = n.raw
	switch {
	case at < len(sub) && (sub[at].is("OPENQUERY") || sub[at].is("OPENROWSET") || sub[at].is("OPENDATASOURCE")):
		w.Target, w.Unresolvable = sub[at].word, "a rowset function's target, which the check cannot read"
		return w, true
	case !ok:
		w.Unresolvable = "no table name the check can read"
		return w, true
	case len(parts) == 4:
		w.Unresolvable = "a linked server's table, which the check cannot read"
		return w, true
	case len(parts) > 4:
		w.Unresolvable = "no table name the check can read"
		return w, true
	}
	w.Parts = parts
	if len(parts) == 1 && !w.Local() {
		if cteNamed(toks, parts[0]) {
			w.Parts, w.Unresolvable = nil, "a common table expression, whose base tables the check cannot see"
			return w, true
		}
		// An UPDATE or DELETE may name an alias its FROM clause defines.
		if w.Verb != "UPDATE" && w.Verb != "DELETE" {
			return w, true
		}
		switch base, res := aliasOf(toks, i+at+1, toks[i].depth, parts[0]); res {
		case aliasDerived:
			w.Parts, w.Unresolvable = nil, "a derived table, whose base tables the check cannot see"
		case aliasCaseOnly:
			w.Parts, w.Unresolvable = nil, "an alias that matches only ignoring case, which the check cannot resolve without the database collation"
		case aliasFound:
			w.Target, w.Parts = base.raw, base.parts
			if len(w.Parts) >= 4 {
				w.Parts, w.Unresolvable = nil, "a linked server's table, which the check cannot read"
			}
		}
	}
	return w, true
}

// dmlTargetIndex is the index in toks, which starts at an INSERT, UPDATE,
// DELETE or MERGE, of the name it writes: past TOP (n) [PERCENT] and INTO or
// FROM — dmlTarget's walk.
func dmlTargetIndex(toks []token) int {
	i := 1
	if i < len(toks) && toks[i].is("TOP") {
		i++
		if i < len(toks) && toks[i].punct("(") {
			for i++; i < len(toks) && toks[i].depth > toks[0].depth; i++ {
			}
		} else if i < len(toks) && toks[i].kind == sqltext.KindNumber {
			i++ // the legacy TOP n
		}
		if i < len(toks) && toks[i].is("PERCENT") {
			i++
		}
	}
	if i < len(toks) && (toks[i].is("INTO") || toks[i].is("FROM")) {
		i++
	}
	return i
}

// cteNamed reports whether toks, a statement, opens with WITH and defines a
// common table expression called name: WITH name [(cols)] AS (…), compared
// without case, as the server compares identifiers under a case-insensitive
// collation. Unlike aliasOf it may fold: a false match only refuses more.
func cteNamed(toks []token, name string) bool { return cteAs(toks, name) >= 0 }

// cteAs is cteNamed's search: the index of the matching definition's AS, or -1.
func cteAs(toks []token, name string) int {
	if len(toks) == 0 || !toks[0].is("WITH") {
		return -1
	}
	d := toks[0].depth
	for j := 1; j < len(toks); j++ {
		t := toks[j]
		if t.depth != d || t.kind != sqltext.KindWord && t.kind != sqltext.KindQuotedIdent {
			continue
		}
		if t.kind == sqltext.KindWord && writeVerbs[t.word] || t.is("SELECT") {
			return -1 // the main statement: the CTE list is over
		}
		if !(toks[j-1].is("WITH") || toks[j-1].punct(",")) {
			continue
		}
		k := j + 1
		if k < len(toks) && toks[k].punct("(") {
			for k++; k < len(toks) && toks[k].depth > d; k++ {
			}
		}
		if k < len(toks) && toks[k].is("AS") && strings.EqualFold(t.word, name) {
			return k
		}
	}
	return -1
}

// aliasResult is what aliasOf found for an alias.
type aliasResult int

const (
	aliasNone     aliasResult = iota // no FROM clause defines it: the name is a table's
	aliasFound                       // one table name, returned
	aliasDerived                     // a derived table or rowset result, or two different names
	aliasCaseOnly                    // an alias spelled differently only in case
)

// aliasOf looks in toks, from index from on, for alias defined in the FROM
// clause of the statement at depth d — FROM or JOIN, or a comma after FROM,
// then a table name, then [AS] alias — and returns the name it stands for.
// aliasDerived is when alias names a derived table or a rowset function's
// result (FROM (SELECT …) alias, CROSS APPLY f(x) alias), whose base tables
// are unknowable, or stands for two different names; aliasFound when one table
// name was found.
//
// Names compare exactly: this package has no collation. An alias that matches
// only ignoring case (DELETE t FROM dbo.Other T) is aliasCaseOnly — under a
// _CS_ database collation t is not that alias but the table dbo.t, under a _CI_
// one it is, and only the caller's refusal is safe either way. Two table names
// differing only in case count as two (aliasDerived): refusing more is safe.
func aliasOf(toks []token, from, d int, alias string) (dottedName, aliasResult) {
	var name dottedName
	inFrom, found, caseOnly := false, false, false
	for j := from; j < len(toks); j++ {
		t := toks[j]
		if t.depth != d {
			continue
		}
		switch {
		case t.is("FROM"):
			inFrom = true
			continue
		case t.is("WHERE") || t.is("OPTION") || t.is("OUTPUT") || t.is("SET"):
			inFrom = false
			continue
		}
		if !inFrom || !isIdent(t) || !strings.EqualFold(aliasText(t), alias) || j+1 < len(toks) && toks[j+1].punct(".") {
			continue
		}
		k := j - 1
		if toks[k].is("AS") {
			k--
		}
		if toks[k].punct(")") {
			return dottedName{}, aliasDerived
		}
		if !isIdent(toks[k]) {
			continue
		}
		start := k
		for start > 0 && toks[start-1].punct(".") {
			if start--; start > 0 && isIdent(toks[start-1]) {
				start--
			}
		}
		if start == 0 {
			continue
		}
		if p := toks[start-1]; !(p.is("FROM") || p.is("JOIN") || p.punct(",")) {
			continue
		}
		n, _, ok := readName(toks, start)
		if !ok {
			continue
		}
		if aliasText(t) != alias {
			caseOnly = true
			continue
		}
		if found && n.raw != name.raw {
			return dottedName{}, aliasDerived
		}
		name, found = n, true
	}
	switch {
	case caseOnly:
		return dottedName{}, aliasCaseOnly
	case found:
		return name, aliasFound
	}
	return dottedName{}, aliasNone
}

func isIdent(t token) bool { return t.kind == sqltext.KindWord || t.kind == sqltext.KindQuotedIdent }

// aliasText is an identifier token's name: a word as written, a quoted one
// unquoted.
func aliasText(t token) string {
	if t.kind == sqltext.KindQuotedIdent {
		return t.word
	}
	return t.raw
}

// UseDatabases is every database a USE statement in script names, in order,
// each spelling once — the caller compares them under the server collation,
// since on a case-sensitive server Sales and sales are two: the databases the script's writes may
// land in besides the run's own. USE behind IF or ELSE counts too — the check
// cannot know which branch runs, so it looks in every one. USE HINT and USE
// PLAN are query hints, not statements.
func UseDatabases(script string) []string {
	var out []string
	for _, b := range sqltext.SplitBatches(script) {
		toks, _ := lexBatch(b.Text, b.StartLine)
		for i, tk := range toks {
			if !tk.is("USE") || i+1 >= len(toks) {
				continue
			}
			n := toks[i+1]
			if n.is("HINT") || n.is("PLAN") || n.kind != sqltext.KindWord && n.kind != sqltext.KindQuotedIdent {
				continue
			}
			name := aliasText(n)
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}
