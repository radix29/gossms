package sqltext

import (
	"strings"
	"unicode"
)

// ---------------------------------------------------------------------------
// Statement boundaries: which statement a position in a script belongs to
// ---------------------------------------------------------------------------

// dmlLeaders are the statements IntelliSense scopes completion to, and the
// leaders that can be a CTE's main statement or follow AS/THEN as a trigger
// body or MERGE action.
var dmlLeaders = map[string]bool{
	"SELECT": true, "INSERT": true, "UPDATE": true, "DELETE": true, "MERGE": true,
}

// dmlEnders are leaders that never occur inside a DML statement's text, so one
// ends the DML statement before it. EXEC is not one: INSERT ... EXEC continues
// the INSERT.
var dmlEnders = map[string]bool{
	"DECLARE": true, "CREATE": true, "ALTER": true, "DROP": true, "TRUNCATE": true,
}

// IsDMLLeader reports whether word, upper-cased, is a DML statement verb:
// SELECT, INSERT, UPDATE, DELETE or MERGE.
func IsDMLLeader(word string) bool { return dmlLeaders[word] }

// EndsDML reports whether word, upper-cased, is a statement verb that cannot
// occur inside a DML statement (DECLARE, CREATE, ALTER, DROP, TRUNCATE), so a
// top-level one ends the DML statement before it.
//
// IntelliSense (internal/tui/sqlparse) splits a batch into statements with
// these two sets and WITH alone; StatementAt splits on every statementLeaders
// verb, a superset of them.
func EndsDML(word string) bool { return dmlEnders[word] }

// statementLeaders are the top-level keywords that begin a statement unless a
// stmtSplitter rule makes them a continuation: WITH, dmlLeaders, dmlEnders,
// and every other statement verb whose running by accident does harm.
var statementLeaders = func() map[string]bool {
	m := map[string]bool{
		"WITH": true, "SET": true,
		"EXEC": true, "EXECUTE": true, "PRINT": true, "RAISERROR": true, "IF": true, "WHILE": true,
		"BEGIN": true, "COMMIT": true, "ROLLBACK": true, "SAVE": true, "USE": true,
		"GRANT": true, "DENY": true, "REVOKE": true, "BACKUP": true, "RESTORE": true, "DBCC": true,
		"KILL": true, "SHUTDOWN": true, "RECONFIGURE": true, "CHECKPOINT": true, "WAITFOR": true,
		"OPEN": true, "CLOSE": true, "FETCH": true, "DEALLOCATE": true, "BULK": true,
		"THROW": true, "RETURN": true, "GOTO": true, "BREAK": true, "CONTINUE": true,
		"REVERT": true, "SETUSER": true, "READTEXT": true, "WRITETEXT": true, "UPDATETEXT": true,
		"ENABLE": true, "DISABLE": true, "ADD": true, "COPY": true,
	}
	for w := range dmlLeaders {
		m[w] = true
	}
	for w := range dmlEnders {
		m[w] = true
	}
	return m
}()

// StartsStatement reports whether word, upper-cased, is a verb that begins a
// statement (statementLeaders). It ignores the contexts stmtSplitter makes a
// continuation. The Service Broker verbs (brokerVerbs, RECEIVE) are left out:
// alone, each is more often a name, or a block's END.
func StartsStatement(word string) bool { return statementLeaders[word] }

// continuesAfter are tokens no statement ends with, so a leader right after
// one continues the statement: CREATE OR ALTER, CREATE VIEW ... AS SELECT,
// MERGE ... THEN UPDATE, DECLARE ... CURSOR FOR SELECT, FOR UPDATE OF,
// AFTER INSERT, UPDATE / INSTEAD OF DELETE, BULK INSERT, INNER MERGE JOIN, and
// a reserved word used as a dotted name part. ON is not one: SET NOCOUNT ON
// ends a statement.
var continuesAfter = map[string]bool{
	"OR": true, "AS": true, "THEN": true, "FOR": true, "AFTER": true, "OF": true, "BULK": true,
	"INNER": true, "OUTER": true, "LEFT": true, "RIGHT": true, "FULL": true,
	",": true, ".": true,
}

// These statements can contain their own top-level FROM. A completed
// INSERT ... VALUES/EXEC is handled separately; other leaders yield to a new query.
var fromClauseLeaders = map[string]bool{
	"SELECT": true, "FROM": true, "WITH": true, "INSERT": true, "UPDATE": true, "DELETE": true, "MERGE": true,
	"CREATE": true, "ALTER": true, "DROP": true, "RESTORE": true, "FETCH": true, "BULK": true,
	"COPY": true,
}

// notBefore names, per leader, the next tokens that make it no statement:
// UPDATE(col) in a trigger, ON DELETE CASCADE / ON UPDATE SET NULL in a
// foreign key, MERGE ... THEN UPDATE SET, ALTER PARTITION FUNCTION ... MERGE
// RANGE.
var notBefore = map[string]map[string]bool{
	"UPDATE": {"(": true, "CASCADE": true, "NO": true, "SET": true},
	"DELETE": {"CASCADE": true, "NO": true, "SET": true},
	"MERGE":  {"RANGE": true, "JOIN": true},
}

// onlyBefore names, per leader, the only next tokens that make it a statement:
// DISABLE/ENABLE TRIGGER, ADD [COUNTER] SIGNATURE, ADD SENSITIVITY
// CLASSIFICATION, COPY INTO, BULK INSERT (WRITETEXT BULK and UPDATETEXT BULK
// are one statement). Elsewhere they are clauses
// (ALTER TABLE ... ADD c int) or plain names. ENABLE, DISABLE and ADD are never
// a statement inside an ALTER, whose own clauses they are.
var onlyBefore = map[string]map[string]bool{
	"ENABLE":  {"TRIGGER": true},
	"DISABLE": {"TRIGGER": true},
	"ADD":     {"SIGNATURE": true, "COUNTER": true, "SENSITIVITY": true},
	"COPY":    {"INTO": true},
	"BULK":    {"INSERT": true},
}

// flowVerbs are the leaders that are usually an IF/WHILE/ELSE body, which
// StatementAt does not cut from its condition.
var flowVerbs = map[string]bool{"THROW": true, "RETURN": true, "GOTO": true, "BREAK": true, "CONTINUE": true}

// unreserved are leaders T-SQL does not reserve, so they can be column names:
// they start a statement unless the previous token expects an operand
// (WHERE throw = 1, ORDER BY revert, SET revert = 1). ON is not an operand
// token: SET NOCOUNT ON ends a statement. '*' is left out for the same reason
// (SELECT * ends one).
var unreserved = map[string]bool{"THROW": true, "REVERT": true}

// operandBefore are the tokens after which a name or value is expected.
var operandBefore = map[string]bool{
	",": true, "=": true, ".": true, "(": true, "<": true, ">": true, "+": true, "-": true,
	"/": true, "%": true, "!": true, "|": true, "&": true, "^": true,
	"SELECT": true, "WHERE": true, "AND": true, "OR": true, "NOT": true, "BY": true, "SET": true,
	"AS": true, "HAVING": true, "IS": true, "IN": true, "LIKE": true, "BETWEEN": true,
}

// brokerVerbs begin a Service Broker statement only before CONVERSATION (SEND:
// before ON CONVERSATION); elsewhere they are names, clause words (RESTORE ...
// WITH MOVE) or a block's END.
var brokerVerbs = map[string]bool{"SEND": true, "END": true, "MOVE": true, "GET": true}

// nameBefore are the words, besides operandBefore, continuesAfter and
// objectTypes, after which RECEIVE, which is not reserved, is a name.
var nameBefore = map[string]bool{
	"DISTINCT": true, "ALL": true, "FROM": true, "JOIN": true, "INTO": true, "DECLARE": true,
	"INSERT": true, "UPDATE": true, "DELETE": true, "EXEC": true, "EXECUTE": true,
	"ADD": true, "COLUMN": true, "CONSTRAINT": true,
}

// receiveNameFollowers are the words, besides statementLeaders, that follow a
// column, table or alias named receive but never the RECEIVE verb, whose next
// token is TOP, * or a column.
var receiveNameFollowers = map[string]bool{
	"FROM": true, "AS": true, "IS": true, "IN": true, "LIKE": true, "BETWEEN": true,
	"NOT": true, "AND": true, "OR": true, "COLLATE": true, "ASC": true, "DESC": true,
	"WHEN": true, "THEN": true, "ELSE": true, "END": true, "WHERE": true, "GROUP": true,
	"ORDER": true, "HAVING": true, "UNION": true, "EXCEPT": true, "INTERSECT": true,
	"FOR": true, "OPTION": true, "INTO": true, "ON": true, "VALUES": true, "DEFAULT": true,
	"JOIN": true, "INNER": true, "LEFT": true, "RIGHT": true, "FULL": true, "CROSS": true,
	"OUTER": true, "PIVOT": true, "UNPIVOT": true, "TABLESAMPLE": true,
}

// objectTypes are the words after ALTER or DROP that make it a statement of
// its own inside an ALTER statement; anything else (ALTER COLUMN, DROP
// CONSTRAINT, DROP MEMBER, DROP EVENT, ...) is the ALTER's own clause. Also
// the words that DROP ... IF EXISTS puts IF after.
var objectTypes = map[string]bool{
	"TABLE": true, "VIEW": true, "PROCEDURE": true, "PROC": true, "FUNCTION": true,
	"TRIGGER": true, "INDEX": true, "DATABASE": true, "LOGIN": true, "USER": true,
	"ROLE": true, "SCHEMA": true, "TYPE": true, "SYNONYM": true, "SEQUENCE": true,
	"STATISTICS": true, "ASSEMBLY": true, "CERTIFICATE": true, "CREDENTIAL": true,
	"ENDPOINT": true, "AVAILABILITY": true, "PARTITION": true, "FULLTEXT": true,
	"XML": true, "DEFAULT": true, "RULE": true, "QUEUE": true, "SERVICE": true,
	"CONTRACT": true, "MESSAGE": true, "ROUTE": true, "REMOTE": true, "BROKER": true,
	"AGGREGATE": true, "APPLICATION": true, "AUDIT": true, "SERVER": true,
	"RESOURCE": true, "WORKLOAD": true, "MASTER": true, "SYMMETRIC": true,
	"ASYMMETRIC": true, "EXTERNAL": true, "SECURITY": true, "SEARCH": true,
	"SIGNATURE": true, "AUTHORIZATION": true,
}

// bareSetAlters are the words after ALTER whose statement has a SET clause with
// no parentheses: ALTER DATABASE d SET RECOVERY SIMPLE, ALTER SERVER
// CONFIGURATION SET ..., ALTER FULLTEXT INDEX ON t SET ..., ALTER EXTERNAL DATA
// SOURCE s SET .... Every other ALTER's SET clause is SET (...).
var bareSetAlters = map[string]bool{
	"DATABASE": true, "SERVER": true, "FULLTEXT": true, "EXTERNAL": true,
}

// otherAlterClauses are the clause words that take the place of a
// bareSetAlters statement's SET, so a SET after one is a statement: ALTER
// DATABASE d MODIFY NAME = e, ALTER SERVER ROLE r ADD MEMBER u.
var otherAlterClauses = map[string]bool{
	"ADD": true, "DROP": true, "MODIFY": true, "REMOVE": true, "COLLATE": true,
	"WITH": true, "ENABLE": true, "DISABLE": true, "START": true,
}

// moduleOptions are WITH options a CREATE PROCEDURE/FUNCTION/VIEW header can
// follow with AS, which would otherwise read as a CTE named after them.
var moduleOptions = map[string]bool{
	"RECOMPILE": true, "SCHEMABINDING": true, "ENCRYPTION": true,
	"VIEW_METADATA": true, "NATIVE_COMPILATION": true,
}

type stmtTokenKind int

const (
	tokWord   stmtTokenKind = iota // a keyword or plain identifier, upper-cased; @var and #tmp included
	tokIdent                       // a [bracketed] or "quoted" identifier
	tokString                      // a '...' literal
	tokOpen                        // (
	tokClose                       // )
	tokPunct                       // any other non-space rune
)

type stmtToken struct {
	kind     stmtTokenKind
	text     string
	row, col int
}

type pendKind int

const (
	pendNone       pendKind = iota
	pendWith                // WITH: the next token decides hint, option or CTE
	pendWithName            // WITH name: AS or ( next makes it a CTE
	pendWithTies            // TOP n WITH TIES: only AS ( next makes it a CTE named ties
	pendWithTiesAs          // WITH TIES AS: ( next makes it that CTE
	pendSubClause           // ALTER/DROP inside an ALTER: objectTypes next makes it a statement
	pendNotBefore           // UPDATE/DELETE/MERGE: notBefore next makes it no statement
	pendOnlyBefore          // ENABLE/DISABLE/ADD/COPY: only onlyBefore next makes it a statement
	pendAlterSet            // SET inside an ALTER: ( next makes it the ALTER's clause
	pendReceive             // RECEIVE: a token only a name has after it makes it no statement
	pendBroker              // brokerVerbs: CONVERSATION next makes it a statement
	pendSendOn              // SEND ON: CONVERSATION next makes it a statement
	pendElse                // ELSE after an uncut IF/WHILE body: a flowVerbs next keeps it in the statement
)

const (
	topAfter = iota + 1 // TOP, its count next
	topParen            // inside TOP's "(n)"
	topDone             // past the count and a PERCENT
)

// stmtSplitter decides, one token at a time, where statements begin within a
// ';'/GO-delimited batch. Leaders whose role the following token decides are
// held in pend and cut at their own position once it is known.
type stmtSplitter struct {
	cut func(row, col int) // begins a new statement at (row, col)

	depth          int
	prev, prevPrev string // the last two tokens' text
	leader         string // the keyword that began the current statement
	setSeen        bool   // an UPDATE leader already had its SET, or is UPDATE STATISTICS: the next top-level SET is a statement
	alterSet       bool   // a bareSetAlters ALTER still waiting for its one bare SET

	pendingMainSelect bool // INSERT waiting for its SELECT or EXEC
	pendingFromSelect bool // FROM-first source waiting for its optional SELECT
	pendingCTEMain    bool // a CTE waiting for its main statement
	permission        bool // GRANT/DENY/REVOKE before TO/FROM: verbs are permission names
	fromSeen          bool // a top-level FROM already in this query block
	querySource       bool // the statement is a query, so a second top-level FROM begins a FROM-first one
	brokerFrom        bool // BEGIN DIALOG, RECEIVE or GET CONVERSATION GROUP: the next FROM is its own

	pend     pendKind
	pendTok  stmtToken
	pendCont bool // the pending WITH continues the statement (CREATE VIEW v AS WITH ...)

	top           int  // trackTop's state: topAfter, topParen, topDone
	afterTopCount bool // the token being fed follows a TOP's count
	withTies      bool // the pending WITH followed one

	// cutBlocks makes a top-level END that closes no CASE, and a top-level ELSE
	// outside one, begin a fragment of its own, so that a block's last statement
	// does not take the END nor an IF body the ELSE: StatementAt's and
	// ClickedStatementAt's rule, not StatementCutter's. caseDepth counts the open
	// top-level CASEs, whose END is not END CONVERSATION's either.
	cutBlocks bool
	caseDepth int
}

func (s *stmtSplitter) feed(t stmtToken) {
	s.trackTop(t)
	if s.pend != pendNone && s.resolve(t) {
		s.shift(t)
		return
	}
	s.advance(t)
	s.shift(t)
}

// trackTop follows a top-level TOP's count ("TOP 5", "TOP (@n) PERCENT"):
// afterTopCount is whether t comes right after one, where a WITH is WITH TIES.
func (s *stmtSplitter) trackTop(t stmtToken) {
	top := s.top
	s.afterTopCount, s.top = top == topDone, 0
	switch {
	case top == topParen:
		s.top = topParen
		if t.kind == tokClose && s.depth == 1 {
			s.top = topDone
		}
	case top == topAfter && t.kind == tokOpen && s.depth == 0:
		s.top = topParen
	case top == topAfter && t.kind == tokWord, top == topDone && t.kind == tokWord && t.text == "PERCENT":
		s.top = topDone
	case t.kind == tokWord && t.text == "TOP" && s.depth == 0:
		s.top = topAfter
	}
}

func (s *stmtSplitter) shift(t stmtToken) {
	s.prevPrev, s.prev = s.prev, t.text
}

// start makes t, a leader, begin a new statement.
func (s *stmtSplitter) start(t stmtToken) {
	s.cut(t.row, t.col)
	s.leader = t.text
	s.setSeen, s.alterSet = false, false
	s.pendingMainSelect = t.text == "INSERT"
	s.pendingFromSelect = false
	s.pendingCTEMain = false
	s.fromSeen, s.brokerFrom = false, t.text == "RECEIVE"
	s.caseDepth = 0
	s.querySource = t.text == "SELECT" || t.text == "INSERT" || t.text == "FROM" || t.text == "WITH"
	s.permission = t.text == "GRANT" || t.text == "DENY" || t.text == "REVOKE"
}

// resolve settles the pending leader with t, the token after it, and reports
// whether t is consumed (it is then no leader itself).
func (s *stmtSplitter) resolve(t stmtToken) bool {
	p, tok, cont := s.pend, s.pendTok, s.pendCont
	s.pend = pendNone
	switch p {
	case pendWith:
		switch {
		case t.kind == tokWord && (statementLeaders[t.text] || moduleOptions[t.text]):
			return true // WITH ROLLBACK IMMEDIATE, WITH GRANT OPTION, WITH EXECUTE AS
		case t.kind == tokWord && t.text == "TIES" && s.withTies:
			s.pend, s.pendTok, s.pendCont = pendWithTies, tok, cont
			return true
		case t.kind == tokWord || t.kind == tokIdent:
			s.pend, s.pendTok, s.pendCont = pendWithName, tok, cont
			return true
		}
		return false // WITH (NOLOCK), OPENJSON(...) WITH (...): a hint or column list
	case pendWithTies:
		if t.kind == tokWord && t.text == "AS" {
			s.pend, s.pendTok, s.pendCont = pendWithTiesAs, tok, cont
			return true
		}
		return false // TOP n WITH TIES (a) AS x: a select item, not a column list
	case pendWithTiesAs:
		if t.kind == tokOpen {
			if !cont {
				s.start(tok)
			}
			s.pendingCTEMain = true
		}
		return false
	case pendWithName:
		if (t.kind == tokWord && t.text == "AS") || t.kind == tokOpen {
			if !cont {
				s.start(tok)
			}
			s.pendingCTEMain = true
		}
		return false // otherwise an option: WITH NOWAIT, WITH MOVE '...' TO '...'
	case pendSubClause:
		if t.kind == tokWord && objectTypes[t.text] {
			s.start(tok)
		}
	case pendNotBefore:
		if !notBefore[tok.text][t.text] {
			s.start(tok)
		}
	case pendOnlyBefore:
		if onlyBefore[tok.text][t.text] {
			s.start(tok)
		}
	case pendAlterSet:
		if t.kind != tokOpen {
			s.start(tok)
		}
	case pendReceive:
		name := t.kind == tokOpen || t.kind == tokClose || (t.kind == tokPunct && t.text != "*") ||
			(t.kind == tokWord && (receiveNameFollowers[t.text] || statementLeaders[t.text]))
		if !name {
			s.start(tok)
		}
	case pendBroker, pendSendOn:
		switch {
		case t.kind != tokWord:
		case p == pendBroker && tok.text == "SEND":
			if t.text == "ON" {
				s.pend, s.pendTok = pendSendOn, tok
				return true
			}
		case t.text == "CONVERSATION":
			s.start(tok)
		}
	case pendElse:
		if t.kind != tokWord || !flowVerbs[t.text] {
			s.start(tok)
		}
	}
	return false
}

func (s *stmtSplitter) advance(t stmtToken) {
	switch t.kind {
	case tokOpen:
		if s.depth == 0 && s.prev == "AS" {
			s.pendingFromSelect = false // WINDOW name AS (...)
		}
		s.depth++
		return
	case tokClose:
		if s.depth > 0 {
			s.depth--
		}
		return
	}
	if s.depth != 0 || t.kind != tokWord {
		return
	}
	w := t.text
	if s.permission {
		s.permission = w != "TO" && w != "FROM"
		return
	}
	switch {
	case w == "CASE":
		s.caseDepth++
	case w == "END" && s.caseDepth > 0:
		s.caseDepth--
		return
	case w == "END" && s.cutBlocks:
		s.start(t)
		return
	case w == "ELSE" && s.caseDepth == 0 && s.cutBlocks && s.leader != "":
		if s.leader == "IF" || s.leader == "WHILE" {
			s.pend, s.pendTok = pendElse, t // IF x RETURN ELSE RETURN is one statement
		} else {
			s.start(t)
		}
		return
	}
	switch w {
	case "WHERE", "GROUP", "HAVING", "QUALIFY", "ORDER":
		s.pendingFromSelect = false
	case "UNION", "EXCEPT", "INTERSECT":
		s.fromSeen, s.pendingFromSelect = false, false
	}
	if s.prev == "FOR" && (w == "JSON" || w == "XML") {
		s.pendingFromSelect = false
	}
	if w == "VALUES" {
		s.pendingMainSelect = false
		if s.leader == "INSERT" {
			s.querySource = false
		}
		return
	}
	if (w == "DIALOG" && s.prev == "BEGIN") || (w == "CONVERSATION" && s.prev == "GET") {
		s.brokerFrom = true // BEGIN DIALOG @h FROM SERVICE, GET CONVERSATION GROUP @g FROM queue
	}
	switch {
	case w == "STATISTICS" && s.leader == "UPDATE" && s.prev == "UPDATE":
		s.setSeen = true // UPDATE STATISTICS has no SET of its own
	case s.leader == "ALTER" && s.prev == "ALTER":
		s.alterSet = bareSetAlters[w]
	case otherAlterClauses[w] && s.prev != "DATABASE":
		s.alterSet = false // after DATABASE it is the database's name
	}
	continuesUnion := s.prev == "UNION" || s.prev == "EXCEPT" || s.prev == "INTERSECT" ||
		(s.prev == "ALL" && s.prevPrev == "UNION")
	if w == "FROM" {
		if s.brokerFrom && !fromClauseLeaders[s.leader] {
			s.brokerFrom = false
			return
		}
		if (s.prev == "SYSTEM_TIME" && s.prevPrev == "FOR") ||
			(s.prev == "DISTINCT" && (s.prevPrev == "IS" || s.prevPrev == "NOT")) {
			return
		}
		fromFirst := continuesUnion || s.pendingMainSelect || s.pendingCTEMain ||
			((s.leader == "CREATE" || s.leader == "ALTER") && (s.prev == "AS" || s.prev == "RETURN")) ||
			((s.leader == "DECLARE" || s.leader == "SET") && s.prev == "FOR")
		newStatement := !fromFirst && ((s.leader == "" && s.prev == "") || (s.fromSeen && s.querySource) ||
			(s.leader == "INSERT" && !s.querySource) ||
			(s.leader != "" && !fromClauseLeaders[s.leader]))
		if newStatement {
			s.start(t)
		}
		s.fromSeen = true
		if fromFirst || newStatement {
			s.pendingMainSelect, s.pendingCTEMain = false, false
			s.pendingFromSelect, s.querySource = true, true
		}
		return
	}
	switch {
	case continuesAfter[s.prev]:
	case brokerVerbs[w]:
		s.pend, s.pendTok = pendBroker, t
		return
	case w == "RECEIVE" && s.caseDepth == 0 && !operandBefore[s.prev] && !nameBefore[s.prev] && !objectTypes[s.prev]:
		s.pend, s.pendTok = pendReceive, t
		return
	}
	if !statementLeaders[w] {
		return
	}
	if continuesAfter[s.prev] || (w == "IF" && (s.leader == "DROP" || s.leader == "ALTER") &&
		(objectTypes[s.prev] || s.prev == "COLUMN" || s.prev == "CONSTRAINT")) ||
		(w == "FETCH" && (s.prev == "ROWS" || s.prev == "ROW")) {
		switch {
		case w == "WITH":
			s.pend, s.pendTok, s.pendCont, s.withTies = pendWith, t, true, s.afterTopCount
		case (s.prev == "AS" || s.prev == "THEN" || s.prev == "FOR") && dmlLeaders[w]:
			s.leader, s.pendingMainSelect, s.setSeen = w, w == "INSERT", false
			s.querySource = w == "SELECT" || w == "INSERT"
		}
		return
	}
	switch {
	case w == "SELECT" && (s.pendingMainSelect || s.pendingCTEMain || s.pendingFromSelect):
		s.pendingMainSelect, s.pendingCTEMain, s.pendingFromSelect = false, false, false
	case w == "SELECT" && continuesUnion:
	case (w == "EXEC" || w == "EXECUTE") && s.pendingMainSelect:
		s.pendingMainSelect = false // INSERT ... EXEC
		s.querySource = false
	case s.pendingCTEMain && dmlLeaders[w]:
		s.pendingCTEMain = false
		s.leader, s.pendingMainSelect = w, w == "INSERT"
		s.querySource = w == "INSERT" || w == "SELECT"
	case w == "SET" && s.leader == "UPDATE" && !s.setSeen:
		s.setSeen = true
	case w == "SET" && (s.leader == "MERGE" || s.prev == "DELETE" || s.prev == "UPDATE"):
	case w == "SET" && s.alterSet:
		s.alterSet = false
	case w == "SET" && s.leader == "ALTER":
		s.pend, s.pendTok = pendAlterSet, t
	case w == "WITH":
		s.pend, s.pendTok, s.pendCont, s.withTies = pendWith, t, false, s.afterTopCount
	case s.leader == "ALTER" && (w == "ALTER" || w == "DROP"):
		s.pend, s.pendTok = pendSubClause, t
	case notBefore[w] != nil:
		s.pend, s.pendTok = pendNotBefore, t
	case flowVerbs[w] && (s.leader == "IF" || s.leader == "WHILE" || s.prev == "ELSE"):
		// IF x RETURN: an IF's body is not cut (see StatementAt's caveats).
	case unreserved[w] && operandBefore[s.prev]:
		// WHERE throw = 1: a column name, not a statement.
	case onlyBefore[w] != nil:
		if s.leader != "ALTER" || w == "COPY" {
			s.pend, s.pendTok = pendOnlyBefore, t
		}
	default:
		s.start(t)
	}
}

// feedLexed feeds s t, a token Next began in ModeNormal in buf, as the
// splitter's own token, positioned at (row, col). Comments and newlines are
// not statement text and are dropped; ';' is the caller's to handle.
func (s *stmtSplitter) feedLexed(buf []rune, t Token, row, col int) {
	switch t.Kind {
	case KindWord, KindNumber:
		s.feed(stmtToken{tokWord, strings.ToUpper(string(buf[t.Start:t.End])), row, col})
	case KindString:
		s.feed(stmtToken{tokString, "'", row, col})
	case KindQuotedIdent:
		s.feed(stmtToken{tokIdent, string(buf[t.Start]), row, col})
	case KindPunct:
		switch buf[t.Start] {
		case '(':
			s.feed(stmtToken{tokOpen, "(", row, col})
		case ')':
			s.feed(stmtToken{tokClose, ")", row, col})
		default:
			s.feed(stmtToken{tokPunct, string(buf[t.Start]), row, col})
		}
	}
}

// StatementCutter is StatementAt's statement-leader rule for a caller that
// lexes its own token stream (Format Document's SQL layout): fed one token at
// a time, it reports each token that begins a statement. A leader whose role
// the token after it decides (WITH, UPDATE, ...) is reported once that token
// has been fed, so a report can name an earlier token than the last one fed.
//
// It knows only what StatementAt knows: an IF's body, ELSE, a block's END and
// a module body after AS are not cut (see StatementAt's caveats).
type StatementCutter struct {
	cut func(pos int)
	sp  stmtSplitter
}

// NewStatementCutter returns a cutter that calls cut with the pos of every
// token that begins a statement.
func NewStatementCutter(cut func(pos int)) *StatementCutter {
	c := &StatementCutter{cut: cut}
	c.Reset()
	return c
}

// Feed takes t, the next token Next began in ModeNormal in buf, and pos, the
// caller's name for it that cut reports. A ';' ends the statement, like a
// Reset; comments and newlines are ignored.
func (c *StatementCutter) Feed(buf []rune, t Token, pos int) {
	if t.Kind == KindPunct && buf[t.Start] == ';' {
		c.Reset()
		return
	}
	c.sp.feedLexed(buf, t, 0, pos)
}

// Reset forgets the statement in progress, as at a GO separator.
func (c *StatementCutter) Reset() {
	c.sp = stmtSplitter{cut: func(_, pos int) { c.cut(pos) }}
}

// StatementAt returns the trimmed [startRow,startCol]-[endRow,endCol] span of the
// T-SQL statement containing (row, col): what Ctrl+Enter selects, and so what
// the next F5 runs. ok is false when that statement is only white space, e.g. a
// blank line between two GO separators. In the gap between a ';' and the next
// statement, blank or a comment that ends the row, a cursor on the same row as
// the ';' is still at the statement it closes.
//
// Boundaries are ';', a "GO" batch separator line (IsGoSeparatorLine, the rule
// SplitBatches executes by), and a top-level (paren-depth zero) statementLeaders
// keyword, so scripts stacking statements with no ';' still split. Continuations
// (a UNION-chained SELECT, a CTE's main statement, INSERT ... SELECT/EXEC, a
// table hint's WITH (...), GRANT's permission list, an ALTER TABLE's own ALTER
// COLUMN/DROP CONSTRAINT and the rest listed on stmtSplitter) stay part of the
// statement. Next lexes the lines, so a boundary inside a literal, quoted
// identifier or comment is none.
//
// A missed boundary runs the statement after the cursor's too; a false one can
// cut a statement short into one that still parses (a DELETE losing its WHERE).
// Where the two conflict, over-split into a fragment that fails to parse.
//
// This is a lexical approximation, not a parser: a statement inside a module body
// (CREATE PROCEDURE ... AS ...) is split from the header, an IF from its body
// and both from the ELSE, a block's last statement from its END (fragments of
// their own, so the statement before them runs), and INSERT ... VALUES followed by a separate SELECT with no ';' is (rarely)
// missed.
func StatementAt(lines [][]rune, row, col int) (startRow, startCol, endRow, endCol int, ok bool) {
	return statementAt(lines, row, col, false)
}

// ClickedStatementAt is StatementAt for a mouse pick of the statement on a
// line (a triple-click or a line-number click), where the user points at a row
// rather than at a caret position between statements:
//   - ok is false on a row of only white space or a GO separator, so the click
//     picks nothing;
//   - a column in the row's indentation is the row's first non-blank, so the
//     statement on that row is picked, not the one above whose trailing gap
//     the indentation is.
//
// Ctrl+Enter keeps StatementAt, which selects the statement a caret on a blank
// line or in an indentation trails.
func ClickedStatementAt(lines [][]rune, row, col int) (startRow, startCol, endRow, endCol int, ok bool) {
	if row < 0 || row >= len(lines) {
		return 0, 0, 0, 0, false
	}
	lead := 0
	for lead < len(lines[row]) && unicode.IsSpace(lines[row][lead]) {
		lead++
	}
	if lead == len(lines[row]) {
		return 0, 0, 0, 0, false
	}
	return statementAt(lines, row, max(col, lead), true)
}

// statementAt is StatementAt; clicked adds ClickedStatementAt's GO row that picks
// nothing.
func statementAt(lines [][]rune, row, col int, clicked bool) (startRow, startCol, endRow, endCol int, ok bool) {
	type span struct{ sr, sc, er, ec int }
	var segments []span
	curRow, curCol := 0, 0

	// The splitter is reset at every ';'/GO boundary, since a boundary of
	// either kind always falls at paren depth 0 in valid SQL.
	var sp stmtSplitter
	cut := func(r, c int) {
		if r > curRow || (r == curRow && c > curCol) {
			segments = append(segments, span{curRow, curCol, r, c})
			curRow, curCol = r, c
		}
	}
	reset := func() { sp = stmtSplitter{cut: cut, cutBlocks: true} }
	reset()

	var st State
	for r, line := range lines {
		if st.Mode == ModeNormal && IsGoSeparatorLine(line) {
			if clicked && r == row {
				return 0, 0, 0, 0, false // its column 0 also ends the batch above
			}
			segments = append(segments, span{curRow, curCol, r, 0})
			curRow, curCol = r+1, 0
			reset()
			continue
		}
		for c := 0; ; {
			// A token resumed from the line above was fed where it began.
			fresh := st.Mode == ModeNormal
			var t Token
			t, st = Next(line, c, len(line), st)
			if t.Kind == KindEnd {
				break
			}
			c = t.End
			if !fresh {
				continue
			}
			if t.Kind == KindPunct && line[t.Start] == ';' {
				segments = append(segments, span{curRow, curCol, r, t.End})
				curRow, curCol = r, t.End
				reset()
				continue
			}
			sp.feedLexed(line, t, r, t.Start)
		}
		st = st.NextLine()
	}
	lastRow := len(lines) - 1
	segments = append(segments, span{curRow, curCol, lastRow, len(lines[lastRow])})

	cmp := func(r1, c1, r2, c2 int) int {
		switch {
		case r1 != r2:
			if r1 < r2 {
				return -1
			}
			return 1
		case c1 != c2:
			if c1 < c2 {
				return -1
			}
			return 1
		default:
			return 0
		}
	}

	// Adjacent segments share a boundary point, so a cursor exactly there matches
	// both; take the last so it resolves to the statement the cursor is at the
	// start of (Home, or a click on its first line), not the one it trails.
	found := -1
	for i, sg := range segments {
		if cmp(row, col, sg.sr, sg.sc) >= 0 && cmp(row, col, sg.er, sg.ec) <= 0 {
			found = i
		}
	}
	if found < 0 {
		return 0, 0, 0, 0, false
	}
	sg := segments[found]
	startRow, startCol, endRow, endCol, ok = trimStatementRange(lines, sg.sr, sg.sc, sg.er, sg.ec)
	if found > 0 {
		// The gap after a ';': on the same row the cursor is at the end of the
		// statement it closes, where typing it leaves the caret. A comment there
		// was picked instead, or the comment heading the next statement.
		if pr := segments[found-1]; pr.er == row && pr.er == sg.sr && pr.ec == sg.sc &&
			(!ok || (pr.ec > 0 && lines[row][pr.ec-1] == ';' && noCodeFrom(lines[row], pr.ec))) {
			return trimStatementRange(lines, pr.sr, pr.sc, pr.er, pr.ec)
		}
	}
	return startRow, startCol, endRow, endCol, ok
}

// noCodeFrom reports whether line, in normal state at col, holds only white
// space and comments from there on.
func noCodeFrom(line []rune, col int) bool {
	var st State
	for {
		var t Token
		t, st = Next(line, col, len(line), st)
		if t.Kind == KindEnd {
			return true
		}
		if t.Kind != KindComment {
			return false
		}
		col = t.End
	}
}

// trimStatementRange trims leading and trailing whitespace (blank lines
// included) from [sr,sc]-[er,ec], so the selection wraps the statement's text
// rather than the separator whitespace next to it. ok is false if nothing but
// whitespace remains.
func trimStatementRange(lines [][]rune, sr, sc, er, ec int) (int, int, int, int, bool) {
	for {
		if sr > er || (sr == er && sc >= ec) {
			return 0, 0, 0, 0, false
		}
		if sc >= len(lines[sr]) {
			sr++
			sc = 0
			continue
		}
		if unicode.IsSpace(lines[sr][sc]) {
			sc++
			continue
		}
		break
	}
	for {
		if sr > er || (sr == er && sc >= ec) {
			return 0, 0, 0, 0, false
		}
		if ec == 0 {
			er--
			ec = len(lines[er])
			continue
		}
		if unicode.IsSpace(lines[er][ec-1]) {
			ec--
			continue
		}
		break
	}
	return sr, sc, er, ec, true
}
