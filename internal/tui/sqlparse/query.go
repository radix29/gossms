package sqlparse

import (
	"slices"
	"strings"
)

// ---------------------------------------------------------------------------
// Query tree: CTEs, derived tables and subqueries
//
// The scans in scope.go and statement.go read the token stream flat, skipping
// whatever sits inside parentheses. The parser below builds a shallow tree of
// queries so a CTE body, a derived table and the cursor's own innermost SELECT
// each have a shape of their own. It is a lexical approximation, not a T-SQL
// parser: anything unrecognised becomes an unnamed item or a skipped span,
// never a guess.
// ---------------------------------------------------------------------------

// Query is one SELECT's completion-relevant shape.
type Query struct {
	CTEs   []CTE        // WITH-bound names this query and its children see
	Select []SelectItem // the select list, in order
	From   []FromRef    // FROM/JOIN/APPLY refs at this query's own level
	Joins  []Join       // this query's ON conditions, in order

	// Subqueries holds parenthesised sub-SELECTs that bind no name into this query
	// (an EXISTS or IN predicate, a scalar subquery in the select list) plus the
	// second and later branches of a UNION/EXCEPT/INTERSECT chain, whose result
	// names T-SQL takes from the first branch. Nothing resolves against them; they
	// are kept so a cursor inside one still finds its own scope.
	Subqueries []*Query

	// spans is every entry of the select list, the ones Select leaves out
	// included, with the text each covers (select_shape.go).
	spans []selectSpan

	// chained is the first branch of the set operation q is a later branch of
	// (order_by.go).
	chained *Query

	Start int // rune offset of the query's first token
	End   int // rune offset just past its last token, or of its closing ')'

	// bounded records that End is a real end (a ')' or a set operator closed the
	// query) rather than "as far as the tokens went". A cursor past an unbounded
	// query's End is still inside it: the half-typed statement completion exists
	// for.
	bounded bool

	// applies are its CROSS and OUTER APPLYs, in order.
	applies []apply

	// parenJoins bound the inside of each parenthesised join in From
	// (paren_join.go).
	parenJoins []parenJoin

	// sourceAt is where a MERGE's source starts in From, its target being before
	// it; 0 for any other query. arms are its WHEN clauses.
	sourceAt int
	arms     []mergeArm

	// tokStart/tokEnd bound this query's own tokens within the stream ScopeAt
	// was handed, for the clause scan.
	tokStart, tokEnd int
}

// Join is one ON condition and the two sides it joins, as indexes into the
// query's From. In "a JOIN b JOIN c ON … ON …" the first ON joins b to c, the
// second a to both.
type Join struct {
	On          int // rune offset of the ON keyword
	Left, Right []int
}

// apply is one APPLY: the ref it brought in and those of its left operand, the
// only ones of its FROM that ref's query can read (Msg 4104 for the rest: the
// items before a comma, and a in "a JOIN b CROSS APPLY (...) ON").
type apply struct {
	ref  int
	left []int
}

// joinOperands is the stack of join sides still waiting for their ON.
type joinOperands [][]int

// add stacks the refs that the introducer at toks[at] brought in: the last item
// of its list, q.From[item:], several refs for a parenthesised join. first is
// where the list started. An item that did not parse still takes its place,
// empty, so the ONs after it keep their own sides.
func (ops *joinOperands) add(q *Query, toks []Token, at, first, item int) {
	var side []int
	for i := item; i < len(q.From); i++ {
		side = append(side, i)
	}
	word := toks[at].Text
	cross := word == "APPLY" || word == "JOIN" && at > 0 && toks[at-1].Kind == TokenKeyword && toks[at-1].Text == "CROSS"
	switch {
	case cross && len(*ops) > 0:
		// No ON of its own: it extends the side before it.
		top := &(*ops)[len(*ops)-1]
		if word == "APPLY" {
			q.applies = append(q.applies, apply{ref: item, left: *top})
		}
		*top = slices.Concat(*top, side)
	case word == "JOIN" && item == first:
		*ops = append(*ops, side)
	default:
		// A new FROM, or a comma: joins do not reach back past either.
		*ops = joinOperands{side}
	}
}

// on closes the innermost open join with the ON at offset off.
func (ops *joinOperands) on(q *Query, off int) {
	n := len(*ops)
	if n < 2 {
		return
	}
	left, right := (*ops)[n-2], (*ops)[n-1]
	q.Joins = append(q.Joins, Join{On: off, Left: left, Right: right})
	*ops = append((*ops)[:n-2], slices.Concat(left, right))
}

// SelectItem is one entry of a select list.
type SelectItem struct {
	Star      bool // "*" (StarQual "") or "q.*" (StarQual "q")
	StarQual  string
	Qualifier string // "a" in "a.col"
	Name      string // "col" in "a.col" / "col"; "" for an expression
	Alias     string // AS alias, or a trailing bare identifier
	// StarMods are a Fabric star's modifiers, in written order.
	StarMods []StarModifier
}

// StarModifier is one modifier of a Fabric star: EXCLUDE, REPLACE or RENAME
// with the tokens inside its parentheses, or LIKE / NOT LIKE with its LIKE
// token (the pattern is a literal the tokens omit).
type StarModifier struct {
	Kind string
	Args []Token
	Like Token
}

// CTE is one WITH binding.
type CTE struct {
	Name    string
	Columns []string // explicit "(a, b, c)" list; nil when absent
	Body    *Query
}

// Scope is what is in scope at one cursor offset.
type Scope struct {
	Query  *Query    // innermost query containing the offset; nil if none parsed
	Refs   []FromRef // the refs of Query's From an expression there can read
	CTEs   []CTE     // visible CTE definitions, innermost first
	Clause Clause    // clause state within Query, not within the statement
	Outer  []Scope   // visible correlation scopes, nearest first; no Clause
}

// ScopeAt parses one statement's tokens into a Query tree and returns what is in
// scope at upTo: the innermost query containing it, the CTEs visible from there
// (its own plus every enclosing query's), and the clause state within that
// query.
//
// tokens must span a whole statement: the forward half matters as much as the
// prefix, since a CTE body typed below the cursor still defines the name the
// cursor completes against.
func ScopeAt(tokens []Token, upTo int) Scope {
	p := &queryParser{toks: tokens}
	root := p.parseChain()
	if root == nil {
		return Scope{}
	}
	f := scopeFinder{upTo: upTo}
	f.visit(root, nil, nil, 0)
	if f.best == nil {
		return Scope{}
	}
	return Scope{Query: f.best, Refs: f.best.refsAt(upTo), CTEs: f.ctes, Clause: clauseWithin(tokens, f.best, upTo), Outer: f.outer}
}

// scopeFinder walks the tree for the deepest query containing upTo, carrying
// the CTEs each level adds down with it.
type scopeFinder struct {
	upTo  int
	best  *Query
	depth int
	ctes  []CTE
	outer []Scope
}

func (f *scopeFinder) visit(q *Query, enclosing []CTE, outer []Scope, depth int) {
	// Innermost first, so a name rebound by an inner WITH wins.
	visible := enclosing
	if len(q.CTEs) > 0 {
		visible = append(append([]CTE{}, q.CTEs...), enclosing...)
	}
	// >= rather than >: two queries at one depth can both contain upTo only when
	// the earlier is unbounded, and then the later one is where the cursor is.
	if q.contains(f.upTo) && (f.best == nil || depth >= f.depth) {
		f.best, f.depth, f.ctes, f.outer = q, depth, visible, outer
	}
	for i := range q.CTEs {
		if q.CTEs[i].Body != nil {
			f.visit(q.CTEs[i].Body, visible, nil, depth+1)
		}
	}
	for i, r := range q.From {
		if r.Derived == nil {
			continue
		}
		// A derived table reads the queries around q but not its siblings in q's
		// FROM; one under APPLY reads its left operand too.
		correlated := outer
		if a := slices.IndexFunc(q.applies, func(a apply) bool { return a.ref == i }); a >= 0 {
			left := make([]FromRef, len(q.applies[a].left))
			for n, ref := range q.applies[a].left {
				left[n] = q.From[ref]
			}
			correlated = append([]Scope{{Query: q, Refs: left, CTEs: visible}}, outer...)
		}
		f.visit(r.Derived, visible, correlated, depth+1)
	}
	for _, s := range q.Subqueries {
		correlated := outer
		// Set-operation branches are siblings, not correlation parents.
		if q.contains(s.Start) {
			correlated = append([]Scope{{Query: q, Refs: q.refsAt(s.Start), CTEs: visible}}, outer...)
		}
		f.visit(s, visible, correlated, depth+1)
	}
}

func (q *Query) contains(off int) bool {
	if off < q.Start {
		return false
	}
	return !q.bounded || off <= q.End
}

// clauseWithin runs CurrentClause over q's own tokens up to the cursor. q's
// tokens start at its own paren depth 0, so CurrentClause's depth skipping
// lands on this query's clauses, not an enclosing statement's.
func clauseWithin(tokens []Token, q *Query, upTo int) Clause {
	lo, hi := q.tokStart, q.tokEnd
	for hi > lo && tokens[hi-1].Start >= upTo {
		hi--
	}
	tokens = tokens[lo:hi]
	for i := range tokens {
		if IsDistinctFrom(tokens, i) {
			filtered := append([]Token{}, tokens[:i]...)
			for j := i + 1; j < len(tokens); j++ {
				if !IsDistinctFrom(tokens, j) {
					filtered = append(filtered, tokens[j])
				}
			}
			return CurrentClause(filtered)
		}
	}
	return CurrentClause(tokens)
}

// ---------------------------------------------------------------------------
// The parser
// ---------------------------------------------------------------------------

type queryParser struct {
	toks []Token
	i    int
	item int // where in From the last FROM item parsed starts (parseRef)
}

func (p *queryParser) cur() (Token, bool) {
	if p.i < len(p.toks) {
		return p.toks[p.i], true
	}
	return Token{}, false
}

func (p *queryParser) at(k TokenKind) bool {
	t, ok := p.cur()
	return ok && t.Kind == k
}

func (p *queryParser) atKeyword(text string) bool {
	t, ok := p.cur()
	return ok && t.Kind == TokenKeyword && t.Text == text
}

// setOperators end a query branch: what follows is a sibling SELECT, not a
// continuation of this one.
var setOperators = map[string]bool{"UNION": true, "EXCEPT": true, "INTERSECT": true}

// refIntroducers are the keywords a table reference can follow. APPLY covers
// both CROSS and OUTER APPLY, whose leading keyword is skipped as noise. MERGE
// names its target directly or through INTO; its source follows USING, which
// is no keyword (it is a legal name) and is recognised only in a MERGE (see
// atMergeUsing).
var refIntroducers = map[string]bool{
	"FROM": true, "JOIN": true, "INTO": true, "UPDATE": true, "DELETE": true, "APPLY": true,
	"MERGE": true,
}

// IsDistinctFrom reports whether tokens[i] is the FROM in an IS [NOT] DISTINCT FROM predicate.
func IsDistinctFrom(tokens []Token, i int) bool {
	is := func(at int, word string) bool {
		return at >= 0 && at < len(tokens) && !tokens[at].Quoted && strings.EqualFold(tokens[at].Text, word)
	}
	return is(i, "FROM") && is(i-1, "DISTINCT") &&
		(is(i-2, "IS") || is(i-2, "NOT") && is(i-3, "IS"))
}

// IsWithinGroup reports whether tokens[i] is the GROUP in an ordered
// aggregate's "f(...) WITHIN GROUP (ORDER BY ...)", not the GROUP BY clause
// after an alias spelled "within".
func IsWithinGroup(tokens []Token, i int) bool {
	return i >= 2 && isKeyword(tokens[i], "GROUP") && !tokens[i-1].Quoted && identFold(tokens[i-1], "WITHIN") &&
		tokens[i-2].Kind == TokenParenClose && !(i+1 < len(tokens) && isKeyword(tokens[i+1], "BY"))
}

// isJoinHint reports whether the MERGE at toks[i] is a join hint ("INNER
// MERGE JOIN") rather than a MERGE statement.
func isJoinHint(toks []Token, i int) bool {
	return i > 0 && toks[i-1].Kind == TokenKeyword && joinHintPrefixes[toks[i-1].Text]
}

// atMergeUsing reports whether toks[i] is the USING that introduces a MERGE's
// source, given whether the statement so far is a MERGE.
func atMergeUsing(toks []Token, i int, inMerge bool) bool {
	return inMerge && i < len(toks) && identFold(toks[i], "USING") && !toks[i].Quoted
}

// selectListEnders stop a select list. FROM is the usual one; the rest catch a
// select list with no FROM at all.
var selectListEnders = map[string]bool{
	"FROM": true, "INTO": true, "WHERE": true, "GROUP": true, "ORDER": true, "HAVING": true, "QUALIFY": true,
}

// endsSelectList reports whether toks[i] is a word that ends the select list
// before it, not one inside an item (IS DISTINCT FROM, WITHIN GROUP).
func endsSelectList(toks []Token, i int) bool {
	t := toks[i]
	return t.Kind == TokenKeyword && (selectListEnders[t.Text] || setOperators[t.Text]) &&
		!IsDistinctFrom(toks, i) && !IsWithinGroup(toks, i)
}

func windowClauseAt(toks []Token, i int) bool {
	return i+2 < len(toks) && identFold(toks[i], "WINDOW") && !toks[i].Quoted &&
		toks[i+1].Kind == TokenIdent && toks[i+2].Kind == TokenKeyword && toks[i+2].Text == "AS"
}

// parseChain parses one query and the UNION/EXCEPT/INTERSECT branches chained
// onto it, returning the first (whose column names are the chain's) with the
// rest hung off its Subqueries.
func (p *queryParser) parseChain() *Query {
	head := p.parseBranch()
	if head == nil {
		return nil
	}
	for p.i < len(p.toks) {
		t := p.toks[p.i]
		if t.Kind != TokenKeyword || !setOperators[t.Text] {
			break
		}
		p.i++
		if p.atKeyword("ALL") {
			p.i++
		}
		if next := p.parseBranch(); next != nil {
			next.chained = head
			head.Subqueries = append(head.Subqueries, next)
		}
	}
	return head
}

// parseBranch parses one query up to its closing ')', a set operator, or the
// end of the tokens, leaving that terminator unconsumed.
func (p *queryParser) parseBranch() *Query {
	if p.i >= len(p.toks) {
		return nil
	}
	q := &Query{tokStart: p.i, Start: p.toks[p.i].Start}
	if p.atKeyword("WITH") {
		p.parseCTEs(q)
	}
	merge := false
	var ops joinOperands
	var joins JoinComma
	for p.i < len(p.toks) {
		t := p.toks[p.i]
		if t.Kind == TokenParenClose || (t.Kind == TokenKeyword && setOperators[t.Text]) {
			break
		}
		if joins.At(p.toks, p.i) {
			at, first := p.i, len(q.From)
			p.i++
			p.parseFromRefs(q)
			ops.add(q, p.toks, at, first, p.item)
			continue
		}
		switch {
		case t.Kind == TokenKeyword && t.Text == "SELECT":
			p.i++
			q.Select = p.parseSelectList(q)
		case len(q.arms) > 0 && (isKeyword(t, "UPDATE") || isKeyword(t, "DELETE")):
			p.i++ // a WHEN clause's action names no table: "DELETE OUTPUT …"
		case t.Kind == TokenKeyword && refIntroducers[t.Text] && !IsDistinctFrom(p.toks, p.i):
			if t.Text == "MERGE" && !isJoinHint(p.toks, p.i) {
				merge = true
			}
			hint := t.Text == "MERGE" && isJoinHint(p.toks, p.i)
			at, first := p.i, len(q.From)
			p.i++
			if t.Text != "FROM" && p.atKeyword("TOP") {
				p.skipSelectModifiers() // UPDATE/DELETE/MERGE TOP (n) [PERCENT] target
			}
			p.parseFromRefs(q)
			if t.Text == "INTO" {
				for i := first; i < len(q.From); i++ {
					q.From[i].Into = true
				}
			}
			if !hint {
				ops.add(q, p.toks, at, first, p.item)
			}
		case t.Kind == TokenKeyword && t.Text == "ON":
			ops.on(q, t.Start)
			p.i++
		case atMergeUsing(p.toks, p.i, merge):
			q.sourceAt = len(q.From)
			p.i++
			p.parseFromRefs(q)
		case merge && isKeyword(t, "WHEN"):
			if arm, ok := mergeArmAt(p.toks, p.i); ok {
				q.endArm(t.Start)
				q.arms = append(q.arms, arm)
			}
			p.i++
		case merge && endsMergeArms(p.toks, p.i):
			q.endArm(t.Start)
			p.i++
		case merge && isKeyword(t, "INSERT") && len(q.arms) > 0:
			p.i++
			if p.at(TokenParenOpen) {
				p.parseInsertColumns(q)
			}
		case t.Kind == TokenParenOpen:
			p.parseParenGroup(q)
		default:
			p.i++
		}
	}
	if p.i == q.tokStart {
		return nil // nothing here — an empty "()" or a stray terminator
	}
	q.tokEnd = p.i
	if t, ok := p.cur(); ok {
		q.End, q.bounded = t.Start, true
	} else {
		q.End = tokenEnd(p.toks[p.i-1])
	}
	return q
}

// parseCTEs parses "WITH name [(cols)] AS ( query ) {, ...}". Anything else
// following WITH (a table hint, EXECUTE ... WITH RESULT SETS) is not a CTE
// clause, so the parse is abandoned unless the first binding matches, and only
// the WITH itself is consumed.
//
// Bindings that did parse are kept even when a later one does not: the tail of a
// half-typed clause (from the comma just typed onwards) stops matching until the
// next binding's name arrives, and dropping earlier bindings would empty the
// completion popup on exactly the script this package exists for.
func (p *queryParser) parseCTEs(q *Query) {
	p.i++ // WITH
	// resume is where the branch loop picks up if a binding fails to parse: just
	// past the last complete one, so the abandoned tail is walked as ordinary
	// tokens exactly once and bodies already stored in ctes aren't re-walked as
	// subqueries.
	resume := p.i
	var ctes []CTE
	for {
		t, ok := p.cur()
		if !ok || t.Kind != TokenIdent {
			break
		}
		cte := CTE{Name: t.Text}
		p.i++
		if p.at(TokenParenOpen) {
			cols, ok := p.parseColumnNameList()
			if !ok {
				break
			}
			cte.Columns = cols
		}
		if !p.atKeyword("AS") {
			break
		}
		p.i++
		if !p.at(TokenParenOpen) {
			break
		}
		p.i++
		cte.Body = p.parseChain()
		if p.at(TokenParenClose) {
			p.i++
		}
		ctes = append(ctes, cte)
		resume = p.i
		if p.at(TokenComma) {
			p.i++
			continue
		}
		q.CTEs = ctes
		return
	}
	// A binding didn't match: keep the ones that did and let the branch loop walk
	// what follows as ordinary tokens. With none at all this is not a CTE clause,
	// and resume is still just past WITH.
	q.CTEs = ctes
	p.i = resume
}

// parseColumnNameList parses "( a, b, c )" at p.i, reporting false — and
// consuming nothing — for a parenthesised group holding anything else.
func (p *queryParser) parseColumnNameList() ([]string, bool) {
	start := p.i
	p.i++ // '('
	var names []string
	for {
		t, ok := p.cur()
		switch {
		case !ok:
			p.i = start
			return nil, false
		case t.Kind == TokenParenClose:
			p.i++
			return names, len(names) > 0
		case t.Kind == TokenIdent:
			names = append(names, t.Text)
			p.i++
		case t.Kind == TokenComma:
			p.i++
		default:
			p.i = start
			return nil, false
		}
	}
}

// parseSelectList parses from just past SELECT to the list's end, leaving p.i
// on the terminator.
func (p *queryParser) parseSelectList(q *Query) []SelectItem {
	p.skipSelectModifiers()
	var items []SelectItem
	var item []Token
	var mods []StarModifier
	q.spans = nil
	start := tokenEnd(p.toks[p.i-1])
	flush := func() {
		it, ok := classifySelectItem(item, mods)
		if ok {
			items = append(items, it)
		}
		span := selectSpan{item: it, named: ok, start: start, end: -1}
		if t, more := p.cur(); more {
			span.end, start = t.Start, t.Start+1
		}
		q.spans = append(q.spans, span)
		item, mods = item[:0], nil
	}
	for p.i < len(p.toks) {
		t := p.toks[p.i]
		switch {
		case t.Kind == TokenParenClose:
			flush()
			return items
		case endsSelectList(p.toks, p.i):
			flush()
			return items
		case windowClauseAt(p.toks, p.i):
			flush()
			return items
		case t.Kind == TokenIdent && !t.Quoted && (identFold(t, "FOR") || identFold(t, "OPTION")):
			// "SELECT @x FOR XML PATH", "SELECT 1 OPTION (MAXDOP 1)": a clause of a
			// select with no FROM, not the last item's alias.
			flush()
			return items
		case t.Kind == TokenComma:
			flush()
			p.i++
		case t.Kind == TokenParenOpen:
			// The group's contents are a sub-SELECT's or an expression's, not this item's
			// shape; keeping the brackets alone makes "COUNT(*) c" read as an expression
			// with a trailing alias.
			open, word := p.i, len(item)-1
			p.parseParenGroup(q)
			item = append(item, t)
			end := p.i
			if p.i > 0 && p.toks[p.i-1].Kind == TokenParenClose {
				item = append(item, p.toks[p.i-1])
				end--
			}
			if word > 0 && isWord(item[word], "EXCLUDE", "REPLACE", "RENAME") {
				mods = append(mods, StarModifier{Kind: strings.ToUpper(item[word].Text), Args: p.toks[open+1 : max(end, open+1)]})
			}
		case isWord(t, "LIKE"):
			kind := "LIKE"
			if n := len(item); n > 0 && isWord(item[n-1], "NOT") {
				kind = "NOT LIKE"
			}
			mods = append(mods, StarModifier{Kind: kind, Like: t})
			item = append(item, t)
			p.i++
		default:
			item = append(item, t)
			p.i++
		}
	}
	flush()
	return items
}

// skipSelectModifiers consumes DISTINCT/ALL/TOP n/TOP (n)/PERCENT/WITH TIES.
// PERCENT and TIES are not in sqlKeywordList (TIES is not even reserved), so
// they are matched as identifiers, and only where TOP has already been seen.
func (p *queryParser) skipSelectModifiers() {
	for {
		switch {
		case p.atKeyword("DISTINCT"), p.atKeyword("ALL"):
			p.i++
		case p.atKeyword("TOP"):
			p.i++
			// The count: "TOP (expr)", or the bare "10"/"@n" the lexer hands back as an
			// identifier (it keeps digits and '@'). Never a select item.
			if p.at(TokenParenOpen) {
				p.skipParenGroup()
			} else if p.at(TokenIdent) && !p.atIdentFold("PERCENT") {
				p.i++
			}
			if p.atIdentFold("PERCENT") {
				p.i++
			}
			if p.atKeyword("WITH") && p.i+1 < len(p.toks) && identFold(p.toks[p.i+1], "TIES") {
				p.i += 2
			}
		default:
			return
		}
	}
}

func (p *queryParser) atIdentFold(upper string) bool {
	t, ok := p.cur()
	return ok && identFold(t, upper)
}

func identFold(t Token, upper string) bool {
	return t.Kind == TokenIdent && strings.EqualFold(t.Text, upper)
}

// classifySelectItem reads one select-list item's tokens. Anything it does not
// recognise is an expression: named only if it carries an alias, dropped
// otherwise. mods are the item's star modifiers, kept only on a star.
func classifySelectItem(item []Token, mods []StarModifier) (SelectItem, bool) {
	if len(item) == 0 {
		return SelectItem{}, false
	}
	if len(mods) > 0 {
		if it, ok := modifiedStar(item, mods); ok {
			return it, true
		}
	}
	var it SelectItem
	if n := len(item); n >= 2 && item[n-1].Kind == TokenIdent {
		switch prev := item[n-2]; {
		case prev.Kind == TokenKeyword && prev.Text == "AS":
			it.Alias = item[n-1].Text
			item = item[:n-2]
		case prev.Kind == TokenIdent, prev.Kind == TokenParenClose, prev.Kind == TokenStar:
			it.Alias = item[n-1].Text
			item = item[:n-1]
		}
	}
	switch {
	case len(item) == 1 && item[0].Kind == TokenStar:
		it.Star = true
	case len(item) == 3 && item[0].Kind == TokenIdent && item[1].Kind == TokenDot && item[2].Kind == TokenStar:
		it.Star, it.StarQual = true, item[0].Text
	case len(item) == 1 && item[0].Kind == TokenIdent:
		it.Name = item[0].Text
	case len(item) == 3 && item[0].Kind == TokenIdent && item[1].Kind == TokenDot && item[2].Kind == TokenIdent:
		it.Qualifier, it.Name = item[0].Text, item[2].Text
	default:
		if it.Alias == "" {
			return SelectItem{}, false
		}
	}
	return it, true
}

// modifiedStar reads "*" or "q.*" followed by nothing but Fabric star
// modifiers: EXCLUDE, REPLACE or RENAME with its parentheses, LIKE or NOT LIKE
// (the pattern is a literal the tokens omit; N'…' leaves its N).
func modifiedStar(item []Token, mods []StarModifier) (SelectItem, bool) {
	var it SelectItem
	j := 1
	switch {
	case item[0].Kind == TokenStar:
	case len(item) >= 3 && item[0].Kind == TokenIdent && item[1].Kind == TokenDot && item[2].Kind == TokenStar:
		it.StarQual, j = item[0].Text, 3
	default:
		return SelectItem{}, false
	}
	for j < len(item) {
		switch {
		case isWord(item[j], "EXCLUDE", "REPLACE", "RENAME") && j+1 < len(item) && item[j+1].Kind == TokenParenOpen:
			j += 2
			if j < len(item) && item[j].Kind == TokenParenClose {
				j++
			}
		case isWord(item[j], "NOT") && j+1 < len(item) && isWord(item[j+1], "LIKE"):
			j++
		case isWord(item[j], "LIKE"):
			j++
			if j < len(item) && item[j].Kind == TokenIdent && !item[j].Quoted && strings.EqualFold(item[j].Text, "N") {
				j++
			}
		default:
			return SelectItem{}, false
		}
	}
	it.Star, it.StarMods = true, mods
	return it, true
}

// parseFromRefs parses the comma-separated reference list introduced by one
// FROM/JOIN/APPLY keyword. A JOIN later in the same clause comes back through
// the branch loop.
func (p *queryParser) parseFromRefs(q *Query) {
	for p.parseRef(q) {
		if !p.at(TokenComma) {
			return
		}
		p.i++
	}
}

// parseRef parses one FROM item: "( query ) [AS] alias" into a Derived ref,
// "[schema.]name [[AS] alias]" into an ordinary one, and a parenthesised join
// into the refs it holds.
func (p *queryParser) parseRef(q *Query) bool {
	p.item = len(q.From)
	t, ok := p.cur()
	if !ok {
		return false
	}
	if opensJoin(p.toks, p.i) {
		p.parseParenJoin(q)
		return true
	}
	if t.Kind == TokenParenOpen {
		p.i++
		item := p.item
		sub := p.parseChain()
		p.item = item
		if p.at(TokenParenClose) {
			p.i++
		}
		if sub == nil {
			return false
		}
		ref := FromRef{Derived: sub}
		p.parseRefTail(&ref)
		q.From = append(q.From, ref)
		return true
	}
	if t.Kind != TokenIdent {
		return false
	}
	parts, next := multipartName(p.toks, p.i)
	ref := refFromParts(parts)
	ref.Start, ref.Last = t.Start, p.toks[next-1].Start
	p.i = next
	if p.at(TokenParenOpen) {
		// A table-valued function's argument list, or a legacy "t (NOLOCK)" hint.
		// Either way the alias, if any, follows the group (and, for a rowset function,
		// its WITH column list).
		open := p.i
		p.skipParenGroup()
		ref.Call = true
		ref.Rowset = p.parseRowset(ref)
		if ref.Rowset == nil && ref.Schema == "" && ref.Database == "" && strings.EqualFold(ref.Name, "STRING_SPLIT") {
			ref.Rowset = stringSplitRowset(p.toks[open:p.i])
		}
	}
	p.parseRefTail(&ref)
	q.From = append(q.From, ref)
	return true
}

func stringSplitRowset(tokens []Token) *Rowset {
	depth, argument, start := 0, 0, 0
	for i, tok := range tokens {
		switch tok.Kind {
		case TokenParenOpen:
			depth++
		case TokenParenClose:
			depth--
			if depth == 0 {
				if argument == 2 && i-start == 1 && tokens[start].Kind == TokenIdent &&
					!tokens[start].Quoted && tokens[start].Text == "1" {
					return &Rowset{Function: "STRING_SPLIT", Columns: []BindingColumn{
						{Name: "value"}, {Name: "ordinal", Type: "bigint"},
					}}
				}
				return nil
			}
		case TokenComma:
			if depth == 1 {
				argument++
				start = i + 1
			}
		}
	}
	return nil
}

// multipartName reads the dotted name starting at the identifier tokens[i]
// ("t", "s.t", "db.s.t", "db..t", "srv.db.s.t") and returns its parts (an empty
// one for each ".."), and the index just past it. A trailing dot is left
// unconsumed: "FROM dbo." is a name being typed, and the dot is the qualifier
// the cursor completes after.
func multipartName(tokens []Token, i int) ([]string, int) {
	parts := []string{tokens[i].Text}
	j := i + 1
	for j < len(tokens) && tokens[j].Kind == TokenDot {
		switch {
		case j+1 < len(tokens) && tokens[j+1].Kind == TokenIdent:
			parts = append(parts, tokens[j+1].Text)
			j += 2
		case j+2 < len(tokens) && tokens[j+1].Kind == TokenDot && tokens[j+2].Kind == TokenIdent:
			parts = append(parts, "", tokens[j+2].Text)
			j += 3
		default:
			return parts, j
		}
	}
	return parts, j
}

// refFromParts names a reference from multipartName's parts, last part first.
// More than four parts is no name SQL Server accepts; it is kept as a
// linked-server ref so it resolves to nothing rather than a guess.
func refFromParts(parts []string) FromRef {
	n := len(parts)
	ref := FromRef{Name: parts[n-1]}
	if n >= 2 {
		ref.Schema = parts[n-2]
	}
	if n >= 3 {
		ref.Database = parts[n-3]
	}
	if n >= 4 {
		ref.Server = strings.Join(parts[:n-3], ".")
	}
	return ref
}

// parseRefTail consumes what can follow a table reference's name: an optional
// PIVOT/UNPIVOT clause and an alias.
//
// Both orders occur ("t PIVOT (...) AS p" and "(SELECT ...) AS src PIVOT (...)
// AS p"); the clause is checked first in each, because parseAlias would take the
// bare word PIVOT for the alias. When a clause is found, the alias after it is
// the reference's: a pivoted source's own alias is addressable only inside the
// clause. The source's column names do reach the clause ("(...) s(m, n) PIVOT
// (SUM(n) FOR m IN ...)"), and the pivoted alias takes none (Msg 102).
func (p *queryParser) parseRefTail(ref *FromRef) {
	p.skipSystemTime()
	ref.Pivot = p.parsePivot()
	ref.Alias = p.parseAlias()
	if ref.Alias != "" && p.at(TokenParenOpen) {
		ref.Renamed = true
		// Read even for a legacy hint: left in place, it would end the FROM list
		// before a ", t2" after it.
		ref.ColumnAliases, _ = p.parseColumnNameList()
	}
	if ref.Pivot != nil {
		return
	}
	if pv := p.parsePivot(); pv != nil {
		ref.Pivot, ref.Alias = pv, p.parseAlias()
	}
}

// parseAlias consumes an optional "AS name" or bare trailing name.
func (p *queryParser) parseAlias() string {
	alias, next := aliasAt(p.toks, p.i)
	p.i = next
	return alias
}

// notAliases are reserved words that are not in sqlKeywordList but can follow
// a table reference: a clause of the same statement (FOR JSON, FOR
// SYSTEM_TIME, OPTION, TABLESAMPLE, PIVOT while its clause is still being
// typed) or the first word of the next statement. Unquoted, none can be an
// alias (SQL Server refuses each one bare); taken for one, the reference's
// real name stops resolving and the clause after it is lost.
var notAliases = map[string]bool{
	"FOR": true, "OPTION": true, "TABLESAMPLE": true, "PIVOT": true, "UNPIVOT": true,
	"IF": true, "WHILE": true, "BEGIN": true, "PRINT": true, "RETURN": true,
	"RAISERROR": true, "GOTO": true, "COMMIT": true, "ROLLBACK": true, "SAVE": true,
	"USE": true, "WAITFOR": true, "OPEN": true, "CLOSE": true, "FETCH": true,
	"DEALLOCATE": true, "GRANT": true, "DENY": true, "REVOKE": true, "BREAK": true,
	"CONTINUE": true, "BACKUP": true, "RESTORE": true, "DBCC": true, "KILL": true,
	"CHECKPOINT": true, "RECONFIGURE": true, "REVERT": true,
}

// clauseAliases are the words that are legal aliases ("FROM t output" names
// t "output") but also open a DML clause: OUTPUT in INSERT/UPDATE/DELETE/MERGE,
// USING in MERGE. An alias is never followed by a name or a '(' where the
// clause always is ("OUTPUT inserted.id", "USING src", "USING (SELECT ...)"),
// so that is what decides.
var clauseAliases = map[string]bool{"OUTPUT": true, "USING": true}

// aliasAt reads an optional "AS name" or bare trailing name at toks[i] and
// returns it with the index just past it. It is the one alias rule for the
// tree parser and ParseFromScope.
func aliasAt(toks []Token, i int) (string, int) {
	if windowClauseAt(toks, i) {
		return "", i
	}
	if i < len(toks) && toks[i].Kind == TokenKeyword && toks[i].Text == "AS" {
		// After AS the word is the alias whatever it spells.
		if i+1 < len(toks) && toks[i+1].Kind == TokenIdent {
			return toks[i+1].Text, i + 2
		}
		return "", i + 1
	}
	if i >= len(toks) || toks[i].Kind != TokenIdent {
		return "", i
	}
	t := toks[i]
	if !t.Quoted {
		upper := strings.ToUpper(t.Text)
		if notAliases[upper] {
			return "", i
		}
		if clauseAliases[upper] && i+1 < len(toks) &&
			(toks[i+1].Kind == TokenIdent || toks[i+1].Kind == TokenParenOpen) {
			return "", i
		}
	}
	return t.Text, i + 1
}

// skipSystemTime consumes a temporal table's "FOR SYSTEM_TIME <period>", which
// sits between the name and the alias ("FROM t FOR SYSTEM_TIME AS OF @d AS h").
// Left in place it hides the alias, and its FROM ... TO form reads as a second
// FROM clause. A period's bound is a literal (no token: the tokenizer drops
// strings) or a variable, so only an '@' word is taken for one:
//
//	AS OF <v> | FROM <v> TO <v> | BETWEEN <v> AND <v> | CONTAINED IN ( <v>, <v> ) | ALL
func (p *queryParser) skipSystemTime() {
	if !p.atIdentFold("FOR") || p.i+1 >= len(p.toks) || !identFold(p.toks[p.i+1], "SYSTEM_TIME") {
		return
	}
	p.i += 2
	bound := func() {
		if t, ok := p.cur(); ok && t.Kind == TokenIdent && !t.Quoted && strings.HasPrefix(t.Text, "@") {
			p.i++
		}
	}
	switch {
	case p.atKeyword("AS"):
		p.i++
		if p.atIdentFold("OF") {
			p.i++
		}
		bound()
	case p.atKeyword("FROM"), p.atKeyword("BETWEEN"):
		p.i++
		bound()
		if p.atIdentFold("TO") || p.atKeyword("AND") {
			p.i++
		}
		bound()
	case p.atIdentFold("CONTAINED"):
		p.i++
		if p.atKeyword("IN") {
			p.i++
		}
		if p.at(TokenParenOpen) {
			p.skipParenGroup()
		}
	case p.atKeyword("ALL"):
		p.i++
	}
}

// parseParenGroup walks the group at p.i and leaves p.i past its ')'. A group
// that opens a query is parsed as one and recorded on q.Subqueries (it binds no
// name outward, but the cursor can be inside it); any other group is skipped,
// nested groups included.
func (p *queryParser) parseParenGroup(q *Query) {
	p.i++ // '('
	// TRIM('x' FROM y) is no FROM-first query: strings are no tokens.
	trim := p.i >= 2 && !p.toks[p.i-2].Quoted && strings.EqualFold(p.toks[p.i-2].Text, "TRIM")
	if p.atKeyword("SELECT") || p.atKeyword("WITH") || p.atKeyword("FROM") && !trim {
		if sub := p.parseChain(); sub != nil {
			q.Subqueries = append(q.Subqueries, sub)
		}
	} else {
		for p.i < len(p.toks) {
			switch p.toks[p.i].Kind {
			case TokenParenClose:
				p.i++
				return
			case TokenParenOpen:
				p.parseParenGroup(q)
			default:
				p.i++
			}
		}
		return
	}
	if p.at(TokenParenClose) {
		p.i++
	}
}

// skipParenGroup walks the group at p.i without recording anything in it.
func (p *queryParser) skipParenGroup() {
	depth := 0
	for p.i < len(p.toks) {
		switch p.toks[p.i].Kind {
		case TokenParenOpen:
			depth++
		case TokenParenClose:
			depth--
		}
		p.i++
		if depth == 0 {
			return
		}
	}
}

// tokenEnd is the offset just past t. A bracketed or double-quoted identifier
// reports two runes short, since Text drops the delimiters (and one more per
// doubled closing delimiter it collapses); this only shifts an unbounded
// query's End, which nothing compares against.
func tokenEnd(t Token) int {
	switch t.Kind {
	case TokenIdent, TokenKeyword:
		return t.Start + len([]rune(t.Text))
	default:
		return t.Start + 1
	}
}

// FromRefs is q's own FROM/JOIN/APPLY refs, and nil for a nil q — so a caller
// holding a Scope whose Query never parsed can read it without a nil check.
func (q *Query) FromRefs() []FromRef {
	if q == nil {
		return nil
	}
	return q.From
}
