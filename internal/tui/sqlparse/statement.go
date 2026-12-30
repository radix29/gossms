package sqlparse

import (
	"slices"
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// ---------------------------------------------------------------------------
// Statement bounds: where the DML statement the cursor is in begins and ends
// ---------------------------------------------------------------------------

// DMLStatementStarts scans tokens (depth-tracked from their own start, since a
// ';'/GO boundary falls outside any paren in valid SQL) and returns, ascending,
// the offset of every top-level WITH, FROM-first query or sqltext.IsDMLLeader
// keyword that begins a new statement rather than continuing the current one:
//   - a SELECT chained onto the previous clause by UNION[ ALL]/EXCEPT/INTERSECT
//     is the same statement
//   - the first top-level SELECT after WITH, or after an INSERT with no
//     intervening VALUES or EXEC, is that statement's own main query/source
//     (CTE's SELECT, INSERT ... SELECT); only WITH/INSERT itself is the
//     boundary. An INSERT ... VALUES has no such SELECT to suppress, so a
//     separate SELECT stacked right after it with no ';' is (rarely) missed
//     (known limitation)
//   - an INSERT, UPDATE, DELETE or MERGE right after a CTE list is the WITH's
//     main statement, and an INSERT there still takes its own source query
//   - a FROM-first query's trailing SELECT continues its table sources
//   - an INSERT, UPDATE or DELETE right after THEN is a MERGE action, and a
//     MERGE after INNER/OUTER/LEFT/RIGHT/FULL is a join hint
//   - a DELETE or UPDATE after a foreign key's ON is its action ("REFERENCES
//     t (a) ON DELETE CASCADE"), and a WITH before CHECK or NOCHECK is ALTER
//     TABLE's, one before ROLLBACK ALTER DATABASE's, one before DEFAULT_SCHEMA,
//     or in a CREATE or ALTER before LOGIN and the like, a user's options, one
//     before SCHEMABINDING and its kin a module's, and one in a CREATE or
//     UPDATE STATISTICS its options ("WITH FULLSCAN")
//   - a WITH directly followed by '(' is a table hint ("t WITH (NOLOCK)") or a
//     rowset function's column list ("OPENJSON(@j) WITH (a int)"), never a CTE,
//     which names itself first; a WITH that is the last token is undecided and
//     not reported
//
// Combined with the ';'/GO boundaries PrefixCache and NarrowStatementForward
// apply, this narrows FROM-scope/clause analysis to the statement under the
// cursor even when statements sit back to back with no ';'.
func DMLStatementStarts(tokens []Token) []int {
	var starts []int
	var s dmlSplitter
	for _, t := range tokens {
		if st, ok := s.feed(t); ok {
			starts = append(starts, st.Start)
		}
	}
	return starts
}

// dmlSplitter is DMLStatementStarts' state machine, fed one token at a time so
// a forward scan can stop at the first statement start instead of tokenizing
// everything after the cursor (see NarrowStatementForward).
type dmlSplitter struct {
	depth                   int
	prevKeyword, prevPrevKw string
	pendingMainSelect       bool
	pendingFromSelect       bool
	started                 bool
	prevToken               Token
	fromSeen, querySource   bool
	systemTime              bool
	security, securityTail  bool
	securityOn              bool
	securityWord            Token
	securityPending         bool

	// with is a top-level WITH whose role the token after it decides: a '('
	// makes it a hint or a WITH column list, anything else a CTE clause.
	with        Token
	withPending bool

	// optionsWith is set in a CREATE or UPDATE STATISTICS, a BACKUP or RESTORE
	// DATABASE or LOG, a CREATE or ALTER FULLTEXT, and in a module's header (CREATE or ALTER PROC,
	// FUNCTION, VIEW, TRIGGER) up to its AS or its WITH: a WITH there followed
	// by an option word (withOptionWords) takes options (FULLSCAN,
	// SCHEMABINDING, EXECUTE AS, REPLACE), not a CTE.
	optionsWith bool

	// moduleHeader is set when optionsWith is a module header's: the AS after
	// its options begins the body ("WITH SCHEMABINDING AS (SELECT ...)").
	moduleHeader bool

	// optionCTE is set after a WITH and an option word outside a module's
	// header, until the token that settles them: an AS, straight after the
	// word or after its one group, makes the word a CTE's name ("WITH NAME
	// (a) AS (...)"), as no option there is followed by one.
	optionCTE bool

	// restore is set from RESTORE's second word to its own FROM, which names
	// the backup (FROM DISK, FROM DATABASE_SNAPSHOT) and starts no query.
	restore bool

	// references is set from a top-level REFERENCES to the next statement: an
	// ON there comes before an action. A SET that is no action's own ends it
	// ("SET NOCOUNT ON" and a DELETE below).
	references bool

	// cteList is set from a CTE clause's WITH to its main statement; cteBody
	// while the last top-level group was an "AS ( ... )", the only thing that
	// main statement can follow. EXEC ... WITH RESULT SETS ((...)) and ALTER
	// TABLE ... WITH CHECK ADD ... CHECK (...) look like a CTE clause up to
	// there, and a DML verb after them is a statement of its own.
	cteList, cteBody bool

	// topArg follows a top-level TOP clause: topAfter right after TOP,
	// topParen inside its "(n)", topDone once its count (and a PERCENT) ended.
	// withTies marks a pending WITH there, tiesAs its TIES (1) and AS (2).
	topArg, tiesAs int
	withTies       bool
}

const (
	topAfter = iota + 1
	topParen
	topDone
)

// feed advances the splitter past t and reports the token that begins a new
// statement, if any. Usually t itself, but a WITH is reported one token late,
// when the next token shows what it is, or at the AS when that token is an
// option word naming a CTE (optionCTE). A token that would start a statement
// right after such a WITH (no valid script has one) continues the WITH's.
func (s *dmlSplitter) feed(t Token) (Token, bool) {
	if s.securityPending {
		s.securityPending = false
		if !t.Quoted && slices.Contains(securityPermissionStarts, strings.ToUpper(t.Text)) {
			leader := s.securityWord
			s.security, s.securityTail = true, false
			s.securityOn, s.references = false, false
			s.started, s.fromSeen, s.querySource = true, false, false
			s.pendingMainSelect, s.pendingFromSelect = false, false
			s.prevKeyword, s.prevPrevKw = strings.ToUpper(leader.Text), ""
			s.advance(t)
			return leader, true
		}
	}
	if s.withPending {
		s.withPending = false
		withTies := s.withTies
		s.withTies = false
		if s.security && !t.Quoted && strings.EqualFold(t.Text, "GRANT") {
			s.advance(t)
			return Token{}, false
		}
		userOption := isWord(t, "DEFAULT_SCHEMA", "DEFAULT_DATABASE", "DEFAULT_LANGUAGE", "CHECK_POLICY", "CHECK_EXPIRATION") ||
			(s.prevPrevKw == "CREATE" || s.prevPrevKw == "ALTER") && isWord(t, "LOGIN", "NAME", "PASSWORD", "SID", "CREDENTIAL")
		if s.optionsWith && isWord(t, withOptionWords...) {
			s.optionCTE = !s.moduleHeader && !isWord(t, "EXECUTE", "EXEC")
			s.optionsWith, s.restore = false, false // a RESTORE's FROM comes before its WITH
			s.advance(t)
			return Token{}, false
		}
		s.optionsWith, s.restore = false, false
		// After a TOP count, WITH TIES: a CTE so named only with "AS (" next
		// (tiesAs), a half-typed one with AS next (optionCTE). A keyword names
		// no CTE.
		if withTies && isWord(t, "TIES") {
			s.tiesAs = 1
			s.advance(t)
			return Token{}, false
		}
		ties := withTies && t.Kind == TokenKeyword
		if withTies && t.Kind == TokenIdent && !t.Quoted && strings.HasPrefix("TIES", strings.ToUpper(t.Text)) {
			s.optionCTE = true
			s.advance(t)
			return Token{}, false
		}
		if t.Kind != TokenParenOpen && !isWord(t, "CHECK", "NOCHECK", "ROLLBACK") && !userOption && !ties {
			return s.beginCTE(t), true
		}
	}
	if s.tiesAs > 0 {
		switch stage := s.tiesAs; {
		case stage == 1 && isWord(t, "AS"):
			s.tiesAs = 2
			s.advance(t)
			return Token{}, false
		case stage == 2 && t.Kind == TokenParenOpen:
			s.tiesAs = 0
			return s.beginCTE(t), true
		default:
			s.tiesAs = 0
		}
	}
	if s.optionCTE && s.depth == 0 {
		switch {
		case isWord(t, "AS"):
			s.optionCTE = false
			return s.beginCTE(t), true
		case t.Kind != TokenParenOpen || s.prevToken.Kind == TokenParenClose:
			s.optionCTE = false
		}
	}
	after := s.prevToken
	if s.advance(t) {
		s.optionsWith, s.restore = false, false
		return t, true
	}
	switch {
	case !s.security && isWord(after, "RESTORE") && s.depth == 0 &&
		isWord(t, "DATABASE", "LOG", "HEADERONLY", "FILELISTONLY", "LABELONLY", "VERIFYONLY", "REWINDONLY", "MASTER", "SERVICE"):
		s.optionsWith, s.moduleHeader, s.restore = true, false, true // not a column named Restore
	case !s.security && (isWord(t, "STATISTICS") && isWord(after, "CREATE", "UPDATE") ||
		isWord(t, "PROC", "PROCEDURE", "FUNCTION", "VIEW", "TRIGGER") && isWord(after, "CREATE", "ALTER") ||
		isWord(t, "FULLTEXT") && isWord(after, "CREATE", "ALTER") ||
		isWord(t, "DATABASE", "LOG") && isWord(after, "BACKUP")):
		s.optionsWith = true // not GRANT CREATE VIEW's or BACKUP DATABASE's
		s.moduleHeader = !isWord(t, "STATISTICS", "FULLTEXT", "DATABASE", "LOG")
	case s.depth == 0 && (isWord(t, "CREATE", "ALTER", "DROP") ||
		isWord(t, "AS") && !strings.HasPrefix(after.Text, "@") && !isWord(after, "EXECUTE", "EXEC")):
		s.optionsWith, s.restore = false, false // the next statement, or the module's body (not a parameter's AS or EXECUTE AS)
	}
	return Token{}, false
}

// beginCTE starts a CTE clause at the last WITH and advances past t, the token
// that showed it is one, returning the WITH. advance may overwrite s.with (t
// can be another WITH) and may set a WITH pending; t continues this statement
// either way.
func (s *dmlSplitter) beginCTE(t Token) Token {
	with := s.with
	s.pendingMainSelect = true
	s.pendingFromSelect = false
	s.cteList, s.cteBody = true, false
	s.started, s.references = true, false
	s.fromSeen, s.querySource = false, true
	s.security = false
	s.advance(t)
	s.withPending = false
	return with
}

// joinHintPrefixes are the keywords a MERGE join hint follows ("INNER MERGE
// JOIN", "LEFT OUTER MERGE JOIN", "FULL MERGE JOIN").
var joinHintPrefixes = map[string]bool{"INNER": true, "OUTER": true, "LEFT": true, "RIGHT": true, "FULL": true}

// withOptionWords start an option after a WITH dmlSplitter.optionsWith
// covers. Only they do: the splitter sees no ';', so a CTE after one of those
// statements must still read as a CTE. One named like an option is told by its
// AS (dmlSplitter.optionCTE).
var withOptionWords = []string{
	"FULLSCAN", "SAMPLE", "RESAMPLE", "NORECOMPUTE", "INCREMENTAL", "MAXDOP", "PERSIST_SAMPLE_PERCENT",
	"AUTO_DROP", "STATS_STREAM", "ROWCOUNT", "PAGECOUNT", "ALL", "COLUMNS", "INDEX",
	"ENCRYPTION", "RECOMPILE", "EXECUTE", "EXEC", "SCHEMABINDING", "VIEW_METADATA", "NATIVE_COMPILATION",
	"INLINE", "RETURNS", "CALLED",
	// Full-text catalogs and indexes.
	"CHANGE_TRACKING", "STOPLIST", "SEARCH", "NO", "ACCENT_SENSITIVITY",
	// BACKUP and RESTORE.
	"REPLACE", "RECOVERY", "NORECOVERY", "STANDBY", "MOVE", "FILE", "STATS", "CHECKSUM", "NO_CHECKSUM",
	"CONTINUE_AFTER_ERROR", "STOP_ON_ERROR", "PARTIAL", "RESTRICTED_USER", "KEEP_REPLICATION", "KEEP_CDC",
	"ENABLE_BROKER", "NEW_BROKER", "ERROR_BROKER_CONVERSATIONS", "STOPAT", "STOPATMARK", "STOPBEFOREMARK",
	"FILESTREAM", "CREDENTIAL", "BLOCKSIZE", "BUFFERCOUNT", "MAXTRANSFERSIZE", "REWIND", "NOREWIND",
	"UNLOAD", "NOUNLOAD", "MEDIANAME", "MEDIAPASSWORD", "PASSWORD", "LOADHISTORY", "DBO_ONLY",
	"COMPRESSION", "NO_COMPRESSION", "INIT", "NOINIT", "FORMAT", "NOFORMAT", "COPY_ONLY", "DIFFERENTIAL",
	"DESCRIPTION", "NAME", "EXPIREDATE", "RETAINDAYS", "SKIP", "NOSKIP", "NO_TRUNCATE", "MEDIADESCRIPTION",
}

var securityPermissionStarts = []string{
	"ALL", "ADMINISTER", "ALTER", "AUTHENTICATE", "BACKUP", "CHECKPOINT",
	"CONNECT", "CONTROL", "CREATE", "DELETE", "EXECUTE", "EXTERNAL", "GRANT", "IMPERSONATE",
	"INSERT", "KILL", "RECEIVE", "REFERENCES", "SELECT", "SEND", "SHOWPLAN",
	"SHUTDOWN", "SUBSCRIBE", "TAKE", "UNMASK", "UNSAFE", "UPDATE", "VIEW",
}

// advance is feed for every token but the one after a pending WITH's verdict.
func (s *dmlSplitter) advance(t Token) bool {
	prev := s.prevToken
	temporalFrom := s.systemTime
	s.systemTime = !prev.Quoted && strings.EqualFold(prev.Text, "FOR") &&
		!t.Quoted && strings.EqualFold(t.Text, "SYSTEM_TIME")
	s.prevToken = t
	top := s.topArg
	switch {
	case top == topParen:
		if t.Kind == TokenParenClose && s.depth == 1 {
			s.topArg = topDone
		}
	case top == topAfter && t.Kind == TokenParenOpen && s.depth == 0:
		s.topArg = topParen
	case top == topAfter && t.Kind == TokenIdent,
		top == topDone && isWord(t, "PERCENT"):
		s.topArg = topDone
	default:
		s.topArg = 0
	}
	switch t.Kind {
	case TokenParenOpen:
		if s.depth == 0 && prev.Kind == TokenKeyword && prev.Text == "AS" {
			s.pendingFromSelect = false // WINDOW name AS (...)
		}
		if s.depth == 0 {
			s.cteBody = prev.Kind == TokenKeyword && prev.Text == "AS"
		}
		s.depth++
		return false
	case TokenParenClose:
		if s.depth > 0 {
			s.depth--
		}
		return false
	}
	if s.depth != 0 {
		return false
	}
	word := strings.ToUpper(t.Text)
	if !t.Quoted && prev.Kind != TokenDot && (word == "GRANT" || word == "DENY" || word == "REVOKE") &&
		!(s.security && (strings.EqualFold(prev.Text, "WITH") || strings.EqualFold(prev.Text, "REVOKE"))) {
		s.securityWord, s.securityPending = t, true
		return false
	}
	if s.security {
		if !t.Quoted && word == "ON" {
			s.securityOn = true
		}
		recipient := !s.securityTail && !t.Quoted && (word == "TO" || word == "FROM")
		if recipient {
			s.securityTail = true
		}
		if s.securityTail && !t.Quoted && word == "WITH" {
			s.with, s.withPending = t, true
			return false
		}
		if !s.securityTail || recipient || !sqltext.IsDMLLeader(word) && !sqltext.EndsDML(word) && word != "FROM" {
			return false
		}
		s.security = false
	}
	if !prev.Quoted && strings.EqualFold(prev.Text, "FOR") && !t.Quoted &&
		(strings.EqualFold(t.Text, "JSON") || strings.EqualFold(t.Text, "XML")) {
		s.pendingFromSelect = false
	}
	if t.Kind != TokenKeyword {
		return false
	}
	switch t.Text {
	case "REFERENCES":
		s.references = true
	case "SET":
		s.references = s.references && (s.prevKeyword == "DELETE" || s.prevKeyword == "UPDATE")
	case "DELETE", "UPDATE":
		if s.references && isKeyword(prev, "ON") {
			s.prevPrevKw, s.prevKeyword = s.prevKeyword, t.Text
			return false
		}
	}
	if sqltext.EndsDML(t.Text) {
		s.references = false
	}
	continuesUnion := s.prevKeyword == "UNION" || s.prevKeyword == "EXCEPT" || s.prevKeyword == "INTERSECT" ||
		(s.prevKeyword == "ALL" && s.prevPrevKw == "UNION")
	cteMain := s.cteList && s.cteBody && prev.Kind == TokenParenClose
	if t.Text == "FROM" || sqltext.IsDMLLeader(t.Text) || sqltext.EndsDML(t.Text) {
		s.cteList = false
	}
	switch t.Text {
	case "WHERE", "GROUP", "HAVING", "QUALIFY", "ORDER":
		s.pendingFromSelect = false
	case "UNION", "EXCEPT", "INTERSECT":
		s.fromSeen, s.pendingFromSelect = false, false
	}
	starts := false
	switch {
	case t.Text == "FROM":
		if temporalFrom || (s.prevKeyword == "DISTINCT" && (s.prevPrevKw == "IS" || s.prevPrevKw == "NOT")) {
			break
		}
		if s.prevKeyword == "CREATE" || s.restore {
			// CREATE TYPE s.n FROM base_type: an alias type's base, not a
			// FROM-first query (TYPE and the name are not keywords); nor is
			// a RESTORE's FROM DISK or FROM DATABASE_SNAPSHOT.
			s.restore = false
			break
		}
		starts = !s.started || (s.fromSeen && s.querySource)
		if starts || continuesUnion || s.pendingMainSelect {
			s.pendingMainSelect = false
			s.pendingFromSelect, s.querySource = true, true
		}
		s.fromSeen = true
	case t.Text == "VALUES", t.Text == "EXEC", t.Text == "EXECUTE":
		// INSERT ... VALUES and INSERT ... EXEC have no main SELECT to
		// wait for, so the next top-level SELECT is a statement of its own.
		s.pendingMainSelect, s.pendingFromSelect = false, false
		s.started, s.fromSeen, s.querySource = false, false, false
	case t.Text == "WITH":
		s.with, s.withPending, s.withTies = t, true, top == topDone
	case t.Text == "TOP":
		s.topArg = topAfter
	case sqltext.IsDMLLeader(t.Text):
		switch {
		case t.Text == "SELECT" && (s.pendingMainSelect || s.pendingFromSelect):
			s.pendingMainSelect, s.pendingFromSelect = false, false
		case t.Text == "SELECT" && continuesUnion:
			// UNION-chain continuation of the same statement.
		case s.prevKeyword == "THEN":
			// MERGE's "WHEN MATCHED THEN UPDATE SET ..." action, part of the MERGE
			// (sqltext's splitter makes the same call). A CASE's THEN is followed by
			// an expression, where a leader can only sit inside parentheses.
		case t.Text == "MERGE" && joinHintPrefixes[s.prevKeyword]:
			// "INNER MERGE JOIN": a join hint, not a MERGE statement.
		default:
			starts = !cteMain
			s.pendingMainSelect = t.Text == "INSERT"
			s.pendingFromSelect = false
			s.fromSeen = false
			s.querySource = t.Text == "SELECT" || t.Text == "INSERT"
		}
	}
	s.started = s.started || starts
	s.references = s.references && !starts
	s.prevPrevKw = s.prevKeyword
	s.prevKeyword = t.Text
	return starts
}

// NarrowToDMLStatement tightens [batchStart, batchEnd), the ';'/GO-delimited
// boundaries ScanPrefix/statementEndOffset computed, to the DML statement
// containing upTo, using DMLStatementStarts on tokens (which must span the same
// range so depth tracking starts at 0).
//
// Only tests call it: it is the oracle NarrowStatementForward is checked against
// (statement_forward_test.go) and internal/tui's completion tests' composition.
func NarrowToDMLStatement(tokens []Token, batchStart, batchEnd, upTo int) (start, end int) {
	start, end = batchStart, batchEnd
	for _, off := range DMLStatementStarts(tokens) {
		switch {
		case off <= upTo && off > start:
			start = off
		case off > upTo && off < end:
			return start, off // ascending order: first hit is the closest
		}
	}
	return start, end
}

// NarrowStatementForward is a ';'/GO end scan, TokenizeRange and
// NarrowToDMLStatement (the reference composition in statement_forward_test.go)
// in one bounded pass. prefix holds the tokens of [batchStart, upTo) as
// ScanPrefix returns them; the forward half is lexed from from (upTo, or just
// past a bracket identifier the cursor sits in) and stops at the first top-level
// ';', the next "GO" line below cursorRow, or the first keyword after upTo that
// starts a new statement. It returns the cursor's statement bounds and the
// forward tokens in [from, end).
//
// Stopping at the next statement is the point: in a script that ends no
// statement with ';', a ';'/GO scan lexes everything below the cursor (200-250 ms
// and 53 MB per keystroke on a 20k-line script). The leader test is
// DMLStatementStarts' own, seeded with the prefix, so a SELECT continuing an
// INSERT, WITH or UNION before the cursor still continues it.
func NarrowStatementForward(lines [][]rune, buf []rune, cursorRow, batchStart, from, upTo int, prefix []Token) (start, end int, tail []Token) {
	start, end = batchStart, len(buf)
	var s dmlSplitter
	routineDefinition, controlBody := false, false
	caseDepth := 0
	feed := func(t Token) (Token, bool) {
		word := strings.ToUpper(t.Text)
		if s.depth == 0 && !t.Quoted {
			prev := strings.ToUpper(s.prevToken.Text)
			switch word {
			case "CREATE", "ALTER":
				routineDefinition = false
			case "PROC", "PROCEDURE", "FUNCTION", "TRIGGER":
				routineDefinition = !s.prevToken.Quoted && (prev == "CREATE" || prev == "ALTER")
			case "CASE":
				caseDepth++
			case "IF", "WHILE", "ELSE":
				controlBody = caseDepth == 0
			case "END":
				if caseDepth > 0 {
					caseDepth--
				} else {
					controlBody = false
					s.security = false
				}
			}
			bodyStart := controlBody || !s.prevToken.Quoted && (prev == "BEGIN" || routineDefinition && prev == "AS")
			headerPrev := s.prevToken
			if bodyStart {
				headerPrev = Token{}
			}
			if slices.Contains([]string{"GRANT", "DENY", "REVOKE"}, word) &&
				(securityLineLeader(buf, t.Start) || bodyStart) &&
				securityHeaderStart(buf, headerPrev, t) &&
				!(s.security && (strings.EqualFold(s.prevToken.Text, "WITH") || strings.EqualFold(s.prevToken.Text, "REVOKE"))) {
				controlBody, routineDefinition = false, false
				s.security, s.securityTail, s.securityOn, s.securityPending = true, false, false, false
				s.references = false
				s.started, s.fromSeen, s.querySource = true, false, false
				s.pendingMainSelect, s.pendingFromSelect = false, false
				s.prevToken, s.prevKeyword, s.prevPrevKw = t, word, ""
				return t, true
			}
			if sqltext.IsDMLLeader(word) || word == "EXEC" || word == "EXECUTE" {
				controlBody = false
			}
			if s.security && !s.securityTail && s.securityOn && sqltext.IsDMLLeader(word) && securityLineLeader(buf, t.Start) &&
				!strings.EqualFold(s.prevToken.Text, "ON") {
				s.security = false
			}
		}
		return s.feed(t)
	}
	for _, t := range prefix {
		if st, ok := feed(t); ok && st.Start <= upTo && st.Start > start {
			start = st.Start
		}
	}
	tail = make([]Token, 0, 64)
	seen := 0
	found := false
	// scan feeds the tokens lexed since the last call, stopping at the first
	// one that ends the cursor's statement.
	scan := func() {
		for ; seen < len(tail) && !found; seen++ {
			t := tail[seen]
			st, leader := feed(t)
			switch {
			case leader && st.Start <= upTo:
				if st.Start > start {
					start = st.Start
				}
			case leader:
				end, found = st.Start, true
			case t.Start > upTo && s.depth == 0 && (!s.security || s.securityTail) &&
				t.Kind == TokenKeyword && sqltext.EndsDML(t.Text):
				end, found = t.Start, true
			}
		}
	}
	r := lexSQL(buf, from, len(buf), true, &tail,
		goScan{lo: OffsetForCursor(lines, cursorRow+1, 0), hi: len(buf)}, nil,
		func(_, goNext int) bool {
			scan()
			return found || goNext >= 0
		})
	scan()
	if !found {
		end = r.boundary
		if r.firstGo >= 0 && r.firstGo < end {
			end = r.firstGo
		}
	}
	for i, t := range tail {
		if t.Start >= end {
			tail = tail[:i]
			break
		}
	}
	return start, end, tail
}

func securityLineLeader(buf []rune, at int) bool {
	start := at
	for start > 0 && buf[start-1] != '\n' {
		start--
	}

	for start <= at {
		tok, _ := sqltext.Next(buf, start, len(buf), sqltext.State{})
		if tok.Start == at {
			return true
		}
		if tok.Kind != sqltext.KindComment || tok.End <= start {
			return false
		}
		start = tok.End
	}
	return false
}

func securityHeaderStart(buf []rune, prev, verb Token) bool {
	if prev.Kind == TokenComma || prev.Kind == TokenDot || prev.Kind == TokenParenOpen {
		return false
	}
	if !prev.Quoted && slices.Contains([]string{"SELECT", "AS", "SET", "WHERE", "HAVING", "QUALIFY",
		"ON", "BY", "AND", "OR", "NOT", "WHEN", "THEN", "ELSE"}, strings.ToUpper(prev.Text)) {
		at := prev.Start + len([]rune(prev.Text))
		for at < verb.Start {
			tok, _ := sqltext.Next(buf, at, verb.Start, sqltext.State{})
			if tok.Kind == sqltext.KindEnd {
				return false
			}
			at = tok.End
			if tok.Kind != sqltext.KindComment && tok.Kind != sqltext.KindNewline {
				break
			}
		}
	}
	at := verb.Start + len([]rune(verb.Text))
	for at < len(buf) {
		tok, _ := sqltext.Next(buf, at, len(buf), sqltext.State{})
		if tok.Kind == sqltext.KindEnd {
			return true
		}
		at = tok.End
		if tok.Kind == sqltext.KindComment || tok.Kind == sqltext.KindNewline {
			continue
		}
		if tok.Kind != sqltext.KindWord {
			return false
		}
		word := strings.ToUpper(string(buf[tok.Start:tok.End]))
		if word == "END" || word == "ELSE" {
			return true
		}
		return slices.ContainsFunc(securityPermissionStarts, func(start string) bool {
			return strings.HasPrefix(start, word)
		})
	}
	return true
}
