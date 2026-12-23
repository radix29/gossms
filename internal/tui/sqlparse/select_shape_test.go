package sqlparse

import (
	"slices"
	"strings"
	"testing"
)

func TestNamesCertain(t *testing.T) {
	for list, want := range map[string]bool{
		"*": true, "a.*": true, "a": true, "[a b]": true, "t.a": true, "a, t.b c, d AS e": true,
		"DISTINCT a": true, "TOP (5) a": true, "a + b AS c": true, "a + b c": true, "COUNT(*) n": true,
		"'x' n": true, "/* c */ a -- d\n": true, "CASE WHEN 1 = 1 THEN a END AS c": true,

		"x = a": false, "x = 1": false, "a + b": false, "'x'": false, "'x', a": false, "COUNT(*)": false,
		"1": false, "-a": false, "a 'x'": false, "@v": false, "a,": false, "'x' + a": false,
		"a COLLATE Latin1_General_BIN": false, "t.a + t.b": false,
	} {
		buf := []rune("SELECT 1 FROM (SELECT " + list + " FROM t) d")
		tokens, _, _, _ := TokenizeRange(buf, 0, len(buf), false)
		q := ScopeAt(tokens, len(buf)).Query
		if q == nil || len(q.From) != 1 || q.From[0].Derived == nil {
			t.Fatalf("%q: no derived table", list)
		}
		if got := q.From[0].Derived.NamesCertain(buf); got != want {
			t.Errorf("%q: %v, want %v", list, got, want)
		}
	}
}

func TestInsertColumnsAt(t *testing.T) {
	for _, c := range []struct {
		sql, target, listed string
		ok                  bool
	}{
		{"INSERT INTO a.b.[c d] (|", "a.b.c d", "", true},
		{"INSERT db..t (x, [y z], |, w) VALUES", "db..t", "x,y z,w", true},
		{"INSERT TOP (1 + (2)) PERCENT INTO @t (|", "@t", "", true},
		{"INSERT t WITH (TABLOCK) /* c */ (|", "t", "", true},
		{"INSERT t (|\nVALUES (1)", "t", "", true},
		{"INSERT t (a |", "", "", false},
		{"INSERT t (a) VALUES (|", "", "", false},
		{"INSERT t (SELECT a, |", "", "", false},
		{"INSERT (|", "", "", false},
		{"SELECT f(|", "", "", false},
	} {
		at := strings.IndexByte(c.sql, '|')
		buf := []rune(strings.Replace(c.sql, "|", "", 1))
		tokens, _, _, _ := TokenizeRange(buf, 0, at, false)
		ins, ok := InsertColumnsAt(buf, tokens, at, at)
		if ok != c.ok || ok && (strings.Join(ins.Target, ".") != c.target ||
			!slices.Equal(ins.Listed, strings.FieldsFunc(c.listed, func(r rune) bool { return r == ',' }))) {
			t.Errorf("%q: %+v, %v", c.sql, ins, ok)
		}
	}
}
