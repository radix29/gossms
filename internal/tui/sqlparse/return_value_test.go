package sqlparse

import (
	"strings"
	"testing"
)

func TestReturnValueAt(t *testing.T) {
	const fn = "CREATE FUNCTION dbo.f(@a char(3) = 'x') RETURNS char(10) AS BEGIN "
	for _, c := range []struct {
		sql  string
		want bool
	}{
		{fn + "RETURN |", true},
		{fn + "RETURN 1 + |", true},
		{fn + "RETURN f(1, 2) + |", true},
		{fn + "RETURN CASE WHEN 1 = 1 THEN 1 END + |", true},
		{fn + "RETURN dbo.[Open]() + dbo.Save() + |", true},
		{fn + "IF @a = 1 RETURN 0; SELECT 1 RETURN |", true},
		{fn + "RETURN (|", false},
		{fn + "RETURN CASE WHEN |", false},
		{fn + "RETURN 1; |", false},
		{fn + "RETURN 1 END |", false},
		{fn + "IF @a = 1 RETURN 0 ELSE |", false},
		{fn + "RETURN 1 SET @a = |", false},
		{fn + "|", false},
		{"CREATE FUNCTION f() RETURNS int BEGIN RETURN |", true},
		{"/* c */ CREATE OR ALTER FUNCTION f() RETURNS dbo.T AS BEGIN RETURN |", true},
		{"ALTER FUNCTION Returns(@t dbo.T READONLY) RETURNS int WITH EXECUTE AS OWNER, RETURNS NULL ON NULL INPUT AS BEGIN RETURN |", true},
		{"CREATE FUNCTION f() RETURNS |", false},
		{"CREATE FUNCTION f() RETURNS TABLE AS RETURN |", false},
		{"CREATE FUNCTION f() RETURNS TABLE RETURN |", false},
		{"CREATE FUNCTION f() RETURNS @r TABLE (x int) AS BEGIN RETURN |", false},
		{"CREATE PROCEDURE p AS BEGIN RETURN |", true},
		{"CREATE PROC p @a int = 1 AS RETURN 1 + |", true},
		{"CREATE PROCEDURE p AS BEGIN RETURN -\n|", true},
		{"CREATE PROCEDURE p AS BEGIN RETURN\n|", false}, // a bare RETURN, then the next statement
		{"CREATE PROCEDURE p AS BEGIN RETURN -- done\n|", false},
		{"CREATE PROCEDURE p AS BEGIN RETURN; |", false},
		{"CREATE PROCEDURE p AS BEGIN IF @a = 1 RETURN ELSE |", false},
		{fn + "RETURN\n|", true}, // a function's value is not optional
		{"CREATE TRIGGER t ON v AFTER INSERT AS RETURN |", false},
		{"RETURN |", false},
	} {
		at := strings.IndexByte(c.sql, '|')
		buf := []rune(c.sql[:at])
		tokens, _, _, _ := TokenizeRange(buf, 0, len(buf), false)
		start, got := ReturnValueAt(buf, tokens, len(buf))
		if got != c.want {
			t.Errorf("%q: got %v, want %v", c.sql, got, c.want)
		}
		if got && !strings.HasSuffix(string(buf[:start]), "RETURN") {
			t.Errorf("%q: value starts after %q", c.sql, string(buf[:start]))
		}
	}
}
