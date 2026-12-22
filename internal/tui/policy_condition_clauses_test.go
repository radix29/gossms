package tui

import (
	"slices"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
)

// policyCmp is @name op value, its value typed as the editor would read it.
func policyCmp(t *testing.T, name, op, value string) gosmo.PolicyExpr {
	t.Helper()
	typ := policyProp(t, name).Type
	right := gosmo.PolicyExpr(nil)
	if slices.Contains(policyValueChoices(typ), value) {
		right = policyChoice(typ, value)
	} else {
		var err error
		if right, err = parsePolicyValue(typ, op, value); err != nil {
			t.Fatal(err)
		}
	}
	return &gosmo.PolicyOperator{Op: op, Left: &gosmo.PolicyAttribute{Name: name, TypeClass: typ.Class}, Right: right}
}

func policyFacet(t *testing.T, name string) *gosmo.PolicyFacetInfo {
	t.Helper()
	f, ok := gosmo.PolicyFacetInfoByName(name)
	if !ok {
		t.Fatalf("no facet %s", name)
	}
	return f
}

// policyProp is a Database Options property.
func policyProp(t *testing.T, name string) *gosmo.PolicyFacetProperty {
	t.Helper()
	p, ok := policyFacet(t, "IDatabaseOptions").Property(name)
	if !ok {
		t.Fatalf("no property %s", name)
	}
	return p
}

func policyJoin(op string, l, r gosmo.PolicyExpr) gosmo.PolicyExpr {
	return &gosmo.PolicyOperator{Op: op, Left: l, Right: r}
}

func policyParens(e gosmo.PolicyExpr) gosmo.PolicyExpr { return &gosmo.PolicyGroup{Expr: e} }

// clauseTexts is each grid row's cells joined, blanks left out.
func clauseTexts(m policyClauses) []string {
	var out []string
	for _, r := range m.cells() {
		out = append(out, strings.Join(strings.Fields(strings.Join(r, " ")), " "))
	}
	return out
}

func builtText(t *testing.T, m policyClauses) string {
	t.Helper()
	e, err := m.expr()
	if err != nil {
		t.Fatal(err)
	}
	return e.Text()
}

// An expression keeps its meaning through the grid: Text parenthesizes nested
// AND and OR, so equal texts nest alike.
func TestPolicyClausesRoundTrip(t *testing.T) {
	a, b, c, d := policyCmp(t, "AutoClose", "=", "True"), policyCmp(t, "AutoShrink", "=", "False"),
		policyCmp(t, "ID", ">", "4"), policyCmp(t, "Name", "LIKE", "x%")
	unknown := &gosmo.PolicyUnknownExpr{Name: "Odd", XML: "<Odd/>"}
	for _, tc := range []struct {
		name string
		e    gosmo.PolicyExpr
		rows []string
		text string // "" for e's own
	}{
		{"one", a, []string{"@AutoClose = True"}, ""},
		{"and in or", policyJoin("OR", policyJoin("AND", a, b), c),
			[]string{"@AutoClose = True", "AND @AutoShrink = False", "OR @ID > 4"}, ""},
		{"or, then and", policyJoin("OR", a, policyJoin("AND", b, c)),
			[]string{"@AutoClose = True", "OR @AutoShrink = False", "AND @ID > 4"}, ""},
		// Only the tree says this OR comes first; the grid needs a group.
		{"or in and", policyJoin("AND", policyJoin("OR", a, b), c),
			[]string{"( @AutoClose = True", "OR @AutoShrink = False )", "AND @ID > 4"}, ""},
		{"or in and, right", policyJoin("AND", a, policyJoin("OR", b, c)),
			[]string{"@AutoClose = True", "AND ( @AutoShrink = False", "OR @ID > 4 )"}, ""},
		{"nested groups", policyJoin("OR", policyParens(policyJoin("AND", policyParens(policyJoin("OR", a, b)), c)), d),
			[]string{"(( @AutoClose = True", "OR @AutoShrink = False )", "AND @ID > 4 )", "OR @Name LIKE 'x%'"}, ""},
		{"double group", policyParens(policyParens(policyJoin("AND", a, b))),
			[]string{"(( @AutoClose = True", "AND @AutoShrink = False ))"}, ""},
		{"right-nested or", policyJoin("OR", a, policyJoin("OR", b, c)),
			[]string{"@AutoClose = True", "OR @AutoShrink = False", "OR @ID > 4"}, ""},
		{"unknown", policyJoin("AND", a, policyJoin("OR", unknown, &gosmo.PolicyOperator{Op: "=", Left: unknown, Right: unknown})),
			[]string{"@AutoClose = True", "AND ( <Odd …>", "OR <Odd …> = <Odd …> )"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := policyClausesOf(tc.e)
			if got := clauseTexts(m); !slices.Equal(got, tc.rows) {
				t.Errorf("rows = %q, want %q", got, tc.rows)
			}
			// The rebuilt tree may have a group the loaded one only implied, which
			// Text shows as the same parentheses.
			if got := builtText(t, m); got != tc.e.Text() {
				t.Errorf("built %q, want %q", got, tc.e.Text())
			}
			rebuilt, _ := m.expr()
			if again := policyClausesOf(rebuilt); !again.equal(m) {
				t.Errorf("the rebuilt expression reads as %q", clauseTexts(again))
			}
		})
	}
}

// fourClauses is A AND B AND C AND D over four ID comparisons.
func fourClauses(t *testing.T) policyClauses {
	t.Helper()
	e := policyCmp(t, "ID", "=", "1")
	for _, v := range []string{"2", "3", "4"} {
		e = policyJoin("AND", e, policyCmp(t, "ID", "=", v))
	}
	return policyClausesOf(e)
}

// ids is the built expression with "@ID = n" shortened to n.
func ids(t *testing.T, m policyClauses) string {
	return strings.ReplaceAll(builtText(t, m), "@ID = ", "")
}

func TestPolicyClausesGroupAndUngroup(t *testing.T) {
	m := fourClauses(t)
	m.items[1].join, m.items[2].join = "OR", "OR"
	step := func(err error, want string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if got := ids(t, m); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	step(nil, "1 OR 2 OR (3 AND 4)") // AND binds tighter
	step(m.group(1, 2), "1 OR ((2 OR 3) AND 4)")
	step(m.group(1, 3), "1 OR ((2 OR 3) AND 4)") // now with a group of its own
	for _, bad := range [][2]int{{2, 3}, {0, 1}, {0, 2}, {1, 2}, {1, 1}} {
		if err := m.group(bad[0], bad[1]); err == nil {
			t.Errorf("grouping %v was allowed", bad)
		}
	}
	step(m.ungroup(2), "1 OR (2 OR (3 AND 4))") // the innermost first
	step(m.ungroup(2), "1 OR 2 OR (3 AND 4)")
	if err := m.ungroup(2); err == nil {
		t.Error("ungrouped a clause in no group")
	}
}

func TestPolicyClausesInsertAndRemove(t *testing.T) {
	grouped := func() policyClauses {
		m := fourClauses(t)
		m.items[1].join, m.items[2].join = "OR", "AND"
		if err := m.group(1, 2); err != nil {
			t.Fatal(err)
		}
		return m // 1 OR (2 AND 3) AND 4
	}
	for i, want := range []string{"(2 AND 3) AND 4", "1 OR (3 AND 4)", "1 OR (2 AND 4)", "1 OR (2 AND 3)"} {
		m := grouped()
		m.remove(i)
		if got := ids(t, m); got != want {
			t.Errorf("remove clause %d: got %q, want %q", i+1, got, want)
		}
		for _, g := range m.groups {
			if g.lo >= g.hi || g.hi >= len(m.items) {
				t.Errorf("remove clause %d left group %v", i+1, g)
			}
		}
	}
	nine := policyClausesOf(policyCmp(t, "ID", "=", "9")).items[0]
	for i, want := range []string{"9", "1 9", "1 2 9", "1 2 3 9", "1 2 3 4 9"} {
		m := grouped()
		m.insert(i, nine)
		if got := strings.Join(strings.Fields(strings.NewReplacer("(", "", ")", "", "OR", "", "AND", "").Replace(ids(t, m))), " "); !strings.HasPrefix(got, want) {
			t.Errorf("insert at %d: %q", i, got)
		}
		span := map[int]clauseSpan{0: {2, 3}, 1: {1, 3}, 2: {1, 3}, 3: {1, 2}, 4: {1, 2}}[i]
		if !slices.Equal(m.groups, []clauseSpan{span}) {
			t.Errorf("insert at %d: groups %v, want %v", i, m.groups, span)
		}
	}
	m := fourClauses(t)
	for range 4 {
		m.remove(0)
	}
	if _, err := m.expr(); err == nil {
		t.Error("an empty expression was built")
	}
}

// Removing a clause must not leave two groups over the same clauses.
func TestPolicyClausesRemoveMergesGroups(t *testing.T) {
	m := fourClauses(t)
	for _, g := range [][2]int{{0, 1}, {0, 2}} {
		if err := m.group(g[0], g[1]); err != nil {
			t.Fatal(err)
		}
	}
	m.remove(2)
	if !slices.Equal(m.groups, []clauseSpan{{0, 1}}) {
		t.Errorf("groups = %v", m.groups)
	}
}

func TestParsePolicyValue(t *testing.T) {
	facet := policyFacet(t, "IDatabaseOptions")
	guid := &gosmo.PolicyPropertyType{Name: "System.Guid", Class: "Guid"}
	bytes := &gosmo.PolicyPropertyType{Name: "System.Byte[]", Class: "Array"}
	typeOf := func(name string) *gosmo.PolicyPropertyType {
		p, ok := facet.Property(name)
		if !ok {
			t.Fatalf("no property %s", name)
		}
		return p.Type
	}
	for _, tc := range []struct {
		typ            *gosmo.PolicyPropertyType
		op, text, want string // want "" is a refusal
	}{
		{typeOf("Name"), "=", "abc", "'abc'"},
		{typeOf("Name"), "=", "'abc'", "'abc'"},
		{typeOf("Name"), "=", "it's", "'it''s'"},
		{typeOf("Name"), "=", "''", "''"},
		{typeOf("Name"), "=", "a, b", "'a, b'"},
		{typeOf("Name"), "=", "'a' or 'b'", "'''a'' or ''b'''"},
		{typeOf("Name"), "=", " ", ""},
		{typeOf("Name"), "IN", "a, 'b,c' ,d", "Array('a', 'b,c', 'd')"},
		{typeOf("Name"), "NOT IN", "a,,b", ""},
		{typeOf("Name"), "IN", "'a", ""},
		{typeOf("ID"), "=", " 5 ", "5"},
		{typeOf("ID"), "=", "-1.5", "-1.5"},
		{typeOf("ID"), "=", "five", ""},
		{typeOf("ID"), "=", "1,000", ""},
		{typeOf("ID"), "IN", "1, 2", "Array(1, 2)"},
		{typeOf("ID"), "IN", "1, b", ""},
		{typeOf("CreateDate"), ">", "2026-12-31", "DateTime('2026-12-31')"},
		{typeOf("CreateDate"), ">", "2026-12-31 10:00:00", "DateTime('2026-12-31 10:00:00')"},
		{typeOf("CreateDate"), ">", "31/12/2026", ""},
		{typeOf("CreateDate"), ">", "2026-02-30", ""},
		{guid, "=", "00000000-0000-0000-0000-000000000001", "Guid('00000000-0000-0000-0000-000000000001')"},
		{guid, "=", "nope", ""},
		{bytes, "=", "1, 2", "Array(1, 2)"},
	} {
		e, err := parsePolicyValue(tc.typ, tc.op, tc.text)
		if tc.want == "" {
			if err == nil {
				t.Errorf("%s %s %q was read as %s", tc.typ.Name, tc.op, tc.text, e)
			}
			continue
		}
		if err != nil || e.String() != tc.want {
			t.Errorf("%s %s %q = %v, %v, want %s", tc.typ.Name, tc.op, tc.text, e, err, tc.want)
			continue
		}
		// What the field then shows reads back the same.
		text, ok := typedPolicyValue(tc.typ, tc.op, e)
		if again, err := parsePolicyValue(tc.typ, tc.op, text); !ok || err != nil || again.String() != tc.want {
			t.Errorf("%s shows as %q (typed %v) and reads back as %v, %v", tc.want, text, ok, again, err)
		}
	}
	upper := &gosmo.PolicyFunction{Name: "Upper", Args: []gosmo.PolicyExpr{policyString("x")}}
	for _, e := range []gosmo.PolicyExpr{upper, policyString("two\nlines"), &gosmo.PolicyFunction{Name: "Array", Args: []gosmo.PolicyExpr{upper}}} {
		if text, ok := typedPolicyValue(typeOf("Name"), "=", e); ok {
			t.Errorf("%s is offered for typing as %q", e, text)
		}
	}
}

// Every property of every facet can start a clause, and every operator it
// offers leaves one that is either complete or asks for a value.
func TestEveryPolicyPropertyMakesAClause(t *testing.T) {
	for _, f := range listedPolicyFacets() {
		for i := range f.Properties {
			p := &f.Properties[i]
			c := newPolicyClause(p)
			for _, op := range p.Type.Operators {
				c.setOperator(p.Type, op)
				m := policyClauses{items: []policyClause{c}}
				e, err := m.expr()
				if fixed := policyValueChoices(p.Type) != nil; fixed != (err == nil) {
					t.Errorf("%s.%s %s: %v", f.Name, p.Name, op, err)
				} else if fixed {
					if _, err := gosmo.FormatPolicyExpr(e); err != nil {
						t.Errorf("%s.%s: %v", f.Name, p.Name, err)
					}
				}
			}
		}
	}
}
