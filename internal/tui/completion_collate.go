package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// fabricCollations are the two collations a Fabric warehouse's columns take,
// its default first: what its sys.fn_helpcollations() lists.
var fabricCollations = []string{"Latin1_General_100_BIN2_UTF8", "Latin1_General_100_CI_AS_KS_WS_SC_UTF8"}

// collateClauses take COLLATE after an expression, a predicate clause's
// (predicateClause) too.
var collateClauses = []string{"SELECT", "ORDER", "GROUP", "PARTITION", "SET"}

// setValueStarted reports whether SET's assignment ending at from has its
// "=": its value takes COLLATE, its column does not.
func setValueStarted(buf []rune, start, from int) bool {
	if start < 0 {
		return false
	}
	depth, value := 0, false
	for i := start; i < from; {
		tok, _ := sqltext.Next(buf, i, from, sqltext.State{})
		if tok.Kind == sqltext.KindEnd {
			break
		}
		i = tok.End
		if tok.Kind != sqltext.KindPunct {
			continue
		}
		switch buf[tok.Start] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			value = value && depth != 0
		case '=':
			value = value || depth == 0
		}
	}
	return value
}

// collationCandidates offers the collations after COLLATE: a column's or
// database's from the server's list, an expression's from every name the
// engine takes (on Fabric gosmo.KnownCollations, its list being the
// columns' two). The database's own comes first (Fabric's two), then
// DATABASE_DEFAULT and CATALOG_DEFAULT, then the nearest kin (collationRank).
func (p *QueryPanel) collationCandidates(pos *completionPosition) ([]editor.CompletionItem, bool) {
	if pos.state != sqlparse.LexNormal || pos.hasQualifier || len(pos.chain) > 0 {
		return nil, false
	}
	var last sqlparse.Token
	for _, tok := range pos.tokens {
		if tok.Start >= pos.at {
			break
		}
		last = tok
	}
	if !keywordIs(last, "COLLATE") {
		return nil, false
	}
	fabric := p.conn.IsFabricDW()
	ddlAction, ddlType, _ := ddlCompletionTarget(pos.tokens, pos.at)
	st := pos.stmtTokens
	database := len(st) > 1 && (keywordIs(st[0], "CREATE") || keywordIs(st[0], "ALTER")) && strings.EqualFold(st[1].Text, "DATABASE")
	declared := database || (ddlAction == "CREATE" || ddlAction == "ALTER") &&
		slices.Contains([]string{"TABLE", "TYPE"}, ddlType)
	var names []string
	switch {
	case fabric && declared:
		names = slices.Clone(fabricCollations)
	case fabric:
		names = gosmo.KnownCollations()
	default:
		sys := p.app.ensureSysCompletionInventory(p.conn)
		if sys.loading {
			return []editor.CompletionItem{loadingCompletionItem}, true
		}
		// A copy: the appends and the filter below must not reach the cache.
		if names = slices.Clone(sys.collations); names == nil {
			names = gosmo.KnownCollations()
		}
	}
	if !fabric && !database || !declared {
		names = append(names, "DATABASE_DEFAULT", "CATALOG_DEFAULT")
	}
	// A database's collation sets its varchar columns' too.
	if database || slices.Contains(codePageTypes, p.operandType(pos, last.Start)) {
		names = slices.DeleteFunc(names, gosmo.CollationUnicodeOnly) // Msg 459
	}
	def := ""
	if inv := p.currentInventory(); inv != nil {
		def = inv.collation
	}
	pl := strings.ToLower(pos.prefix)
	type ranked struct {
		item editor.CompletionItem
		rank int
	}
	var list []ranked
	for _, name := range names {
		if ok, partial := nameMatch(name, pl); ok {
			list = append(list, ranked{editor.CompletionItem{Text: name, Label: name, Detail: "collation", Partial: partial},
				collationRank(name, def, fabric)})
		}
	}
	slices.SortFunc(list, func(a, b ranked) int {
		if a.item.Partial != b.item.Partial {
			if a.item.Partial {
				return 1
			}
			return -1
		}
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return strings.Compare(strings.ToLower(a.item.Label), strings.ToLower(b.item.Label))
	})
	items := make([]editor.CompletionItem, len(list))
	for i, r := range list {
		items[i] = r.item
	}
	return items, true
}

// collationRank orders name among the collations COLLATE offers: the
// database's default (Fabric's two), DATABASE_DEFAULT and CATALOG_DEFAULT,
// then on Fabric the Latin1_General UTF-8 ones and the other UTF-8 ones,
// elsewhere the default's own family and Latin1_General, then the rest.
func collationRank(name, def string, fabric bool) int {
	switch {
	case fabric && name == fabricCollations[0], !fabric && def != "" && strings.EqualFold(name, def):
		return 0
	case fabric && name == fabricCollations[1]:
		return 1
	case name == "DATABASE_DEFAULT" || name == "CATALOG_DEFAULT":
		return 2
	}
	latin := strings.HasPrefix(name, "Latin1_General_")
	if fabric {
		if strings.HasSuffix(name, "_UTF8") {
			if latin {
				return 3
			}
			return 4
		}
		return 6
	}
	if def != "" && collationFamily(name) == collationFamily(def) {
		return 3
	}
	if latin {
		return 5
	}
	return 6
}

// collationFamily is name's leading words before its version or options:
// Latin1_General of Latin1_General_100_CI_AS, SQL_Latin1_General_CP1 of
// SQL_Latin1_General_CP1_CI_AS.
func collationFamily(name string) string {
	parts := strings.Split(strings.ToUpper(name), "_")
	n := 0
	for n < len(parts) && !caseFlagWord(parts[n]) && strings.Trim(parts[n], "0123456789") != "" {
		n++
	}
	return strings.Join(parts[:n], "_")
}

func caseFlagWord(word string) bool {
	switch word {
	case "CI", "CS", "AI", "AS", "KS", "WS", "SC", "UTF8", "VSS", "BIN", "BIN2":
		return true
	}
	return false
}

// characterResults are the built-ins whose result may be a character string:
// a string function's, or its argument's or target type's (operandType tells
// CAST's apart).
var characterResults = strings.Fields("CAST CONVERT TRY_CAST TRY_CONVERT COALESCE ISNULL NULLIF IIF CHOOSE " +
	"MIN MAX GREATEST LEAST LAG LEAD FIRST_VALUE LAST_VALUE ANY_VALUE MIN_BY MAX_BY " +
	"CONCAT CONCAT_WS FORMAT LEFT LOWER LTRIM REPLACE REPLICATE REVERSE RIGHT RTRIM STUFF SUBSTRING TRIM UPPER " +
	"TRANSLATE UNISTR CHAR NCHAR QUOTENAME SOUNDEX SPACE STR STRING_ESCAPE STRING_AGG DATENAME " +
	"JSON_QUERY JSON_VALUE JSON_MODIFY JSON_ARRAY JSON_OBJECT JSON_ARRAYAGG JSON_OBJECTAGG " +
	"REGEXP_REPLACE REGEXP_SUBSTR BASE64_ENCODE AI_ANALYZE_SENTIMENT AI_CLASSIFY AI_EXTRACT AI_FIX_GRAMMAR " +
	"AI_GENERATE_RESPONSE AI_SUMMARIZE AI_TRANSLATE APP_NAME HOST_NAME ORIGINAL_LOGIN CURRENT_TIMEZONE " +
	"CURRENT_TIMEZONE_ID ERROR_MESSAGE ERROR_PROCEDURE FORMATMESSAGE DB_NAME SCHEMA_NAME OBJECT_NAME " +
	"OBJECT_SCHEMA_NAME OBJECT_DEFINITION COL_NAME TYPE_NAME USER_NAME SUSER_NAME SUSER_SNAME PARSENAME INDEX_COL " +
	"CURRENT_USER SESSION_USER SYSTEM_USER USER")

// collateFollows reports whether the expression in buf[start:from] ends in an
// operand COLLATE may follow: a name, a string literal, a call or
// parenthesized expression, a CASE's END. Not a number, a keyword or a
// collation's own name, a built-in's call returning no character string
// (LEN(Name), Msg 447), nor the list or query of IN, EXISTS, a
// quantifier, OVER, VALUES or WITHIN GROUP.
func collateFollows(buf []rune, start, from int) bool {
	var toks []sqltext.Token
	for i := start; i < from; {
		tok, _ := sqltext.Next(buf, i, from, sqltext.State{})
		if tok.Kind == sqltext.KindEnd {
			break
		}
		i = tok.End
		if tok.Kind != sqltext.KindComment && tok.Kind != sqltext.KindNewline {
			toks = append(toks, tok)
		}
	}
	if len(toks) == 0 {
		return false
	}
	word := func(i int) string {
		if i < 0 || toks[i].Kind != sqltext.KindWord {
			return ""
		}
		return strings.ToUpper(string(buf[toks[i].Start:toks[i].End]))
	}
	n := len(toks) - 1
	if word(n-1) == "COLLATE" {
		return false
	}
	switch tail := toks[n]; tail.Kind {
	case sqltext.KindString, sqltext.KindQuotedIdent:
		return true
	case sqltext.KindWord:
		w := word(n)
		switch {
		case (w == "ROWS" || w == "ROW") && n > 0 && (toks[n-1].Kind == sqltext.KindNumber ||
			strings.HasPrefix(word(n-1), "@") || buf[toks[n-1].Start] == ')'):
			return false // OFFSET 1 ROWS, FETCH NEXT @n ROW
		case w == "ONLY" && (word(n-1) == "ROWS" || word(n-1) == "ROW"):
			return false
		}
		return w == "END" || n > 0 && buf[toks[n-1].Start] == '.' || !gosmo.IsReservedKeyword(w) ||
			slices.Contains(characterResults, w)
	case sqltext.KindPunct:
		if buf[tail.Start] != ')' {
			return false
		}
		depth := 0
		for i := n; i >= 0; i-- {
			switch {
			case toks[i].Kind != sqltext.KindPunct:
			case buf[toks[i].Start] == ')':
				depth++
			case buf[toks[i].Start] == '(':
				if depth--; depth == 0 {
					w := word(i - 1)
					if _, builtin := completionBuiltins[w]; builtin && (i < 2 || buf[toks[i-2].Start] != '.') {
						return slices.Contains(characterResults, w)
					}
					return !slices.Contains([]string{"IN", "EXISTS", "ANY", "SOME", "ALL", "OVER", "VALUES", "GROUP",
						"ROLLUP", "CUBE", "SETS"}, w) && !parenthesizedCondition(buf, toks[i+1:n])
				}
			}
		}
	}
	return false
}

// parenthesizedCondition reports whether inner, a parenthesis's tokens, hold a
// condition rather than a value: "(Id = 1)", "(a AND b)". A query's or a
// CASE's own comparisons don't count.
func parenthesizedCondition(buf []rune, inner []sqltext.Token) bool {
	if len(inner) > 0 && inner[0].Kind == sqltext.KindWord &&
		slices.Contains([]string{"SELECT", "FROM", "WITH"}, strings.ToUpper(string(buf[inner[0].Start:inner[0].End]))) {
		return false
	}
	depth, cases := 0, 0
	for _, tok := range inner {
		text := strings.ToUpper(string(buf[tok.Start:tok.End]))
		switch {
		case tok.Kind == sqltext.KindPunct && text == "(":
			depth++
		case tok.Kind == sqltext.KindPunct && text == ")":
			depth--
		case depth != 0:
		case tok.Kind == sqltext.KindWord && text == "CASE":
			cases++
		case tok.Kind == sqltext.KindWord && text == "END":
			cases--
		case cases != 0:
		case tok.Kind == sqltext.KindPunct && strings.ContainsAny(text, "=<>!"),
			tok.Kind == sqltext.KindWord && slices.Contains([]string{"AND", "OR", "NOT", "LIKE", "IS", "BETWEEN", "IN", "EXISTS"}, text):
			return true
		}
	}
	return false
}

// collateTypeExcluded reports whether the operand before pos's word is known
// to hold no character string, so takes no COLLATE (Msg 447).
func (p *QueryPanel) collateTypeExcluded(pos *completionPosition) bool {
	return slices.Contains(nonCharacterTypes, p.operandType(pos, pos.at))
}

// operandType is the type, lower-cased and without its length ("varchar"), of
// the operand ending just before end, or "" when unknown: a column the
// scope's sources type (a CTE's, a temp table's too), a declared variable, or
// CAST's or CONVERT's target.
func (p *QueryPanel) operandType(pos *completionPosition, end int) string {
	toks := pos.stmtTokens
	for len(toks) > 0 && toks[len(toks)-1].Start >= end {
		toks = toks[:len(toks)-1]
	}
	n := len(toks) - 1
	if n < 0 {
		return ""
	}
	if toks[n].Kind != sqlparse.TokenIdent && toks[n].Kind != sqlparse.TokenParenClose {
		return ""
	}
	// The parser drops operators and literals: "Id = 'x'" ends in its string.
	raw, _ := sqltext.Next(pos.buf, toks[n].Start, end, sqltext.State{})
	for at := raw.End; ; {
		tok, _ := sqltext.Next(pos.buf, at, end, sqltext.State{})
		if tok.Kind == sqltext.KindEnd {
			break
		}
		if tok.Kind != sqltext.KindComment && tok.Kind != sqltext.KindNewline {
			return ""
		}
		at = tok.End
	}
	typeOf := func(typ string) string {
		typ, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(typ)), "(")
		return strings.TrimSpace(typ)
	}
	if toks[n].Kind == sqlparse.TokenParenClose {
		depth := 0
		for i := n; i >= 0; i-- {
			switch toks[i].Kind {
			case sqlparse.TokenParenClose:
				depth++
			case sqlparse.TokenParenOpen:
				if depth--; depth > 0 {
					continue
				}
				if i == 0 || toks[i-1].Kind != sqlparse.TokenIdent {
					// A name in parentheses, (Id), is the name's.
					if inner := toks[i+1 : n]; len(inner) > 0 && !slices.ContainsFunc(inner, func(tok sqlparse.Token) bool {
						return tok.Kind != sqlparse.TokenIdent && tok.Kind != sqlparse.TokenDot
					}) {
						return p.operandType(pos, toks[n].Start)
					}
					if i == 0 {
						return ""
					}
				}
				switch strings.ToUpper(toks[i-1].Text) {
				case "CONVERT", "TRY_CONVERT":
					if i+1 < n {
						return typeOf(toks[i+1].Text)
					}
				case "CAST", "TRY_CAST":
					for k, d := i+1, 0; k < n; k++ {
						switch toks[k].Kind {
						case sqlparse.TokenParenOpen:
							d++
						case sqlparse.TokenParenClose:
							d--
						}
						if d == 0 && strings.EqualFold(toks[k].Text, "AS") && k+1 < n {
							return typeOf(toks[k+1].Text)
						}
					}
				}
				// A declared column's or variable's type: varchar(10) COLLATE.
				return systemType(typeOf(toks[i-1].Text))
			}
		}
		return ""
	}
	name := toks[n].Text
	if n > 0 && toks[n-1].Kind == sqlparse.TokenIdent && !toks[n].Quoted {
		// A declaration's type with no length: a varchar COLLATE.
		if typ := systemType(strings.ToLower(name)); typ != "" {
			return typ
		}
	}
	if !toks[n].Quoted && strings.HasPrefix(name, "@") {
		if strings.HasPrefix(name, "@@") {
			switch strings.ToUpper(name) {
			case "@@SERVERNAME", "@@SERVICENAME", "@@VERSION", "@@LANGUAGE", "@@REMSERVER":
				return "nvarchar"
			}
			return "int" // @@ROWCOUNT, @@SPID, @@ERROR…: numbers
		}
		vars, _ := p.completionBatch.Variables(pos.req.Lines, pos.buf, pos.req.Row, pos.pre.BatchStart, end)
		for _, v := range slices.Backward(vars) {
			if !v.Table && gosmo.SameName(serverCollation(p.conn), v.Name, name) {
				return typeOf(v.Type)
			}
		}
		return ""
	}
	inv := p.currentInventory()
	if inv == nil || inv.catalog == nil {
		return ""
	}
	var bindings []sqlparse.Binding
	if refsUseSigil(pos.refs) {
		bindings = p.completionBatch.Bindings(pos.req.Lines, pos.buf, pos.req.Row)
	}
	var pending bool
	rels := resolveRefs(p.panelResolveCtx(inv, pos.scope.CTEs, bindings, &pending), pos.refs)
	// Then the queries around it, as the server binds a name.
	for _, outer := range pos.scope.Outer {
		rels = append(rels, resolveRefs(p.panelResolveCtx(inv, outer.CTEs, bindings, &pending), outer.Refs)...)
	}
	if n >= 2 && toks[n-1].Kind == sqlparse.TokenDot {
		r, ok := findRelation(inv.collation, rels, toks[n-2].Text)
		if !ok {
			return ""
		}
		rels = []relation{r}
	}
	for _, r := range rels {
		if col, ok := findColumnIn(inv.collation, r.columns(), name); ok {
			return typeOf(string(col.DataType))
		}
	}
	return ""
}

// nonCharacterTypes are the system types COLLATE refuses; codePageTypes the
// character ones a Unicode-only collation does (Msg 459). Any other type, an
// alias type's name too, may be a character string.
var (
	nonCharacterTypes = strings.Fields("bigint int smallint tinyint bit decimal numeric money smallmoney float real " +
		"date datetime datetime2 datetimeoffset smalldatetime time uniqueidentifier binary varbinary image " +
		"timestamp rowversion xml sql_variant geography geometry hierarchyid json vector")
	codePageTypes = []string{"char", "varchar", "text"}
)

// systemType is typ if it names a system type COLLATE takes or refuses.
func systemType(typ string) string {
	if slices.Contains(characterTypes, typ) || slices.Contains(nonCharacterTypes, typ) {
		return typ
	}
	return ""
}

// characterTypes are the types COLLATE applies to.
var characterTypes = []string{"char", "varchar", "nchar", "nvarchar", "text", "ntext", "sysname"}

// collateItem is COLLATE, reopening on the collations. Its space is its own:
// a space already after the caret stays, between the collation and what follows.
func collateItem(prefix string) (editor.CompletionItem, bool) {
	if !strings.HasPrefix("COLLATE", strings.ToUpper(prefix)) {
		return editor.CompletionItem{}, false
	}
	return editor.CompletionItem{Text: "COLLATE ", Label: "COLLATE", Detail: "keyword", Reopen: true,
		Soft: prefix == ""}, true
}
