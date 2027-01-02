package tui

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// ---------------------------------------------------------------------------
// SQL-aware completion.Provider for the query editor, the only caller of
// editor.Editor.SetCompletionProvider. Resolves the identifier at the cursor
// against the connected database's completionInventory (completion_inventory.go):
// schemas, tables, views and columns, with schema/alias/table-dot member lookup
// and FROM-clause alias resolution.
//
// A lexical approximation, not a full T-SQL parser (same spirit as
// editor.Editor's SelectStatementAtCursor). Anything genuinely ambiguous offers
// nothing rather than guessing; common keyword/phrase contexts are supplemented
// by completion_keywords.go.
//
// Covered: FROM/JOIN/APPLY refs and aliases; CTEs (including recursive and
// chained); derived tables and sub-SELECTs, completing against the innermost
// query's clause state; temp tables and table variables, resolved from their
// declaration in the cursor's GO batch (temp tables also from earlier batches until
// a DROP TABLE); PIVOT/UNPIVOT; and OPENJSON/OPENROWSET/OPENXML (see
// sqlparse.ScanBindings, CarryTempBindings, Pivot and Rowset).
//
// Table-valued functions resolve to their catalog result columns. Three-part names
// ("Sales.dbo.Orders", "Sales..Orders") resolve against that database's own
// inventory, loaded on first use (completion_crossdb.go); four-part names against
// the remote catalog via the linked server (completion_linked.go).
// ---------------------------------------------------------------------------

// newCompletionProvider builds the editor.CompletionProvider installed on
// this panel's editor (see NewQueryPanel). p's conn/database are read fresh on
// every call, so reconnecting or switching database (a mid-script USE) takes
// effect on the next keystroke without rebuilding it.
func (p *QueryPanel) newCompletionProvider() editor.CompletionProvider {
	return func(req editor.CompletionRequest) ([]editor.CompletionItem, int) {
		return p.sqlCompletionCandidates(req)
	}
}

// loadingCompletionItem stands in for identifiers until the backing inventory finishes
// its first load. completion_inventory.go's refreshSysCompletionPopups
// re-queries this provider once the data lands, replacing it without another
// keystroke.
var loadingCompletionItem = editor.CompletionItem{Label: "Loading suggestions...", Placeholder: true}

// sqlCompletionCandidates answers one provider call. req.Text identifies the
// revision of req.Lines, which lets the prefix scan resume from
// p.completionPrefix rather than restarting at offset 0 on every keystroke; a
// zero Text (as the tests pass) never resumes.
//
// baseCompletionCandidates picks the candidates; the completionPost steps it
// armed on the way to its return then reshape them in one fixed order.
func (p *QueryPanel) sqlCompletionCandidates(req editor.CompletionRequest) ([]editor.CompletionItem, int) {
	items, replaceCol, post := p.baseCompletionCandidates(req)
	items = post.apply(items)
	items = slices.DeleteFunc(items, func(item editor.CompletionItem) bool { return hasControlChar(item.Label) })
	reuseQualifierDots(items, req)
	// Inside a closed bracket ("[Orders|]") a commit still moves the cursor past
	// the ']', and Enter as a newline would split the name: nothing is Soft. Nor
	// in a string, where the newline lands inside the value.
	if post.shift == 0 && !post.literal {
		softenExactMatches(items, req, replaceCol, post.collation)
	}
	return items, replaceCol
}

// reuseQualifierDots widens a qualifier's (qualifierItem) replaced span over
// the '.' already after it, which its own would otherwise double ("sales..Region").
// Before "..", a default schema's empty part, it does not reopen: the part
// the popup would offer is the one left empty.
func reuseQualifierDots(items []editor.CompletionItem, req editor.CompletionRequest) {
	if req.Row < 0 || req.Row >= len(req.Lines) {
		return
	}
	line := req.Lines[req.Row]
	for i := range items {
		if at := req.Col + items[i].ReplaceAfter; items[i].Reopen && at >= 0 && at < len(line) && line[at] == '.' {
			items[i].ReplaceAfter++
			items[i].Reopen = at+1 >= len(line) || line[at+1] != '.'
		}
	}
}

// hasControlChar reports a C0 control character or DEL in s. A catalog name
// holding one (legal inside brackets) cannot be offered faithfully: its popup
// label draws without the character and a CR is lost to the editor's CRLF
// normalisation, so the insert would name a different object. Typing such a
// name by hand still works. Labels are the raw names; keyword and template
// Text may legitimately hold newlines, which is why the Label is tested.
func hasControlChar(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// softenExactMatches marks Soft every name candidate whose Text the typed span
// [replaceCol, Col+ReplaceAfter) already equals under collation: committing it
// would change nothing, so Enter after a name typed in full ("FROM
// sys.tables⏎") must break the line, not swallow the key. Tab still commits.
// A qualifier (qualifierItem) typed in full is soft too: its '.' is no reason
// to take the Enter.
// Under a case-sensitive collation `ORDERS` is not `Orders`, and Enter commits
// the fix. Keywords are left alone: a fully typed one still commits on Enter,
// upper-cased with its space (TestSQLKeywordCompletionKeepsFullyTypedKeywords).
func softenExactMatches(items []editor.CompletionItem, req editor.CompletionRequest, replaceCol int, collation string) {
	if req.Row < 0 || req.Row >= len(req.Lines) {
		return
	}
	line := req.Lines[req.Row]
	if replaceCol < 0 || replaceCol > req.Col || req.Col > len(line) {
		return
	}
	for i := range items {
		item := &items[i]
		if item.Detail == "keyword" || item.Placeholder || item.Soft || item.ReplaceBefore > 0 || item.CursorOffset != 0 {
			continue
		}
		end := req.Col + max(0, item.ReplaceAfter)
		if end > len(line) {
			continue
		}
		if typed := string(line[replaceCol:end]); typed != "" &&
			(gosmo.SameName(collation, typed, item.Text) || qualifiesTyped(collation, typed, item.Text) ||
				item.Reopen && gosmo.SameName(collation, typed, strings.TrimSuffix(item.Text, "."))) {
			item.Soft = true
		}
	}
}

// qualifiesTyped reports whether text is typed with qualifiers added in front
// ("dbo.Customers" for "Customers"): an unqualified object candidate inserts
// its schema-qualified name (issue #65), and a name typed in full still must
// not swallow Enter just because the commit would add the schema.
func qualifiesTyped(collation, typed, text string) bool {
	cut := len(text) - len(typed)
	return cut > 0 && text[cut-1] == '.' && gosmo.SameName(collation, typed, text[cut:])
}

// completionPost is the post-processing baseCompletionCandidates arms as it
// goes. Each step is armed at a fixed point in that function, so a return
// carries exactly the steps armed before it: moving a return across an arming
// point changes the output. apply runs them in this order:
//
//  1. tvf: drop table-valued functions outside FROM/JOIN (or everything but
//     sources inside APPLY) and render the catalog TVFs as calls. It runs
//     before the keyword merge, so the built-in templates that merge adds are
//     neither filtered nor re-rendered.
//  2. keywords: merge the keyword/template candidates — "keyword" items lead,
//     the rest sort in with the catalog items. On a lone loading placeholder
//     with no prefix, only the built-in TVF templates join it. An APPLY source
//     then orders its functions, VALUES, schemas and databases
//     (applySourceRank).
//  3. bracket: the user opened the name with '[', so bracket every part of the
//     inserted name (bracketNameParts), needed or not.
//  4. shift: in an unterminated bracket identifier whose ']' was found further
//     on, extend every item's replaced span past it; in an option's string
//     value (completion_literals.go), up to its closing quote.
//
// Last, the foreign-key join conditions lead whatever the steps left, keywords
// included, unless they matched only mid-text.
//
// keywords is armed only in normal lexer state, bracket only in a bracket and
// shift only in a bracket or a string, so step 2 never applies with 3 or 4.
type completionPost struct {
	tvf      bool
	tvfApply bool   // the cursor is an APPLY source (completionContext.apply)
	tvfWhere string // completionContext.clause
	callBuf  []rune // the statement up to its end, for completionCallItem
	callFrom int    // the forward-scan start, for completionCallItem

	keywords          []editor.CompletionItem
	keywordsNoPrefix  bool
	keywordsTableSort bool // clause == sqlparse.ClauseTable

	bracket bool
	shift   int
	// literal: the cursor is in a string's value (completion_literals.go).
	literal bool

	// collation is the database's (completionInventory.collation) once the
	// inventory was read; softenExactMatches compares under it (empty folds).
	collation string
}

func (post completionPost) apply(items []editor.CompletionItem) []editor.CompletionItem {
	if post.tvf {
		items = slices.DeleteFunc(items, func(item editor.CompletionItem) bool {
			if post.tvfApply && !item.Placeholder {
				return item.Detail != "table-valued function" && item.Detail != "schema" &&
					!strings.HasPrefix(item.Detail, "database") && item.Detail != "linked server"
			}
			return item.Detail == "table-valued function" && post.tvfWhere != "FROM" && post.tvfWhere != "JOIN"
		})
		for i, item := range items {
			if item.Detail == "table-valued function" {
				call := completionCallItem(post.callBuf, post.callFrom, item.Text, item.Detail, false)
				call.Label, call.Icon, call.Partial = item.Label, item.Icon, item.Partial
				items[i] = call
			}
		}
	}
	if len(post.keywords) > 0 {
		var leadingKeywords []editor.CompletionItem
		for _, item := range post.keywords {
			if len(items) == 1 && items[0].Placeholder && post.keywordsNoPrefix && item.Detail != "table-valued function" {
				continue
			}
			if item.Detail == "keyword" {
				leadingKeywords = append(leadingKeywords, item)
			} else {
				items = append(items, item)
			}
		}
		sortCompletionItemsInContext(items, post.keywordsTableSort)
		items = append(leadingKeywords, items...)
	}
	if post.tvfApply {
		// An APPLY source is a call first: the functions and VALUES, then the
		// names that qualify one.
		slices.SortStableFunc(items, func(a, b editor.CompletionItem) int {
			// A prefix match still leads a substring match (Tab commits the first).
			if a.Partial != b.Partial {
				if a.Partial {
					return 1
				}
				return -1
			}
			return applySourceRank(a) - applySourceRank(b)
		})
	}
	if post.bracket {
		for i := range items {
			items[i].Text = bracketNameParts(items[i].Text)
		}
	}
	if post.shift != 0 {
		for i := range items {
			items[i].ReplaceAfter += post.shift
		}
	}
	leads := func(item editor.CompletionItem) bool { return item.Detail == joinConditionDetail && !item.Partial }
	if slices.ContainsFunc(items, leads) {
		slices.SortStableFunc(items, func(a, b editor.CompletionItem) int {
			switch {
			case leads(a) == leads(b):
				return 0
			case leads(a):
				return -1
			}
			return 1
		})
	}
	return items
}

// applySourceRank orders an APPLY source's candidates (completionPost.apply).
func applySourceRank(item editor.CompletionItem) int {
	switch {
	case item.Detail == "table-valued function", item.Detail == "table-valued constructor":
		return 0
	case item.Detail == "schema":
		return 1
	case strings.HasPrefix(item.Detail, "database"):
		return 2
	}
	return 3
}

// bracketNameParts brackets each bare part of the dotted name text starts with
// ("dbo.Fn()" gives "[dbo].[Fn]()"), leaving bracketed parts and whatever
// follows the name alone. A variable stays bare: "[@t]" names a column or
// object, not the table variable.
func bracketNameParts(text string) string {
	buf := []rune(text)
	var out strings.Builder
	at := 0
	for {
		tok, _ := sqltext.Next(buf, at, len(buf), sqltext.State{})
		if tok.Start != at || tok.Kind != sqltext.KindWord && tok.Kind != sqltext.KindQuotedIdent || buf[at] == '@' {
			break
		}
		part := string(buf[at:tok.End])
		if tok.Kind == sqltext.KindWord {
			part = gosmo.QuoteName(part)
		}
		out.WriteString(part)
		at = tok.End
		if at == len(buf) || buf[at] != '.' {
			break
		}
		out.WriteRune('.')
		at++
	}
	return out.String() + string(buf[at:])
}

// baseCompletionCandidates is sqlCompletionCandidates before its
// completionPost steps. Its phases run in a fixed order, each either answering
// or passing on: a routine's RETURN value, a trigger's events, what follows a RETURN's
// value (afterReturnCandidates) and routine signatures (read from the
// un-narrowed prefix), an option inside parentheses
// (optionListCandidates), a table's hints (tableHintCandidates), the option a SET sets (settingCandidates), an @name
// (variableCandidates), an empty procedure argument (callParameterCandidates),
// a named one's value or the call's WITH options (callPlaceCandidates),
// a select list's star (starCandidates), an INSERT's column list
// (insertColumnCandidates), a place inside a CREATE, ALTER or DROP
// (ddlPositionCandidates), the positional answers that need no inventory, the
// catalog answers (DDL targets, procedures), then the relation answers. They
// arm post as they go, so moving a phase changes which steps a return carries
// (see completionPost).
func (p *QueryPanel) baseCompletionCandidates(req editor.CompletionRequest) (items []editor.CompletionItem, replaceCol int, post completionPost) {
	if p.app.cfg.IntelliSenseDisabled || p.lang != format.LangSQL {
		return nil, req.Col, post
	}
	if p.conn == nil || !p.app.isConnected(p.conn) {
		return nil, req.Col, post
	}
	pos, ok := p.completionPositionAt(req, &post)
	if !ok {
		return nil, req.Col, post
	}
	switch pos.literal {
	case literalLakehouse:
		return p.lakehouseCandidates(pos), pos.replaceFrom, post
	case literalDataSource:
		return p.dataSourceCandidates(pos), pos.replaceFrom, post
	}
	if items, done := p.returnValueCandidates(pos, &post); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.triggerEventCandidates(pos); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.moduleOptionCandidates(pos); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.afterReturnCandidates(pos); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.routineSignatureCandidates(pos); done {
		return items, pos.replaceFrom, post
	}
	p.scopeCompletionPosition(pos)
	if items, ok := p.collationCandidates(pos); ok {
		return items, pos.replaceFrom, post
	}
	if items, done := p.optionListCandidates(pos, &post); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.tableHintCandidates(pos, &post); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.settingCandidates(pos, &post); done {
		return items, pos.replaceFrom, post
	}
	if items, handled := p.securityCompletionCandidates(pos, &post); handled {
		return items, pos.replaceFrom, post
	}
	if items, done := p.variableCandidates(pos, &post); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.callParameterCandidates(pos); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.callPlaceCandidates(pos, &post); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.starCandidates(pos); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.insertColumnCandidates(pos, &post); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.ddlPositionCandidates(pos, &post); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.pivotCandidates(pos); done {
		return items, pos.replaceFrom, post
	}
	if items, done := p.positionalCandidates(pos, &post); done {
		return items, pos.replaceFrom, post
	}
	inv := p.app.ensureCompletionInventory(p.conn, p.database, p.openedAt)
	if inv.loading {
		// The common sys procedures need no catalog: offered at once, the
		// placeholder says the rest are on the way.
		known := &completionInventory{systemProcedures: knownSystemProcedures(systemProcedureGroups(p.conn))}
		if items, ok := p.procedureCallCandidates(pos, known); ok && len(items) > 0 {
			return append(items, loadingCompletionItem), pos.replaceFrom, post
		}
		return []editor.CompletionItem{loadingCompletionItem}, pos.replaceFrom, post
	}
	if inv.err != nil || inv.catalog == nil {
		return nil, pos.replaceFrom, post
	}
	post.collation = inv.collation
	if items, done := p.catalogCandidates(pos, inv, &post); done {
		return items, pos.replaceFrom, post
	}
	items = p.relationCandidates(pos, inv, &post)
	return items, pos.replaceFrom, post
}

// completionPosition is what baseCompletionCandidates's phases share about the
// cursor. completionPositionAt fills the lexical half; scopeCompletionPosition
// fills the statement half once routineSignatureCandidates has had its turn.
type completionPosition struct {
	req   editor.CompletionRequest
	pre   sqlparse.PrefixScan
	buf   []rune
	upTo  int // the cursor's offset in buf
	state sqlparse.LexState
	// literal: the cursor is in a string literal completion answers, an
	// option's value (completion_literals.go).
	literal literalKind

	qualifier, prefix string
	hasQualifier      bool
	chain             []string

	rowStart    int // the cursor row's offset in buf
	replaceFrom int // the replaced span's start, as a column on the cursor's row
	at          int // rowStart+replaceFrom: the same start as a buf offset
	forwardFrom int // where the forward scan resumes (past an open '[''s ']')
	batchStart  int

	// tokens is the statement up to the cursor: split at a DML header by
	// completionPositionAt, then narrowed by scopeCompletionPosition.
	tokens []sqlparse.Token
	// routine is the un-narrowed batch up to the replaced span where it opens
	// with a CREATE or ALTER of a procedure or function (batchObjectTokens).
	routine []sqlparse.Token

	// Set by scopeCompletionPosition.
	stmt               []rune           // buf up to the statement's end
	stmtTokens         []sqlparse.Token // the whole statement, both sides of the cursor
	scope              sqlparse.Scope
	refs               []sqlparse.FromRef
	clause             sqlparse.Clause
	cc                 completionContext
	memberAccess       bool // the last token before the replaced span is a '.'
	ddlAction, ddlType string
	ddlTail            []sqlparse.Token
}

// completionPositionAt lexes up to the cursor and finds the replaced span. It
// reports false when nothing completes here (a comment, a string other than an
// option's value completion_literals.go answers, mid-word, a span the next
// token continues as a name);
// post.shift is armed on the way.
func (p *QueryPanel) completionPositionAt(req editor.CompletionRequest, post *completionPost) (*completionPosition, bool) {
	lines, row, col := req.Lines, req.Row, req.Col
	p.completionBuf = sqlparse.FlattenLinesInto(p.completionBuf, lines)
	pos := &completionPosition{req: req, buf: p.completionBuf}
	buf := pos.buf
	pos.upTo = sqlparse.OffsetForCursor(lines, row, col)
	upTo := pos.upTo

	// Scoped to the current statement — a table named in an earlier ';'- or
	// GO-separated statement must not leak into this one's FROM-scope/clause
	// detection (see sqlparse.ScanPrefix, which PrefixCache answers for).
	pos.pre = p.completionPrefix.Scan(lines, buf, row, upTo, sqlparse.TextRevision{
		Doc: req.Text.Doc, Version: req.Text.Version, DirtyFrom: req.Text.DirtyFrom,
	})
	tokens, quoteStart := pos.pre.Tokens, pos.pre.QuoteStart
	pos.state, pos.batchStart = pos.pre.State, pos.pre.BatchStart

	var replaceFrom int
	switch pos.state {
	case sqlparse.LexNormal:
		if upTo < len(buf) && sqltext.IsWordContinue(buf[upTo]) {
			return nil, false
		}
		pos.qualifier, pos.prefix, replaceFrom, pos.hasQualifier = sqlparse.TokenContext(tokens, upTo)
		pos.chain = sqlparse.QualifierChain(tokens, upTo)
	case sqlparse.LexBracket:
		// An unterminated bracket identifier ("FROM [Cus|") is one of the two
		// non-normal lexer states completion works in (the other an option's
		// string value, below): everything after
		// the '[' is the prefix, and the whole "[..." span is replaced on
		// commit by a bracketed name (post.bracket).
		post.bracket = true
		pos.qualifier, _, _, pos.hasQualifier = sqlparse.TokenContext(tokens, quoteStart)
		pos.chain = sqlparse.QualifierChain(tokens, quoteStart)
		pos.prefix = string(buf[quoteStart+1 : upTo])
		replaceFrom = quoteStart
	case sqlparse.LexSingleQuote:
		// Only an option's value completes in a string (completion_literals.go).
		kind, from, after := stringLiteralAt(buf, tokens, upTo)
		if kind == literalNone {
			return nil, false
		}
		pos.literal, pos.prefix, replaceFrom, post.shift, post.literal = kind, string(buf[from:upTo]), from, after, true
	default:
		return nil, false // inside a comment or a quoted identifier
	}

	// Everything above works in flattened-buffer offsets, but the
	// editor.CompletionProvider contract wants a column on the cursor's row (the
	// editor replaces [replaceFrom, col) there and anchors the popup at it). The
	// replaced span always starts on the cursor's own row (identifiers can't span
	// lines; a '[' on an earlier row is malformed and bails), so subtracting the
	// row's start offset converts it.
	pos.rowStart = sqlparse.OffsetForCursor(lines, row, 0)
	if replaceFrom < pos.rowStart {
		return nil, false
	}
	pos.at, pos.replaceFrom = replaceFrom, replaceFrom-pos.rowStart
	if pos.literal != literalNone {
		return pos, true
	}

	// FROM-scope/clause analysis looks at the whole statement, not just the
	// part already typed — a table named in "SELECT | FROM Customers c"
	// resolves as well as one typed above the cursor. The forward scan must
	// resume in normal lexer state, so when the cursor sits inside an
	// unterminated bracket identifier, skip past its closing ']' first.
	pos.forwardFrom = upTo
	if pos.state == sqlparse.LexBracket {
		quoted, after := sqltext.Next(buf, quoteStart, len(buf), sqltext.State{})
		pos.forwardFrom = quoted.End
		if after.Mode == sqltext.ModeNormal {
			post.shift = quoted.End - upTo
		}
	}
	if pos.at < upTo {
		tail := keywordNextToken(buf, pos.forwardFrom)
		if tail.Kind == sqltext.KindPunct &&
			(buf[tail.Start] == '.' || buf[tail.Start] == ':' && keywordNextIs(buf, tail.End, ":")) {
			return nil, false
		}
	}
	// DML splitting leaves non-DML headers together. Also recognize the next
	// statement after a table definition while its leader is only a prefix.
	// Every DML ender is a tokenizer keyword, and a keyword token's Text is
	// already upper-cased: no per-token ToUpper on every keystroke.
	if slices.ContainsFunc(tokens, func(tok sqlparse.Token) bool {
		return tok.Kind == sqlparse.TokenKeyword && sqltext.EndsDML(tok.Text) ||
			keywordIs(tok, "EXEC") || keywordIs(tok, "EXECUTE")
	}) {
		start := keywordStatementStart(buf, tokens[0].Start, pos.at)
		current := sqlparse.TokensFrom(tokens, start)
		action, objectType, tail := ddlCompletionTarget(current, pos.at)
		if action == "CREATE" && objectType == "TABLE" {
			depth, closed := 0, false
			storage := false // the last word is ON or its kin, which takes a filegroup
			for _, tok := range tail {
				if tok.Start < pos.at {
					storage = keywordIs(tok, "ON") || keywordIs(tok, "TEXTIMAGE_ON") || keywordIs(tok, "FILESTREAM_ON")
				}
				switch tok.Kind {
				case sqlparse.TokenParenOpen:
					depth++
				case sqlparse.TokenParenClose:
					depth--
					closed = closed || depth == 0
				}
			}
			if closed && depth == 0 && !storage && (pos.prefix == "" || slices.ContainsFunc(
				[]string{"CREATE", "ALTER", "DROP", "TRUNCATE", "SELECT", "INSERT", "UPDATE", "DELETE", "EXEC", "EXECUTE", "DECLARE"},
				func(word string) bool { return strings.HasPrefix(word, strings.ToUpper(pos.prefix)) },
			)) {
				start = pos.at
			}
		}
		tokens, pos.batchStart = sqlparse.TokensFrom(tokens, start), start
	}
	if start, ok := controlStatementStart(tokens, pos.at); ok {
		tokens, pos.batchStart = sqlparse.TokensFrom(tokens, start), start
	}
	pos.tokens = tokens
	pos.routine = batchObjectTokens(buf, pos.pre, pos.at, "PROCEDURE", "PROC", "FUNCTION")
	return pos, true
}

// routineSignatureCandidates answers a data-type position in a routine's
// parameter list or RETURNS clause, read from the un-narrowed prefix. An open
// '[' reaches it too: there it starts a user-defined type name
// (keywordCandidates).
func (p *QueryPanel) routineSignatureCandidates(pos *completionPosition) ([]editor.CompletionItem, bool) {
	if len(pos.routine) == 0 {
		return nil, false
	}
	if !pos.hasQualifier && len(pos.chain) == 0 {
		// A body's select list is the statement's (viewQueryChoices), not the
		// signature's.
		if keywords, only := p.keywordCandidates(pos.buf, pos.buf, pos.routine, nil, pos.at, pos.upTo, pos.prefix); only &&
			p.analyzeCompletionContext(pos.buf, pos.routine, nil, pos.at).clause != "SELECT" {
			return keywords, true
		}
	}
	if len(pos.chain) == 1 {
		if types, handled := p.qualifiedTypeCandidates(pos.buf, pos.routine, nil, pos.at, pos.upTo, pos.prefix); handled {
			return types, true
		}
	}
	return nil, false
}

// scopeCompletionPosition narrows pos to the statement holding the cursor and
// fills the statement half of pos: its query scope, clause and DDL target.
func (p *QueryPanel) scopeCompletionPosition(pos *completionPosition) {
	// Statements stacked with no ';' between them still lex as one
	// ';'/GO-delimited span; narrow to the DML statement holding the cursor so
	// a bare column context doesn't pick up FROM refs from an unrelated
	// statement above or below it. The forward lex stops at the next statement
	// rather than running to the next ';' or GO (see
	// sqlparse.NarrowStatementForward).
	stmtStart, stmtEnd, forwardTokens := sqlparse.NarrowStatementForward(pos.req.Lines, pos.buf, pos.req.Row, pos.batchStart, pos.forwardFrom, pos.upTo, pos.tokens)
	pos.tokens = sqlparse.TokensFrom(pos.tokens, stmtStart)
	pos.stmt = pos.buf[:stmtEnd]
	pos.stmtTokens = append(append([]sqlparse.Token{}, pos.tokens...), forwardTokens...)

	// The query tree, not the flat scan: the cursor's innermost SELECT, the
	// CTEs visible from it, and its own clause state (see sqlparse.ScopeAt). A
	// statement the parser can make nothing of leaves Query nil, and the flat
	// FROM-scope scan answers for it.
	pos.scope = sqlparse.ScopeAt(pos.stmtTokens, pos.upTo)
	pos.refs, pos.clause = pos.scope.Refs, pos.scope.Clause
	if pos.scope.Query == nil {
		pos.refs, pos.clause = sqlparse.ParseFromScope(pos.stmtTokens), sqlparse.CurrentClause(pos.tokens)
	}
	pos.cc = p.analyzeCompletionContext(pos.stmt, pos.stmtTokens, pos.scope.Query, pos.at)
	if pos.cc.apply {
		pos.clause = sqlparse.ClauseTable
	}
	if pos.cc.top {
		pos.clause = sqlparse.ClauseColumn // UPDATE TOP (|: a count, not the target
	}
	if predicateClause(pos.cc.clause) {
		pos.clause = sqlparse.ClauseColumn
	}
	if pos.cc.output != nil {
		pos.refs, pos.clause = pos.cc.output.Refs, sqlparse.ClauseColumn
	}
	if pos.cc.argKind == 's' || pos.cc.argKind == 'i' {
		pos.refs = nil // a constant argument: a typed word gets no column (builtinArgKinds)
	}

	for _, tok := range pos.tokens {
		if tok.Start >= pos.at {
			break
		}
		pos.memberAccess = tok.Kind == sqlparse.TokenDot
	}
	pos.ddlAction, pos.ddlType, pos.ddlTail = ddlCompletionTarget(pos.tokens, pos.at)
}

// positionalCandidates answers what the position alone settles, with no
// inventory: spatial statics, qualified data types (CREATE TABLE and
// qualifiedDataTypePosition), and keywords. Keywords that leave room for
// catalog names are armed on post instead of returned.
func (p *QueryPanel) positionalCandidates(pos *completionPosition, post *completionPost) ([]editor.CompletionItem, bool) {
	var options []editor.CompletionItem
	if pos.state == sqlparse.LexNormal && !pos.hasQualifier && len(pos.chain) == 0 &&
		!pos.memberAccess && !sqlparse.HasSigil(pos.prefix) {
		var only bool
		options, only = p.functionOptionCandidates(pos.stmt, pos.stmtTokens, pos.at, pos.upTo, pos.prefix)
		if only {
			return options, true
		}
	}
	if k := pos.cc.argKind; (k == 's' || k == 'i') && pos.prefix == "" && pos.state == sqlparse.LexNormal && !pos.hasQualifier && len(pos.chain) == 0 && !pos.memberAccess {
		// A constant or variable argument: no column, no function until a word
		// is typed (builtinArgKinds).
		items := p.variableValueItems(pos, post)
		if k == 's' {
			items = append(items, stringLiteralItems("")...)
		}
		return items, true
	}
	if pos.cc.only && len(pos.cc.choices) == 0 {
		return nil, true
	}
	if pos.state == sqlparse.LexNormal {
		if spatial, handled := p.spatialStaticCandidates(pos.stmt, pos.stmtTokens, pos.scope.Query, pos.at, pos.upTo, pos.prefix); handled {
			return spatial, true
		}
	}
	if len(pos.chain) == 1 &&
		(pos.ddlAction == "CREATE" && pos.ddlType == "TABLE" || qualifiedDataTypePosition(pos.buf, pos.stmtTokens, pos.at)) {
		if types, handled := p.qualifiedTypeCandidates(pos.stmt, pos.stmtTokens, pos.scope.Query, pos.at, pos.upTo, pos.prefix); handled {
			return types, true
		}
	}
	if pos.hasQualifier || len(pos.chain) > 0 || pos.memberAccess {
		return nil, false
	}
	switch pos.state {
	case sqlparse.LexBracket:
		if types, only := p.keywordCandidates(pos.stmt, pos.buf, pos.stmtTokens, pos.scope.Query, pos.at, pos.upTo, pos.prefix); only {
			return types, true
		}
	case sqlparse.LexNormal:
		keywords, sourceComplete := p.keywordCandidates(pos.stmt, pos.buf, pos.stmtTokens, pos.scope.Query, pos.at, pos.upTo, pos.prefix)
		if i := slices.IndexFunc(keywords, func(it editor.CompletionItem) bool { return it.Label == "COLLATE" }); i >= 0 && p.collateTypeExcluded(pos) {
			keywords = slices.Delete(keywords, i, i+1)
		}
		keywords = viewQueryChoices(pos, append(options, keywords...))
		for i := range keywords {
			if strings.HasSuffix(keywords[i].Label, "DISTINCT FROM") {
				keywords[i] = reuseDistinctCompletionTail(keywords[i], pos.buf, pos.upTo)
			}
		}
		if sourceComplete {
			return keywords, true
		}
		post.keywords = keywords
		post.keywordsNoPrefix = pos.prefix == ""
		post.keywordsTableSort = pos.clause == sqlparse.ClauseTable && !pos.cc.scalar
	}
	return nil, false
}

// ddlTargetType reports an object type whose DDL names a catalog object
// ddlTargetCandidates lists.
func ddlTargetType(objectType string) bool {
	switch objectType {
	case "TABLE", "VIEW", "PROCEDURE", "FUNCTION":
		return true
	}
	return false
}

// catalogCandidates answers the DDL target and procedure-call positions from
// the inventory. post.tvf is armed between the two, so a DDL target list
// carries no TVF step and everything after it does.
func (p *QueryPanel) catalogCandidates(pos *completionPosition, inv *completionInventory, post *completionPost) ([]editor.CompletionItem, bool) {
	ddlTail := pos.ddlTail
	if pos.ddlAction == "DROP" {
		if len(ddlTail) >= 2 && keywordIs(ddlTail[0], "IF") && keywordIs(ddlTail[1], "EXISTS") {
			ddlTail = ddlTail[2:]
		}
		for i := len(ddlTail) - 1; i >= 0; i-- {
			if ddlTail[i].Kind == sqlparse.TokenComma {
				ddlTail = ddlTail[i+1:]
				break
			}
		}
	}
	if ddlTargetType(pos.ddlType) && !slices.ContainsFunc(ddlTail, func(tok sqlparse.Token) bool {
		return tok.Kind != sqlparse.TokenIdent && tok.Kind != sqlparse.TokenDot
	}) {
		if len(ddlTail) > 0 && ddlTail[len(ddlTail)-1].Kind != sqlparse.TokenDot {
			return nil, true
		}
		targets, wait := p.ddlTargetCandidates(inv, pos.ddlAction, pos.ddlType, pos.chain, pos.prefix)
		if wait {
			return []editor.CompletionItem{loadingCompletionItem}, true
		}
		if pos.ddlType == "TABLE" && pos.ddlAction != "CREATE" && len(pos.chain) == 0 && sqlparse.ContainsSigil(pos.buf, 0) {
			bindings := p.completionBatch.Bindings(pos.req.Lines, pos.buf, pos.req.Row)
			temps := slices.DeleteFunc(p.bindingItems(bindings, pos.prefix), func(item editor.CompletionItem) bool {
				return item.Detail != "temp table"
			})
			targets = append(targets, temps...)
			sortCompletionItems(targets)
		}
		return targets, true
	}
	post.tvf, post.tvfApply, post.tvfWhere = true, pos.cc.apply, pos.cc.clause
	post.callBuf, post.callFrom = pos.stmt, pos.forwardFrom
	return p.procedureCallCandidates(pos, inv)
}

// procedureCallCandidates answers a statement's procedure-name position from
// inv's user and system procedures, passing on anywhere else.
func (p *QueryPanel) procedureCallCandidates(pos *completionPosition, inv *completionInventory) ([]editor.CompletionItem, bool) {
	if statementProcedureContext(pos.buf, pos.tokens, pos.at, len(pos.chain)) {
		tokens := pos.tokens
		procStart := pos.at
		if len(tokens) > 0 {
			procStart = tokens[0].Start
		}
		explicit := len(tokens) > 0 && tokens[0].Start < pos.at &&
			(keywordIs(tokens[0], "EXEC") || keywordIs(tokens[0], "EXECUTE"))
		// A bare procedure call is valid only as the batch's first statement.
		// Keep the keyword-only list until EXEC is supplied in later statements.
		if !explicit && keywordNextToken(pos.buf, pos.pre.GoStart).Start < procStart {
			return nil, true
		}
		items := procedureItems(inv, pos.chain, pos.prefix, false)
		items = append(items, procedureItems(inv, pos.chain, pos.prefix, true)...)
		if explicit && len(pos.chain) == 0 && inv.catalog != nil {
			items = append(items, p.schemaItems(inv.catalog.Schemas, strings.ToLower(pos.prefix))...)
		}
		sortCompletionItemsInContext(items, false)
		return items, true
	}
	return nil, false
}

// relationCandidates answers from the statement's FROM scope: objects,
// columns, members of a qualifier, and multi-part names.
func (p *QueryPanel) relationCandidates(pos *completionPosition, inv *completionInventory, post *completionPost) []editor.CompletionItem {
	sysInv := p.app.ensureSysCompletionInventory(p.conn)
	scope, refs, clause, tokens := pos.scope, pos.refs, pos.clause, pos.tokens
	chain, qualifier, prefix := pos.chain, pos.qualifier, pos.prefix

	// Temp tables and table variables are declared in a different statement from
	// the one using them, so their shapes come from a scan of the whole
	// GO-delimited batch plus the temp tables the batches above carry in: the one
	// piece of cross-statement work a keystroke does. bindingsWanted keeps it off
	// the path of scripts that name none, and p.completionBatch re-lexes only what
	// changed since the last scan. The sigil test starts at the top, not the
	// batch: a temp table outlives GO.
	var bindings []sqlparse.Binding
	wantBindings := bindingsWanted(clause, scope.Query, refs, scope.CTEs, qualifier, prefix)
	if pos.hasQualifier {
		for _, outer := range scope.Outer {
			wantBindings = wantBindings || bindingsWanted(clause, outer.Query, nil, outer.CTEs, qualifier, prefix)
		}
	}
	// An INSERT without INTO leaves its target out of the query's refs.
	wantBindings = wantBindings || pos.cc.output != nil && refsUseSigil(refs)
	order, ordering := orderNamesAt(pos)
	wantBindings = wantBindings || ordering && order.Only && bindingsWanted(clause, order.Query, nil, scope.CTEs, "", "")
	if wantBindings && sqlparse.ContainsSigil(pos.buf, 0) {
		bindings = p.completionBatch.Bindings(pos.req.Lines, pos.buf, pos.req.Row)
	}
	// A three-part ref whose database's inventory is still loading leaves
	// pending set: the column answer would be missing its columns, so the
	// loading row stands in until refreshSysCompletionPopups re-asks.
	var pending bool
	rc := p.panelResolveCtx(inv, scope.CTEs, bindings, &pending)
	if ordering && order.Only {
		// Nothing but the first branch's names is legal here, keywords included.
		post.keywords = nil
		items := p.columnItemsFor(orderColumns(rc, order.Query, pos.buf), prefix)
		if pending {
			return []editor.CompletionItem{loadingCompletionItem}
		}
		return items
	}
	var rels []relation
	if pos.cc.output != nil && !pos.hasQualifier {
		// An OUTPUT column needs its qualifier: names alone, resolved or not.
		for _, ref := range refs {
			rels = append(rels, relation{name: refName(ref)})
		}
	} else {
		rels = resolveRefs(rc, refs)
	}
	sourceObject := clause == sqlparse.ClauseTable && !pos.cc.scalar
	qualifiedRelation := false
	if pos.hasQualifier && !sourceObject {
		matches := func(ref sqlparse.FromRef) bool {
			name := cmp.Or(ref.Alias, ref.Name)
			return inv.sameName(name, qualifier)
		}
		qualifiedRelation = slices.ContainsFunc(refs, matches)
		if !qualifiedRelation {
		outerScopes:
			for _, outer := range scope.Outer {
				for _, ref := range outer.Refs {
					if matches(ref) {
						qualifiedRelation = true
						outerRC := rc
						outerRC.ctes = outer.CTEs
						rels = append(rels, resolveRefs(outerRC, []sqlparse.FromRef{ref})...)
						break outerScopes
					}
				}
			}
		}
	}
	if pos.state == sqlparse.LexNormal && pos.memberAccess && pos.cc.scalar {
		if spatial, handled := p.spatialMemberCandidates(pos.stmt, tokens, pos.pre.GoStart, pos.at, pos.upTo, rels, inv.collation, prefix); handled {
			return spatial
		}
	}
	var scalarFunctions []editor.CompletionItem
	scalarAllowed := func(cc completionContext, at int) bool {
		// UDFs share grammar gates, but not Fabric's built-in GROUP BY restriction.
		if cc.clause == "GROUP" {
			cc.classifyPosition(pos.stmt, at, false)
		}
		if cc.parenthesized && !cc.scalar && !cc.only && p.conn.IsFabricDW() {
			start := 0
			if scope.Query != nil {
				start = scope.Query.StartAt(at)
			}
			stack, _ := completionFrames(pos.stmt, pos.stmtTokens, start, at, true)
			if len(stack) > 1 {
				p.parenthesizedPosition(pos.stmt, stack, at, false, &cc)
			}
		}
		return cc.scalar && !cc.only
	}
	scalarContext := scalarAllowed(pos.cc, pos.at)
	var aliases []editor.CompletionItem
	if ordering {
		aliases = p.orderAliasItems(order.Query, pos.buf, rels, inv.collation, prefix)
	}
	// Classify before the schema, so AS/COLLATE stay name-only contexts.
	if pos.hasQualifier && len(chain) == 1 {
		for i := len(pos.tokens) - 1; i > 0; i-- {
			if pos.tokens[i].Start < pos.at && pos.tokens[i].Kind == sqlparse.TokenDot {
				cc := p.analyzeCompletionContext(pos.stmt, pos.stmtTokens, scope.Query, pos.tokens[i-1].Start)
				scalarContext = scalarAllowed(cc, pos.tokens[i-1].Start)
				break
			}
		}
	}
	if scalarContext && !qualifiedRelation && len(chain) < 2 {
		scalarFunctions = p.scalarFunctionCandidates(inv, qualifier, prefix, pos.stmt, pos.forwardFrom)
	}
	loadingOr := func(items []editor.CompletionItem, wait bool) []editor.CompletionItem {
		if len(items) == 0 && wait {
			return []editor.CompletionItem{loadingCompletionItem}
		}
		return items
	}
	if len(tokens) >= 2 && keywordIs(tokens[0], "TRUNCATE") && keywordIs(tokens[1], "TABLE") {
		if len(chain) > 0 {
			return loadingOr(p.ddlTargetCandidates(inv, "ALTER", "TABLE", chain, prefix))
		}
		items := p.tableCandidates(inv, sysInv, nil, bindings, prefix)
		return slices.DeleteFunc(items, func(item editor.CompletionItem) bool {
			return item.Detail != "schema" && item.Detail != "table" && item.Detail != "temp table" &&
				!strings.HasPrefix(item.Detail, "database")
		})
	}

	switch {
	case openQueryServer(pos):
		items := p.linkedServerItems(strings.ToLower(prefix))
		for i := range items {
			items[i].Text, items[i].Reopen = strings.TrimSuffix(items[i].Text, "."), false
		}
		sortCompletionItems(items)
		return items
	case len(chain) >= 2:
		return loadingOr(p.chainCandidates(inv, sysInv, chain, prefix))
	case pos.hasQualifier:
		if qualifiedRelation {
			if pos.cc.starColumn && pos.cc.starRef != "" && !gosmo.SameName(inv.collation, qualifier, pos.cc.starRef) {
				return nil
			}
			if r, ok := findRelation(inv.collation, rels, qualifier); ok {
				return withoutExcluded(p.columnItemsFor(r.columns(), prefix), pos.cc, inv.collation)
			}
			return loadingOr(nil, pending)
		}
		for _, in := range []*completionInventory{inv, sysInv} {
			if in != nil {
				if objs, ok := in.bySchema.Get(qualifier); ok {
					if sourceObject {
						return p.objectItems(objs, prefix)
					}
					return scalarFunctions
				}
			}
		}
		if sourceObject {
			rels = nil
		}
		if pos.cc.output != nil {
			// A table outside the clause's refs, the target's own name included.
			if _, ok := resolveQualifierToRelation(inv, sysInv, nil, qualifier); ok {
				return nil
			}
		}
		items, wait := p.memberCandidates(inv, sysInv, rels, qualifier, prefix)
		return loadingOr(append(items, scalarFunctions...), wait || pending)
	case sourceObject:
		return p.tableCandidates(inv, sysInv, scope.CTEs, bindings, prefix)
	case pending:
		return []editor.CompletionItem{loadingCompletionItem}
	case len(rels) == 0 && pos.cc.clause != "GROUP":
		// Column context but nothing resolvable FROM'd yet: no columns to
		// pull, so fall back to the object list.
		items := append(p.tableCandidates(inv, sysInv, nil, bindings, prefix), scalarFunctions...)
		items = append(aliases, items...)
		return append(p.outerReferenceItems(scope, inv.collation, prefix), items...)
	case pos.cc.starColumn:
		if pos.cc.starRef != "" {
			r, _ := findRelation(inv.collation, rels, pos.cc.starRef)
			rels = []relation{r}
		}
		items := append(withoutExcluded(p.scopedColumnCandidates(rels, inv.collation, prefix), pos.cc, inv.collation), renamedItems(pos.cc, inv.collation, prefix)...)
		// One source needs no qualifier; a JOIN's tells same-named columns apart.
		if pos.cc.starBare || len(rels) == 1 {
			items = slices.DeleteFunc(items, func(item editor.CompletionItem) bool { return item.Detail == "table reference" })
		}
		return items
	default:
		items := append(withoutExcluded(p.scopedColumnCandidates(rels, inv.collation, prefix), pos.cc, inv.collation),
			renamedItems(pos.cc, inv.collation, prefix)...)
		items = append(items, p.outerReferenceItems(scope, inv.collation, prefix)...)
		if scalarContext || pos.cc.analytic && !pos.cc.frame.aggregate && p.conn.IsFabricDW() {
			pl := strings.ToLower(prefix)
			items = append(items, p.schemaItems(inv.catalog.Schemas, pl)...)
			if sysInv != nil && sysInv.catalog != nil {
				items = append(items, p.schemaItems(sysInv.catalog.Schemas, pl)...)
			}
		}
		items = append(items, scalarFunctions...)
		if len(aliases) > 0 {
			items = append(items, aliases...)
			sortCompletionItemsInContext(items, false)
		}
		return append(p.joinConditionCandidates(pos, rc), items...)
	}
}

// withoutExcluded drops the columns a star's EXCLUDE already names, and those
// its LIKE patterns leave out (starModifierArgument).
func withoutExcluded(items []editor.CompletionItem, cc completionContext, collation string) []editor.CompletionItem {
	if len(cc.excluded) == 0 && len(cc.starLikes) == 0 {
		return items
	}
	excluded := newNameSet(collation)
	for _, name := range cc.excluded {
		excluded.Add(name)
	}
	type like struct {
		re  *regexp.Regexp
		not bool
	}
	var likes []like
	for _, l := range cc.starLikes {
		if re := likeRegexp(l.pattern, collation); re != nil {
			likes = append(likes, like{re, l.not})
		}
	}
	return slices.DeleteFunc(items, func(item editor.CompletionItem) bool {
		if item.Detail == "table reference" {
			return false
		}
		return excluded.Has(item.Label) || slices.ContainsFunc(likes, func(l like) bool { return l.re.MatchString(item.Label) == l.not })
	})
}

// renamedItems are the names a star's RENAME gave its columns, which the later
// modifiers see in place of the old ones, less any an EXCLUDE then took.
func renamedItems(cc completionContext, collation, prefix string) []editor.CompletionItem {
	excluded := newNameSet(collation)
	for _, name := range cc.excluded {
		excluded.Add(name)
	}
	var items []editor.CompletionItem
	for _, name := range cc.renamed {
		if !excluded.Has(name) && strings.HasPrefix(strings.ToLower(name), strings.ToLower(prefix)) {
			items = append(items, editor.CompletionItem{Text: name, Label: name, Detail: "renamed column"})
		}
	}
	return items
}

// outerReferenceItems offer the outer queries' references (outerRelations)
// after the query's own references and columns: the nearer scope first.
func (p *QueryPanel) outerReferenceItems(s sqlparse.Scope, collation, prefix string) []editor.CompletionItem {
	items := p.scopedColumnCandidates(outerRelations(s, collation), collation, prefix)
	for i := range items {
		items[i].Detail = "outer reference"
	}
	return items
}

// outerRelations is the references of the queries around s's that no nearer
// one hides, by name alone: their columns come after "alias.".
func outerRelations(s sqlparse.Scope, collation string) []relation {
	seen := newNameSet(collation)
	for _, ref := range s.Refs {
		seen.Add(refName(ref))
	}
	var rels []relation
	for _, outer := range s.Outer {
		for _, ref := range outer.Refs {
			if name := refName(ref); name != "" && !seen.Has(name) {
				seen.Add(name)
				rels = append(rels, relation{name: name})
			}
		}
	}
	return rels
}

// bindingsWanted reports whether this keystroke's answer can depend on the batch's
// declarations: something it is about to resolve carries a temp-table or
// table-variable sigil — a FROM-scope name at any nesting, a CTE body's, or the
// name being typed — or it is a table clause, where every temp table in the batch
// belongs in the list even before the sigil is typed.
//
// It gates the batch scan ScanBindings needs. A column-context keystroke in a
// script that merely passes scalar variables around ("WHERE id = @id") names no
// table variable, so it never pays for one.
func bindingsWanted(clause sqlparse.Clause, q *sqlparse.Query, refs []sqlparse.FromRef, ctes []sqlparse.CTE, qualifier, prefix string) bool {
	if clause == sqlparse.ClauseTable || sqlparse.HasSigil(qualifier) || sqlparse.HasSigil(prefix) {
		return true
	}
	for _, cte := range ctes {
		if queryUsesSigil(cte.Body, 0) {
			return true
		}
	}
	if q != nil {
		return queryUsesSigil(q, 0)
	}
	return refsUseSigil(refs)
}

// queryUsesSigil walks one query's refs, derived tables, sub-SELECTs and CTE
// bodies, bounded by the same depth cap relation resolution uses.
func queryUsesSigil(q *sqlparse.Query, depth int) bool {
	if q == nil || depth >= maxRelationDepth {
		return false
	}
	if refsUseSigil(q.From) {
		return true
	}
	for _, r := range q.From {
		if queryUsesSigil(r.Derived, depth+1) {
			return true
		}
	}
	for _, sub := range q.Subqueries {
		if queryUsesSigil(sub, depth+1) {
			return true
		}
	}
	return slices.ContainsFunc(q.CTEs, func(cte sqlparse.CTE) bool { return queryUsesSigil(cte.Body, depth+1) })
}

func refsUseSigil(refs []sqlparse.FromRef) bool {
	return slices.ContainsFunc(refs, func(r sqlparse.FromRef) bool { return r.Derived == nil && r.Schema == "" && sqlparse.HasSigil(r.Name) })
}
