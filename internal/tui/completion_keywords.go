package tui

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// keywordCandidates supplements identifiers with SQL keywords and expressions.
// It recognizes common clauses and DDL headers, not the full T-SQL grammar.
// sourceComplete reports a keyword-only position, where catalog identifiers
// are not valid continuations. With an open '[' at from (prefix is what
// follows it), only a data-type position answers, with its user-defined
// types: no keyword or system type is written bracketed. doc is the whole
// document buf (cut at the statement's end) begins: a template looks past the
// statement, at the rest of the line and an END already written.
func (p *QueryPanel) keywordCandidates(buf, doc []rune, tokens []sqlparse.Token, query *sqlparse.Query, from, cursor int, prefix string) (items []editor.CompletionItem, sourceComplete bool) {
	bracket := from < len(buf) && buf[from] == '['
	if sqlparse.HasSigil(prefix) || from < len(buf) && buf[from] == '"' ||
		cursor < len(buf) && (sqltext.IsWordContinue(buf[cursor]) || buf[cursor] == '.') {
		return nil, false
	}
	fabric := p.conn.IsFabricDW()
	cc := p.analyzeCompletionContext(buf, tokens, query, from)
	columnType := cc.datatype
	ddlAction, ddlType, ddlTail := ddlCompletionTarget(tokens, from)
	userTypes := ddlTypes{fabric: fabric}
	if columnType || ddlAction == "CREATE" && ddlType == "TABLE" {
		userTypes = p.ddlTypes()
	}
	// Inside a CHECK, DEFAULT or computed column, CAST(x AS ‸) and DATEADD(‸ have
	// their answer already.
	if ddlAction == "CREATE" && ddlType == "TABLE" && !(cc.only && len(cc.choices) > 0) {
		if types, inside := ddlColumnTypeChoices(ddlTail, userTypes); inside {
			cc.only, cc.choices, columnType = true, types, true
		}
	}
	if bracket && !columnType {
		return nil, false
	}
	// CREATE OR ALTER (2016 SP1) and DROP … IF EXISTS (2016) are at the
	// supported floor (docs/testing.md § Version support), so every
	// server is offered both; the WINDOW clause is SQL Server 2022's, gated
	// with the builtins (builtinDefinitions).
	f := cc.frame
	statement, statementStart := keywordDMLStatement(f.tokens)
	collateStart := -1 // where the expression COLLATE may follow starts
	defer func() {
		if !bracket && !columnType {
			// A call's own continuation (OVER, WITHIN GROUP) leads, or is all
			// there is: ROW_NUMBER() takes no alias before its OVER.
			continuation, required := p.windowContinuationItems(buf, tokens, query, from, cursor, prefix, cc)
			if required {
				items, sourceComplete = nil, true
			}
			items = append(continuation, items...)
			if collateStart >= 0 && !required && collateFollows(buf, collateStart, from) {
				if item, ok := collateItem(prefix); ok {
					items = append(items, item)
				}
			}
		}
		if !sourceComplete && !bracket {
			if cc.scalar && strings.HasPrefix("CASE", strings.ToUpper(prefix)) {
				items = append(items, caseCompletionItem(buf, cursor))
			}
			items = append(items, expressionCompletionItems(buf, cursor, prefix, cc, fabric, items)...)
		}
		items = slices.DeleteFunc(items, func(item editor.CompletionItem) bool {
			return !p.builtinCompletionSupported(item.Label, columnType)
		})
	}()
	s := keywordScope{buf: buf, from: from, fabric: fabric, cc: cc, f: f, clause: cc.clause,
		statement: statement, statementStart: statementStart, ddlAction: ddlAction, ddlTail: ddlTail}
	clause := cc.clause
	control := false
	templateTokens := f.tokens // what a completed keyword's template follows
	if cc.only {
		s.choices, s.sourceComplete = cc.choices, true
	} else if choices, closed, ok := parenOperandChoices(tokens, from, ddlType, fabric); ok {
		s.choices, s.sourceComplete, s.ended = choices, true, closed
	} else if len(f.tokens) == 0 && p.derivedTableParen(buf, tokens, query, f.start) {
		// "FROM (‸": a derived table's query or row constructor, or a
		// parenthesized join's first table.
		s.choices, s.derivedValues = []string{"SELECT", "VALUES"}, true
		if fabric {
			s.choices = append(s.choices, "FROM")
		}
	} else if len(cc.caseNext) > 0 {
		// A simple CASE's value may come first: "CASE Status WHEN".
		s.choices, s.sourceComplete = slices.Clone(cc.caseNext), !cc.scalar
		collateStart = f.start
	} else if len(cc.argKeywords) > 0 {
		s.choices = slices.Clone(cc.argKeywords)
	} else if cc.caseDepth > 0 && clause != "WHEN" || cc.parenthesized {
		// A finished argument takes an operator, a comma or the close: no name.
		// ALL, and TRIM's LEADING|TRAILING|BOTH, still take their operand.
		argStart := f.start
		for _, tok := range f.tokens {
			if tok.Kind == sqlparse.TokenComma {
				argStart = tok.Start + 1
			}
		}
		_, last := keywordExpressionComplete(buf, argStart, from, "VALUE")
		modifier := last.Kind == sqltext.KindWord &&
			slices.Contains([]string{"ALL", "LEADING", "TRAILING", "BOTH"}, strings.ToUpper(string(buf[last.Start:last.End])))
		done := !cc.scalar && !modifier && argumentExpressionComplete(buf, argStart, from)
		if done {
			collateStart = argStart
		}
		return nil, cc.parenthesized && cc.caseDepth == 0 && done &&
			!slices.ContainsFunc(f.tokens, func(tok sqlparse.Token) bool { return keywordIs(tok, "SELECT") })
	} else if len(f.tokens) == 0 {
		if f.window {
			s.choices = []string{"PARTITION BY", "ORDER BY"}
			if f.partitionOnly {
				s.choices = s.choices[:1]
			}
		} else if choices, operator, ok := setOperandChoices(tokens, f.start, fabric); ok {
			// A word typed after UNION starts the operand's own query.
			s.choices, s.sourceComplete, templateTokens = choices, true, operator
		} else if !f.predicate {
			s.choices = statementKeywordChoices(fabric)
		}
	} else if choices, ok := controlBodyChoices(buf, f.tokens, from, fabric, ddlType == "FUNCTION"); ok && !f.window {
		// A statement starts here: a table name cannot.
		s.choices, s.sourceComplete = choices, true
		control = keywordIs(f.tokens[len(f.tokens)-1], "ELSE")
	} else if choices, only, ok := statementFollowChoices(f.tokens, fabric); ok && !f.window {
		s.choices, s.sourceComplete = choices, only
	} else if choices, ok := windowFrameChoices(buf, f.tokens); ok && f.window && f.framed {
		s.choices, s.sourceComplete = choices, true
	} else {
		s.last = f.tokens[len(f.tokens)-1]
		expressionStart := s.last.Start
		if clause == "SELECT" && s.last.Kind == sqlparse.TokenStar {
			expressionStart = cc.clauseStart
		}
		if clause == "OUTPUT" {
			expressionStart = max(expressionStart, cc.clauseStart)
		}
		s.complete, s.tail = keywordExpressionComplete(buf, expressionStart, from, clause)
		// A predicate's operand takes it before its operator too; a clause's
		// own word ("QUALIFY ‸") is no operand.
		keywordTail := s.last.Kind == sqlparse.TokenKeyword && !keywordIs(s.last, "END") &&
			strings.TrimSpace(string(buf[min(from, s.last.Start+len([]rune(s.last.Text))):from])) == ""
		if (s.complete || predicateClause(clause)) && (slices.Contains(collateClauses, clause) || predicateClause(clause)) &&
			(clause != "SELECT" || selectItemAliasable(buf, cc.clauseStart, from)) &&
			(clause != "SET" || setValueStarted(buf, cc.clauseStart, from)) && !keywordTail {
			collateStart = expressionStart
			if cc.clauseStart >= 0 {
				// Far enough back to see a COLLATE already there.
				collateStart = min(collateStart, cc.clauseStart)
			}
		}
		// A finished source or sort or grouping key takes no name next.
		s.sourceComplete = s.complete && slices.Contains([]string{"FROM", "JOIN", "GROUP", "ORDER", "PARTITION"}, clause)
		s.applyClauseRules()
		s.aliasChoices()
		if fabric && cc.selectStart < 0 && s.complete && (clause == "FROM" || clause == "ON") {
			s.choices = append(s.choices, "SELECT")
		}
		// "SELECT *| FROM t": the block's own FROM follows, so nothing may end
		// it here.
		if clause != "SELECT" || !keywordNextIs(buf, cursor, "FROM") {
			s.trailingClauseChoices()
		}
		// A finished item takes no column, only a comma or what may follow it:
		// an alias is a new name, and a star or its modifiers take none.
		if clause == "SELECT" && s.complete {
			s.sourceComplete = true
		}
	}

	// After ELSE a statement starts: "SET NOCOUNT ON ELSE" has no join ON.
	if predicateClause(clause) && (clause != "QUALIFY" || fabric) && !control && len(cc.caseNext) == 0 && !(cc.only && len(cc.choices) > 0) {
		var only bool
		s.choices, _, only = predicateChoices(buf, cc.clauseStart, from, s.choices)
		s.sourceComplete = s.sourceComplete || only
	}
	if statement != "" && statement != "SELECT" || f.predicate && cc.selectStart < 0 && !cc.hasFrom {
		s.choices = dmlClauseChoices(s.choices, f.tokens, statement, statementStart, clause, s.sourceComplete)
	}
	s.nextStatementChoices(prefix)
	choices, sourceComplete := s.choices, s.sourceComplete
	if len(choices) == 0 {
		return nil, sourceComplete
	}

	blocked := blockedClauses(tokens, cursor, f)
	nextToken := keywordNextToken(buf, cursor)
	nextWord := ""
	if nextToken.Kind == sqltext.KindWord {
		nextWord = strings.ToUpper(string(buf[nextToken.Start:nextToken.End]))
	}
	prefixUpper, prefixLower := strings.ToUpper(prefix), strings.ToLower(prefix)
	for _, candidate := range choices {
		if typ, ok := userTypes.userType(candidate); ok && columnType {
			// Typed as the start of the qualified name, or anywhere in the
			// bare one as catalog names match (nameMatch).
			match, partial := strings.HasPrefix(strings.ToUpper(candidate), prefixUpper), false
			if !match {
				match, partial = nameMatch(typ.Name, prefixLower)
			}
			if match {
				items = append(items, editor.CompletionItem{Text: candidate, Label: candidate, Detail: ddlUserTypeDetail(typ),
					Soft: prefix == "", Partial: partial})
			}
			continue
		}
		if bracket {
			continue
		}
		function := strings.HasSuffix(candidate, "(")
		label := strings.TrimSuffix(candidate, "(")
		word, _, phrase := strings.Cut(label, " ")
		nextIsWord := nextWord == word
		if (word == "ASC" || word == "DESC") && (nextWord == "ASC" || nextWord == "DESC") {
			nextIsWord = true
		}
		if columnType && (label == "NULL" || label == "NOT NULL") && (nextWord == "NULL" || nextWord == "NOT" || nextWord == "MASKED") {
			continue
		}
		if columnType && (label == "MASKED" || strings.HasPrefix(label, "'")) {
			if strings.HasPrefix(strings.ToUpper(label), prefixUpper) && !nextIsWord && nextToken.Kind != sqltext.KindString &&
				(label == "MASKED" || strings.HasSuffix(strings.TrimRightFunc(string(buf[:from]), unicode.IsSpace), "=")) {
				// MASKED reopens on the mask functions its FUNCTION = takes (DROP
				// MASKED takes none); a mask is the only thing there, so Enter
				// commits it.
				item := editor.CompletionItem{Text: label, Label: label, Detail: "mask function"}
				if label == "MASKED" {
					item.Detail, item.Soft = "keyword", prefix == ""
					drop := false // the word before is DROP
					for _, tok := range tokens {
						if tok.Start >= from {
							break
						}
						drop = keywordIs(tok, "DROP")
					}
					if !drop {
						item.Text, item.CursorOffset, item.Reopen = "MASKED WITH (FUNCTION = )", -1, true
					}
				}
				items = append(items, item)
			}
			continue
		}
		if label == securityPredicateLabel {
			if strings.HasPrefix("SECURITY PREDICATE", prefixUpper) && completionLineTailEmpty(doc, cursor) {
				_, unit := p.completionIndent(buf, from)
				body := strings.ReplaceAll(strings.ReplaceAll(securityPredicateTemplate, "\n", "\n"+externalLineIndent(doc, cursor)), "\t", unit)
				caret := strings.Index(body, "|")
				items = append(items, editor.CompletionItem{Text: body[:caret] + body[caret+1:], Label: label, Detail: "keyword",
					CursorOffset: -(len(body) - caret - 1), Soft: prefix == ""})
			}
			continue
		}
		if !strings.HasPrefix(strings.ToUpper(label), prefixUpper) || !function && (blocked[word] || nextIsWord) {
			continue
		}
		if label == "EXTERNAL DATA SOURCE" || label == "EXTERNAL FILE FORMAT" || label == "EXTERNAL" {
			create := keywordIs(s.last, "CREATE")
			if create && (label == "EXTERNAL") == externalKindFollows(buf, cursor) {
				continue
			}
			if label == "EXTERNAL" {
				items = append(items, editor.CompletionItem{Text: label, Label: label, Detail: "keyword", AppendSpace: true, Soft: prefix == ""})
				continue
			}
			_, unit := p.completionIndent(buf, cursor)
			if item, ok := externalDDLKeyword(buf, cursor, prefix, label, keywordIs(s.last, "DROP"), create, unit); ok {
				items = append(items, item)
			}
			continue
		}
		text := label
		if s.derivedValues && (label == "VALUES" || label == "SELECT" || label == "FROM") {
			// Inside the derived table's own parentheses: the query or rows,
			// then the ")" and alias it still lacks.
			head, alias := label+" ", freeDerivedAlias(tokens, from, "t")
			if label == "VALUES" {
				head, alias = "VALUES (, , ), (, , ), (, , )", freeDerivedAlias(tokens, from, "v")+"(a, b, c)"
			}
			tail, after := derivedTableClose(doc, cursor, alias)
			caret := -len(tail)
			if label == "VALUES" {
				caret = -len(head[len("VALUES ("):]) - len(tail)
			}
			items = append(items, editor.CompletionItem{Text: head + tail, Label: label, Detail: "keyword",
				ReplaceAfter: after, CursorOffset: caret, Soft: prefix == ""})
			continue
		}
		if s.sourceFunctions && label == "VALUES" {
			// A derived table needs its alias, and VALUES its column names: three
			// rows of three columns to fill, the caret in the first cell.
			items = append(items, editor.CompletionItem{Text: valuesSourceTemplate, Label: label, Detail: "table-valued constructor",
				CursorOffset: -len(valuesSourceTemplate[len("(VALUES ("):])})
			continue
		}
		if function {
			detail := "function"
			if s.sourceFunctions {
				detail = "table-valued function"
			} else if clause == "GROUP" || columnType {
				detail = "keyword"
			}
			kind := completionBuiltins[label].kind
			window := !columnType && (clause == "QUALIFY" || kind&builtinWindow != 0 && kind&builtinAggregate == 0 &&
				(!fabric || kind&builtinFabricAggregate == 0))
			item := fabricExists(completionCallItem(buf, cursor, label, detail, window), fabric)
			if s.starModifiers && (label == "EXCLUDE" || label == "REPLACE" || label == "RENAME") {
				item.Detail, item.Soft = "keyword", prefix == ""
				if open := strings.Index(item.Text, "("); label != "EXCLUDE" && item.ReplaceAfter == 0 && open >= 0 && strings.HasSuffix(item.Text, ")") {
					// REPLACE(expression AS column), RENAME(column AS name): the caret
					// first, not the REPLACE function's skeleton.
					item.Text, item.CursorOffset = item.Text[:open]+"( AS )", -len(" AS )")
				}
				// The popup opens on the columns the argument names.
				item.Reopen = item.ReplaceAfter == 0
			}
			items = append(items, item)
			continue
		}
		if phrase {
			text, _ = completionPhrasePrefix(buf, cursor, label)
		}
		if (s.starModifiers || cc.starNot) && (label == "LIKE" || label == "NOT LIKE") && nextToken.Kind != sqltext.KindString {
			// A star's LIKE takes a pattern literal: the caret between its quotes.
			items = append(items, editor.CompletionItem{Text: text + " ''", Label: label, Detail: "keyword",
				AppendSpace: true, CursorOffset: -2, Soft: prefix == ""})
			continue
		}
		before := 0
		if s.jsonOptions && f.tokens[len(f.tokens)-1].Kind != sqlparse.TokenComma {
			text, before = ", "+text, s.jsonBefore
		}
		// Templates write whole lines, so only at the end of one; a fully typed
		// word is Soft there (Enter breaks the line, Tab expands).
		templateSoft := prefix == "" || strings.EqualFold(prefix, label)
		lineEnd := completionLineTailEmpty(doc, cursor)
		if template, ok := statementTemplates[label]; ok && text == label && len(f.tokens) == 0 && lineEnd {
			// The whole statement, as CASE expands: the caret lands on the target.
			items = append(items, editor.CompletionItem{Text: label + " " + template, Label: label, Detail: "keyword",
				CursorOffset: -len(template), Soft: templateSoft})
			continue
		}
		if (label == "PIVOT" || label == "UNPIVOT") && clause == "FROM" && lineEnd {
			items = append(items, p.pivotCompletionItem(buf, from, label, templateSoft))
			continue
		}
		if (label == "BEGIN" || label == "BEGIN TRY" || label == "TRY") && text == label && lineEnd && !unmatchedEndFollows(doc, cursor) {
			items = append(items, p.blockCompletionItem(buf, from, label, templateSoft))
			continue
		}
		if template := templateBeforeText(label, clauseTemplate(label, buf, templateTokens, fabric), doc, cursor); template != "" && text == label &&
			(lineEnd || !strings.Contains(template, "\n") && closeParenFollows(doc, cursor)) {
			// The caret lands on the "|" the template marks.
			_, unit := p.completionIndent(buf, from)
			reopen := strings.HasSuffix(template, " |")
			template = strings.ReplaceAll(strings.ReplaceAll(template, "\n", "\n"+externalLineIndent(doc, cursor)), "\t", unit)
			caret := strings.Index(template, "|")
			insert := label + template[:caret] + template[caret+1:]
			items = append(items, editor.CompletionItem{Text: insert, Label: label, Detail: "keyword",
				CursorOffset: -(len(template) - caret - 1), Soft: templateSoft, Reopen: reopen})
			continue
		}
		if label == "COLLATE" {
			item, _ := collateItem(prefix)
			items = append(items, item)
			continue
		}
		items = append(items, editor.CompletionItem{Text: text, Label: label, Detail: "keyword", ReplaceBefore: before,
			// With nothing typed ("WHERE o.name |") a keyword is Soft: Enter at the
			// end of a line is a line break, not "=". A started word commits on
			// Enter even where it could be a new alias ("FROM Orders o"):
			// docs/decisions.md, Enter commits a keyword at an alias position.
			// A fully typed word that ends a statement ("SET NOCOUNT ON",
			// "COMMIT TRAN", "GO") is Soft too: nothing follows it to commit.
			// A join's ON is not: its condition follows (a SET option's ON is
			// settingCandidates').
			AppendSpace: !columnType && clause != "DATEPART",
			Soft:        prefix == "" || statementFinalWords[label] && strings.EqualFold(prefix, label) && label != "ON" && label != "OFF"})
	}
	return items, sourceComplete
}

// completionIndent returns the leading whitespace of the line holding from,
// tabs expanded, and one indent level: the editor inserts both verbatim.
func (p *QueryPanel) completionIndent(buf []rune, from int) (indent, unit string) {
	lineStart := from
	for lineStart > 0 && buf[lineStart-1] != '\n' {
		lineStart--
	}
	unit = strings.Repeat(" ", p.editor.IndentWidth())
	var b strings.Builder
	for _, r := range buf[lineStart:from] {
		switch r {
		case '\t':
			b.WriteString(unit)
		case ' ':
			b.WriteByte(' ')
		default:
			return b.String(), unit
		}
	}
	return b.String(), unit
}

// pivotCompletionItem writes PIVOT or UNPIVOT whole, one indent level in from
// the current line: the caret on PIVOT's empty aggregate line, or in UNPIVOT's
// IN list after placeholder names for its two new columns.
func (p *QueryPanel) pivotCompletionItem(buf []rune, from int, label string, soft bool) editor.CompletionItem {
	ind, unit := p.completionIndent(buf, from)
	tail := "\n" + ind + unit + "FOR  IN ()\n" + ind + ") AS p"
	head := ""
	if label == "UNPIVOT" {
		head, tail = "_value_col FOR _attribute_col IN (", ")\n"+ind+") AS u"
	}
	return editor.CompletionItem{Text: label + " (\n" + ind + unit + head + tail, Label: label, Detail: "keyword",
		CursorOffset: -len(tail), Soft: soft}
}

// blockCompletionItem writes a BEGIN … END block, or BEGIN TRY (TRY after a
// typed BEGIN) with its CATCH, whole: the caret on the empty indented line of
// the (TRY) body.
func (p *QueryPanel) blockCompletionItem(buf []rune, from int, label string, soft bool) editor.CompletionItem {
	ind, unit := p.completionIndent(buf, from)
	tail := "\n" + ind + "END"
	if strings.HasSuffix(label, "TRY") {
		tail = "\n" + ind + "END TRY\n" + ind + "BEGIN CATCH\n" + ind + unit + "\n" + ind + "END CATCH"
	}
	return editor.CompletionItem{Text: label + "\n" + ind + unit + tail, Label: label, Detail: "keyword",
		CursorOffset: -len(tail), Soft: soft}
}

// statementTemplates complete a bulk-load statement whole after its phrase,
// the caret before them on the target table: COPY INTO's WITH is required
// (FILE_TYPE and the like), BULK INSERT's optional and left out.
var statementTemplates = map[string]string{
	"COPY INTO":   " FROM '' WITH ( )",
	"BULK INSERT": " FROM ''",
}

// valuesSourceTemplate is VALUES as a data source (FROM, JOIN, APPLY, MERGE
// USING): a derived table, so parenthesized and aliased with its columns.
const valuesSourceTemplate = "(VALUES (, , ), (, , ), (, , )) AS v(a, b, c)"

// securityPredicateLabel is no keyword but a snippet CREATE offers: the
// schema-bound inline function a row-level security policy's predicate
// calls, written whole with the caret on its name ("|"; a tab is one indent).
const (
	securityPredicateLabel    = "(security predicate)"
	securityPredicateTemplate = "FUNCTION | ()\n\tRETURNS TABLE\nWITH SCHEMABINDING\nAS\n" +
		"\tRETURN SELECT 1 AS fn_securitypredicate_result\n" +
		"\tWHERE -- predicate using CAST(SESSION_CONTEXT(N'') AS int) or USER_NAME()"
)

// statementKeywordChoices are the words offered where a statement starts,
// in the order the list keeps: by how often a query window writes them —
// queries, data changes, script variables and flow, DDL, transactions, then
// the rarer ones. Save points, triggers (ENABLE/DISABLE TRIGGER), cursors and
// server administration are not offered on Fabric DW, which has none of
// them; there FROM starts a FROM-first query, and COPY INTO is its own bulk
// load, beside BULK INSERT.
func statementKeywordChoices(fabric bool) []string {
	choices := []string{"SELECT"}
	if fabric {
		choices = append(choices, "FROM")
	}
	choices = append(choices, "WITH", "INSERT", "UPDATE", "DELETE", "EXEC", "DECLARE", "SET", "IF", "BEGIN",
		"CREATE", "ALTER", "DROP", "TRUNCATE", "MERGE", "BEGIN TRAN", "COMMIT", "ROLLBACK", "BEGIN TRY",
		"PRINT", "WHILE", "RETURN", "USE", "GO", "EXECUTE", "THROW", "RAISERROR")
	if fabric {
		choices = append(choices, "COPY INTO")
	}
	choices = append(choices, "BULK INSERT", "GRANT", "DENY", "REVOKE", "BREAK", "CONTINUE", "GOTO", "WAITFOR", "REVERT")
	if fabric {
		return choices
	}
	return append(choices, "BACKUP", "RESTORE", "DBCC", "KILL", "OPEN", "FETCH", "CLOSE", "DEALLOCATE",
		"SAVE", "ENABLE", "DISABLE", "CHECKPOINT", "RECONFIGURE")
}

func (s *keywordScope) nextStatementChoices(prefix string) {
	direction := s.clause == "ORDER" && (keywordIs(s.last, "ASC") || keywordIs(s.last, "DESC"))
	afterControl := len(s.f.tokens) > 0 && controlLeader(s.f.tokens, 0)
	if prefix == "" || !s.ended && (s.statement != "SELECT" && !afterControl || !(s.complete || direction)) ||
		s.cc.only || s.cc.caseDepth > 0 || s.cc.queryDepth > 0 || s.cc.parenthesized ||
		s.f.window || s.f.predicate || s.f.subquery {
		return
	}
	for i := s.from - 1; i >= 0; i-- {
		if s.buf[i] == '\n' {
			// A partial leader may start a statement, but a newline alone
			// must not discard the current query's continuation choices.
			for _, word := range statementKeywordChoices(s.fabric) {
				if strings.HasPrefix(word, strings.ToUpper(prefix)) && !slices.Contains(s.choices, word) {
					s.choices = append(s.choices, word)
				}
			}
			return
		}
		if !keywordWhitespace(s.buf[i]) {
			return
		}
	}
}

// keywordScope is one keywordCandidates request as the clause rules see it:
// the analyzed context and the last token before the cursor (inputs), and
// the choices plus their side facts (outputs).
type keywordScope struct {
	buf            []rune
	from           int
	fabric         bool
	cc             completionContext
	f              completionFrame
	last           sqlparse.Token
	clause         string
	statement      string
	statementStart int
	ddlAction      string
	ddlTail        []sqlparse.Token
	// complete: the expression before the cursor is finished. selectChoices
	// clears it for an unfinished projection, which the later alias and
	// trailing-clause steps read.
	complete bool
	tail     sqltext.Token
	ended    bool // the statement may end here, so a new line may start the next one

	choices         []string
	sourceComplete  bool
	sourceFunctions bool // choices are table-valued functions
	derivedValues   bool // VALUES is a derived table's row constructor, inside its "("
	starModifiers   bool // choices include a star's modifiers (starModifierChoices)
	jsonOptions     bool // choices are FOR JSON options, joined with ", "
	jsonBefore      int  // blanks between the last option and the cursor
}

// clauseRule is one arm of the keyword ladder. Rules are tried in order and
// the first whose match holds supplies the choices; complete marks a
// keyword-only position (sourceComplete).
type clauseRule struct {
	match    func(s *keywordScope) bool
	choices  func(s *keywordScope) []string
	complete bool
}

// fixedChoices returns a fresh slice per call: later steps append to and
// filter choices in place.
func fixedChoices(words ...string) func(*keywordScope) []string {
	return func(*keywordScope) []string { return slices.Clone(words) }
}

func lastIs(words ...string) func(s *keywordScope) bool {
	return func(s *keywordScope) bool {
		return slices.ContainsFunc(words, func(word string) bool { return keywordIs(s.last, word) })
	}
}

// variableAssigned reports a finished value of a SET @x = or a DECLARE @x
// type =, where no name fits.
func variableAssigned(s *keywordScope) bool {
	if s.clause != "DECLARE" && (s.clause != "SET" || s.statement != "" || !keywordNextIsVariable(s.buf, s.cc.clauseStart)) {
		return false
	}
	value, done := assignmentValue(s.buf, s.cc.clauseStart, s.from)
	return value && done
}

func keywordNextIsVariable(buf []rune, at int) bool {
	next := keywordNextToken(buf, at)
	return next.Kind != sqltext.KindEnd && buf[next.Start] == '@'
}

var clauseRules = []clauseRule{
	{match: variableAssigned, choices: func(s *keywordScope) []string {
		s.ended = true // nothing continues the value: an operator is no keyword
		return nil
	}, complete: true},
	{match: func(s *keywordScope) bool {
		return len(s.f.tokens) == 1 && lastIs("CREATE", "ALTER", "DROP")(s)
	}, choices: ddlObjectTypeChoices, complete: true},
	{match: func(s *keywordScope) bool {
		return len(s.f.tokens) == 2 && keywordIs(s.f.tokens[0], "CREATE") && keywordIs(s.last, "OR")
	}, choices: fixedChoices("ALTER"), complete: true},
	{match: func(s *keywordScope) bool {
		return len(s.f.tokens) == 3 && keywordIs(s.f.tokens[0], "CREATE") && keywordIs(s.f.tokens[1], "OR") && keywordIs(s.last, "ALTER")
	}, choices: func(s *keywordScope) []string {
		choices := []string{"VIEW", "PROCEDURE", "FUNCTION", securityPredicateLabel}
		if !s.fabric {
			choices = append(choices, "TRIGGER")
		}
		return choices
	}, complete: true},
	{match: func(s *keywordScope) bool {
		return s.ddlAction == "DROP" && len(s.ddlTail) == 0
	}, choices: fixedChoices("IF EXISTS")},
	{match: func(s *keywordScope) bool {
		return s.ddlAction == "DROP" && len(s.ddlTail) == 1 && keywordIs(s.ddlTail[0], "IF")
	}, choices: fixedChoices("EXISTS"), complete: true},
	{match: func(s *keywordScope) bool {
		return s.clause == "" && keywordIs(s.f.tokens[0], "UPDATE") && s.complete &&
			keywordAliasPosition(keywordProjection(s.f.tokens[1:]), s.f.start)
	}, choices: fixedChoices("SET"), complete: true},
	{match: func(s *keywordScope) bool {
		return s.clause == "" && s.statement == "DELETE" && s.complete &&
			keywordAliasPosition(keywordProjection(s.f.tokens[s.statementStart+1:]), s.f.start)
	}, choices: fixedChoices("WHERE", "FROM"), complete: true},
	{match: func(s *keywordScope) bool { return s.clause == "FOR" }, choices: forClauseChoices, complete: true},
	{match: func(s *keywordScope) bool { return s.clause == "OUTPUT" && s.complete }, choices: outputFollowChoices, complete: true},
	{match: lastIs("CROSS"), choices: fixedChoices("JOIN", "APPLY")},
	{match: lastIs("OUTER"), choices: func(s *keywordScope) []string {
		if len(s.f.tokens) > 1 {
			prev := s.f.tokens[len(s.f.tokens)-2]
			if keywordIs(prev, "LEFT") || keywordIs(prev, "RIGHT") || keywordIs(prev, "FULL") {
				return []string{"JOIN"}
			}
		}
		return []string{"APPLY"}
	}},
	{match: lastIs("LEFT", "RIGHT", "FULL", "INNER"), choices: fixedChoices("JOIN")},
	{match: func(s *keywordScope) bool {
		return lastIs("ORDER", "GROUP")(s) || s.f.window && keywordIs(s.last, "PARTITION")
	}, choices: fixedChoices("BY")},
	{match: func(s *keywordScope) bool {
		return (s.clause == "FROM" || s.clause == "JOIN") && !s.complete &&
			(lastIs("FROM", "JOIN", "APPLY")(s) || s.last.Kind == sqlparse.TokenComma)
	}, choices: func(s *keywordScope) []string {
		s.sourceFunctions = true
		choices := slices.Clone(tableValuedCompletions)
		// A DELETE's first FROM names its target; only a second one reads a source.
		if s.statement != "DELETE" || slices.ContainsFunc(s.f.tokens[s.statementStart+1:len(s.f.tokens)-1],
			func(tok sqlparse.Token) bool { return keywordIs(tok, "FROM") }) {
			choices = append(choices, "VALUES(")
		}
		return choices
	}},
	{match: func(s *keywordScope) bool { return s.statement == "MERGE" && lastIs("USING")(s) }, choices: func(s *keywordScope) []string {
		s.sourceFunctions = true
		return []string{"VALUES("}
	}},
	{match: func(s *keywordScope) bool { return s.clause == "SELECT" }, choices: selectChoices},
	{match: func(s *keywordScope) bool { return s.clause == "HAVING" && !s.complete }, choices: func(s *keywordScope) []string {
		if s.fabric {
			return fabricAggregateCompletions
		}
		return aggregateCompletions
	}},
	{match: func(s *keywordScope) bool {
		return s.clause == "QUALIFY" && !s.complete && s.fabric
	}, choices: func(*keywordScope) []string { return windowCompletions }},
	{match: func(s *keywordScope) bool {
		return s.clause == "ORDER" && !s.complete && !s.f.window
	}, choices: func(*keywordScope) []string { return windowCompletions }},
	{match: func(s *keywordScope) bool {
		return s.clause == "GROUP" && (keywordIs(s.last, "BY") || s.last.Kind == sqlparse.TokenComma)
	}, choices: func(s *keywordScope) []string {
		choices := []string{"ROLLUP(", "CUBE(", "GROUPING SETS("}
		if s.fabric && keywordIs(s.last, "BY") {
			choices = append([]string{"ALL"}, choices...)
		}
		return choices
	}},
	{match: func(s *keywordScope) bool { return s.complete }, choices: nextClauseChoices},
}

func (s *keywordScope) applyClauseRules() {
	for _, rule := range clauseRules {
		if rule.match(s) {
			if rule.complete {
				s.sourceComplete = true
			}
			s.choices = rule.choices(s)
			return
		}
	}
}

// ddlObjectTypeChoices follows a bare CREATE, ALTER or DROP. CREATE leads
// with OR ALTER and the routine kinds, the security predicate snippet among
// them.
func ddlObjectTypeChoices(s *keywordScope) []string {
	create := keywordIs(s.last, "CREATE")
	choices := []string{"TABLE", "VIEW", "PROCEDURE", "FUNCTION"}
	if create {
		choices = append([]string{"OR ALTER"}, append(choices, securityPredicateLabel)...)
	}
	if !s.fabric {
		choices = append(choices, "TRIGGER")
	}
	choices = append(choices, "SCHEMA")
	if !s.fabric {
		choices = append(choices, "INDEX", "DATABASE", "SEQUENCE")
		if !keywordIs(s.last, "ALTER") {
			choices = append(choices, "TYPE", "SYNONYM")
		}
	}
	if create {
		// EXTERNAL alone; its DATA SOURCE or FILE FORMAT follows it
		// (externalDDLKeyword), unless the kind is already on the right.
		choices = append(choices, "EXTERNAL")
	}
	choices = append(choices, "EXTERNAL DATA SOURCE")
	if !keywordIs(s.last, "ALTER") {
		choices = append(choices, "EXTERNAL FILE FORMAT", "STATISTICS")
	}
	return choices
}

// forClauseChoices completes FOR JSON|XML|BROWSE, their modes, and the
// FOR JSON options not yet given.
func forClauseChoices(s *keywordScope) (choices []string) {
	switch {
	case keywordIs(s.last, "FOR"):
		if !s.fabric || s.cc.queryDepth == 0 {
			choices = []string{"JSON"}
		}
		if !s.fabric {
			choices = append(choices, "XML", "BROWSE")
		}
	case keywordIs(s.last, "JSON"):
		choices = []string{"PATH", "AUTO"}
	case !s.fabric && keywordIs(s.last, "XML"):
		choices = []string{"PATH", "AUTO", "RAW", "EXPLICIT"}
	}
	format := s.f.tokens
	for len(format) > 0 && format[0].Start < s.cc.clauseStart {
		format = format[1:]
	}
	if len(format) >= 2 && keywordIs(format[0], "JSON") &&
		(keywordIs(format[1], "PATH") || keywordIs(format[1], "AUTO")) {
		s.jsonOptions = true
		for _, option := range []string{"WITHOUT_ARRAY_WRAPPER", "INCLUDE_NULL_VALUES"} {
			if !slices.ContainsFunc(format, func(tok sqlparse.Token) bool { return keywordIs(tok, option) }) {
				choices = append(choices, option)
			}
		}
		if s.last.Kind != sqlparse.TokenComma {
			end := keywordNextToken(s.buf, s.last.Start).End
			if strings.Trim(string(s.buf[end:s.from]), " \t") == "" {
				s.jsonBefore = s.from - end
			}
		}
	}
	return choices
}

// selectChoices completes the projection list, or FROM after a finished one;
// on Fabric DW a finished star also takes its modifiers.
func selectChoices(s *keywordScope) (choices []string) {
	projection := keywordProjection(s.f.tokens[s.cc.selectStart:])
	star := false
	if s.fabric {
		star, _ = starModifierTail(projection)
	}
	// "SELECT -" and "SELECT 'a' +" have begun an item sqlparse does not see.
	empty := len(projection) == 0 && s.tail.Kind != sqltext.KindString &&
		(s.tail.Kind != sqltext.KindPunct || s.buf[s.tail.Start] == ')')
	if empty || !s.complete {
		s.complete = false
		if empty {
			choices = []string{"*"}
			if keywordIs(s.last, "SELECT") {
				choices = append(choices, "DISTINCT", "TOP")
			} else if keywordIs(s.last, "DISTINCT") || keywordIs(s.last, "ALL") {
				choices = append(choices, "TOP")
			}
			choices = append(topTailChoices(s.f.tokens[s.cc.selectStart:]), choices...)
		}
		if keywordIs(s.last, "TOP") {
			// Its count: a number or a parenthesized expression, no name.
			s.sourceComplete = true
			return nil
		}
		choices = append(choices, projectionCompletions...)
		choices = append(choices, scalarCompletions...)
	} else if !s.cc.hasFrom {
		choices = []string{"FROM"}
	}
	if star && s.complete {
		choices = append(choices, starModifierChoices...)
		s.starModifiers = true
	}
	return choices
}

// outputFollowChoices follows a finished expression of an OUTPUT clause.
func outputFollowChoices(s *keywordScope) []string {
	switch s.cc.output.Verb {
	case "INSERT":
		return []string{"INTO", "VALUES", "SELECT"}
	case "MERGE":
		return []string{"INTO"}
	}
	return []string{"INTO", "FROM", "WHERE"}
}

// nextClauseChoices follows a finished expression in the current clause.
func nextClauseChoices(s *keywordScope) []string {
	switch s.clause {
	case "FROM":
		choices := []string{"WHERE", "JOIN", "INNER JOIN", "LEFT JOIN", "RIGHT JOIN", "FULL JOIN", "CROSS JOIN", "CROSS APPLY", "OUTER APPLY"}
		if s.statement == "SELECT" || s.statement == "" {
			choices = append(choices, "PIVOT", "UNPIVOT")
		}
		return append(choices, "GROUP BY", "ORDER BY")
	case "JOIN":
		return []string{"ON"}
	case "SET":
		if s.statement == "UPDATE" {
			if value, done := assignmentValue(s.buf, s.cc.clauseStart, s.from); value && done {
				return []string{"FROM", "WHERE"}
			}
		}
	case "WHERE":
		return []string{"AND", "OR", "GROUP BY", "ORDER BY"}
	case "IF", "WHILE":
		return []string{"AND", "OR"}
	case "WHEN":
		return []string{"THEN", "AND", "OR"}
	case "ON":
		if s.statement == "MERGE" {
			return []string{"AND", "OR", "WHEN MATCHED THEN", "WHEN NOT MATCHED THEN", "WHEN NOT MATCHED BY SOURCE THEN"}
		}
		return []string{"AND", "OR", "WHERE", "JOIN", "CROSS APPLY", "OUTER APPLY", "GROUP BY", "ORDER BY"}
	case "GROUP":
		return []string{"HAVING", "ORDER BY"}
	case "WINDOW":
		return []string{"ORDER BY"}
	case "HAVING", "QUALIFY":
		return []string{"AND", "OR", "ORDER BY"}
	case "ORDER":
		if s.f.window {
			if s.f.framed {
				return []string{"ASC", "DESC", "ROWS BETWEEN", "RANGE BETWEEN"}
			}
			return []string{"ASC", "DESC"}
		}
		// A query's ORDER BY ends with OFFSET … ROWS [FETCH NEXT … ROWS ONLY].
		for i := len(s.f.tokens) - 1; i >= 0 && s.f.tokens[i].Start >= s.cc.clauseStart; i-- {
			if keywordIs(s.f.tokens[i], "FETCH") {
				return nil
			}
			if keywordIs(s.f.tokens[i], "OFFSET") {
				if keywordIs(s.last, "ROWS") || keywordIs(s.last, "ROW") {
					return []string{"FETCH NEXT"}
				}
				if !keywordIs(s.last, "OFFSET") {
					return []string{"ROWS"}
				}
				return nil
			}
		}
		return []string{"ASC", "DESC", "OFFSET"}
	case "PARTITION":
		if s.f.window && !s.f.partitionOnly {
			return []string{"ORDER BY"}
		}
	}
	return nil
}

// aliasChoices adds AS where the finished expression may take an alias.
func (s *keywordScope) aliasChoices() {
	if !s.complete || s.clause != "SELECT" && s.clause != "FROM" && s.clause != "JOIN" {
		return
	}
	if s.clause == "SELECT" {
		if selectItemAliasable(s.buf, s.cc.clauseStart, s.from) {
			s.choices = append(s.choices, "AS")
		}
		return
	}
	if !keywordAliasPosition(s.f.tokens, s.cc.clauseStart) {
		return
	}
	s.choices = append(s.choices, "AS")
}

// trailingClauseChoices adds the clauses that may follow the current one in
// a query: WHERE … WINDOW, QUALIFY (Fabric), FOR JSON|XML|BROWSE and the set
// operators, and the frame of an ordered window that takes one.
func (s *keywordScope) trailingClauseChoices() {
	direction := keywordIs(s.last, "ASC") || keywordIs(s.last, "DESC")
	if s.f.window && s.f.framed && s.clause == "ORDER" && direction {
		s.choices = append(s.choices, "ROWS BETWEEN", "RANGE BETWEEN")
	}
	if s.f.window || !(s.complete || s.clause == "ORDER" && direction) {
		return
	}
	if s.clause == "ORDER" && direction {
		s.choices = append(s.choices, "OFFSET")
	}
	switch s.clause {
	case "SELECT":
		if s.cc.hasFrom {
			s.choices = append(s.choices, "WHERE", "GROUP BY", "ORDER BY")
		}
		fallthrough
	case "FROM", "WHERE", "ON", "GROUP", "HAVING":
		if s.clause != "SELECT" || s.cc.hasFrom {
			s.choices = append(s.choices, "WINDOW")
		}
		if s.fabric {
			s.choices = append(s.choices, "QUALIFY")
		}
		fallthrough
	case "QUALIFY", "ORDER":
		if !s.fabric || s.cc.queryDepth == 0 {
			s.choices = append(s.choices, "FOR JSON")
		}
		if !s.fabric {
			s.choices = append(s.choices, "FOR XML", "FOR BROWSE")
		}
		if s.clause != "ORDER" {
			// A set operator ends the query block; ORDER BY sorts the whole set.
			s.choices = append(s.choices, "UNION", "UNION ALL", "EXCEPT", "INTERSECT")
		}
	}
}

// dmlClauseChoices drops query-only clauses from a DML statement's choices,
// and joins where a DELETE has a single FROM source; that DELETE's source
// may take a second FROM instead.
func dmlClauseChoices(choices []string, tokens []sqlparse.Token, statement string, statementStart int, clause string, sourceComplete bool) []string {
	joins := true
	if statement == "DELETE" {
		tail := tokens[statementStart+1:]
		if len(tail) >= 2 && keywordIs(tail[0], "TOP") {
			tail = tail[2:]
			if len(tail) > 0 && keywordIs(tail[0], "PERCENT") {
				tail = tail[1:]
			}
		}
		if len(tail) > 0 && keywordIs(tail[0], "FROM") {
			sources := 0
			for i, tok := range tail {
				if keywordIs(tok, "FROM") && !sqlparse.IsDistinctFrom(tail, i) {
					sources++
				}
			}
			joins = sources > 1
		}
	}
	if !joins && clause == "FROM" && sourceComplete {
		choices = append(choices, "FROM")
	}
	return slices.DeleteFunc(choices, func(choice string) bool {
		word, _, _ := strings.Cut(choice, " ")
		switch word {
		case "GROUP", "HAVING", "ORDER", "WINDOW", "QUALIFY", "FOR", "UNION", "EXCEPT", "INTERSECT":
			return true
		case "JOIN", "INNER", "LEFT", "RIGHT", "FULL", "CROSS", "OUTER", "ON", "AS":
			return !joins
		}
		return false
	})
}

// blockedClauses names the clauses a later one after the cursor already
// rules out. Only singleton clauses block later clauses. Functions, joins,
// boolean operators and per-column modifiers can repeat at this nesting level.
func blockedClauses(tokens []sqlparse.Token, cursor int, f completionFrame) map[string]bool {
	future := make(map[string]bool)
	depth := 0
futureScan:
	for i, tok := range tokens {
		if tok.Start < cursor {
			continue
		}
		switch tok.Kind {
		case sqlparse.TokenParenOpen:
			depth++
		case sqlparse.TokenParenClose:
			if depth == 0 {
				break futureScan
			}
			depth--
		default:
			if depth == 0 && !tok.Quoted && !sqlparse.IsDistinctFrom(tokens, i) && !sqlparse.IsWithinGroup(tokens, i) {
				future[strings.ToUpper(tok.Text)] = true
			}
		}
	}
	clauses := []string{"FROM", "WHERE", "GROUP", "HAVING", "WINDOW", "QUALIFY", "ORDER", "FOR"}
	if f.window {
		clauses = []string{"PARTITION", "ORDER"}
	} else if len(f.tokens) > 0 && keywordIs(f.tokens[0], "FROM") {
		clauses[0] = "SELECT"
	}
	blocked := make(map[string]bool)
	for i, word := range clauses {
		if future[word] {
			for _, later := range clauses[i:] {
				blocked[later] = true
			}
			break
		}
	}
	return blocked
}

func keywordDMLStatement(tokens []sqlparse.Token) (kind string, start int) {
	for i, tok := range tokens {
		if tok.Quoted || i > 0 && tokens[i-1].Kind == sqlparse.TokenDot || kind == "MERGE" {
			continue
		}
		switch strings.ToUpper(tok.Text) {
		case "SELECT", "INSERT", "UPDATE", "DELETE", "MERGE":
			kind, start = strings.ToUpper(tok.Text), i
		}
	}
	return
}

func keywordStatementStart(buf []rune, start, end int) int {
	cutter := sqltext.NewStatementCutter(func(pos int) { start = pos })
	for pos := start; pos < end; {
		tok, _ := sqltext.Next(buf, pos, end, sqltext.State{})
		if tok.Kind == sqltext.KindEnd {
			break
		}
		pos = tok.End
		cutter.Feed(buf, tok, tok.Start)
		if tok.Kind == sqltext.KindPunct && buf[tok.Start] == ';' {
			start = tok.End
		}
	}
	return start
}

// freeDerivedAlias is base, or base1, base2… when the statement already has
// that name (the word typed at prefix aside): "MERGE … AS t USING (" must not alias its source t too (Msg 1011).
func freeDerivedAlias(tokens []sqlparse.Token, prefix int, base string) string {
	alias := base
	for n := 1; slices.ContainsFunc(tokens, func(tok sqlparse.Token) bool {
		return tok.Kind == sqlparse.TokenIdent && tok.Start != prefix && strings.EqualFold(tok.Text, alias)
	}); n++ {
		alias = base + strconv.Itoa(n)
	}
	return alias
}

// selectItemAliasable reports whether the select list item ending at end
// (the list starts at start, just past SELECT) may take an alias: it has
// none yet ("alias = expr", or a name or string right after a finished
// operand, AS's included) and ends no operator. It reads the raw text, since sqlparse drops
// operators and strings: "FirstName + LastName" is one operand, not an
// aliased one.
func selectItemAliasable(buf []rune, start, end int) bool {
	type atom struct {
		kind sqltext.Kind
		word string // a word's upper case, or a punctuation's rune
	}
	var item []atom
	depth, cases := 0, 0
	for i := start; i < end; {
		tok, _ := sqltext.Next(buf, i, end, sqltext.State{})
		if tok.Kind == sqltext.KindEnd {
			break
		}
		i = tok.End
		text := strings.ToUpper(string(buf[tok.Start:tok.End]))
		switch {
		case tok.Kind == sqltext.KindComment || tok.Kind == sqltext.KindNewline ||
			text == "N" && i < end && buf[i] == '\'': // N'…' is one string
			continue
		case tok.Kind == sqltext.KindPunct && text == "(":
			depth++
			continue
		case tok.Kind == sqltext.KindPunct && text == ")":
			if depth--; depth == 0 && cases == 0 {
				// A call's or a subquery's parentheses: one operand.
				item = append(item, atom{sqltext.KindNumber, ")"})
			}
			continue
		case depth > 0:
			continue
		case tok.Kind == sqltext.KindWord && text == "CASE":
			cases++
			continue
		case tok.Kind == sqltext.KindWord && text == "END" && cases > 0:
			if cases--; cases == 0 {
				item = append(item, atom{sqltext.KindNumber, "END"})
			}
			continue
		case cases > 0:
			continue
		case tok.Kind == sqltext.KindPunct && text == ",":
			item = item[:0]
			continue
		}
		item = append(item, atom{tok.Kind, text})
	}
	// The first item follows DISTINCT|ALL and TOP (n) [PERCENT] [WITH TIES].
	if len(item) > 0 && (item[0].word == "DISTINCT" || item[0].word == "ALL") {
		item = item[1:]
	}
	if len(item) > 1 && item[0].word == "TOP" {
		item = item[2:]
		for _, word := range []string{"PERCENT", "WITH", "TIES"} {
			if len(item) > 0 && item[0].word == word {
				item = item[1:]
			}
		}
	}
	operator := func(a atom) bool {
		return a.kind == sqltext.KindPunct || a.kind == sqltext.KindWord && slices.Contains([]string{"AND", "OR", "NOT",
			"IS", "LIKE", "IN", "BETWEEN", "ESCAPE", "COLLATE", "AT", "OVER", "WITHIN", "IGNORE", "RESPECT", "FOR",
			"SELECT", "DISTINCT", "ALL", "TOP", "PERCENT", "WITH", "WHEN", "THEN", "ELSE"}, a.word)
	}
	if len(item) == 0 || operator(item[len(item)-1]) ||
		len(item) > 1 && item[1].kind == sqltext.KindPunct && item[1].word == "=" {
		return false
	}
	for i, a := range item {
		// A star, t.* included, and its modifiers take no alias; Price * Qty does.
		if a.word == "*" && (i == 0 || item[i-1].word == ".") {
			return false
		}
	}
	if n := len(item); n > 1 {
		last, previous := item[n-1], item[n-2]
		named := last.kind == sqltext.KindWord || last.kind == sqltext.KindQuotedIdent || last.kind == sqltext.KindString
		zone := previous.word == "ZONE" && n > 3 && item[n-3].word == "TIME" && item[n-4].word == "AT"
		if named && !operator(previous) && !zone {
			return false // already aliased: "Name N", "Name 'N'"
		}
	}
	return true
}

func keywordAliasPosition(tokens []sqlparse.Token, start int) bool {
	first := 0
	for i, tok := range tokens {
		if tok.Start < start || tok.Kind == sqlparse.TokenComma {
			first = i + 1
		}
	}
	tokens = tokens[first:]
	if len(tokens) == 0 {
		return false
	}
	if tokens[len(tokens)-1].Kind == sqlparse.TokenParenClose {
		tokens = tokens[:len(tokens)-1]
		if len(tokens) == 0 {
			return true
		}
	}
	for i, tok := range tokens {
		if i%2 == 0 && tok.Kind != sqlparse.TokenIdent || i%2 == 1 && tok.Kind != sqlparse.TokenDot {
			return false
		}
	}
	return len(tokens)%2 == 1
}

// topTailChoices follow a select list's TOP count: PERCENT, then WITH TIES,
// each until written.
func topTailChoices(tokens []sqlparse.Token) []string {
	if len(tokens) > 0 && (keywordIs(tokens[0], "DISTINCT") || keywordIs(tokens[0], "ALL")) {
		tokens = tokens[1:]
	}
	if len(tokens) < 2 || !keywordIs(tokens[0], "TOP") {
		return nil
	}
	switch rest := tokens[2:]; {
	case len(rest) == 0:
		return []string{"PERCENT", "WITH TIES"}
	case len(rest) == 1 && keywordIs(rest[0], "PERCENT"):
		return []string{"WITH TIES"}
	}
	return nil
}

// Parenthesized TOP arguments have already collapsed to their closing token.
func keywordProjection(tokens []sqlparse.Token) []sqlparse.Token {
	if len(tokens) > 0 && (keywordIs(tokens[0], "DISTINCT") || keywordIs(tokens[0], "ALL")) {
		tokens = tokens[1:]
	}
	if len(tokens) >= 2 && keywordIs(tokens[0], "TOP") {
		tokens = tokens[2:]
		if len(tokens) > 0 && keywordIs(tokens[0], "PERCENT") {
			tokens = tokens[1:]
		}
		if len(tokens) >= 2 && keywordIs(tokens[0], "WITH") && keywordIs(tokens[1], "TIES") {
			tokens = tokens[2:]
		}
	}
	return tokens
}

func keywordIs(tok sqlparse.Token, word string) bool {
	return !tok.Quoted && strings.EqualFold(tok.Text, word)
}
