package sqlparse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/sqltext"
)

func TestProcedureCallAt(t *testing.T) {
	for _, c := range []struct{ sql, want string }{
		{"EXEC dbo.p |", "dbo.p 0 [] false false"},
		{"EXEC dbo.p @i|", "dbo.p 0 [] false false"},
		{"execute @rc = [my db]..[p]]x] /* c */\n  @|", "my db..p]x 0 [] false false"},
		{`EXEC "dbo".p @|`, "dbo.p 0 [] false false"},
		{"dbo.p @|", "dbo.p 0 [] false false"},
		{"SELECT 1 EXEC p @|", "p 0 [] false false"},
		{"EXEC p 1, -2.5, $3, N'a,b', @v OUTPUT, DEFAULT, 0x1F, .5, @|", "p 8 [] false false"},
		{"EXEC p 1, @b = N'x' , @c = @v OUT,|", "p 1 [@b @c] true false"},
		{"EXEC p @|, @b = 1, @c = @v OUTPUT", "p 0 [@b @c] false false"},
		{"EXEC p @a| = 1, @b = 2", "p 0 [@b] false true"},
		{"EXEC p @a| =", "p 0 [] false true"},
		{"EXEC p | @b = 2", "p 0 [@b] false false"},
		{"EXEC p @|\nSELECT @b = 2", "p 0 [] false false"},
		{"EXEC p @|\nGO\nEXEC q @b = 2", "p 0 [] false false"},

		{"EXEC p|", ""},
		{"EXEC |", ""},
		{"EXEC [p]|", ""},
		{"EXEC dbo.|", ""},
		{"EXEC @|", ""},
		{"EXEC @proc @|", ""},
		{"EXEC p @a = @|", ""},
		{"EXEC p 1 |", ""},
		{"EXEC p; @|", ""},
		{"EXEC p; dbo.q @|", ""},
		{"EXEC p 1\nSELECT 1, @|", ""},
		{"EXEC p\nSELECT @|", ""},
		{"EXEC p\nPRINT @|", ""},
		{"EXEC p @|, 5", ""},
		{"EXEC ('SELECT 1') @|", ""},
		{"PRINT @|", ""},
		{"SELECT @|", ""},
		{"|", ""},
	} {
		before, after, _ := strings.Cut(c.sql, "|")
		buf := []rune(before + after)
		upTo := len([]rune(before))
		at := upTo
		for at > 0 && sqltext.IsWordContinue(buf[at-1]) {
			at--
		}
		tokens, _, _, _ := TokenizeRange(buf, 0, at, false)
		got := ""
		if call, ok := ProcedureCallAt(buf, tokens, at, upTo); ok {
			got = fmt.Sprintf("%s %d %v %v %v", strings.Join(call.Name, "."), call.Positional, call.Named, call.NamedOnly, call.Assigned)
		}
		if got != c.want {
			t.Errorf("%q: got %q, want %q", c.sql, got, c.want)
		}
	}
}
