package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// statementFollowChoices completes the fixed words that follow a statement's
// leading keyword or a set operator, positions the clause analysis knows
// nothing about: COMMIT TRAN, TRUNCATE TABLE, WAITFOR DELAY, MERGE INTO,
// UNION ALL SELECT, and the statement a WITH's common table expressions
// lead into. sourceComplete is false only where a table name may follow
// directly (MERGE dbo.t), so the catalog still answers there.
func statementFollowChoices(tokens []sqlparse.Token, fabric bool) (choices []string, sourceComplete, ok bool) {
	n := len(tokens)
	if n == 0 {
		return nil, false, false
	}
	last := tokens[n-1]
	switch {
	case keywordIs(last, "UNION"):
		if fabric {
			return []string{"ALL", "SELECT", "FROM"}, true, true
		}
		return []string{"ALL", "SELECT"}, true, true
	case keywordIs(last, "EXCEPT"), keywordIs(last, "INTERSECT"),
		keywordIs(last, "ALL") && n >= 2 && keywordIs(tokens[n-2], "UNION"):
		if fabric {
			return []string{"SELECT", "FROM"}, true, true
		}
		return []string{"SELECT"}, true, true
	case n >= 4 && keywordIs(tokens[0], "WITH") && last.Kind == sqlparse.TokenParenClose && keywordIs(tokens[n-2], "AS") &&
		!slices.ContainsFunc(tokens[1:n-1], func(tok sqlparse.Token) bool {
			// Still in the CTE list: a WINDOW w AS (…) of the main query also ends
			// "AS )", whose query may be FROM-first.
			return keywordIs(tok, "SELECT") || keywordIs(tok, "INSERT") || keywordIs(tok, "UPDATE") ||
				keywordIs(tok, "DELETE") || keywordIs(tok, "MERGE") || keywordIs(tok, "FROM")
		}):
		if fabric {
			return []string{"SELECT", "FROM", "INSERT", "UPDATE", "DELETE", "MERGE"}, true, true
		}
		return []string{"SELECT", "INSERT", "UPDATE", "DELETE", "MERGE"}, true, true
	}
	if head, columns, hinted := insertHead(tokens); head {
		if fabric {
			return []string{"SELECT", "FROM", "VALUES"}, true, true
		}
		choices := []string{"SELECT", "VALUES", "EXEC", "OUTPUT"}
		if !columns {
			choices = append(choices, "DEFAULT VALUES") // Msg 156 after a column list
		}
		if !columns && !hinted {
			choices = append(choices, "WITH") // INSERT t WITH (TABLOCK)
		}
		return choices, true, true
	}
	if n != 1 {
		return nil, false, false
	}
	switch {
	case keywordIs(last, "COMMIT"), keywordIs(last, "ROLLBACK"):
		return append([]string{"TRAN", "TRANSACTION"}, statementKeywordChoices(fabric)...), true, true
	case keywordIs(last, "SAVE") && !fabric:
		return []string{"TRAN", "TRANSACTION"}, true, true
	case keywordIs(last, "TRUNCATE"):
		return []string{"TABLE"}, true, true
	case keywordIs(last, "WAITFOR"):
		return []string{"DELAY", "TIME"}, true, true
	case keywordIs(last, "MERGE"):
		return []string{"INTO"}, false, true
	}
	return nil, false, false
}

// setOperandChoices answers a query block that starts right after a set
// operator, as statementFollowChoices does there, with the tokens through the
// operator; ok is false elsewhere.
func setOperandChoices(tokens []sqlparse.Token, start int, fabric bool) ([]string, []sqlparse.Token, bool) {
	n := 0
	for n < len(tokens) && tokens[n].Start < start {
		n++
	}
	if n == 0 {
		return nil, nil, false
	}
	if !endsInSetOperator(tokens[:n]) {
		return nil, nil, false
	}
	choices, _, ok := statementFollowChoices(tokens[:n], fabric)
	return choices, tokens[:n], ok
}

// endsInSetOperator reports UNION [ALL], EXCEPT or INTERSECT as the last of
// tokens.
func endsInSetOperator(tokens []sqlparse.Token) bool {
	n := len(tokens)
	if n == 0 {
		return false
	}
	last := tokens[n-1]
	return keywordIs(last, "UNION") || keywordIs(last, "EXCEPT") || keywordIs(last, "INTERSECT") ||
		keywordIs(last, "ALL") && n >= 2 && keywordIs(tokens[n-2], "UNION")
}

// operandParen reports whether the '(' at tokens[open] opens an operand of a
// set operator ("SELECT 1 UNION ("), the statement or an object's body
// (opensQueryBody), where only a query fits, the parentheses around it
// skipped. nested says it is inside others.
func operandParen(tokens []sqlparse.Token, open int, objectType string) (nested, ok bool) {
	at := open
	for at > 0 && tokens[at-1].Kind == sqlparse.TokenParenOpen {
		at--
	}
	depth := 0
	for _, tok := range tokens[:open] {
		switch tok.Kind {
		case sqlparse.TokenParenOpen:
			depth++
		case sqlparse.TokenParenClose:
			depth--
		}
	}
	return depth > 0, at == 0 || endsInSetOperator(tokens[:at]) || opensQueryBody(tokens[:at], objectType)
}

// opensQueryBody reports header, a CREATE or ALTER of an objectType, as whole
// up to its query: a view's or procedure's AS, an inline function's RETURN.
func opensQueryBody(header []sqlparse.Token, objectType string) bool {
	if len(header) == 0 {
		return false
	}
	last := len(header) - 1
	switch objectType {
	case "VIEW", "PROCEDURE":
		// The body's AS is the first but for "@a AS int" and "EXECUTE AS"; a
		// later one is a CTE's.
		for i, tok := range header {
			if keywordIs(tok, "AS") && i > 0 && !sqlparse.HasSigil(header[i-1].Text) &&
				!keywordIs(header[i-1], "EXECUTE") && !keywordIs(header[i-1], "EXEC") {
				return i == last
			}
		}
	case "FUNCTION":
		return keywordIs(header[last], "RETURN") && viewQuery(header, objectType)
	}
	return false
}

// viewQuery reports whether the query of the objectType tokens create is a
// view's or an inline function's (RETURNS TABLE): it ends as a subquery does.
func viewQuery(tokens []sqlparse.Token, objectType string) bool {
	if objectType != "FUNCTION" {
		return objectType == "VIEW"
	}
	returns := slices.IndexFunc(tokens, func(tok sqlparse.Token) bool { return keywordIs(tok, "RETURNS") })
	return returns >= 0 && returns+1 < len(tokens) && keywordIs(tokens[returns+1], "TABLE")
}

// viewQueryChoices drops from items what the query of a view or an inline
// function refuses: FOR BROWSE, FOR JSON|XML after a set operator (Msg 1086),
// and those and ORDER BY after a parenthesized operand (Msg 156). The
// statement's tokens begin at the query's SELECT, so the header is read from
// the batch, and only where one of these is offered.
func viewQueryChoices(pos *completionPosition, items []editor.CompletionItem) []editor.CompletionItem {
	refusable := func(item editor.CompletionItem) bool {
		switch item.Label {
		case "ORDER BY", "FOR JSON", "FOR XML", "FOR BROWSE", "BROWSE":
			return true
		}
		return false
	}
	if !slices.ContainsFunc(items, refusable) {
		return items
	}
	tokens := batchObjectTokens(pos.buf, pos.pre, pos.at, "VIEW", "FUNCTION")
	_, objectType, _ := ddlCompletionTarget(tokens, pos.at)
	if !viewQuery(tokens, objectType) {
		return items
	}
	_, operand, _ := parenOperandChoices(tokens, pos.at, objectType, false)
	set := operand || afterSetOperator(tokens)
	return slices.DeleteFunc(items, func(item editor.CompletionItem) bool {
		switch item.Label {
		case "ORDER BY":
			return operand
		case "FOR JSON", "FOR XML":
			return set
		}
		return refusable(item)
	})
}

// afterSetOperator reports a set operator in the innermost parentheses open
// at the end of tokens.
func afterSetOperator(tokens []sqlparse.Token) bool {
	depth := 0
	for i := len(tokens) - 1; i >= 0 && depth >= 0; i-- {
		switch tokens[i].Kind {
		case sqlparse.TokenParenClose:
			depth++
		case sqlparse.TokenParenOpen:
			depth--
		default:
			if depth == 0 && endsInSetOperator(tokens[:i+1]) {
				return true
			}
		}
	}
	return false
}

// derivedTableParen reports whether the "(" that ends before at opens a FROM
// item: after FROM, JOIN, APPLY, USING or a FROM list's comma.
func (p *QueryPanel) derivedTableParen(buf []rune, tokens []sqlparse.Token, query *sqlparse.Query, at int) bool {
	open := -1
	for i, tok := range tokens {
		if tok.Start >= at {
			break
		}
		open = i
	}
	if open < 1 || tokens[open].Kind != sqlparse.TokenParenOpen {
		return false
	}
	prev := tokens[open-1]
	if prev.Kind == sqlparse.TokenComma {
		switch p.analyzeCompletionContext(buf, tokens, query, prev.Start).clause {
		case "FROM":
			return true
		case "ON":
			// "JOIN o ON c.Id = o.Id, (‸": the FROM list goes on, unless the
			// comma is a call's.
			depth := 0
			for i := open - 2; i >= 0; i-- {
				switch tokens[i].Kind {
				case sqlparse.TokenParenClose:
					depth++
				case sqlparse.TokenParenOpen:
					if depth == 0 {
						return false
					}
					depth--
				default:
					if depth == 0 && keywordIs(tokens[i], "ON") {
						return true
					}
				}
			}
		}
		return false
	}
	if keywordIs(prev, "FROM") {
		// Not IS [NOT] DISTINCT FROM's operand, nor TRIM(chars FROM's.
		if open >= 2 && keywordIs(tokens[open-2], "DISTINCT") {
			return false
		}
		depth := 0
		for i := open - 2; i >= 0; i-- {
			switch tokens[i].Kind {
			case sqlparse.TokenParenClose:
				depth++
			case sqlparse.TokenParenOpen:
				if depth == 0 {
					return i == 0 || !strings.EqualFold(tokens[i-1].Text, "TRIM")
				}
				depth--
			}
		}
		return true
	}
	return keywordIs(prev, "JOIN") || keywordIs(prev, "APPLY") || keywordIs(prev, "USING")
}

// derivedTableClose is what a derived table opened by derivedTableParen still
// needs after the caret: its ")" and alias. A ")" that follows is replaced
// (after runes) unless an alias already follows it.
func derivedTableClose(doc []rune, cursor int, alias string) (text string, after int) {
	closing := keywordNextToken(doc, cursor)
	if closing.Kind != sqltext.KindPunct || doc[closing.Start] != ')' {
		if closing.Kind == sqltext.KindEnd || closing.Kind == sqltext.KindPunct && doc[closing.Start] == ';' ||
			closing.Kind == sqltext.KindWord && derivedTableFollowWords[strings.ToUpper(string(doc[closing.Start:closing.End]))] {
			return ") AS " + alias, 0
		}
		// Text already follows: the query goes on there.
		return "", 0
	}
	end := closing.Start
	next := keywordNextToken(doc, end+1)
	// A FROM-first query's SELECT follows its source's alias.
	if next.Kind == sqltext.KindQuotedIdent ||
		next.Kind == sqltext.KindWord && !derivedTableFollowWords[strings.ToUpper(string(doc[next.Start:next.End]))] &&
			!strings.EqualFold(string(doc[next.Start:next.End]), "SELECT") {
		return "", 0
	}
	return ") AS " + alias, end + 1 - cursor
}

// derivedTableFollowWords may follow a derived table's ")" in place of its
// alias: the alias is then still missing.
var derivedTableFollowWords = map[string]bool{"WHERE": true, "JOIN": true, "INNER": true, "LEFT": true, "RIGHT": true,
	"FULL": true, "CROSS": true, "OUTER": true, "ON": true, "GROUP": true, "ORDER": true, "HAVING": true, "UNION": true,
	"EXCEPT": true, "INTERSECT": true, "OPTION": true, "FOR": true, "WINDOW": true, "QUALIFY": true,
	"PIVOT": true, "UNPIVOT": true, "GO": true,
	// the next statement's reserved first word
	"INSERT": true, "UPDATE": true, "DELETE": true, "MERGE": true, "DECLARE": true, "SET": true, "EXEC": true,
	"EXECUTE": true, "IF": true, "ELSE": true, "BEGIN": true, "END": true, "WHILE": true, "PRINT": true,
	"RETURN": true, "TRUNCATE": true, "CREATE": true, "ALTER": true, "DROP": true, "USE": true, "GRANT": true,
	"REVOKE": true, "DENY": true, "RAISERROR": true, "BREAK": true, "CONTINUE": true, "COMMIT": true,
	"ROLLBACK": true, "WAITFOR": true, "GOTO": true}

// parenOperandChoices completes around a parenthesized query operandParen
// knows: the query's first word where it is still empty, "UNION (‸", and
// after it, "UNION (SELECT 2) ‸", another operator or what ends the whole set.
// ORDER BY, FOR JSON and FOR XML end the outermost query only: in a subquery,
// a view or an inline function they are a syntax error after a parenthesized
// operand (Msg 156). objectType is what the statement creates, if anything.
// closed tells the two apart; ok is false elsewhere.
func parenOperandChoices(tokens []sqlparse.Token, from int, objectType string, fabric bool) (choices []string, closed, ok bool) {
	n := 0
	for n < len(tokens) && tokens[n].Start < from {
		n++
	}
	if n == 0 {
		return nil, false, false
	}
	open := n - 1
	switch tokens[open].Kind {
	case sqlparse.TokenParenOpen:
		if _, ok := operandParen(tokens, open, objectType); !ok {
			return nil, false, false
		}
		if fabric {
			return []string{"SELECT", "FROM"}, false, true
		}
		return []string{"SELECT"}, false, true
	case sqlparse.TokenParenClose:
	default:
		return nil, false, false
	}
	for depth := 1; depth > 0; {
		if open--; open < 0 {
			return nil, false, false
		}
		switch tokens[open].Kind {
		case sqlparse.TokenParenClose:
			depth++
		case sqlparse.TokenParenOpen:
			depth--
		}
	}
	first := open // the operand's first word
	for tokens[first].Kind == sqlparse.TokenParenOpen {
		first++
	}
	nested, ok := operandParen(tokens, open, objectType)
	if !ok || !keywordIs(tokens[first], "SELECT") && !(fabric && keywordIs(tokens[first], "FROM")) {
		return nil, false, false
	}
	choices = []string{"UNION", "UNION ALL", "EXCEPT", "INTERSECT"}
	if !nested && !viewQuery(tokens, objectType) {
		choices = append(choices, "ORDER BY", "FOR JSON")
		if !fabric {
			choices = append(choices, "FOR XML")
		}
	}
	return choices, true, true
}

// insertHead reports whether tokens are an INSERT's head, INSERT [TOP (n)
// [PERCENT]] [INTO] name [WITH (hints)] [(columns)], so its rows come next,
// and whether the head has the column list and the table hint.
func insertHead(tokens []sqlparse.Token) (head, columns, hinted bool) {
	i := 1
	if len(tokens) < 2 || !keywordIs(tokens[0], "INSERT") {
		return false, false, false
	}
	if keywordIs(tokens[i], "TOP") {
		if i += 2; i < len(tokens) && keywordIs(tokens[i], "PERCENT") {
			i++
		}
	}
	if i < len(tokens) && keywordIs(tokens[i], "INTO") {
		i++
	}
	name := i
	for part := true; i < len(tokens); part = !part {
		want := sqlparse.TokenDot
		if part {
			want = sqlparse.TokenIdent
		}
		if tokens[i].Kind != want {
			break
		}
		i++
	}
	if i == name || tokens[i-1].Kind != sqlparse.TokenIdent {
		return false, false, false
	}
	// A parenthesis' contents are its own frame's: only ")" stays here.
	if i+1 < len(tokens) && keywordIs(tokens[i], "WITH") && tokens[i+1].Kind == sqlparse.TokenParenClose {
		i, hinted = i+2, true
	}
	if i < len(tokens) && tokens[i].Kind == sqlparse.TokenParenClose {
		i, columns = i+1, true
	}
	return i == len(tokens), columns, hinted
}

// clauseTemplate is what follows a keyword completed whole, "|" marking the
// caret and a tab one indent level: OFFSET's row count, FETCH NEXT's,
// WAITFOR's quoted delay or time (TIME is a data type everywhere else), the
// header a CREATE [OR ALTER] FUNCTION, VIEW or PROCEDURE shares whatever its
// body, or CREATE STATISTICS', a CTE's and a MERGE's skeleton, the operands
// of BETWEEN, IN and TOP, and the AND a window frame's first bound takes (a
// line break takes the statement's indent). A template ending " |" reopens
// the popup on what follows. A Fabric warehouse's CTE is FROM-first, its
// SELECT optional. buf holds tokens' text.
func clauseTemplate(label string, buf []rune, tokens []sqlparse.Token, fabric bool) string {
	switch label {
	case "OFFSET":
		return " | ROWS"
	case "FETCH NEXT":
		return " | ROWS ONLY"
	case "WITH":
		if len(tokens) == 0 && fabric {
			return " | AS (\n\tFROM \n)\nFROM \nSELECT "
		}
		if len(tokens) == 0 {
			return " | AS (\n\tSELECT \n)"
		}
	case "MERGE":
		if len(tokens) == 0 {
			return " | AS t\nUSING () AS s ON \nWHEN MATCHED THEN UPDATE SET \nWHEN NOT MATCHED THEN INSERT () VALUES ();"
		}
	case "IN", "NOT IN", "TOP":
		return " (|)"
	case "UNION", "UNION ALL", "EXCEPT", "INTERSECT", "ALL":
		if label == "ALL" && (len(tokens) == 0 || !keywordIs(tokens[len(tokens)-1], "UNION")) {
			break
		}
		if fabric {
			return " (FROM |)" // a FROM-first operand is parenthesized
		}
		return " SELECT * FROM |"
	case "ROWS BETWEEN", "RANGE BETWEEN":
		return " |"
	case "BETWEEN", "NOT BETWEEN":
		if len(tokens) > 0 && frameAt(buf, tokens) == len(tokens)-1 {
			return " |"
		}
		return " | AND "
	case "UNBOUNDED PRECEDING", "CURRENT ROW", "PRECEDING", "FOLLOWING", "ROW":
		if frameStartPending(buf, tokens) {
			return " AND |"
		}
	case "DELAY", "TIME":
		if len(tokens) == 1 && keywordIs(tokens[0], "WAITFOR") {
			return " '|'"
		}
	case "FUNCTION", "VIEW", "PROCEDURE", "PROC", "STATISTICS":
		create := len(tokens) == 1 && keywordIs(tokens[0], "CREATE") ||
			len(tokens) == 3 && keywordIs(tokens[0], "CREATE") && keywordIs(tokens[1], "OR") && keywordIs(tokens[2], "ALTER")
		switch {
		case !create:
		case label == "FUNCTION":
			return " | ()\nRETURNS\nAS"
		case label == "VIEW":
			return " |\nAS"
		case label == "STATISTICS":
			return " |\nON "
		default:
			return " |\nAS BEGIN\n\nEND"
		}
	}
	return ""
}

// windowFrameChoices follows a window's ROWS or RANGE one bound at a time,
// each bound offered whole; ok is false before either. Only those valid
// after the frame's start are offered for its end, and RANGE takes no
// offset (Msg 4194).
func windowFrameChoices(buf []rune, tokens []sqlparse.Token) (choices []string, ok bool) {
	at := frameAt(buf, tokens)
	if at < 0 {
		return nil, false
	}
	rows, words := keywordIs(tokens[at], "ROWS"), tokens[at+1:]
	switch {
	case len(words) == 0:
		return []string{"BETWEEN", "UNBOUNDED PRECEDING", "CURRENT ROW"}, true
	case !keywordIs(words[0], "BETWEEN"):
		// ROWS UNBOUNDED PRECEDING, ROWS 3 PRECEDING, ROWS CURRENT ROW: the
		// start alone, the end being the current row.
		switch {
		case len(words) > 1:
			return nil, true
		case keywordIs(words[0], "UNBOUNDED"):
			return []string{"PRECEDING"}, true
		case keywordIs(words[0], "CURRENT"):
			return []string{"ROW"}, true
		case rows:
			return []string{"PRECEDING"}, true
		}
		return nil, true
	}
	words = words[1:]
	and := slices.IndexFunc(words, func(tok sqlparse.Token) bool { return keywordIs(tok, "AND") })
	if and < 0 {
		return frameBound(words, rows, ""), true
	}
	start := ""
	if and > 0 {
		start = strings.ToUpper(words[and-1].Text) // PRECEDING, ROW or FOLLOWING
	}
	return frameBound(words[and+1:], rows, start), true
}

// frameBound is what completes typed into a frame bound: its start's when
// start is "", else its end's after a start ending in start.
func frameBound(typed []sqlparse.Token, rows bool, start string) []string {
	end := start != ""
	switch {
	case len(typed) == 0 && !end:
		return []string{"UNBOUNDED PRECEDING", "CURRENT ROW"}
	case len(typed) == 0 && start == "FOLLOWING":
		return []string{"UNBOUNDED FOLLOWING"}
	case len(typed) == 0:
		return []string{"CURRENT ROW", "UNBOUNDED FOLLOWING"}
	case len(typed) > 1:
		return nil
	case keywordIs(typed[0], "UNBOUNDED") && end:
		return []string{"FOLLOWING"}
	case keywordIs(typed[0], "UNBOUNDED"):
		return []string{"PRECEDING"}
	case keywordIs(typed[0], "CURRENT"):
		if start == "FOLLOWING" {
			return nil
		}
		return []string{"ROW"}
	case !rows:
		return nil
	case end && start != "PRECEDING":
		return []string{"FOLLOWING"}
	}
	return []string{"PRECEDING", "FOLLOWING"} // after an offset
}

// frameAt is the index of a window's frame ROWS or RANGE, -1 for none. They
// are not reserved, so a column so named is no frame: a frame follows a whole
// ORDER BY item, not BY, a comma, a dot or an operator ("Id + Rows").
func frameAt(buf []rune, tokens []sqlparse.Token) int {
	order := slices.IndexFunc(tokens, func(tok sqlparse.Token) bool { return keywordIs(tok, "ORDER") })
	for i := order + 2; order >= 0 && i < len(tokens); i++ {
		prev := tokens[i-1]
		if (keywordIs(tokens[i], "ROWS") || keywordIs(tokens[i], "RANGE")) && !keywordIs(prev, "BY") &&
			prev.Kind != sqlparse.TokenComma && prev.Kind != sqlparse.TokenDot && !operatorBefore(buf, prev.Start, tokens[i].Start) {
			return i
		}
	}
	return -1
}

// operatorBefore reports an operator as the last lexeme in buf[from:at],
// comments aside: the tokens skip operators.
func operatorBefore(buf []rune, from, at int) bool {
	var last sqltext.Token
	for pos := from; pos < at; {
		tok, _ := sqltext.Next(buf, pos, at, sqltext.State{})
		if tok.Kind == sqltext.KindEnd {
			break
		}
		pos = tok.End
		if tok.Kind != sqltext.KindComment && tok.Kind != sqltext.KindNewline {
			last = tok
		}
	}
	return last.Kind == sqltext.KindPunct && strings.ContainsRune("+-*/%&|^~=<>!", buf[last.Start])
}

// frameStartPending reports a window frame's BETWEEN whose AND is still to
// come: a bound completed there is the start, and the AND follows it.
func frameStartPending(buf []rune, tokens []sqlparse.Token) bool {
	at := frameAt(buf, tokens)
	return at >= 0 && at+1 < len(tokens) && keywordIs(tokens[at+1], "BETWEEN") &&
		!slices.ContainsFunc(tokens[at+1:], func(tok sqlparse.Token) bool { return keywordIs(tok, "AND") })
}

// templateBeforeText trims label's template to what the text after cursor,
// on later lines too, does not already write: no frame AND before an AND,
// and a set operator's operand or a Fabric CTE's main query only where the
// query ends — joining two written queries with UNION must not leave an
// empty one between them.
func templateBeforeText(label, template string, doc []rune, cursor int) string {
	next := keywordNextToken(doc, cursor)
	word := ""
	if next.Kind == sqltext.KindWord {
		word = strings.ToUpper(string(doc[next.Start:next.End]))
	}
	ends := next.Kind == sqltext.KindEnd || word == "GO" || next.End-next.Start == 1 && (doc[next.Start] == ';' || doc[next.Start] == ')')
	switch {
	case word == "AND" && template == " AND |": // a frame's own AND, on a later line
		// BETWEEN keeps its AND: one starting a later line is usually the
		// WHERE's next condition.
		return ""
	case ends:
	case label == "WITH":
		return strings.TrimSuffix(template, "\nFROM \nSELECT ")
	case strings.HasSuffix(template, "FROM |") || strings.HasSuffix(template, "FROM |)"):
		return "" // a set operator's operand
	}
	return template
}

// closeParenFollows reports only blanks and a ')' after cursor on its line: a
// one-line template completes inside parentheses too ("OVER (ORDER BY x |)").
func closeParenFollows(buf []rune, cursor int) bool {
	for i := cursor; i < len(buf) && buf[i] != '\n'; i++ {
		if buf[i] != ' ' && buf[i] != '\t' {
			return buf[i] == ')'
		}
	}
	return false
}

// statementFinalWords end a statement, so nothing follows them to commit:
// fully typed, Enter after them breaks the line instead of adding a space.
var statementFinalWords = map[string]bool{"ON": true, "OFF": true, "TRAN": true, "TRANSACTION": true,
	"END": true, "BREAK": true, "CONTINUE": true, "COMMIT": true, "ROLLBACK": true, "GO": true}

// completionLineTailEmpty reports whether only blanks follow cursor on its
// line: a template that writes whole lines would otherwise duplicate the text
// already there ("ORDER BY Id | 5 ROWS").
func completionLineTailEmpty(buf []rune, cursor int) bool {
	for i := cursor; i < len(buf); i++ {
		switch buf[i] {
		case ' ', '\t':
		case '\n', '\r':
			return true
		default:
			return false
		}
	}
	return true
}

// unmatchedEndFollows reports an END after cursor that no later BEGIN or CASE
// opens: the block it closes is already written, so BEGIN completes alone.
// The scan stops at a GO, which ends the batch.
func unmatchedEndFollows(buf []rune, cursor int) bool {
	depth := 0
	for pos, n := cursor, 0; n < 20000; n++ {
		tok, _ := sqltext.Next(buf, pos, len(buf), sqltext.State{})
		if tok.Kind == sqltext.KindEnd {
			return false
		}
		pos = tok.End
		if tok.Kind != sqltext.KindWord {
			continue
		}
		switch strings.ToUpper(string(buf[tok.Start:tok.End])) {
		case "BEGIN":
			if !keywordNextIs(buf, tok.End, "TRAN") && !keywordNextIs(buf, tok.End, "TRANSACTION") &&
				!keywordNextIs(buf, tok.End, "DISTRIBUTED") {
				depth++
			}
		case "CASE":
			depth++
		case "END":
			if depth--; depth < 0 {
				return true
			}
		case "GO":
			return false
		}
	}
	return false
}
