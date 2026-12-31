package tui

import (
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

func ddlCompletionTarget(tokens []sqlparse.Token, from int) (action, objectType string, tail []sqlparse.Token) {
	end := 0
	for end < len(tokens) && tokens[end].Start < from {
		end++
	}
	tokens = tokens[:end]
	if len(tokens) < 2 || !(keywordIs(tokens[0], "CREATE") || keywordIs(tokens[0], "ALTER") || keywordIs(tokens[0], "DROP")) {
		return "", "", nil
	}
	action, at := strings.ToUpper(tokens[0].Text), 1
	if action == "CREATE" && len(tokens) >= 3 && keywordIs(tokens[1], "OR") && keywordIs(tokens[2], "ALTER") {
		action, at = "ALTER", 3
	}
	if at >= len(tokens) || tokens[at].Quoted {
		return "", "", nil
	}
	objectType = strings.ToUpper(tokens[at].Text)
	if objectType == "PROC" {
		objectType = "PROCEDURE"
	}
	switch objectType {
	case "TABLE", "VIEW", "PROCEDURE", "FUNCTION":
		return action, objectType, tokens[at+1:]
	case "SCHEMA", "INDEX", "DATABASE", "TRIGGER", "SEQUENCE", "TYPE", "SYNONYM":
		if action == "DROP" {
			return action, objectType, tokens[at+1:]
		}
	}
	return "", "", nil
}

func ddlColumnTypeChoices(tokens []sqlparse.Token, types ddlTypes) ([]string, bool) {
	open := slices.IndexFunc(tokens, func(tok sqlparse.Token) bool { return tok.Kind == sqlparse.TokenParenOpen })
	if open < 1 || !keywordAliasPosition(tokens[:open], 0) {
		return nil, false
	}
	return ddlColumnDefinitionChoices(tokens[open+1:], types, true)
}

// ddlColumnDefinitionChoices completes a column list; masked is a table's,
// whose columns take MASKED WITH (a table variable's or TABLE result's not).
func ddlColumnDefinitionChoices(tokens []sqlparse.Token, types ddlTypes, masked bool) ([]string, bool) {
	depth, start := 1, 0
	for i := start; i < len(tokens); i++ {
		switch tokens[i].Kind {
		case sqlparse.TokenParenOpen:
			depth++
		case sqlparse.TokenParenClose:
			depth--
			if depth == 0 {
				return nil, false
			}
		case sqlparse.TokenComma:
			if depth == 1 {
				start = i + 1
			}
		}
	}
	column := tokens[start:]
	if depth > 1 {
		if masked && len(column) > 1 {
			if choices := ddlNullabilityChoices(column[1:], types, true); choices != nil {
				return choices, true
			}
		}
		return ddlMaxLengthChoices(column), true
	}
	if depth != 1 || len(column) == 0 || column[0].Kind != sqlparse.TokenIdent ||
		keywordIs(column[0], "CONSTRAINT") || keywordIs(column[0], "PRIMARY") || keywordIs(column[0], "UNIQUE") ||
		keywordIs(column[0], "FOREIGN") || keywordIs(column[0], "CHECK") {
		return nil, true
	}
	if len(column) == 1 {
		return types.withUser(ddlDataTypes(types.fabric), false), true
	}
	return ddlNullabilityChoices(column[1:], types, masked), true
}

// ddlNullabilityChoices completes after a column's data type, written at
// rest[0]: NULL and NOT NULL once the type and its length are, NULL after a
// NOT. A table type takes neither. A masked (table) column takes MASKED
// right after its type only (NOT NULL MASKED is Msg 102), then the mask
// functions its type supports inside MASKED WITH (FUNCTION = ‸.
func ddlNullabilityChoices(rest []sqlparse.Token, types ddlTypes, masked bool) []string {
	end, typ, ok := types.match(rest, 0)
	if !ok || typ != nil && typ.Kind == gosmo.CatalogTableType {
		return nil
	}
	end, ok = ddlSkipTypeLength(rest, end)
	if !ok {
		return nil
	}
	choices := []string{"NULL", "NOT NULL"}
	// A character type takes its collation first: COLLATE name NOT NULL.
	if slices.Contains(characterTypes, strings.ToLower(rest[0].Text)) {
		if end == len(rest) {
			choices = append(choices, "COLLATE")
		} else if end+1 < len(rest) && keywordIs(rest[end], "COLLATE") {
			end += 2
		}
	}
	if masked {
		tail := rest[end:]
		if len(tail) == 0 {
			choices = append(choices, "MASKED")
		} else if keywordIs(tail[0], "MASKED") {
			close := slices.IndexFunc(tail, func(tok sqlparse.Token) bool { return tok.Kind == sqlparse.TokenParenClose })
			if close < 0 {
				return ddlMaskWithChoices(tail, rest[0].Text)
			}
			end += close + 1
		}
	}
	if end == len(rest) {
		return choices
	}
	if end+1 == len(rest) && keywordIs(rest[end], "NOT") {
		return []string{"NULL"}
	}
	return nil
}

// ddlAlterMaskChoices completes ALTER COLUMN c ADD|DROP, rest after it.
func ddlAlterMaskChoices(rest []sqlparse.Token, typ string) []string {
	if len(rest) == 0 {
		return []string{"MASKED"}
	}
	if keywordIs(rest[0], "MASKED") && !slices.ContainsFunc(rest, func(tok sqlparse.Token) bool { return tok.Kind == sqlparse.TokenParenClose }) {
		return ddlMaskWithChoices(rest, typ)
	}
	return nil
}

// ddlMaskWithChoices completes an open MASKED WITH (FUNCTION = ‸ at tail[0]
// with the masks a column of type typ takes, every one for "" (the "=" is
// keywordCandidates' to check: tokens drop operators). email() and
// partial() mask strings, random() numbers (Msg 16003 else); datetime()
// dates, but a time only by hour, minute or second (Msg 16005).
func ddlMaskWithChoices(tail []sqlparse.Token, typ string) []string {
	if len(tail) != 4 || !keywordIs(tail[1], "WITH") || tail[2].Kind != sqlparse.TokenParenOpen || !keywordIs(tail[3], "FUNCTION") {
		return nil
	}
	const email, partial, random, date, hour = `'email()'`, `'partial(1, "xxxxx", 1)'`, "'random(1, 100)'", `'datetime("Y")'`, `'datetime("h")'`
	switch strings.ToUpper(typ) {
	case "":
		return []string{"'default()'", email, partial, random, date}
	case "CHAR", "VARCHAR", "NCHAR", "NVARCHAR", "TEXT", "NTEXT":
		return []string{"'default()'", email, partial}
	case "TINYINT", "SMALLINT", "INT", "BIGINT", "DECIMAL", "NUMERIC", "FLOAT", "REAL", "MONEY", "SMALLMONEY":
		return []string{"'default()'", random}
	case "DATE", "DATETIME", "DATETIME2", "DATETIMEOFFSET", "SMALLDATETIME":
		return []string{"'default()'", date}
	case "TIME":
		return []string{"'default()'", hour}
	}
	return []string{"'default()'"}
}

// ddlSkipTypeLength steps end, the index after a data type's name, past its
// "(length)"; ok is false while that is still open.
func ddlSkipTypeLength(tokens []sqlparse.Token, end int) (int, bool) {
	if end < len(tokens) && tokens[end].Kind == sqlparse.TokenParenOpen {
		close := slices.IndexFunc(tokens[end+1:], func(tok sqlparse.Token) bool { return tok.Kind == sqlparse.TokenParenClose })
		if close < 0 {
			return end, false
		}
		end += close + 2
	}
	return end, true
}

// ddlTypes is what a DDL data-type position offers: the system types for the
// edition, then the database's user-defined ones, schema-qualified — alias
// and CLR types wherever a type goes, table types in a parameter list only.
// user is empty on Fabric, which has no CREATE TYPE, and until the
// database's inventory has loaded (ddlTypes reads it, never starts it).
type ddlTypes struct {
	fabric    bool
	user      []gosmo.CatalogType
	collation string
	// schemas is where an unqualified type name resolves after the system
	// types, in the server's order: the login's default schema, then dbo
	// (completionInventory.qualifierSchemas). Never another schema.
	schemas []string
	// columnType is the system type of a column of the table the statement in
	// tokens alters, "" when not known (an alias type too).
	columnType func(tokens []sqlparse.Token, column string) string
}

// ddlTypes is the type set p's database offers a DDL data-type position.
func (p *QueryPanel) ddlTypes() ddlTypes {
	t := ddlTypes{fabric: p.conn.IsFabricDW()}
	if t.fabric || p.app == nil {
		return t
	}
	if inv := p.currentInventory(); inv != nil {
		t.user, t.collation, t.schemas = inv.catalog.Types, inv.collation, inv.qualifierSchemas("")
		t.columnType = func(tokens []sqlparse.Token, column string) string { return p.alteredColumnType(inv, tokens, column) }
	}
	return t
}

// ddlUserTypeLabel is the schema-qualified name a user-defined type is offered
// and inserted as.
func ddlUserTypeLabel(typ gosmo.CatalogType) string {
	return gosmo.QuoteNameIfNeeded(typ.Schema) + "." + gosmo.QuoteNameIfNeeded(typ.Name)
}

// ddlUserTypeDetail is a user-defined type's popup detail.
func ddlUserTypeDetail(typ gosmo.CatalogType) string {
	switch typ.Kind {
	case gosmo.CatalogTableType:
		return "table type"
	case gosmo.CatalogClrType:
		return "CLR type"
	}
	return "alias type"
}

// withUser appends the user-defined types to names, table types only when
// table (a parameter list).
func (t ddlTypes) withUser(names []string, table bool) []string {
	for _, typ := range t.user {
		if table || typ.Kind != gosmo.CatalogTableType {
			names = append(names, ddlUserTypeLabel(typ))
		}
	}
	return names
}

// withKind appends the user-defined types of one kind to names.
func (t ddlTypes) withKind(names []string, kind gosmo.CatalogTypeKind) []string {
	for _, typ := range t.user {
		if typ.Kind == kind {
			names = append(names, ddlUserTypeLabel(typ))
		}
	}
	return names
}

// userType is the user-defined type offered as label, if one is.
func (t ddlTypes) userType(label string) (gosmo.CatalogType, bool) {
	for _, typ := range t.user {
		if ddlUserTypeLabel(typ) == label {
			return typ, true
		}
	}
	return gosmo.CatalogType{}, false
}

// match finds the data type written at tokens[at]: a system type or an
// unqualified user-defined one (one token), or schema.type (three). end is
// the index after it; typ is the user-defined type matched, nil for a
// system one. Names compare under the database collation. An unqualified
// name resolves as the server does: system type, then t.schemas in order —
// a type of that name in any other schema is not it.
func (t ddlTypes) match(tokens []sqlparse.Token, at int) (end int, typ *gosmo.CatalogType, ok bool) {
	if at >= len(tokens) || tokens[at].Kind != sqlparse.TokenIdent {
		return 0, nil, false
	}
	if at+2 < len(tokens) && tokens[at+1].Kind == sqlparse.TokenDot && tokens[at+2].Kind == sqlparse.TokenIdent {
		for i, u := range t.user {
			if gosmo.SameName(t.collation, u.Schema, tokens[at].Text) && gosmo.SameName(t.collation, u.Name, tokens[at+2].Text) {
				return at + 3, &t.user[i], true
			}
		}
		return 0, nil, false
	}
	if slices.ContainsFunc(ddlDataTypes(t.fabric), func(name string) bool { return keywordIs(tokens[at], strings.TrimSuffix(name, "(")) }) {
		return at + 1, nil, true
	}
	for _, schema := range t.schemas {
		for i, u := range t.user {
			if gosmo.SameName(t.collation, u.Schema, schema) && gosmo.SameName(t.collation, u.Name, tokens[at].Text) {
				return at + 1, &t.user[i], true
			}
		}
	}
	return 0, nil, false
}

// qualifiedTypeCandidates answers "schema.|" where a DDL data type goes: that
// schema's user-defined types, inserted by bare name after the typed
// qualifier. handled is false where the qualifier does not start a data
// type, leaving the position to the catalog-name path (which would offer
// the schema's tables here).
func (p *QueryPanel) qualifiedTypeCandidates(buf []rune, tokens []sqlparse.Token, query *sqlparse.Query, from, cursor int, prefix string) (items []editor.CompletionItem, handled bool) {
	end := 0
	for end < len(tokens) && tokens[end].Start < from {
		end++
	}
	if end < 2 || tokens[end-1].Kind != sqlparse.TokenDot || tokens[end-2].Kind != sqlparse.TokenIdent ||
		end >= 3 && tokens[end-3].Kind == sqlparse.TokenDot {
		return nil, false
	}
	schema := tokens[end-2]
	types := p.ddlTypes()
	// The position decides, not the names offered there: CHAR is a function in
	// an expression.
	action, objectType, tail := ddlCompletionTarget(tokens, schema.Start)
	column := false
	if action == "CREATE" && objectType == "TABLE" {
		_, column = ddlColumnTypeChoices(tail, types)
	}
	if !column && !p.analyzeCompletionContext(buf, tokens, query, schema.Start).datatype {
		return nil, false
	}
	system := ddlDataTypes(types.fabric)
	at, _ := p.keywordCandidates(buf, buf, tokens, query, schema.Start, cursor, "")
	for _, item := range at {
		typ, ok := types.userType(item.Label)
		if !ok {
			handled = handled || slices.ContainsFunc(system, func(name string) bool { return strings.TrimSuffix(name, "(") == item.Label })
			continue
		}
		handled = true
		if !gosmo.SameName(types.collation, typ.Schema, schema.Text) {
			continue
		}
		if ok, partial := nameMatch(typ.Name, strings.ToLower(prefix)); ok {
			item.Text, item.Soft, item.Partial = gosmo.QuoteNameIfNeeded(typ.Name), prefix == "", partial
			items = append(items, item)
		}
	}
	return items, handled
}

// ddlRoutineDataTypes is the system types a routine signature accepts.
func ddlRoutineDataTypes(fabric bool) []string {
	return slices.DeleteFunc(ddlDataTypes(fabric), func(name string) bool {
		return name == "IMAGE" || name == "NTEXT" || name == "TEXT" || name == "ROWVERSION"
	})
}

// ddlVariableDataTypes is the system types a local variable takes: not text,
// ntext or image (Msg 2739).
func ddlVariableDataTypes(fabric bool) []string {
	return slices.DeleteFunc(ddlDataTypes(fabric), func(name string) bool {
		return name == "IMAGE" || name == "NTEXT" || name == "TEXT"
	})
}

// ddlAliasBaseTypes is the system types CREATE TYPE … FROM takes: not the
// CLR, XML, JSON and vector types, rowversion or sysname (Msgs 222, 15226,
// 13657, 42212 on SQL Server 2025).
func ddlAliasBaseTypes(fabric bool) []string {
	return slices.DeleteFunc(ddlDataTypes(fabric), func(name string) bool {
		switch name {
		case "GEOGRAPHY", "GEOMETRY", "HIERARCHYID", "JSON", "ROWVERSION", "SYSNAME", "VECTOR(", "XML":
			return true
		}
		return false
	})
}

func ddlDataTypes(fabric bool) []string {
	// JSON and VECTOR are listed for every edition and gated by version and
	// edition in builtinDefinitions (builtinDataType).
	types := []string{"BIGINT", "BIT", "CHAR(", "DATE", "DATETIME2", "DECIMAL(", "FLOAT", "INT", "JSON", "NUMERIC(",
		"REAL", "SMALLINT", "TIME", "UNIQUEIDENTIFIER", "VARBINARY(", "VARCHAR(", "VECTOR("}
	if !fabric {
		types = append(types, "BINARY(", "DATETIME", "DATETIMEOFFSET", "GEOGRAPHY", "GEOMETRY", "HIERARCHYID",
			"IMAGE", "MONEY", "NCHAR(", "NTEXT", "NVARCHAR(", "ROWVERSION", "SMALLDATETIME", "SMALLMONEY",
			"SQL_VARIANT", "SYSNAME", "TEXT", "TINYINT", "XML")
	}
	return types
}

// batchObjectTokens is the whole batch up to from where it opens with a CREATE
// or ALTER of one of types, nil elsewhere: the statement's own tokens may start
// inside the object's body.
func batchObjectTokens(buf []rune, pre sqlparse.PrefixScan, from int, types ...string) []sqlparse.Token {
	head := keywordNextToken(buf[:from], pre.GoStart)
	if !keywordNextIs(buf[:from], head.Start, "CREATE") && !keywordNextIs(buf[:from], head.Start, "ALTER") {
		return nil
	}
	at := head.End
	// Split, not one "CREATE OR ALTER" literal: this matches typed text and
	// emits nothing, which TestOnlyKnownSitesEmitCreateOrAlter cannot tell.
	if strings.EqualFold(string(buf[head.Start:head.End]), "CREATE") && keywordNextIs(buf[:from], at, "OR ALTER") {
		at = keywordNextToken(buf[:from], keywordNextToken(buf[:from], at).End).End
	}
	if !slices.ContainsFunc(types, func(word string) bool { return keywordNextIs(buf[:from], at, word) }) {
		return nil
	}
	if len(pre.Tokens) > 0 && pre.Tokens[0].Start == head.Start {
		end := 0
		for end < len(pre.Tokens) && pre.Tokens[end].Start < from {
			end++
		}
		return pre.Tokens[:end]
	}
	// PrefixCache narrows to a body statement, not the enclosing routine.
	// Reconstruct only such batches; ordinary queries stay cached.
	tokens, _, _, _ := sqlparse.TokenizeRange(buf, pre.GoStart, from, false)
	return tokens
}

func ddlMaxLengthChoices(tokens []sqlparse.Token) []string {
	if len(tokens) < 2 || tokens[len(tokens)-1].Kind != sqlparse.TokenParenOpen {
		return nil
	}
	for _, typ := range []string{"VARCHAR", "NVARCHAR", "VARBINARY"} {
		if keywordIs(tokens[len(tokens)-2], typ) {
			return []string{"MAX"}
		}
	}
	return nil
}

func ddlParameterChoices(buf []rune, tokens []sqlparse.Token, from int, function, parenthesized bool, types ddlTypes) ([]string, bool) {
	start, depth := 0, 0
	for i, tok := range tokens {
		switch tok.Kind {
		case sqlparse.TokenParenOpen:
			depth++
		case sqlparse.TokenParenClose:
			depth--
		case sqlparse.TokenComma:
			if depth == 0 {
				start = i + 1
			}
		}
	}
	param := tokens[start:]
	if len(param) == 0 || !sqlparse.HasSigil(param[0].Text) || param[0].Quoted {
		return nil, false
	}
	at := 1
	if at < len(param) && keywordIs(param[at], "AS") {
		at++
	}
	if at == len(param) {
		return types.withUser(ddlRoutineDataTypes(types.fabric), true), true
	}
	if depth > 0 {
		return ddlMaxLengthChoices(param[at:]), true
	}
	// A table type must be READONLY, so that is all it is offered.
	typeEnd, typ, ok := types.match(param, at)
	if !ok {
		typeEnd = at + 1
	}
	if typ != nil && typ.Kind == gosmo.CatalogTableType && typeEnd == len(param) {
		return []string{"READONLY"}, false
	}
	afterType := keywordNextToken(buf, param[typeEnd-1].Start).End
	complete, last := keywordExpressionComplete(buf, afterType, from, "VALUE")
	tail := keywordNextToken(buf[:from], afterType)
	if tail.Kind != sqltext.KindEnd && !complete {
		return nil, false
	}
	if function {
		return nil, false
	}
	choices := []string{"AS"}
	if parenthesized {
		choices = nil
	}
	if !keywordIs(param[len(param)-1], "OUTPUT") && !keywordIs(param[len(param)-1], "OUT") &&
		!(last.Kind == sqltext.KindWord && strings.EqualFold(string(buf[last.Start:last.End]), "READONLY")) {
		choices = append(choices, "OUTPUT", "OUT")
	}
	return choices, false
}

// Only routine signatures and their first body keywords; SQL inside the body
// continues through the normal query completion path.
func ddlRoutineChoices(buf []rune, tail []sqlparse.Token, objectType string, from int, types ddlTypes) ([]string, bool, bool) {
	if len(tail) == 0 || tail[0].Kind != sqlparse.TokenIdent {
		return nil, false, false
	}
	nameEnd := 1
	for nameEnd+1 < len(tail) && tail[nameEnd].Kind == sqlparse.TokenDot && tail[nameEnd+1].Kind == sqlparse.TokenIdent {
		nameEnd += 2
	}
	if nameEnd < len(tail) && tail[nameEnd].Kind == sqlparse.TokenDot {
		return nil, false, false
	}
	tail = tail[nameEnd:]
	function := objectType == "FUNCTION"
	h, ok := scanRoutineHeader(tail, function)
	if !ok {
		return nil, false, false
	}
	if h.options && h.optionExpected {
		return nil, false, true
	}
	if h.options && h.as < 0 {
		return []string{"AS"}, false, true
	}
	if h.as >= 0 {
		choices, handled := ddlRoutineBodyChoices(buf, tail, h, from, function, types.fabric)
		return choices, false, handled
	}
	return ddlRoutineSignatureChoices(buf, tail, h, from, function, types)
}

// routineHeader locates a routine header's RETURNS and its body's AS (-1
// when absent) in tail, the tokens after the routine name; depth is the
// paren nesting at the end, options a WITH list (optionExpected: an option
// is still due).
type routineHeader struct {
	depth, returns, as      int
	options, optionExpected bool
}

// scanRoutineHeader is false where tail is not a routine header this
// completion understands (an unknown WITH option).
func scanRoutineHeader(tail []sqlparse.Token, function bool) (h routineHeader, ok bool) {
	h.returns, h.as = -1, -1
	for i, tok := range tail {
		switch tok.Kind {
		case sqlparse.TokenParenOpen:
			h.depth++
		case sqlparse.TokenParenClose:
			h.depth--
		default:
			if h.depth == 0 {
				if function && h.returns >= 0 && i > h.returns+1 && !h.optionExpected &&
					(keywordIs(tok, "BEGIN") || keywordIs(tok, "RETURN") && keywordIs(tail[h.returns+1], "TABLE")) {
					h.as = i - 1
					break
				}
				if keywordIs(tok, "WITH") {
					h.options, h.optionExpected = true, true
					continue
				}
				if h.options {
					// Any option's words (EXECUTE AS OWNER, INLINE = OFF,
					// RETURNS NULL ON NULL INPUT) until the body's AS;
					// moduleOptionCandidates knows which are valid.
					executeAS := keywordIs(tok, "AS") && (keywordIs(tail[i-1], "EXECUTE") || keywordIs(tail[i-1], "EXEC"))
					if (keywordIs(tok, "AS") || tok.Kind == sqlparse.TokenComma) && i >= 2 && keywordIs(tail[i-1], "AS") &&
						(keywordIs(tail[i-2], "EXECUTE") || keywordIs(tail[i-2], "EXEC")) {
						h.optionExpected = false // EXECUTE AS 'user' AS or ,: the literal is no token
					}
					switch {
					case tok.Kind == sqlparse.TokenComma:
						if h.optionExpected {
							return h, false
						}
						h.optionExpected = true
						continue
					case !keywordIs(tok, "AS") || executeAS:
						h.optionExpected = executeAS || keywordIs(tok, "EXECUTE") || keywordIs(tok, "EXEC")
						continue
					case h.optionExpected:
						return h, false
					}
				}
				if keywordIs(tok, "RETURNS") {
					h.returns = i
				}
				parameterAS := i > 0 && sqlparse.HasSigil(tail[i-1].Text) &&
					(i == 1 || tail[i-2].Kind == sqlparse.TokenComma)
				if keywordIs(tok, "AS") && !parameterAS {
					h.as = i
				}
			}
		}
		if h.as >= 0 {
			break
		}
	}
	return h, true
}

func (h routineHeader) inline(tail []sqlparse.Token) bool {
	return h.returns >= 0 && h.returns+1 < len(tail) && keywordIs(tail[h.returns+1], "TABLE")
}

// procedureFlowChoices and functionFlowChoices are the control-of-flow and
// other statements a routine body may start besides DML, DECLARE, SET and
// RETURN: a function allows no PRINT, RAISERROR, THROW, TRY, transaction or MERGE.
var (
	procedureFlowChoices = []string{"MERGE", "IF", "WHILE", "BEGIN TRY", "BEGIN TRAN", "PRINT", "RAISERROR", "THROW",
		"COMMIT", "ROLLBACK", "TRUNCATE"}
	functionFlowChoices = []string{"IF", "WHILE"}

	// procedureBodyChoices start a procedure's or a trigger's body.
	procedureBodyChoices = slices.Concat([]string{"BEGIN", "SELECT", "INSERT", "UPDATE", "DELETE", "DECLARE", "EXEC", "EXECUTE", "RETURN", "SET", "WITH"},
		procedureFlowChoices)
)

// ddlRoutineBodyChoices completes the first keywords after a routine's AS:
// RETURN for an inline function, BEGIN, the statements a BEGIN block opens
// with, and END where the block can close. An inline function's query is
// FROM-first too in a Fabric warehouse.
func ddlRoutineBodyChoices(buf []rune, tail []sqlparse.Token, h routineHeader, from int, function, fabric bool) ([]string, bool) {
	inline := h.inline(tail)
	body := tail[h.as+1:]
	if len(body) == 0 {
		if function && inline {
			return []string{"RETURN"}, true
		}
		if !function {
			return procedureBodyChoices, true
		}
		return []string{"BEGIN"}, true
	}
	if len(body) == 1 && keywordIs(body[0], "BEGIN") {
		if function && !sqlparse.HasSigil(tail[h.returns+1].Text) {
			return slices.Concat([]string{"DECLARE", "SET", "SELECT", "RETURN"}, functionFlowChoices), true
		}
		if function {
			return slices.Concat([]string{"SELECT", "INSERT", "UPDATE", "DELETE", "DECLARE", "SET", "RETURN"}, functionFlowChoices), true
		}
		return slices.Concat([]string{"TRY", "TRAN", "TRANSACTION", "SELECT", "INSERT", "UPDATE", "DELETE", "DECLARE", "EXEC", "EXECUTE", "RETURN", "SET", "WITH", "END"},
			procedureFlowChoices), true
	}
	if function && inline && keywordIs(body[0], "RETURN") &&
		(len(body) == 1 || len(body) == 2 && body[1].Kind == sqlparse.TokenParenOpen) {
		if fabric {
			return []string{"SELECT", "FROM"}, true
		}
		return []string{"SELECT"}, true
	}
	if !inline && len(body) > 0 && keywordIs(body[0], "BEGIN") {
		return ddlRoutineBlockChoices(buf, tail, body, h.returns, from, function)
	}
	return nil, false
}

// ddlRoutineBlockChoices completes inside an open BEGIN … END body: the next
// statement after a ';', and END. A RETURN's value is returnValueCandidates'.
func ddlRoutineBlockChoices(buf []rune, tail, body []sqlparse.Token, returns, from int, function bool) ([]string, bool) {
	blocks, cases, parens, lastReturn := 0, 0, 0, -1
	for i, tok := range body {
		switch tok.Kind {
		case sqlparse.TokenParenOpen:
			parens++
		case sqlparse.TokenParenClose:
			parens--
		}
		if keywordIs(tok, "CASE") {
			cases++
		} else if keywordIs(tok, "RETURN") && cases == 0 && parens == 0 {
			lastReturn = i
		} else if keywordIs(tok, "BEGIN") {
			transaction := i+1 < len(body) && (keywordIs(body[i+1], "TRAN") ||
				keywordIs(body[i+1], "TRANSACTION") || keywordIs(body[i+1], "DISTRIBUTED"))
			if !transaction {
				blocks++
			}
		} else if keywordIs(tok, "END") {
			if cases > 0 {
				cases--
			} else {
				blocks--
			}
		}
	}
	if blocks <= 0 {
		return nil, false
	}
	if function && cases == 0 && parens == 0 && lastReturn >= 0 &&
		keywordStatementStart(buf, body[lastReturn].Start, from) == body[lastReturn].Start {
		value := body[lastReturn].Start + len("RETURN")
		if phrase, _ := timeZonePhrase(buf, body[lastReturn+1:], value, from); phrase != "" {
			return []string{phrase}, true
		}
		complete, _ := keywordExpressionComplete(buf, value, from, "VALUE")
		if complete || returns+1 < len(tail) && sqlparse.HasSigil(tail[returns+1].Text) {
			return []string{"END"}, true
		}
	}
	last := keywordNextToken(buf, body[len(body)-1].Start)
	for next := keywordNextToken(buf[:from], last.End); next.Kind != sqltext.KindEnd; next = keywordNextToken(buf[:from], last.End) {
		last = next
	}
	if blocks > 0 && cases == 0 && last.Kind == sqltext.KindPunct && buf[last.Start] == ';' {
		choices := []string{"SELECT", "INSERT", "UPDATE", "DELETE", "DECLARE", "SET", "RETURN", "END"}
		if !function {
			choices = append(slices.Concat(choices, procedureFlowChoices), "EXEC", "EXECUTE", "WITH")
		} else {
			choices = slices.Concat(choices, functionFlowChoices)
		}
		return choices, true
	}
	if blocks > 0 && cases == 0 && from < len(buf) && sqltext.IsWordRune(buf[from]) &&
		strings.HasPrefix("END", strings.ToUpper(string(buf[from:keywordNextToken(buf, from).End]))) {
		last := body[len(body)-1]
		start := last.Start
		if keywordIs(last, "RETURN") {
			start += len("RETURN")
		}
		if complete, _ := keywordExpressionComplete(buf, start, from, "VALUE"); complete {
			return []string{"END"}, true
		}
	}
	return nil, false
}

// ddlRoutineSignatureChoices completes a routine header before its AS: the
// parameter list, RETURNS and its type, and AS itself.
func ddlRoutineSignatureChoices(buf []rune, tail []sqlparse.Token, h routineHeader, from int, function bool, types ddlTypes) ([]string, bool, bool) {
	if h.returns >= 0 {
		result := tail[h.returns+1:]
		if len(result) == 0 {
			return append(types.withUser(ddlRoutineDataTypes(types.fabric), false), "TABLE"), true, true
		}
		if sqlparse.HasSigil(result[0].Text) {
			if len(result) == 1 {
				return []string{"TABLE("}, true, true
			}
			if len(result) < 3 || !keywordIs(result[1], "TABLE") || result[2].Kind != sqlparse.TokenParenOpen {
				return nil, false, true
			}
			if h.depth > 0 {
				choices, _ := ddlColumnDefinitionChoices(result[3:], types, false)
				return choices, true, true
			}
		}
		if h.depth == 0 {
			return []string{"AS"}, false, true
		}
		return ddlMaxLengthChoices(result), true, true
	}
	if h.depth > 0 {
		if tail[0].Kind == sqlparse.TokenParenOpen {
			choices, datatype := ddlParameterChoices(buf, tail[1:], from, function, true, types)
			return choices, datatype, true
		}
		choices, datatype := ddlParameterChoices(buf, tail, from, function, false, types)
		return choices, datatype, true
	}
	if function {
		if len(tail) > 0 && tail[len(tail)-1].Kind == sqlparse.TokenParenClose {
			return []string{"RETURNS"}, false, true
		}
		return nil, false, true
	}
	if len(tail) == 0 {
		return []string{"AS"}, false, true
	}
	if tail[0].Kind == sqlparse.TokenParenOpen && tail[len(tail)-1].Kind == sqlparse.TokenParenClose {
		return []string{"AS"}, false, true
	}
	choices, datatype := ddlParameterChoices(buf, tail, from, function, false, types)
	return choices, datatype, true
}

// alteredColumnType is types.columnType for the ALTER TABLE in tokens.
func (p *QueryPanel) alteredColumnType(inv *completionInventory, tokens []sqlparse.Token, column string) string {
	var name []string
	for i := len(tokens) - 2; i >= 0; i-- {
		if !keywordIs(tokens[i], "ALTER") || !keywordIs(tokens[i+1], "TABLE") {
			continue
		}
		for j := i + 2; j < len(tokens) && tokens[j].Kind == sqlparse.TokenIdent; j += 2 {
			name = append(name, tokens[j].Text)
			if j+1 >= len(tokens) || tokens[j+1].Kind != sqlparse.TokenDot {
				break
			}
		}
		break
	}
	if len(name) == 0 || len(name) > 3 {
		return ""
	}
	pending := false
	_, table := joinTable(p.panelResolveCtx(inv, nil, nil, &pending), targetRef(name))
	if table == nil {
		return ""
	}
	for _, c := range table.Columns {
		if inv.sameName(c.Name, column) && slices.ContainsFunc(ddlDataTypes(false), func(t string) bool {
			return strings.EqualFold(strings.TrimSuffix(t, "("), string(c.DataType))
		}) {
			return string(c.DataType)
		}
	}
	return ""
}
