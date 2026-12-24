package tui

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	gosmo "github.com/radix29/gosmo"

	"github.com/radix29/gossms/internal/slicex"
)

// policy_condition_clauses.go is the model behind the condition editor
// (policy_condition_editor.go): a condition's expression tree as the flat list
// of clauses SSMS's Expression grid shows, the groups over it, and the way back
// to a tree. It also reads a clause's typed value. No widgets here.
//
// Going to clauses and back keeps the meaning, not the exact tree: AND binds
// tighter than OR, and an OR directly under an AND, which only a tree can say
// without parentheses, becomes a group. So an expression is written back only
// when it was edited.

// policyClause is one row of the Expression grid: a comparison, or, with whole
// set, a part of the expression the grid cannot take apart.
type policyClause struct {
	// join is AND or OR, to what stands before the clause or before the
	// outermost group it begins. It means nothing on the first clause.
	join string

	policyComparison

	// kept holds the comparison each field had before another one was picked, by
	// the field's text: the Field list reports every item the arrow keys pass.
	kept map[string]policyComparison

	whole gosmo.PolicyExpr
}

type policyComparison struct {
	left gosmo.PolicyExpr
	op   string
	policyValue

	// swapped is the last change between a list and a single value, nil before
	// the first. See setOperator.
	swapped *policyValueSwap
}

// policyValue is the right side of a comparison.
type policyValue struct {
	right gosmo.PolicyExpr // nil while typed is not a value

	// typed is the text of a value that does not parse, and err why.
	typed string
	err   error
}

func (v policyValue) equal(o policyValue) bool {
	return v.typed == o.typed && samePolicyExpr(v.right, o.right)
}

// policyValueSwap is a value an operator replaced, and what it became.
type policyValueSwap struct{ from, to policyValue }

// clauseSpan is a group: the clauses lo through hi, in parentheses.
type clauseSpan struct{ lo, hi int }

// policyClauses is the edited expression. Groups nest or are disjoint; they
// never cross.
type policyClauses struct {
	items  []policyClause
	groups []clauseSpan
}

func (m *policyClauses) clone() policyClauses {
	return policyClauses{items: slices.Clone(m.items), groups: slices.Clone(m.groups)}
}

// policyClausesOf takes an expression apart.
func policyClausesOf(e gosmo.PolicyExpr) policyClauses {
	var m policyClauses
	if e != nil {
		m.flatten(e)
	}
	return m
}

func isPolicyJoin(e gosmo.PolicyExpr) bool {
	o, ok := e.(*gosmo.PolicyOperator)
	return ok && (o.Op == "AND" || o.Op == "OR")
}

func (m *policyClauses) flatten(e gosmo.PolicyExpr) {
	start := len(m.items)
	switch e := e.(type) {
	case *gosmo.PolicyGroup:
		m.flatten(e.Expr)
		m.groups = append(m.groups, clauseSpan{start, len(m.items) - 1})
	case *gosmo.PolicyOperator:
		if !isPolicyJoin(e) {
			c := policyClause{join: "AND", policyComparison: policyComparison{
				left: e.Left, op: e.Op, policyValue: policyValue{right: e.Right}}}
			if hasUnknownPolicyExpr(e) {
				c = policyClause{join: "AND", whole: e}
			}
			m.items = append(m.items, c)
			return
		}
		m.flattenOperand(e.Left, e.Op)
		second := len(m.items)
		m.flattenOperand(e.Right, e.Op)
		m.items[second].join = e.Op
	default:
		m.items = append(m.items, policyClause{join: "AND", whole: e})
	}
}

// flattenOperand flattens an operand of op, grouping an OR under an AND.
func (m *policyClauses) flattenOperand(e gosmo.PolicyExpr, op string) {
	if o, ok := e.(*gosmo.PolicyOperator); ok && op == "AND" && o.Op == "OR" {
		e = &gosmo.PolicyGroup{Expr: e}
	}
	m.flatten(e)
}

func hasUnknownPolicyExpr(e gosmo.PolicyExpr) bool {
	found := false
	gosmo.InspectPolicyExpr(e, func(e gosmo.PolicyExpr) bool {
		if _, ok := e.(*gosmo.PolicyUnknownExpr); ok {
			found = true
		}
		return !found
	})
	return found
}

// expr puts the clauses back into a tree. The error names the first clause that
// has no value yet.
func (m *policyClauses) expr() (gosmo.PolicyExpr, error) {
	if len(m.items) == 0 {
		return nil, errors.New("add at least one clause to the expression")
	}
	for i, c := range m.items {
		if c.whole == nil && c.right == nil {
			err := c.err
			if err == nil {
				err = errNoPolicyValue
			}
			return nil, fmt.Errorf("clause %d (%s): %w", i+1, c.left.Text(), err)
		}
	}
	return m.build(clauseSpan{0, len(m.items) - 1}, m.groups), nil
}

// build is the tree of the clauses in span, groups being the groups inside it.
func (m *policyClauses) build(span clauseSpan, groups []clauseSpan) gosmo.PolicyExpr {
	var or, and gosmo.PolicyExpr // the terms before the last OR, and since
	for i := span.lo; i <= span.hi; {
		first := i
		var term gosmo.PolicyExpr
		if g := outermostAt(groups, i); g >= 0 {
			group := groups[g]
			var inner []clauseSpan
			for j, x := range groups {
				if j != g && x.lo >= group.lo && x.hi <= group.hi {
					inner = append(inner, x)
				}
			}
			term = &gosmo.PolicyGroup{Expr: m.build(group, inner)}
			i = group.hi + 1
		} else {
			term = m.items[i].expr()
			i++
		}
		switch {
		case and == nil:
			and = term
		case m.items[first].join == "OR":
			or, and = joinPolicyExprs(or, "OR", and), term
		default:
			and = joinPolicyExprs(and, "AND", term)
		}
	}
	return joinPolicyExprs(or, "OR", and)
}

// joinPolicyExprs is left op right, or right alone when there is no left.
func joinPolicyExprs(left gosmo.PolicyExpr, op string, right gosmo.PolicyExpr) gosmo.PolicyExpr {
	if left == nil {
		return right
	}
	return &gosmo.PolicyOperator{Op: op, Left: left, Right: right}
}

// outermostAt is the index of the widest group beginning at clause i, or -1.
func outermostAt(groups []clauseSpan, i int) int {
	best := -1
	for j, g := range groups {
		if g.lo == i && (best < 0 || g.hi > groups[best].hi) {
			best = j
		}
	}
	return best
}

func (c *policyClause) expr() gosmo.PolicyExpr {
	if c.whole != nil {
		return c.whole
	}
	return &gosmo.PolicyOperator{Op: c.op, Left: c.left, Right: c.right}
}

// valueText is the clause's value for reading.
func (c *policyClause) valueText() string {
	if c.right == nil {
		return c.typed
	}
	return c.right.Text()
}

// equal reports whether two lists say the same thing in the same way.
func (m *policyClauses) equal(o policyClauses) bool {
	i := -1
	return slices.Equal(m.groups, o.groups) && slices.EqualFunc(m.items, o.items, func(a, b policyClause) bool {
		i++
		return (i == 0 || a.join == b.join) && a.op == b.op && a.policyValue.equal(b.policyValue) &&
			samePolicyExpr(a.left, b.left) && samePolicyExpr(a.whole, b.whole)
	})
}

func samePolicyExpr(a, b gosmo.PolicyExpr) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a == b || a.String() == b.String()
}

// ============================================================
// Editing
// ============================================================

// insert puts c before clause i, inside every group clause i is in; i past the
// last clause appends it, outside every group.
func (m *policyClauses) insert(i int, c policyClause) {
	if i >= len(m.items) {
		m.items = append(m.items, c)
		return
	}
	c.join, m.items[i].join = m.items[i].join, "AND"
	m.items = slices.Insert(m.items, i, c)
	for j := range m.groups {
		if m.groups[j].lo > i {
			m.groups[j].lo++
		}
		if m.groups[j].hi >= i {
			m.groups[j].hi++
		}
	}
}

// remove takes clause i out. A group left with one clause, or covering the same
// clauses as another, goes with it.
func (m *policyClauses) remove(i int) {
	join := m.items[i].join
	m.items = slices.Delete(m.items, i, i+1)
	var groups []clauseSpan
	for _, g := range m.groups {
		if g.lo == i && g.hi > i {
			// The group now begins with the next clause, which takes over what
			// joins the group to the clauses before it.
			m.items[i].join = join
		}
		single := g.lo == g.hi
		touched := g.lo <= i && i <= g.hi
		if g.lo > i {
			g.lo--
		}
		if g.hi >= i {
			g.hi--
		}
		if touched && (single || g.lo >= g.hi) || slices.Contains(groups, g) {
			continue
		}
		groups = append(groups, g)
	}
	m.groups = groups
}

// group puts clauses lo through hi in parentheses.
func (m *policyClauses) group(lo, hi int) error {
	if lo >= hi {
		return errors.New("select two or more clauses to group: Shift+Down in the grid extends the selection")
	}
	for _, g := range m.groups {
		if g.lo == lo && g.hi == hi {
			return errors.New("these clauses are already a group")
		}
		if g.lo < lo && g.hi >= lo && g.hi < hi || g.lo > lo && g.lo <= hi && g.hi > hi {
			return errors.New("the selection covers only part of a group: select all of it, or ungroup it first")
		}
	}
	m.groups = append(m.groups, clauseSpan{lo, hi})
	return nil
}

// ungroup removes the innermost group clause i is in.
func (m *policyClauses) ungroup(i int) error {
	best := -1
	for j, g := range m.groups {
		if g.lo <= i && i <= g.hi && (best < 0 || g.hi-g.lo < m.groups[best].hi-m.groups[best].lo) {
			best = j
		}
	}
	if best < 0 {
		return errors.New("this clause is not in a group")
	}
	m.groups = slices.Delete(m.groups, best, best+1)
	return nil
}

// cells are the grid's rows, under policyClauseColumns.
func (m *policyClauses) cells() [][]string {
	rows := make([][]string, len(m.items))
	for i, c := range m.items {
		opens, closes := 0, 0
		for _, g := range m.groups {
			if g.lo == i {
				opens++
			}
			if g.hi == i {
				closes++
			}
		}
		join := c.join
		if i == 0 {
			join = ""
		}
		field, op, value := "", c.op, flattenLogText(c.valueText())
		if c.whole != nil {
			field = c.whole.Text()
		} else {
			field = c.left.Text()
		}
		rows[i] = []string{join, strings.Repeat("(", opens), flattenLogText(field), op, value, strings.Repeat(")", closes)}
	}
	return rows
}

var policyClauseColumns = []string{"And/Or", "(", "Field", "Operator", "Value", ")"}

// ============================================================
// Properties and values
// ============================================================

// newPolicyClause is a clause on a property, with the property's first operator
// and, where its values are a list, the first of them.
func newPolicyClause(p *gosmo.PolicyFacetProperty) policyClause {
	c := policyClause{join: "AND"}
	c.setProperty(p)
	return c
}

// fieldText is the clause's left side as the Field list shows it.
func (c *policyClause) fieldText() string { return flattenLogText(c.left.Text()) }

// setProperty makes the clause compare p, with its first operator.
func (c *policyClause) setProperty(p *gosmo.PolicyFacetProperty) {
	c.keep()
	c.policyComparison = policyComparison{
		left:        &gosmo.PolicyAttribute{Name: p.Name, TypeClass: p.Type.Class},
		op:          p.Type.Operators[0],
		policyValue: policyValue{right: defaultPolicyValue(p.Type)},
	}
}

// setField goes back to the comparison the clause had on the field shown as
// text, and reports whether it had one.
func (c *policyClause) setField(text string) bool {
	if text == c.fieldText() {
		return true
	}
	was, ok := c.kept[text]
	if ok {
		c.keep()
		c.policyComparison = was
	}
	return ok
}

// keep remembers the comparison before the field changes, a value that does not
// parse included. The map is copied: the clauses Revert goes back to share it.
func (c *policyClause) keep() {
	if c.left == nil {
		return
	}
	kept := map[string]policyComparison{}
	maps.Copy(kept, c.kept)
	kept[c.fieldText()] = c.policyComparison
	c.kept = kept
}

// setOperator changes the operator, turning the value into a list or back when
// the two operators differ in that. The Operator list reports every item the
// arrow keys pass, so a value the change made and nobody edited since goes back
// to the one it was made from: a list of several has no single value to become.
func (c *policyClause) setOperator(t *gosmo.PolicyPropertyType, op string) {
	was := takesPolicyList(t, c.op)
	c.op = op
	is := takesPolicyList(t, op)
	if was == is {
		return
	}
	from := c.policyValue
	if s := c.swapped; s != nil && c.policyValue.equal(s.to) {
		c.policyValue = s.from
	} else {
		c.reshapeValue(t, is)
	}
	c.swapped = &policyValueSwap{from: from, to: c.policyValue}
}

// reshapeValue makes the value a list, or a single value.
func (c *policyClause) reshapeValue(t *gosmo.PolicyPropertyType, toList bool) {
	list, isList := c.right.(*gosmo.PolicyFunction)
	isList = isList && list.Name == "Array"
	switch {
	case c.right == nil:
		c.setValue(t, c.typed)
	case toList && !isList:
		c.right = &gosmo.PolicyFunction{Name: "Array", Args: []gosmo.PolicyExpr{c.right}}
	case !toList && isList && len(list.Args) == 1:
		c.right = list.Args[0]
	case !toList && isList:
		c.right = defaultPolicyValue(t)
	}
}

// setValue reads a typed value into the clause.
func (c *policyClause) setValue(t *gosmo.PolicyPropertyType, text string) {
	c.typed = ""
	if c.right, c.err = parsePolicyValue(t, c.op, text); c.err != nil {
		c.right, c.typed = nil, text
	}
}

// policyValueChoices are the values of a property that has a fixed set, nil for
// any other.
func policyValueChoices(t *gosmo.PolicyPropertyType) []string {
	switch {
	case t.Class == "Bool":
		return []string{"True", "False"}
	case t.IsEnum():
		return slicex.Map(t.EnumValues, func(v gosmo.PolicyEnumValue) string { return v.Name })
	}
	return nil
}

// policyChoice is the expression for one of policyValueChoices.
func policyChoice(t *gosmo.PolicyPropertyType, name string) gosmo.PolicyExpr {
	if !t.IsEnum() {
		return &gosmo.PolicyFunction{Name: name}
	}
	return &gosmo.PolicyFunction{Name: "Enum", Args: []gosmo.PolicyExpr{policyString(t.Name), policyString(name)}}
}

// chosenPolicyValue is e as one of policyValueChoices, or a member the
// catalogue does not list; ok is false when e is anything else.
func chosenPolicyValue(t *gosmo.PolicyPropertyType, e gosmo.PolicyExpr) (name string, ok bool) {
	f, isFunction := e.(*gosmo.PolicyFunction)
	switch {
	case !isFunction:
		return "", false
	case !t.IsEnum():
		return f.Name, t.Class == "Bool" && (f.Name == "True" || f.Name == "False")
	case f.Name != "Enum" || len(f.Args) != 2:
		return "", false
	}
	typ, ok1 := f.Args[0].(*gosmo.PolicyConstant)
	member, ok2 := f.Args[1].(*gosmo.PolicyConstant)
	if !ok1 || !ok2 || typ.Value != t.Name {
		return "", false
	}
	return member.Value, true
}

func defaultPolicyValue(t *gosmo.PolicyPropertyType) gosmo.PolicyExpr {
	if choices := policyValueChoices(t); len(choices) > 0 {
		return policyChoice(t, choices[0])
	}
	return nil
}

func policyString(s string) *gosmo.PolicyConstant {
	return &gosmo.PolicyConstant{Type: "System.String", Value: s}
}

// takesPolicyList reports whether op compares t with a list of values.
func takesPolicyList(t *gosmo.PolicyPropertyType, op string) bool {
	return op == "IN" || op == "NOT IN" || t.Class == "Array"
}

var (
	errNoPolicyValue  = errors.New("type a value to compare with")
	policyGUID        = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	policyDateFormats = []string{time.DateOnly, "2006-01-02 15:04", time.DateTime, "2006-01-02T15:04:05"}
)

// parsePolicyValue reads the text typed for a property of type t compared by
// op. Text needs no quotes; a value in quotes is taken without them, which is
// how to type an empty one, or a comma inside a list.
func parsePolicyValue(t *gosmo.PolicyPropertyType, op, text string) (gosmo.PolicyExpr, error) {
	if strings.TrimSpace(text) == "" {
		return nil, errNoPolicyValue
	}
	class := t.Class
	if class == "Array" {
		class = "String"
		if t.Name == "System.Byte[]" {
			class = "Numeric"
		}
	}
	if !takesPolicyList(t, op) {
		return policyScalar(class, text)
	}
	items, err := splitPolicyList(text)
	if err != nil {
		return nil, err
	}
	list := &gosmo.PolicyFunction{Name: "Array"}
	for _, item := range items {
		e, err := policyScalar(class, item)
		if err != nil {
			return nil, err
		}
		list.Args = append(list.Args, e)
	}
	return list, nil
}

func policyScalar(class, text string) (gosmo.PolicyExpr, error) {
	if class == "String" {
		if s, ok := unquotePolicyString(strings.TrimSpace(text)); ok {
			text = s
		}
		return checkedPolicyValue(policyString(text))
	}
	text = strings.TrimSpace(text)
	if s, ok := unquotePolicyString(text); ok && class != "Numeric" {
		text = s
	}
	switch class {
	case "Numeric":
		// SSMS stores every number as a Double.
		n := &gosmo.PolicyConstant{Type: "System.Double", Value: text}
		if _, err := gosmo.FormatPolicyExpr(n); err != nil {
			return nil, fmt.Errorf("%q is not a number", text)
		}
		return n, nil
	case "DateTime":
		for _, layout := range policyDateFormats {
			if _, err := time.Parse(layout, text); err == nil {
				return &gosmo.PolicyFunction{Name: "DateTime", Args: []gosmo.PolicyExpr{policyString(text)}}, nil
			}
		}
		return nil, fmt.Errorf("%q is not a date: type 2026-12-31 or 2026-12-31 23:59:59", text)
	case "Guid":
		if !policyGUID.MatchString(text) {
			return nil, fmt.Errorf("%q is not a GUID", text)
		}
		return &gosmo.PolicyFunction{Name: "Guid", Args: []gosmo.PolicyExpr{policyString(text)}}, nil
	}
	return nil, fmt.Errorf("a %s value cannot be typed", class)
}

func checkedPolicyValue(e gosmo.PolicyExpr) (gosmo.PolicyExpr, error) {
	if _, err := gosmo.FormatPolicyExpr(e); err != nil {
		return nil, err
	}
	return e, nil
}

// unquotePolicyString is what a text wholly in single quotes stands for, its
// inner quotes doubled.
func unquotePolicyString(s string) (string, bool) {
	if len(s) < 2 || s[0] != '\'' || s[len(s)-1] != '\'' {
		return "", false
	}
	inner := s[1 : len(s)-1]
	if strings.Contains(strings.ReplaceAll(inner, "''", ""), "'") {
		return "", false
	}
	return strings.ReplaceAll(inner, "''", "'"), true
}

// splitPolicyList splits a list at the commas outside quotes.
func splitPolicyList(text string) ([]string, error) {
	var items []string
	start, quoted := 0, false
	for i := 0; i <= len(text); i++ {
		switch {
		case i < len(text) && text[i] == '\'':
			quoted = !quoted
		case i == len(text) || text[i] == ',' && !quoted:
			item := strings.TrimSpace(text[start:i])
			if item == "" {
				return nil, errors.New("the list has an empty item; type '' for an empty text")
			}
			items = append(items, item)
			start = i + 1
		}
	}
	if quoted {
		return nil, errors.New("the list has a quote that is not closed")
	}
	return items, nil
}

// typedPolicyValue is the text parsePolicyValue would read e from, or ok false
// for a value that is not typed: a function, or another property.
func typedPolicyValue(t *gosmo.PolicyPropertyType, op string, e gosmo.PolicyExpr) (text string, ok bool) {
	switch e := e.(type) {
	case nil:
		return "", true
	case *gosmo.PolicyConstant:
		text = e.Value
		if e.Type == "System.String" {
			if s, err := policyScalar("String", text); err != nil || strings.TrimSpace(text) == "" || s.String() != e.String() {
				text = e.String()
			}
		}
	case *gosmo.PolicyFunction:
		switch {
		case e.Name == "Array":
			parts := make([]string, len(e.Args))
			for i, arg := range e.Args {
				if _, constant := arg.(*gosmo.PolicyConstant); !constant {
					return "", false
				}
				parts[i] = arg.String()
			}
			text = strings.Join(parts, ", ")
		case (e.Name == "DateTime" || e.Name == "Guid") && len(e.Args) == 1:
			c, constant := e.Args[0].(*gosmo.PolicyConstant)
			if !constant {
				return "", false
			}
			text = c.Value
		default:
			return "", false
		}
	default:
		return "", false
	}
	if strings.ContainsAny(text, "\r\n\t") {
		return "", false // a one-line field would lose them
	}
	// A value of another class than the property's is shown, not retyped.
	back, err := parsePolicyValue(t, op, text)
	return text, err == nil && back.Class() == e.Class()
}
