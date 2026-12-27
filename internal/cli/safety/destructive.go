package safety

import (
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// Destruction is one statement that removes or changes a whole object.
type Destruction struct {
	// Line is the 1-based script line of the verb.
	Line int
	// Verb is UPDATE, DELETE, TRUNCATE TABLE, DROP TABLE or DROP DATABASE.
	Verb string
	// Object is what it acts on as written, an alias resolved to its table;
	// the permanent tables of a DROP TABLE list. "" when no name could be read.
	Object string
}

// Destructive is every statement of script that the query window asks about
// before running it, in script order: an UPDATE or DELETE that nothing limits
// to some of its target's rows, TRUNCATE TABLE, DROP TABLE and DROP DATABASE.
//
// It is a warning about a slip, not a check: it reads no class and refuses
// nothing, and Classify does not use it. A WHERE of any kind counts as a limit,
// WHERE 1 = 1 included; TOP does not, since it picks no particular rows.
// Temporary tables and table variables are exempt, and a module's body runs
// later, if at all. Dynamic SQL, called procedures and MERGE are not read.
func Destructive(script string) []Destruction {
	var out []Destruction
	for _, b := range sqltext.SplitBatches(script) {
		eachStatement(b.Text, b.StartLine, func(toks []token, _, module bool) {
			if module {
				return
			}
			// Every word, not the leader only: a statement behind IF or ELSE can be
			// merged into the one before it.
			for i := range toks {
				if d, ok := destructionAt(toks, i); ok {
					out = append(out, d)
				}
			}
		})
	}
	return out
}

// destructionAt reads the destructive statement whose verb is toks[i]. toks is
// the whole statement, for its WITH clause.
func destructionAt(toks []token, i int) (Destruction, bool) {
	d := Destruction{Line: toks[i].line, Verb: toks[i].word}
	at := func(j int) token {
		if j < len(toks) {
			return toks[j]
		}
		return token{}
	}
	switch {
	case toks[i].is("UPDATE") && !at(i+1).is("STATISTICS"), toks[i].is("DELETE"):
		w, ok := readWrite(toks, i)
		if !ok || w.Local() || limited(toks, i) {
			return d, false
		}
		d.Object = w.Target
		if src, ok := targetSource(toks, i); ok && src.body == nil {
			// aliasOf gives up on an alias differing in case; a warning need not.
			if localName(src.name) {
				return d, false
			}
			d.Object = src.name.raw
		}
		return d, true
	case toks[i].is("TRUNCATE") && at(i+1).is("TABLE"):
		n, _, _ := readName(toks, i+2)
		d.Verb, d.Object = "TRUNCATE TABLE", n.raw
		return d, !localName(n)
	case toks[i].is("DROP") && (at(i+1).is("TABLE") || at(i+1).is("DATABASE")):
		d.Verb += " " + toks[i+1].word
		j := i + 2
		if d.Verb == "DROP DATABASE" {
			switch a, b := at(j), at(j+1); {
			case a.is("SCOPED") && b.is("CREDENTIAL"), a.is("AUDIT") && b.is("SPECIFICATION"),
				a.is("ENCRYPTION") && b.is("KEY"):
				return d, false
			}
		}
		if at(j).is("IF") && at(j+1).is("EXISTS") {
			j += 2
		}
		var names []string
		for {
			n, next, ok := readName(toks, j)
			if ok && !localName(n) {
				names = append(names, n.raw)
			}
			if !ok || !at(next).punct(",") {
				break
			}
			j = next + 1
		}
		d.Object = strings.Join(names, ", ")
		return d, len(names) > 0
	}
	return d, false
}

// localName reports whether n is a temporary table or a table variable.
func localName(n dottedName) bool { return Write{Parts: n.parts}.Local() }

// limited reports whether something limits the UPDATE or DELETE at toks[i] to
// some of its target's rows: a WHERE of its own, a join condition its target's
// rows must meet, or, for a target that is a common table expression or derived
// table, a WHERE or an inner join directly inside it.
func limited(toks []token, i int) bool {
	d := toks[i].depth
	for _, t := range toks[i:] {
		if t.depth == d && t.is("WHERE") {
			return true
		}
	}
	src, ok := targetSource(toks, i)
	if ok && src.joined {
		return true
	}
	body := src.body
	name := src.name
	if !ok {
		name, _, _ = readName(toks[i:], dmlTargetIndex(toks[i:]))
	}
	if body == nil && len(name.parts) == 1 {
		if as := cteAs(toks, name.parts[0]); as >= 0 && as+1 < len(toks) {
			body = parenBody(toks, as+1)
		}
	}
	for k, t := range body {
		if t.depth == body[0].depth && (t.is("WHERE") || t.is("JOIN") && joinType(body, k) == "INNER") {
			return true
		}
	}
	return false
}

// parenBody is the tokens inside the parenthesis toks[open] opens; nil when it
// opens none or holds nothing.
func parenBody(toks []token, open int) []token {
	if !toks[open].punct("(") {
		return nil
	}
	end := open + 1
	for end < len(toks) && !(toks[end].punct(")") && toks[end].depth == toks[open].depth+1) {
		end++
	}
	if end == open+1 {
		return nil
	}
	return toks[open+1 : end]
}

// fromSource is one table of a FROM clause.
type fromSource struct {
	name  dottedName // as written; empty for a derived table
	alias string
	body  []token // a derived table's query, nil for a name
	// joined: a join condition decides which of its rows the FROM clause keeps.
	joined bool
}

// targetSource is the entry in the FROM clause of the UPDATE or DELETE at
// toks[i] that is its target, found by alias and then by the name's last part.
// Names compare ignoring case. ok is false when there is no FROM clause, or it
// does not name the target (the server then joins every row of it) or holds it
// inside a parenthesised join, which is not read.
func targetSource(toks []token, i int) (src fromSource, ok bool) {
	sub := toks[i:]
	n, next, ok := readName(sub, dmlTargetIndex(sub))
	if !ok {
		return src, false
	}
	target := n.parts[len(n.parts)-1]
	sources := fromSources(sub, next)
	if len(n.parts) == 1 {
		for _, s := range sources {
			if strings.EqualFold(s.alias, target) {
				return s, true
			}
		}
	}
	for _, s := range sources {
		if k := len(s.name.parts); k > 0 && strings.EqualFold(s.name.parts[k-1], target) {
			return s, true
		}
	}
	return src, false
}

// fromSources reads the FROM clause of the statement toks starts with, looking
// from toks[from] on.
//
// A join limits the side it does not preserve: INNER both, LEFT its right
// side, RIGHT everything before it. CROSS JOIN, APPLY, FULL and a comma limit
// neither, and a join after a comma does not reach the tables before it.
func fromSources(toks []token, from int) []fromSource {
	d := toks[0].depth
	j := from
	// IS [NOT] DISTINCT FROM in a SET list is no clause.
	for ; j < len(toks); j++ {
		if toks[j].depth == d && toks[j].is("FROM") && !toks[j-1].is("DISTINCT") {
			break
		}
	}
	var out []fromSource
	group := 0 // where the comma-separated item being read starts in out
	join := ""
	for j++; j < len(toks); {
		var s fromSource
		if toks[j].punct("(") {
			s.body = parenBody(toks, j)
			j += len(s.body) + 2
		} else {
			var ok bool
			if s.name, j, ok = readName(toks, j); !ok {
				return out
			}
		}
		// The word after it, whatever it is: a clause's keyword is no target.
		a := j
		if a < len(toks) && toks[a].is("AS") {
			a++
		}
		if a < len(toks) && isIdent(toks[a]) {
			s.alias = aliasText(toks[a])
		}
		s.joined = join == "INNER" || join == "LEFT"
		if join == "INNER" || join == "RIGHT" {
			for k := group; k < len(out); k++ {
				out[k].joined = true
			}
		}
		out = append(out, s)
		for ; j < len(toks); j++ {
			t := toks[j]
			if t.depth != d {
				continue
			}
			if t.punct(",") {
				group, join = len(out), ""
				break
			}
			if t.is("JOIN") {
				join = joinType(toks, j)
				break
			}
			if t.is("APPLY") {
				join = "APPLY"
				break
			}
		}
		j++
	}
	return out
}

// joinType is INNER, LEFT, RIGHT, FULL or CROSS for the JOIN at toks[j], read
// back past OUTER and a join hint.
func joinType(toks []token, j int) string {
	for j--; j >= 0; j-- {
		switch t := toks[j]; {
		case t.is("LEFT"), t.is("RIGHT"), t.is("FULL"), t.is("CROSS"):
			return t.word
		case t.is("OUTER"), t.is("LOOP"), t.is("HASH"), t.is("MERGE"), t.is("REMOTE"):
		default:
			return "INNER"
		}
	}
	return "INNER"
}
