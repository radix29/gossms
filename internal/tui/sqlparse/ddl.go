package sqlparse

import (
	"slices"
	"strings"
)

// ddl.go reads what a CREATE, ALTER or DROP takes at the cursor: an object of
// some kind, a column or a constraint of its table, an expression. ENABLE and
// DISABLE TRIGGER and UPDATE STATISTICS, which name objects too, are read here
// as well. Those statements have no query for ScopeAt to find.

// DDLKind is a set of kinds of object.
type DDLKind uint32

const (
	DDLTable DDLKind = 1 << iota
	DDLView
	DDLRoutine // procedures and functions
	DDLType
	DDLSchema
	DDLDatabase
	DDLIndex
	DDLTrigger
	DDLSequence
	DDLSynonym
	DDLStatistic
	DDLUser
	DDLRole
	DDLApplicationRole
	DDLLogin
	DDLServerRole
	DDLFileGroup       // of rows
	DDLOtherFileGroup  // of FILESTREAM or memory-optimized data
	DDLPartitionScheme // takes a filegroup's place
)

// DDLUse is what a statement does with the object named, which decides the ones
// the server refuses there: a fixed role is altered but not dropped.
type DDLUse uint8

const (
	DDLAltered DDLUse = iota
	DDLDropped
	DDLMember // of a role
	DDLOwner  // after AUTHORIZATION, or ALTER AUTHORIZATION ... TO
	DDLMapped // the login of a user
	DDLNamed  // as a value alone: a default schema
)

// DDLPlace is what a position of such a statement takes.
type DDLPlace uint8

const (
	DDLNothing    DDLPlace = iota // a new name, an option, a kind completion has no names of
	DDLObject                     // an object of Kinds
	DDLColumn                     // a column of Table
	DDLConstraint                 // a constraint of Table
	DDLExpression                 // an expression, over Table's columns when Columns
)

// DDL is a position of a CREATE, ALTER or DROP statement.
type DDL struct {
	Place DDLPlace
	Kinds DDLKind
	// Local reports that the object must be in this database.
	Local bool
	Use   DDLUse
	// Optional reports a name that may be left out, so that the statement may be
	// over; Assigned one that is an option's value, written after an '='.
	Optional, Assigned bool
	// Toggled is ENABLE or DISABLE TRIGGER, where a table's trigger needs an ON
	// too.
	Toggled bool
	// Database is the one whose filegroup is named, "" for the current one.
	Database string
	// Table is the dotted name of the table the position is about, "" for an
	// omitted part. Created is set when that is the table the statement
	// creates, whose columns CreatedColumns has. A DDLTrigger or
	// DDLStatistic position with a Table takes that table's alone.
	Table   []string
	Created bool
	// Listed holds the names already given in the cursor's list.
	Listed []string
	// Checks limits a DDLConstraint to those CHECK and NOCHECK take: check
	// constraints and foreign keys.
	Checks bool

	// Start is where a DDLExpression begins. Columns reports that it may read
	// Table's; Condition that it is a predicate, not a value; Filter that it is
	// a filtered index's, which calls no function.
	Start                      int
	Columns, Condition, Filter bool

	// Keywords are the words that may be typed here instead; for a
	// DDLExpression, once it is finished.
	Keywords []string
	// Open reports a position inside parentheses, where no statement starts.
	Open bool
	// ExternalHeader marks the unfinished EXTERNAL DATA SOURCE / FILE FORMAT header.
	ExternalHeader bool
}

const (
	ddlRelations   = DDLTable | DDLView
	ddlPrincipals  = DDLUser | DDLRole | DDLApplicationRole
	ddlServerOwner = DDLLogin | DDLServerRole
	ddlFileGroups  = DDLFileGroup | DDLOtherFileGroup
)

var (
	ddlIfExists  = []string{"IF EXISTS"}
	ddlOn        = []string{"ON"}
	ddlTriggerOn = []string{"DATABASE", "ALL SERVER"}
	ddlSortTail  = []string{"ASC", "DESC"}

	ddlAlterTable = []string{"ADD", "ALTER COLUMN", "DROP COLUMN", "DROP CONSTRAINT", "WITH CHECK", "WITH NOCHECK",
		"CHECK CONSTRAINT", "NOCHECK CONSTRAINT", "ENABLE TRIGGER", "DISABLE TRIGGER", "REBUILD", "SWITCH", "SET"}
	ddlTableConstraints = []string{"PRIMARY KEY", "UNIQUE", "FOREIGN KEY", "CHECK"}
	ddlActions          = []string{"NO ACTION", "CASCADE", "SET NULL", "SET DEFAULT"}

	// ddlElementWords start an element of a table definition that is no column.
	ddlElementWords = []string{"CONSTRAINT", "PRIMARY", "UNIQUE", "FOREIGN", "CHECK", "DEFAULT", "INDEX", "PERIOD"}

	// ddlDropIfExists are the kinds DROP takes an IF EXISTS for.
	ddlDropIfExists = []string{"AGGREGATE", "ASSEMBLY", "DATABASE", "DEFAULT", "INDEX", "ROLE", "RULE", "SCHEMA",
		"SEQUENCE", "SYNONYM", "TRIGGER", "TYPE", "USER"}

	// ddlIndexWords may stand between CREATE and INDEX.
	ddlIndexWords = []string{"UNIQUE", "CLUSTERED", "NONCLUSTERED", "COLUMNSTORE", "PRIMARY", "XML", "SPATIAL", "FULLTEXT", "JSON", "VECTOR"}
)

// dbccDatabase reports the open argument list of a DBCC command whose first
// argument is a database named whole, and whether the name typed is that
// first argument. tokens may hold earlier statements of the batch.
func dbccDatabase(tokens []Token) (open, first bool) {
	i := openParen(tokens)
	open = i >= 2 && isWord(tokens[i-2], "DBCC") &&
		isWord(tokens[i-1], "CHECKDB", "CHECKALLOC", "CHECKCATALOG", "SHRINKDATABASE", "UPDATEUSAGE", "CLONEDATABASE")
	return open, open && i == len(tokens)-1
}

// DDLAt reads tokens, a statement's up to the name being typed, whose
// qualifier may be the last of them. ok is false for another statement and for
// the parts of these that have their own completion: the name after CREATE,
// ALTER or DROP TABLE, VIEW, PROCEDURE and FUNCTION, a routine's or view's
// text, a trigger's body, a column's type.
func DDLAt(tokens []Token) (d DDL, ok bool) {
	tokens = withoutQualifier(tokens)
	if len(tokens) == 1 && isWord(tokens[0], "ENABLE", "DISABLE") {
		return DDL{Keywords: []string{"TRIGGER"}}, true
	}
	// Counted from the end: USE, PRINT, CHECKPOINT and DBCC don't split the
	// batch's tokens, so an earlier statement may precede these.
	n := len(tokens)
	dbcc, dbccFirst := dbccDatabase(tokens)
	if n >= 1 && isWord(tokens[n-1], "USE") && openParen(tokens) < 0 || // not AI_GENERATE_EMBEDDINGS's USE MODEL
		n >= 2 && isWord(tokens[n-2], "BACKUP", "RESTORE") && isWord(tokens[n-1], "DATABASE", "LOG") ||
		dbccFirst {
		return DDL{Place: DDLObject, Kinds: DDLDatabase}, true
	}
	if dbcc {
		return DDL{}, true // a later argument: options or numbers, no database
	}
	if n > 2 && (isWord(tokens[n-1], "DATABASE_SNAPSHOT") && isWord(tokens[n-2], "FROM") ||
		isWord(tokens[n-1], "DEFAULT_DATABASE") && (isWord(tokens[n-2], "WITH") || tokens[n-2].Kind == TokenComma) &&
			slices.ContainsFunc(tokens, func(t Token) bool { return isWord(t, "LOGIN") })) {
		return DDL{Place: DDLObject, Kinds: DDLDatabase, Assigned: true}, true // a RESTORE's, a login's: not a column
	}
	if len(tokens) < 2 {
		return d, false
	}
	r := &ddlReader{toks: tokens, i: 1}
	switch {
	case len(tokens) <= 3 && isWord(tokens[0], "CREATE", "ALTER", "DROP") && r.skip("EXTERNAL"):
		d.ExternalHeader = true
		alter := isWord(tokens[0], "ALTER")
		switch {
		case r.done():
			d.Keywords = []string{"DATA SOURCE"}
			if !alter {
				d.Keywords = append(d.Keywords, "FILE FORMAT")
			}
		case r.is("DATA"):
			d.Keywords = []string{"SOURCE"}
		case !alter && r.is("FILE"):
			d.Keywords = []string{"FORMAT"}
		}
		ok = true
	case isWord(tokens[0], "CREATE"):
		d, ok = r.create()
	case isWord(tokens[0], "ALTER"):
		d, ok = r.alter()
	case isWord(tokens[0], "DROP"):
		d, ok = r.drop()
	case isWord(tokens[0], "ENABLE", "DISABLE") && r.skip("TRIGGER"):
		d, ok = r.toggleTrigger(), true
	case isWord(tokens[0], "UPDATE") && r.skip("STATISTICS"):
		d, ok = r.updateStatistics(), true
	}
	d.Open = openParen(tokens) >= 0
	return d, ok
}

// withoutQualifier is tokens without the "a.b." the name being typed follows.
func withoutQualifier(tokens []Token) []Token {
	n := len(tokens)
	for n >= 2 && tokens[n-1].Kind == TokenDot {
		n--
		if tokens[n-1].Kind == TokenIdent {
			n--
		}
	}
	return tokens[:n]
}

// DDLOnTarget is the name after ON where tokens, those past an index's or a
// trigger's name, start with it: a table's, or DATABASE; server is ALL SERVER.
// on is false without the ON. A list of triggers has one, after its last name:
// list passes the names before it.
func DDLOnTarget(tokens []Token, list bool) (name []string, server, on bool) {
	r := &ddlReader{toks: tokens}
	for list && !r.done() && r.toks[r.i].Kind == TokenComma {
		r.i++
		r.name()
	}
	if !r.skip("ON") {
		return nil, false, false
	}
	return r.name(), r.is("ALL"), true
}

// lastItem is the part of tokens after its last comma outside parentheses.
func lastItem(tokens []Token) []Token {
	start, depth := 0, 0
	for i, t := range tokens {
		switch t.Kind {
		case TokenParenOpen:
			depth++
		case TokenParenClose:
			depth--
		case TokenComma:
			if depth == 0 {
				start = i + 1
			}
		}
	}
	return tokens[start:]
}

// ddlReader reads tokens from the front.
type ddlReader struct {
	toks []Token
	i    int
}

func (r *ddlReader) done() bool    { return r.i >= len(r.toks) }
func (r *ddlReader) rest() []Token { return r.toks[min(r.i, len(r.toks)):] }

func (r *ddlReader) is(words ...string) bool { return !r.done() && isWord(r.toks[r.i], words...) }

// skip passes one of words.
func (r *ddlReader) skip(words ...string) bool {
	if !r.is(words...) {
		return false
	}
	r.i++
	return true
}

func (r *ddlReader) skipAll(words ...string) {
	for r.skip(words...) {
	}
}

// name passes a dotted name, or returns nil.
func (r *ddlReader) name() []string {
	if r.done() || r.toks[r.i].Kind != TokenIdent {
		return nil
	}
	parts := []string{r.toks[r.i].Text}
	for r.i++; !r.done() && r.toks[r.i].Kind == TokenDot; {
		r.i++
		if !r.done() && r.toks[r.i].Kind == TokenIdent {
			parts = append(parts, r.toks[r.i].Text)
			r.i++
		} else {
			parts = append(parts, "")
		}
	}
	return parts
}

// group passes a parenthesised group. closed is false when the cursor is in
// it; inner is what it holds so far.
func (r *ddlReader) group() (inner []Token, closed bool) {
	depth := 0
	for i := r.i; i < len(r.toks); i++ {
		switch r.toks[i].Kind {
		case TokenParenOpen:
			depth++
		case TokenParenClose:
			if depth--; depth == 0 {
				inner = r.toks[r.i+1 : i]
				r.i = i + 1
				return inner, true
			}
		}
	}
	inner = r.toks[r.i+1:]
	r.i = len(r.toks)
	return inner, false
}

// ends reports whether the last tokens are words.
func (r *ddlReader) ends(words ...string) bool {
	at := len(r.toks) - len(words)
	if at < r.i {
		return false
	}
	for i, w := range words {
		if !isWord(r.toks[at+i], w) {
			return false
		}
	}
	return true
}

func (r *ddlReader) atGroup() bool { return !r.done() && r.toks[r.i].Kind == TokenParenOpen }

// ---------------------------------------------------------------------------
// CREATE
// ---------------------------------------------------------------------------

func (r *ddlReader) create() (d DDL, ok bool) {
	if r.skip("OR") {
		r.skip("ALTER")
	}
	if r.done() || r.is("VIEW", "PROC", "PROCEDURE", "FUNCTION") {
		return d, false
	}
	if r.skip("TABLE") {
		return r.createTable()
	}
	if r.skip("TRIGGER") {
		return r.trigger()
	}
	if r.skip("SYNONYM") {
		r.name()
		switch {
		case r.done():
			return d, true
		case r.skip("FOR") && r.done():
			d.Place, d.Kinds = DDLObject, ddlRelations|DDLRoutine
		}
		return d, true
	}
	if r.skip("TYPE") {
		r.name()
		if r.skip("AS") && r.skip("TABLE") && r.atGroup() {
			if items, closed := r.group(); !closed {
				return element(lastItem(items), DDL{Created: true}, false)
			}
			return d, true
		}
		return d, r.done() // its FROM type has its own completion
	}
	if r.skip("STATISTICS") {
		// Past its columns, WHERE and WITH; WITH's own options, unparenthesised,
		// are OptionListAt's. ON belongs to an index only.
		d := r.index(false)
		switch last := r.toks[len(r.toks)-1]; {
		case d.Filter:
			d.Keywords = slices.DeleteFunc(d.Keywords, func(w string) bool { return w == "ON" })
		case d.Place == DDLNothing && d.Keywords == nil && last.Kind == TokenParenClose && openParen(r.toks) < 0 &&
			!slices.ContainsFunc(r.toks, func(t Token) bool { return isWord(t, "WHERE", "WITH") }):
			d.Keywords = []string{"WHERE", "WITH"}
		}
		return d, true
	}
	if r.skip("USER") {
		return r.user(), true
	}
	if r.skip("PARTITION") {
		if at := openParen(r.toks); r.skip("SCHEME") && at > 0 && isWord(r.toks[at-1], "TO") {
			if last := r.toks[len(r.toks)-1]; last.Kind == TokenParenOpen || last.Kind == TokenComma {
				return DDL{Place: DDLObject, Kinds: ddlFileGroups}, true
			}
		}
		return d, true
	}
	if r.ends("AUTHORIZATION") {
		d = DDL{Place: DDLObject, Kinds: ddlPrincipals, Use: DDLOwner}
		switch {
		case r.is("SERVER"):
			d.Kinds = ddlServerOwner
		case r.is("ENDPOINT"):
			d.Kinds = DDLLogin
		}
		return d, true
	}
	from := r.i
	r.skipAll(ddlIndexWords...)
	switch {
	case r.done():
		return DDL{Keywords: []string{"INDEX"}}, true
	case r.skip("INDEX"):
		special := slices.ContainsFunc(r.toks[from:r.i], func(t Token) bool {
			return isWord(t, "COLUMNSTORE", "PRIMARY", "XML", "SPATIAL", "FULLTEXT", "JSON", "VECTOR")
		})
		return r.index(!special), true
	}
	return d, true
}

// user reads on from CREATE or ALTER USER.
func (r *ddlReader) user() DDL {
	r.name()
	switch {
	case r.ends("FOR", "LOGIN"), r.ends("FROM", "LOGIN"):
		return DDL{Place: DDLObject, Kinds: DDLLogin, Use: DDLMapped}
	case r.ends("DEFAULT_SCHEMA"):
		return DDL{Place: DDLObject, Kinds: DDLSchema, Use: DDLNamed, Assigned: true}
	case r.ends("LOGIN") && !r.ends("WITHOUT", "LOGIN"):
		return DDL{Place: DDLObject, Kinds: DDLLogin, Use: DDLMapped, Assigned: true}
	}
	return DDL{}
}

// ddlStorage is what the clause word, ON or one of its kin, takes.
func ddlStorage(word Token) DDL {
	d := DDL{Place: DDLObject, Kinds: DDLFileGroup}
	switch {
	case isWord(word, "ON"):
		d.Kinds |= DDLPartitionScheme
	case isWord(word, "FILESTREAM_ON"):
		d.Kinds = DDLOtherFileGroup | DDLPartitionScheme
	}
	return d
}

// createTable reads on from CREATE TABLE.
func (r *ddlReader) createTable() (d DDL, ok bool) {
	name := r.name()
	if name == nil || r.done() {
		return d, false
	}
	d.Table, d.Created = name, true
	if r.skip("AS") {
		// Fabric: AS CLONE OF source; AS SELECT is a query's.
		if r.skip("CLONE") && r.skip("OF") && r.done() {
			return DDL{Place: DDLObject, Kinds: DDLTable}, true
		}
		return DDL{}, true
	}
	if !r.atGroup() {
		return DDL{}, true
	}
	if items, closed := r.group(); !closed {
		return element(lastItem(items), d, false)
	}
	for !r.done() {
		if r.skip("ON", "TEXTIMAGE_ON", "FILESTREAM_ON", "CLUSTER") {
			// ON scheme (column), and Fabric's CLUSTER BY (columns).
			if clause := r.toks[r.i-1]; r.done() && !isWord(clause, "CLUSTER") {
				return ddlStorage(clause), true
			}
			if !r.skip("BY") {
				r.name()
			}
			if r.atGroup() {
				if group, closed := r.group(); !closed {
					return columnList(group, d, nil), true
				}
			}
			continue
		}
		if r.atGroup() {
			if _, closed := r.group(); !closed {
				return DDL{}, true
			}
			continue
		}
		r.i++
	}
	return DDL{}, true
}

// trigger reads on from CREATE or ALTER TRIGGER.
func (r *ddlReader) trigger() (d DDL, ok bool) {
	if slices.ContainsFunc(r.rest(), func(t Token) bool { return isWord(t, "AS") }) {
		return d, false
	}
	if r.name() == nil {
		return d, true
	}
	if r.done() {
		return DDL{Keywords: ddlOn}, true
	}
	if !r.skip("ON") {
		return d, true
	}
	if r.done() {
		return DDL{Place: DDLObject, Kinds: ddlRelations, Local: true, Keywords: ddlTriggerOn}, true
	}
	if r.name() != nil && r.done() {
		return DDL{Keywords: []string{"AFTER", "INSTEAD OF", "FOR", "WITH"}}, true
	}
	return d, true
}

// index reads on from CREATE ... INDEX or CREATE STATISTICS: name ON table
// (columns) INCLUDE (columns) WHERE filter ON scheme (column). A FULLTEXT one
// has no name; plain is an ordinary index, whose key columns take a direction.
func (r *ddlReader) index(plain bool) DDL {
	if name := r.name(); r.done() {
		if name == nil {
			return DDL{}
		}
		return DDL{Keywords: ddlOn}
	}
	if !r.skip("ON") {
		return DDL{}
	}
	if r.done() {
		return DDL{Place: DDLObject, Kinds: ddlRelations}
	}
	table := r.name()
	if table == nil {
		return DDL{}
	}
	return r.indexTail(DDL{Table: table}, plain)
}

// indexTail reads an index's columns and options, on the table d has.
func (r *ddlReader) indexTail(d DDL, plain bool) DDL {
	key := true
	for !r.done() {
		switch {
		case r.atGroup():
			group, closed := r.group()
			if !closed {
				if key && plain {
					return columnList(group, d, ddlSortTail)
				}
				return columnList(group, d, nil)
			}
			key = false
		case r.is("WHERE"):
			start := r.toks[r.i]
			r.i++
			// WITH and ON follow the filter; neither is in one.
			if slices.ContainsFunc(r.rest(), func(t Token) bool { return isWord(t, "WITH", "ON") }) {
				for !r.is("WITH", "ON") {
					r.i++
				}
				continue
			}
			d.Place, d.Start = DDLExpression, start.Start+len("WHERE")
			d.Columns, d.Condition, d.Filter = true, true, true
			if openParen(r.rest()) < 0 {
				d.Keywords = []string{"WITH", "ON"}
			}
			return d
		case r.skip("WITH"):
			if !r.atGroup() {
				continue
			}
			if _, closed := r.group(); !closed {
				return DDL{}
			}
		case r.skip("ON", "FILESTREAM_ON"):
			// A full-text index's is a catalog, not a filegroup.
			if r.done() && !isWord(r.toks[min(1, len(r.toks)-1)], "FULLTEXT") {
				return ddlStorage(r.toks[r.i-1])
			}
			r.name() // a filegroup, or a scheme and its column
		default:
			r.i++
		}
	}
	if plain && !key && r.toks[len(r.toks)-1].Kind == TokenParenClose {
		return DDL{Keywords: []string{"INCLUDE", "WHERE", "WITH", "ON"}}
	}
	return DDL{}
}

// columnList is a place in a parenthesised list of d.Table's columns; tail is
// what may follow one.
func columnList(group []Token, d DDL, tail []string) DDL {
	if openParen(group) >= 0 {
		return DDL{}
	}
	switch item := lastItem(group); {
	case len(item) == 1:
		return DDL{Keywords: tail}
	case len(item) > 1:
		return DDL{}
	}
	d.Place = DDLColumn
	for i, t := range group {
		if t.Kind == TokenIdent && (i == 0 || group[i-1].Kind == TokenComma) {
			d.Listed = append(d.Listed, t.Text)
		}
	}
	return d
}

// ---------------------------------------------------------------------------
// Table definitions
// ---------------------------------------------------------------------------

// element is a place in item, one column or constraint of the table d has, in
// a CREATE TABLE or after ALTER TABLE ... ADD. ok is false for a column's name
// and type.
func element(item []Token, d DDL, add bool) (_ DDL, ok bool) {
	r := &ddlReader{toks: item}
	if r.done() {
		if add {
			return DDL{Keywords: append([]string{"CONSTRAINT"}, ddlTableConstraints...)}, true
		}
		return DDL{}, false
	}
	if r.is(ddlElementWords...) {
		if r.skip("CONSTRAINT") {
			if r.name() == nil {
				return DDL{}, true
			}
			if r.done() {
				words := ddlTableConstraints
				if add {
					words = append(slices.Clone(words), "DEFAULT")
				}
				return DDL{Keywords: words}, true
			}
		}
		return r.constraint(d, true), true
	}
	if r.name() == nil {
		return DDL{}, false
	}
	if r.is("AS") { // a computed column
		d.Start = r.toks[r.i].Start + len("AS")
		r.i++
		d.Place, d.Columns = DDLExpression, true
		if openParen(r.rest()) < 0 {
			d.Keywords = []string{"PERSISTED"}
		}
		return d, true
	}
	// The last constraint of the column holds the cursor.
	at, depth := -1, 0
	for i := r.i; i < len(item); i++ {
		switch t := item[i]; {
		case t.Kind == TokenParenOpen:
			depth++
		case t.Kind == TokenParenClose:
			depth--
		case depth == 0 && isWord(t, "CONSTRAINT", "PRIMARY", "UNIQUE", "FOREIGN", "CHECK", "DEFAULT", "REFERENCES", "INDEX") &&
			// ON DELETE SET DEFAULT, and FOREIGN KEY ahead of its REFERENCES.
			!isWord(item[i-1], "SET") && !(isWord(t, "REFERENCES") && at >= 0 && isWord(item[at], "FOREIGN")):
			at = i
		}
	}
	if at < 0 {
		return DDL{}, false
	}
	r.i = at
	if r.skip("CONSTRAINT") {
		if r.name() != nil && r.done() {
			return DDL{Keywords: []string{"DEFAULT", "CHECK", "PRIMARY KEY", "UNIQUE", "REFERENCES", "NOT NULL", "NULL"}}, true
		}
		return DDL{}, true
	}
	return r.constraint(d, false), true
}

// constraint reads one constraint from its first word; table is one of the
// table's own, not of a column.
func (r *ddlReader) constraint(d DDL, table bool) DDL {
	word := r.toks[r.i]
	r.i++
	switch {
	case isWord(word, "INDEX"):
		r.name()
		special := r.is("CLUSTERED", "NONCLUSTERED") && r.i+1 < len(r.toks) && isWord(r.toks[r.i+1], "COLUMNSTORE")
		r.skipAll("UNIQUE", "CLUSTERED", "NONCLUSTERED", "HASH", "COLUMNSTORE")
		return r.indexTail(d, !special)
	case isWord(word, "PRIMARY", "UNIQUE"):
		if isWord(word, "PRIMARY") && !r.skip("KEY") {
			return DDL{Keywords: []string{"KEY"}}
		}
		if r.done() {
			return DDL{Keywords: []string{"CLUSTERED", "NONCLUSTERED"}}
		}
		r.skipAll("CLUSTERED", "NONCLUSTERED", "HASH")
		if r.atGroup() {
			if group, closed := r.group(); !closed {
				return columnList(group, d, ddlSortTail)
			}
		}
		if r.ends("ON") && openParen(r.rest()) < 0 {
			return ddlStorage(r.toks[len(r.toks)-1])
		}
	case isWord(word, "FOREIGN"):
		if !r.skip("KEY") {
			return DDL{Keywords: []string{"KEY"}}
		}
		if r.atGroup() {
			if group, closed := r.group(); !closed {
				return columnList(group, d, nil)
			}
		}
		if r.done() {
			return DDL{Keywords: []string{"REFERENCES"}}
		}
		if r.skip("REFERENCES") {
			return r.references(d)
		}
	case isWord(word, "REFERENCES"):
		return r.references(d)
	case isWord(word, "CHECK"):
		r.skipAll("NOT", "FOR", "REPLICATION")
		if !r.atGroup() {
			return DDL{}
		}
		start := r.toks[r.i].Start + 1
		if _, closed := r.group(); !closed {
			d.Place, d.Start, d.Columns, d.Condition = DDLExpression, start, true, true
			return d
		}
	case isWord(word, "DEFAULT"):
		rest := r.rest()
		if table && len(rest) > 0 && isWord(rest[len(rest)-1], "FOR") && openParen(rest) < 0 {
			d.Place = DDLColumn
			return d
		}
		if table && slices.ContainsFunc(rest, func(t Token) bool { return isWord(t, "FOR") }) {
			return DDL{}
		}
		if slices.ContainsFunc(rest, func(t Token) bool { return isWord(t, "NOT", "WITH", "COLLATE") }) {
			return DDL{}
		}
		out := DDL{Place: DDLExpression, Start: word.Start + len("DEFAULT")}
		if openParen(rest) < 0 {
			out.Keywords = []string{"NOT NULL", "NULL"}
			if table {
				out.Keywords = []string{"FOR"}
			}
		}
		return out
	}
	return DDL{}
}

// references reads on from REFERENCES: table (columns) ON DELETE action.
func (r *ddlReader) references(d DDL) DDL {
	if r.done() {
		return DDL{Place: DDLObject, Kinds: DDLTable, Local: true}
	}
	table := r.name()
	if table == nil {
		return DDL{}
	}
	if r.atGroup() {
		// The table being created may reference itself.
		self := d.Created && slices.EqualFunc(table, d.Table, strings.EqualFold)
		if group, closed := r.group(); !closed {
			return columnList(group, DDL{Table: table, Created: self}, nil)
		}
	}
	rest := r.rest()
	if len(rest) == 0 {
		return DDL{Keywords: []string{"ON DELETE", "ON UPDATE"}}
	}
	switch last := rest[len(rest)-1]; {
	case isWord(last, "ON"):
		return DDL{Keywords: []string{"DELETE", "UPDATE"}}
	case isWord(last, "DELETE", "UPDATE"):
		return DDL{Keywords: ddlActions}
	case isWord(last, "NO"):
		return DDL{Keywords: []string{"ACTION"}}
	case isWord(last, "SET"):
		return DDL{Keywords: []string{"NULL", "DEFAULT"}}
	case isWord(last, "ACTION", "CASCADE", "NULL", "DEFAULT"):
		return DDL{Keywords: []string{"ON DELETE", "ON UPDATE"}}
	}
	return DDL{}
}

// CreatedColumns is the columns the CREATE TABLE (or CREATE TYPE ... AS TABLE)
// starting tokens defines, those after the cursor too: a constraint may name
// any of them.
func CreatedColumns(tokens []Token) []string {
	open := slices.IndexFunc(tokens, func(t Token) bool { return t.Kind == TokenParenOpen })
	if open < 0 {
		return nil
	}
	r := &ddlReader{toks: tokens, i: open}
	items, _ := r.group()
	var names []string
	depth, first := 0, true
	for i, t := range items {
		switch t.Kind {
		case TokenParenOpen:
			depth++
		case TokenParenClose:
			depth--
		case TokenComma:
			if depth == 0 {
				first = true
				continue
			}
		}
		// A name alone is one still being typed.
		if first && t.Kind == TokenIdent && !isWord(t, ddlElementWords...) &&
			i+1 < len(items) && items[i+1].Kind != TokenComma {
			names = append(names, t.Text)
		}
		first = false
	}
	return names
}

// ---------------------------------------------------------------------------
// ALTER and DROP
// ---------------------------------------------------------------------------

func (r *ddlReader) alter() (d DDL, ok bool) {
	if r.done() || r.is("VIEW", "PROC", "PROCEDURE", "FUNCTION") {
		return d, false
	}
	if r.skip("AUTHORIZATION") {
		return r.authorization()
	}
	if r.skip("USER") {
		if r.done() {
			return DDL{Place: DDLObject, Kinds: DDLUser}, true
		}
		return r.user(), true
	}
	if r.skip("LOGIN") {
		if r.done() {
			d.Place, d.Kinds = DDLObject, DDLLogin
		}
		return d, true
	}
	if r.skip("APPLICATION") {
		if r.skip("ROLE") && r.done() {
			return DDL{Place: DDLObject, Kinds: DDLApplicationRole}, true
		}
		if r.name(); r.ends("DEFAULT_SCHEMA") {
			return DDL{Place: DDLObject, Kinds: DDLSchema, Use: DDLNamed, Assigned: true}, true
		}
		return d, true
	}
	if r.skip("ROLE") {
		return r.alterRole(DDLRole, ddlPrincipals), true
	}
	if r.skip("SERVER") {
		if r.skip("ROLE") {
			return r.alterRole(DDLServerRole, ddlServerOwner), true
		}
		return d, true
	}
	if r.skip("PARTITION") {
		if r.skip("SCHEME") {
			if r.done() {
				return DDL{Place: DDLObject, Kinds: DDLPartitionScheme}, true
			}
			if r.name() != nil && r.ends("NEXT", "USED") {
				return DDL{Place: DDLObject, Kinds: ddlFileGroups}, true
			}
		}
		return d, true
	}
	if r.skip("TABLE") {
		table := r.name()
		if table == nil {
			return d, false
		}
		return r.alterTable(DDL{Table: table})
	}
	if r.skip("TRIGGER") {
		if r.done() {
			return DDL{Place: DDLObject, Kinds: DDLTrigger, Local: true}, true
		}
		return r.trigger()
	}
	if r.skip("SEQUENCE") && r.done() {
		return DDL{Place: DDLObject, Kinds: DDLSequence, Local: true}, true
	}
	if r.skip("INDEX") {
		if r.done() {
			return DDL{Place: DDLObject, Kinds: DDLIndex, Local: true, Keywords: []string{"ALL"}}, true
		}
		if r.name(); r.done() {
			return DDL{Keywords: ddlOn}, true
		}
		r.skip("ALL")
		if r.done() {
			return DDL{Keywords: ddlOn}, true
		}
		if !r.skip("ON") {
			return d, true
		}
		if r.done() {
			return DDL{Place: DDLObject, Kinds: ddlRelations}, true
		}
		if r.name() != nil && r.done() {
			return DDL{Keywords: []string{"REBUILD", "REORGANIZE", "DISABLE", "SET", "RESUME", "PAUSE", "ABORT"}}, true
		}
		return d, true
	}
	if r.skip("SCHEMA") {
		if r.done() {
			return DDL{Place: DDLObject, Kinds: DDLSchema}, true
		}
		if r.name(); r.done() {
			return DDL{Keywords: []string{"TRANSFER"}}, true
		}
		if r.skip("TRANSFER") && r.done() {
			return DDL{Place: DDLObject, Kinds: ddlRelations | DDLRoutine, Local: true}, true
		}
		return d, true
	}
	if r.skip("DATABASE") {
		if r.done() {
			return DDL{Place: DDLObject, Kinds: DDLDatabase, Keywords: []string{"CURRENT", "SCOPED CONFIGURATION"}}, true
		}
		if r.skip("SCOPED") {
			return r.scopedConfiguration(), true
		}
		group := DDL{Place: DDLObject, Kinds: ddlFileGroups}
		if !r.skip("CURRENT") {
			if name := r.name(); name != nil {
				group.Database = name[0]
			}
		}
		switch {
		case r.is("MODIFY") && r.ends("MODIFY", "FILEGROUP"), r.is("ADD") && r.ends("TO", "FILEGROUP"):
			return group, true
		case r.is("REMOVE") && r.ends("REMOVE", "FILEGROUP"):
			group.Use = DDLDropped
			return group, true
		}
	}
	return d, true
}

// scopedConfiguration reads on from ALTER DATABASE SCOPED, up to the SET whose
// options SettingAt reads.
func (r *ddlReader) scopedConfiguration() DDL {
	switch {
	case r.done():
		return DDL{Keywords: []string{"CONFIGURATION"}}
	case !r.skip("CONFIGURATION"):
	case r.done():
		return DDL{Keywords: []string{"SET", "FOR SECONDARY", "CLEAR PROCEDURE_CACHE"}}
	case r.skip("CLEAR") && r.done():
		return DDL{Keywords: []string{"PROCEDURE_CACHE"}}
	case r.skip("FOR"):
		if r.done() {
			return DDL{Keywords: []string{"SECONDARY"}}
		}
		if r.skip("SECONDARY") && r.done() {
			return DDL{Keywords: []string{"SET"}}
		}
	}
	return DDL{}
}

// authorization reads on from ALTER AUTHORIZATION: ON class::name TO owner. ok
// is false for the name, which has no completion of its own.
func (r *ddlReader) authorization() (d DDL, ok bool) {
	if r.done() {
		return DDL{Keywords: ddlOn}, true
	}
	if !r.skip("ON") || !slices.ContainsFunc(r.rest(), func(t Token) bool { return isWord(t, "TO") }) {
		return d, false
	}
	if !r.ends("TO") || r.is("TO") {
		return d, true
	}
	d = DDL{Place: DDLObject, Kinds: ddlPrincipals, Use: DDLOwner}
	class := r.toks[r.i]
	r.i++
	if r.is("TO") || r.toks[r.i].Kind == TokenDot {
		class = Token{} // a name: the object's
	}
	switch {
	case isWord(class, "DATABASE", "ENDPOINT", "AVAILABILITY"):
		d.Kinds = DDLLogin
	case isWord(class, "SERVER"):
		d.Kinds = ddlServerOwner
	case class.Text == "", isWord(class, "OBJECT", "TYPE", "XML"):
		d.Keywords = []string{"SCHEMA OWNER"}
	}
	return d, true
}

// alterRole reads on from ALTER ROLE or ALTER SERVER ROLE, a role of kind.
func (r *ddlReader) alterRole(kind, members DDLKind) DDL {
	if r.done() {
		return DDL{Place: DDLObject, Kinds: kind}
	}
	role := r.name()
	switch {
	case role == nil:
	case r.done():
		return DDL{Keywords: []string{"ADD MEMBER", "DROP MEMBER", "WITH NAME ="}}
	case r.skip("ADD", "DROP"):
		if r.done() {
			return DDL{Keywords: []string{"MEMBER"}}
		}
		if r.skip("MEMBER") && r.done() {
			return DDL{Place: DDLObject, Kinds: members, Use: DDLMember, Listed: role[:1]}
		}
	}
	return DDL{}
}

// toggleTrigger reads on from ENABLE or DISABLE TRIGGER: names, or ALL, ON
// table, DATABASE or ALL SERVER.
func (r *ddlReader) toggleTrigger() DDL {
	d := DDL{Place: DDLObject, Kinds: DDLTrigger, Local: true, Toggled: true, Keywords: []string{"ALL"}}
	for !r.done() {
		if name := r.name(); name != nil {
			d.Listed = append(d.Listed, name[len(name)-1])
		} else if len(d.Listed) > 0 || !r.skip("ALL") {
			return DDL{}
		}
		switch {
		case r.done():
			return DDL{Keywords: ddlOn}
		case r.skip("ON"):
			if r.done() {
				return DDL{Place: DDLObject, Kinds: ddlRelations, Local: true, Keywords: ddlTriggerOn}
			}
			if r.skip("ALL") && r.done() {
				return DDL{Keywords: []string{"SERVER"}}
			}
			return DDL{}
		case r.toks[r.i].Kind != TokenComma || len(d.Listed) == 0:
			return DDL{}
		}
		r.i++
		d.Keywords = nil
	}
	return d
}

// updateStatistics reads on from UPDATE STATISTICS: table, then a statistic or
// a parenthesised list of them.
func (r *ddlReader) updateStatistics() DDL {
	if r.done() {
		return DDL{Place: DDLObject, Kinds: ddlRelations}
	}
	table := r.name()
	if table == nil {
		return DDL{}
	}
	d := DDL{Place: DDLObject, Kinds: DDLStatistic, Table: table}
	if r.done() {
		d.Optional, d.Keywords = true, []string{"WITH"}
		return d
	}
	if r.atGroup() {
		if group, closed := r.group(); !closed {
			if d = columnList(group, d, nil); d.Place == DDLColumn {
				d.Place = DDLObject
			}
			return d
		}
	} else if r.name() == nil {
		return DDL{}
	}
	if r.done() {
		return DDL{Keywords: []string{"WITH"}}
	}
	return DDL{}
}

// alterTable reads on from ALTER TABLE name, d.Table.
func (r *ddlReader) alterTable(d DDL) (_ DDL, ok bool) {
	if r.done() {
		return DDL{Keywords: ddlAlterTable}, true
	}
	if r.skip("WITH") {
		if r.done() {
			return DDL{Keywords: []string{"CHECK", "NOCHECK"}}, true
		}
		if !r.skip("CHECK", "NOCHECK") {
			return DDL{}, true
		}
		if r.done() {
			return DDL{Keywords: []string{"ADD", "CHECK CONSTRAINT"}}, true
		}
	}
	switch {
	case r.skip("ADD"):
		return element(lastItem(r.rest()), d, true)
	case r.skip("ALTER"):
		switch {
		case r.done():
			return DDL{Keywords: []string{"COLUMN"}}, true
		case r.skip("COLUMN") && r.done():
			d.Place = DDLColumn
			return d, true
		}
		return DDL{}, false
	case r.skip("DROP"):
		return r.alterTableDrop(d), true
	case r.skip("CHECK", "NOCHECK"):
		if r.done() {
			return DDL{Keywords: []string{"CONSTRAINT"}}, true
		}
		if !r.skip("CONSTRAINT") {
			return DDL{}, true
		}
		if d = r.nameList(d); d.Place == DDLConstraint {
			d.Checks = true
			if len(d.Listed) == 0 {
				d.Keywords = []string{"ALL"}
			}
		}
		return d, true
	case r.skip("ENABLE", "DISABLE"):
		switch {
		case r.done():
			return DDL{Keywords: []string{"TRIGGER"}}, true
		case r.skip("TRIGGER"):
			if d = r.nameList(d); d.Place == DDLConstraint {
				d.Place, d.Kinds, d.Local = DDLObject, DDLTrigger, true
				if len(d.Listed) == 0 {
					d.Keywords = []string{"ALL"}
				}
			}
			return d, true
		}
	case r.skip("SWITCH"):
		if isWord(r.toks[len(r.toks)-1], "TO") {
			return DDL{Place: DDLObject, Kinds: DDLTable}, true
		}
		return DDL{Keywords: []string{"TO"}}, true
	}
	return DDL{}, true
}

// nameList reads the names after CONSTRAINT, or a table's after TRIGGER.
func (r *ddlReader) nameList(d DDL) DDL {
	for {
		if r.done() {
			d.Place = DDLConstraint
			return d
		}
		name := r.name()
		if name == nil || r.done() || r.toks[r.i].Kind != TokenComma {
			return DDL{}
		}
		d.Listed = append(d.Listed, name[0])
		r.i++
	}
}

// alterTableDrop reads the list after ALTER TABLE t DROP: COLUMN a, b,
// CONSTRAINT c. An item without the word is another of the last kind, and a
// constraint when none was named.
func (r *ddlReader) alterTableDrop(d DDL) DDL {
	d.Place = DDLConstraint
	d.Keywords = []string{"COLUMN", "CONSTRAINT"}
	for {
		word := true
		switch {
		case r.skip("COLUMN"):
			d.Place = DDLColumn
		case r.skip("CONSTRAINT"):
			d.Place = DDLConstraint
		default:
			word = false
		}
		if word {
			d.Listed, d.Keywords = nil, nil
			if r.done() {
				d.Keywords = ddlIfExists
				return d
			}
			if r.skip("IF") && !r.skip("EXISTS") {
				return DDL{Keywords: []string{"EXISTS"}}
			}
		}
		if r.done() {
			return d
		}
		name := r.name()
		if name == nil || r.done() || r.toks[r.i].Kind != TokenComma {
			return DDL{}
		}
		r.i++
		d.Listed = append(d.Listed, name[0])
		d.Keywords = []string{"COLUMN", "CONSTRAINT"}
	}
}

func (r *ddlReader) drop() (d DDL, ok bool) {
	if r.done() || r.is("TABLE", "VIEW", "PROC", "PROCEDURE", "FUNCTION") {
		return d, false
	}
	object := r.toks[r.i]
	r.i++
	if isWord(object, "APPLICATION", "SERVER", "PARTITION") {
		if !r.skip("ROLE", "SCHEME") {
			return d, true
		}
	}
	if isWord(object, ddlDropIfExists...) {
		d.Keywords = ddlIfExists
		if r.skip("IF") && !r.skip("EXISTS") {
			return DDL{Keywords: []string{"EXISTS"}}, true
		} else if r.i > 2 {
			d.Keywords = nil
		}
	}
	d.Place, d.Use = DDLObject, DDLDropped
	single := false // it drops one
	switch {
	case isWord(object, "TYPE"):
		d.Kinds, d.Local = DDLType, true
	case isWord(object, "DATABASE"):
		d.Kinds = DDLDatabase
	case isWord(object, "STATISTICS"):
		d.Kinds, d.Local = DDLStatistic, true
	case isWord(object, "INDEX"):
		d.Kinds, d.Local = DDLIndex, true
	case isWord(object, "TRIGGER"):
		d.Kinds, d.Local = DDLTrigger, true
	case isWord(object, "SEQUENCE"):
		d.Kinds, d.Local = DDLSequence, true
	case isWord(object, "SYNONYM"):
		d.Kinds, d.Local, single = DDLSynonym, true, true
	case isWord(object, "SCHEMA"):
		d.Kinds, single = DDLSchema, true
	case isWord(object, "USER"):
		d.Kinds, single = DDLUser, true
	case isWord(object, "ROLE"):
		d.Kinds, single = DDLRole, true
	case isWord(object, "APPLICATION"):
		d.Kinds, single = DDLApplicationRole, true
	case isWord(object, "LOGIN"):
		d.Kinds, single = DDLLogin, true
	case isWord(object, "SERVER"):
		d.Kinds, single = DDLServerRole, true
	case isWord(object, "PARTITION"):
		d.Kinds, single = DDLPartitionScheme, true
	default:
		d.Place = DDLNothing
	}
	for !r.done() {
		if r.name() == nil {
			return DDL{}, true
		}
		if isWord(object, "INDEX") {
			if r.done() {
				return DDL{Keywords: ddlOn}, true
			}
			if r.skip("ON") {
				if r.done() {
					return DDL{Place: DDLObject, Kinds: ddlRelations}, true
				}
				r.name()
				if r.skip("WITH") && r.atGroup() {
					r.group()
				}
			}
		}
		if r.done() || r.toks[r.i].Kind != TokenComma || single {
			return DDL{}, true
		}
		r.i++
		d.Keywords = nil
	}
	return d, true
}
