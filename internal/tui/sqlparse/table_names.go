package sqlparse

import (
	"slices"
	"strings"
	"unicode"

	"github.com/radix29/gossms/internal/sqltext"
)

// TableName is a name a script uses as an existing table or view.
type TableName struct {
	Database, Schema, Name string // Database and Schema may be empty

	Start, End int // the whole dotted name, as rune offsets

	// Use is the database the last USE above the name switched to, "" when the
	// script has none.
	Use string
}

// TableNames returns the names in the script buf that must be tables or views
// (or synonyms, queues) already there for it to run: the sources of its
// queries and the targets of its INSERT, UPDATE, DELETE and MERGE statements.
//
// It is for telling the user a name is unknown, so it leaves out whatever may
// name something else: a CTE, an alias, a cursor, a variable or temp table, a
// function call, a linked server's table, a template placeholder, and any
// object the script itself creates. An unqualified or schema-qualified name
// above a script's first USE is left out too: which database it means depends
// on when the script is run. A script that calls sp_rename yields nothing.
func TableNames(buf []rune) []TableName {
	s := tableNameScan{buf: buf, known: map[string]bool{"INSERTED": true, "DELETED": true}, local: map[string]bool{}}
	for _, seg := range scriptStatements(buf) {
		s.statement(seg)
	}
	if s.renames {
		return nil
	}
	return slices.DeleteFunc(s.names, func(n TableName) bool {
		name := strings.ToUpper(n.Name)
		return s.known[name] || n.Schema == "" && n.Database == "" && s.local[name] ||
			s.uses && n.Use == "" && n.Database == ""
	})
}

// scriptStatements splits buf into its statements' tokens, by StatementAt's
// rules plus one: a query after AS (a module's body) or FOR (a cursor's) is a
// statement of its own.
func scriptStatements(buf []rune) [][]Token {
	var cuts []int
	cutter := sqltext.NewStatementCutter(func(pos int) { cuts = append(cuts, pos) })
	var goLines [][2]int
	var tokens []Token
	lexSQL(buf, 0, len(buf), false, &tokens, allLines(buf), nil, func(start, goNext int) bool {
		if goNext >= 0 {
			goLines = append(goLines, [2]int{start, goNext})
		}
		return false
	})
	inGo := func(off int) bool {
		for len(goLines) > 0 && off >= goLines[0][1] {
			goLines = goLines[1:]
		}
		return len(goLines) > 0 && off >= goLines[0][0]
	}
	goAt := goLines
	var st sqltext.State
	for i := 0; i < len(buf); {
		normal := st.Mode == sqltext.ModeNormal
		var t sqltext.Token
		t, st = sqltext.Next(buf, i, len(buf), st)
		if t.Kind == sqltext.KindEnd {
			break
		}
		i = t.End
		switch {
		case !normal:
		case inGo(t.Start):
			cutter.Reset()
			cuts = append(cuts, t.Start)
		default:
			cutter.Feed(buf, t, t.Start)
			if t.Kind == sqltext.KindPunct && buf[t.Start] == ';' {
				cuts = append(cuts, t.Start)
			}
		}
	}
	slices.Sort(cuts)

	goLines = goAt
	tokens = slices.DeleteFunc(tokens, func(t Token) bool { return inGo(t.Start) })
	var out [][]Token
	from, depth := 0, 0
	split := func(at int) {
		if at > from {
			out = append(out, tokens[from:at])
		}
		from = at
	}
	for i, t := range tokens {
		cut := false
		for len(cuts) > 0 && cuts[0] <= t.Start {
			cuts, cut = cuts[1:], true
		}
		if cut {
			split(i)
			depth = 0
		}
		switch t.Kind {
		case TokenParenOpen:
			depth++
		case TokenParenClose:
			depth--
		case TokenKeyword:
			if depth == 0 && i > from && opensBody(tokens[i-1], t) {
				split(i)
			}
		}
	}
	split(len(tokens))
	return out
}

// opensBody reports whether t, after prev, begins the query of a module's AS
// or a cursor's FOR.
func opensBody(prev, t Token) bool {
	switch {
	case isKeyword(prev, "AS"):
		return t.Text == "WITH" || sqltext.IsDMLLeader(t.Text)
	case isWord(prev, "FOR"):
		return t.Text == "WITH" || t.Text == "SELECT"
	}
	return false
}

type tableNameScan struct {
	buf   []rune
	names []TableName

	known   map[string]bool // upper-cased names the script creates, whatever qualifies them
	local   map[string]bool // upper-cased CTE names and aliases, which only a bare name can mean
	use     string
	uses    bool
	renames bool
}

// createdKinds are the objects a CREATE makes that a FROM can name.
var createdKinds = []string{"TABLE", "VIEW", "SYNONYM", "QUEUE"}

func (s *tableNameScan) statement(toks []Token) {
	s.renames = s.renames || slices.ContainsFunc(toks, func(t Token) bool {
		return t.Kind == TokenIdent && strings.EqualFold(t.Text, "sp_rename")
	})
	first := toks[0]
	switch {
	case isWord(first, "USE"):
		if len(toks) > 1 && toks[1].Kind == TokenIdent {
			s.use, s.uses = toks[1].Text, true
		}
		return
	case isKeyword(first, "CREATE"), isKeyword(first, "ALTER"):
		s.created(toks)
	}
	dml := first.Kind == TokenKeyword && (first.Text == "WITH" || first.Text == "FROM" || sqltext.IsDMLLeader(first.Text))
	if isKeyword(first, "UPDATE") && len(toks) > 1 && isWord(toks[1], "STATISTICS") {
		return
	}
	q := (&queryParser{toks: toks}).parseChain()
	if q == nil {
		return
	}
	if !dml {
		// IF EXISTS (SELECT ...), SET @x = (SELECT ...): only the queries in
		// parentheses are known to be ones. RESTORE ... FROM names no table.
		s.subqueries(toks, q)
		return
	}
	s.query(toks, q)
	s.insertTarget(toks)
}

// created notes the object a CREATE makes, and the one ALTER SCHEMA moves.
func (s *tableNameScan) created(toks []Token) {
	for i := 1; i < len(toks) && i < 6; i++ {
		t := toks[i]
		switch {
		case isWord(t, "SCHEMA") && isKeyword(toks[0], "ALTER"):
			if last := toks[len(toks)-1]; last.Kind == TokenIdent {
				s.known[strings.ToUpper(last.Text)] = true
			}
			return
		case i+1 < len(toks) && toks[i+1].Kind == TokenIdent && !t.Quoted && slices.Contains(createdKinds, strings.ToUpper(t.Text)):
			parts, _ := multipartName(toks, i+1)
			s.known[strings.ToUpper(parts[len(parts)-1])] = true
			return
		}
	}
}

// query collects q's own references and those of every query inside it.
func (s *tableNameScan) query(toks []Token, q *Query) {
	if q == nil {
		return
	}
	for _, c := range q.CTEs {
		s.local[strings.ToUpper(c.Name)] = true
		s.query(toks, c.Body)
	}
	for _, r := range q.From {
		if r.Alias != "" {
			s.local[strings.ToUpper(r.Alias)] = true
		}
		switch {
		case r.Derived != nil:
			s.query(toks, r.Derived)
		case r.Into:
			s.into(toks, r)
		case !r.Call && r.Rowset == nil:
			s.add(r)
		}
	}
	s.subqueries(toks, q)
}

func (s *tableNameScan) subqueries(toks []Token, q *Query) {
	for _, sub := range q.Subqueries {
		// TRIM('x' FROM y) reads as a query beginning with FROM: strings are no
		// tokens.
		if runeBefore(s.buf, sub.Start) != '\'' {
			s.query(toks, sub)
		}
	}
}

// into sorts out an INTO's target: INSERT's and MERGE's must exist, SELECT's
// is created, and any other (OUTPUT's) counts as created, to be safe.
func (s *tableNameScan) into(toks []Token, r FromRef) {
	i, _ := slices.BinarySearchFunc(toks, r.Start, func(t Token, off int) int { return t.Start - off })
	if i >= 2 && (isKeyword(toks[i-2], "INSERT") || isKeyword(toks[i-2], "MERGE")) {
		s.add(r)
		return
	}
	s.known[strings.ToUpper(r.Name)] = true
}

// insertTarget adds the target of an INSERT written without INTO, which the
// parser has no reference for.
func (s *tableNameScan) insertTarget(toks []Token) {
	depth := 0
	for i, t := range toks {
		switch {
		case t.Kind == TokenParenOpen:
			depth++
		case t.Kind == TokenParenClose:
			depth--
		case depth == 0 && isKeyword(t, "INSERT") && i+1 < len(toks) && toks[i+1].Kind == TokenIdent:
			parts, next := multipartName(toks, i+1)
			r := refFromParts(parts)
			r.Start, r.Last = toks[i+1].Start, toks[next-1].Start
			s.add(r)
		}
	}
}

// add records r unless its text shows it may not be a table's name.
func (s *tableNameScan) add(r FromRef) {
	if r.Server != "" || r.Name == "" || HasSigil(r.Name) || strings.Contains(r.Database+r.Schema+r.Name, "$(") {
		return
	}
	first := s.buf[r.Start]
	if first >= '0' && first <= '9' {
		return // a number
	}
	if first != '[' && first != '"' && r.Start == r.Last {
		// A clause word the parser took for a name: DELETE OUTPUT ..., FOR
		// UPDATE OF ....
		if w := strings.ToUpper(r.Name); notAliases[w] || clauseAliases[w] || w == "OF" {
			return
		}
	}
	last, _ := sqltext.Next(s.buf, r.Last, len(s.buf), sqltext.State{})
	// "dbo." is a name being typed; "<table, sysname, t>", "{table}", "$(table)"
	// and "%s" are for a template to fill in.
	if c := runeAfter(s.buf, last.End); c == '.' || c == '$' || c == '{' || c == '<' || c == '%' {
		return
	}
	if c := runeBefore(s.buf, r.Start); strings.ContainsRune("<{$%:", c) || c == ',' && inTemplateParameter(s.buf, r.Start) {
		return
	}
	if r.Start >= 2 && string(s.buf[r.Start-2:r.Start]) == "$(" {
		return
	}
	s.names = append(s.names, TableName{Database: r.Database, Schema: r.Schema, Name: r.Name,
		Start: r.Start, End: last.End, Use: s.use})
}

// inTemplateParameter reports whether off, after a comma, sits in a
// "<name, type, value>" opened on its line.
func inTemplateParameter(buf []rune, off int) bool {
	for off--; off >= 0; off-- {
		switch c := buf[off]; {
		case c == '<':
			return true
		case c != ',' && c != ' ' && !sqltext.IsWordContinue(c):
			return false
		}
	}
	return false
}

// runeAfter and runeBefore are the nearest non-space rune at or after off, and
// before it; 0 for none.
func runeAfter(buf []rune, off int) rune {
	for ; off < len(buf); off++ {
		if !unicode.IsSpace(buf[off]) {
			return buf[off]
		}
	}
	return 0
}

func runeBefore(buf []rune, off int) rune {
	for off--; off >= 0; off-- {
		if !unicode.IsSpace(buf[off]) {
			return buf[off]
		}
	}
	return 0
}
