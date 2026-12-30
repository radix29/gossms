package sqltext

import (
	"slices"
	"strings"
	"testing"
)

func TestSplitBatches(t *testing.T) {
	tests := []struct {
		name   string
		script string
		want   []Batch
	}{
		{"no separator", "select 1", []Batch{{"select 1", 1, 0}}},
		{"empty", "", nil},
		{"only GO", "GO\nGO 5\n", nil},
		{"two batches", "select 1\nGO\nselect 2", []Batch{{"select 1\n", 1, 0}, {"select 2", 1, 0}}},
		{"CRLF", "select 1\r\nGO\r\nselect 2\r\n", []Batch{{"select 1\r\n", 1, 0}, {"select 2\r\n", 1, 0}}},
		// A lone CR ends a line too (a classic Mac file), and every line end
		// stays in the batch's text as written.
		{"CR only", "select 1\rGO\rselect 2\r", []Batch{{"select 1\r", 1, 0}, {"select 2\r", 1, 0}}},
		{"CR-only GO with count", "select 1\rGO 3\r", []Batch{{"select 1\r", 3, 0}}},
		{"CR GO at the end, no terminator", "select 1\rGO", []Batch{{"select 1\r", 1, 0}}},
		{"mixed line ends", "select 1\r\nGO\rselect 2\nGO\r\nselect 3",
			[]Batch{{"select 1\r\n", 1, 0}, {"select 2\n", 1, 0}, {"select 3", 1, 0}}},
		{"CRLF and CR inside a literal kept", "select 'a\r\nb', 'c\rd'\r\nGO\r\n",
			[]Batch{{"select 'a\r\nb', 'c\rd'\r\n", 1, 0}}},
		{"CR GO inside a literal", "select 'a\rGO\rb'\rGO\rselect 2",
			[]Batch{{"select 'a\rGO\rb'\r", 1, 0}, {"select 2", 1, 0}}},
		{"line comment ends at a lone CR", "select 1 -- x\rGO\rselect 2",
			[]Batch{{"select 1 -- x\r", 1, 0}, {"select 2", 1, 0}}},
		// batch.Split got every one of these rows wrong.
		{"digit in trailing comment", "select 1\nGO -- step 2\nselect 3",
			[]Batch{{"select 1\n", 1, 0}, {"select 3", 1, 0}}},
		{"count on last line, no newline", "select 1\nGO 2", []Batch{{"select 1\n", 2, 0}}},
		{"GO; is not a separator", "select 1\nGO;\nselect 2", []Batch{{"select 1\nGO;\nselect 2", 1, 0}}},
		{"GO/*x*/ is not a separator", "select 1\nGO/*x*/\nselect 2", []Batch{{"select 1\nGO/*x*/\nselect 2", 1, 0}}},
		{"count with comment", "insert t values(1)\nGO 5 -- five rows\n", []Batch{{"insert t values(1)\n", 5, 0}}},
		{"leading separator", "GO\nselect 1\n", []Batch{{"select 1\n", 1, 0}}},
		// A GO line inside a literal, identifier or comment is text.
		{"inside string", "select 'a\nGO\nb'\nGO\nselect 2",
			[]Batch{{"select 'a\nGO\nb'\n", 1, 0}, {"select 2", 1, 0}}},
		{"inside string with doubled quote", "select 'it''s\nGO\n'\nGO",
			[]Batch{{"select 'it''s\nGO\n'\n", 1, 0}}},
		{"inside quoted identifier", "select 1 as \"a\nGO\nb\"\nGO",
			[]Batch{{"select 1 as \"a\nGO\nb\"\n", 1, 0}}},
		{"inside bracket with doubled bracket", "select 1 as [a]]\nGO\nb]\nGO",
			[]Batch{{"select 1 as [a]]\nGO\nb]\n", 1, 0}}},
		{"inside block comment", "select 1\n/*\nGO\n*/\nGO",
			[]Batch{{"select 1\n/*\nGO\n*/\n", 1, 0}}},
		{"inside nested block comment", "select 1\n/* /* */\nGO\n*/\nGO",
			[]Batch{{"select 1\n/* /* */\nGO\n*/\n", 1, 0}}},
		{"after closed block comment", "select 1 /* x */\nGO\nselect 2",
			[]Batch{{"select 1 /* x */\n", 1, 0}, {"select 2", 1, 0}}},
		// A quote inside a line comment opens nothing.
		{"quote in line comment", "select 1 -- don't\nGO\nselect 2",
			[]Batch{{"select 1 -- don't\n", 1, 0}, {"select 2", 1, 0}}},
		{"block opener in line comment", "select 1 -- /*\nGO\nselect 2",
			[]Batch{{"select 1 -- /*\n", 1, 0}, {"select 2", 1, 0}}},
		{"unterminated string", "select 'a\nGO\nselect 2",
			[]Batch{{"select 'a\nGO\nselect 2", 1, 0}}},
	}
	for _, tt := range tests {
		got := SplitBatches(tt.script)
		assertStartLines(t, tt.script, got)
		if got = withoutStartLines(got); !slices.Equal(got, tt.want) {
			t.Errorf("%s: SplitBatches(%q)\n got %#v\nwant %#v", tt.name, tt.script, got, tt.want)
		}
	}
}

// The tables above leave StartLine to assertStartLines, which checks it on every
// case, so they compare Text and Count only.
func withoutStartLines(bs []Batch) []Batch {
	for i := range bs {
		bs[i].StartLine = 0
	}
	return bs
}

// assertStartLines checks that each batch's Text is what the script holds from
// the start of line StartLine: the line a server error's "Line 1" is.
func assertStartLines(t *testing.T, script string, bs []Batch) {
	t.Helper()
	lines := editorLines(script)
	for _, b := range bs {
		if b.StartLine < 0 || b.StartLine >= len(lines) {
			t.Errorf("script %q: batch %q has StartLine %d of %d lines", script, b.Text, b.StartLine, len(lines))
			continue
		}
		if from := strings.Join(lines[b.StartLine:], ""); !strings.HasPrefix(from, b.Text) {
			t.Errorf("script %q: batch %q does not start on line %d (%q)", script, b.Text, b.StartLine, from)
		}
	}
}

// editorLines is script cut after each line end, a CRLF, a lone CR or an LF:
// the lines StartLine counts.
func editorLines(script string) []string {
	var lines []string
	for start, i := 0, 0; ; i++ {
		if i == len(script) {
			return append(lines, script[start:])
		}
		switch {
		case script[i] == '\r' && i+1 < len(script) && script[i+1] == '\n':
			i++
			fallthrough
		case script[i] == '\r' || script[i] == '\n':
			lines = append(lines, script[start:i+1])
			start = i + 1
		}
	}
}

// StartLine counts a CRLF as one line and a lone CR or LF as one each.
func TestSplitBatchesStartLineEOLs(t *testing.T) {
	script := "print 1\r\nGO\r\rGO\nselect 1\r\nGO\rselect 2"
	var got []int
	for _, b := range SplitBatches(script) {
		got = append(got, b.StartLine)
	}
	if want := []int{0, 4, 6}; !slices.Equal(got, want) {
		t.Errorf("StartLines = %v, want %v", got, want)
	}
}

// A batch's StartLine counts the separator lines and dropped empty batches before
// it, a GO line inside a literal does not end one, and a batch's own leading blank
// lines are part of it (the server counts them).
func TestSplitBatchesStartLine(t *testing.T) {
	script := "print 1\nGO\n\nGO\n\nselect 'a\nGO\nb'\nGO 2\nselect 1/0"
	var got []int
	for _, b := range SplitBatches(script) {
		got = append(got, b.StartLine)
	}
	if want := []int{0, 4, 9}; !slices.Equal(got, want) {
		t.Errorf("StartLines = %v, want %v", got, want)
	}
}

// Every separator line the rule accepts ends a batch with its own count, and
// every line it refuses stays inside the batch as text.
func TestSplitBatchesAppliesTheLineRule(t *testing.T) {
	for _, tt := range goSeparatorLineCases {
		script := "select 1\n" + tt.line + "\nselect 2"
		got := SplitBatches(script)
		assertStartLines(t, script, got)
		got = withoutStartLines(got)
		var want []Batch
		if tt.want {
			want = []Batch{{"select 1\n", tt.count, 0}, {"select 2", 1, 0}}
		} else {
			want = []Batch{{script, 1, 0}}
		}
		if !slices.Equal(got, want) {
			t.Errorf("line %q: got %#v, want %#v", tt.line, got, want)
		}
	}
}

// StatementCutter reports the statement starts StatementAt cuts at, by the
// caller's token positions — including a leader whose role the next token
// settles (WITH), reported once that token arrives.
func TestStatementCutter(t *testing.T) {
	src := []rune("select 1 insert t values (1) with c as (select 1) select * from c; " +
		"update t set a = 1 merge t using s on 1 = 1 when matched then update set a = 1;")
	var cuts []string
	var words []string
	c := NewStatementCutter(func(pos int) { cuts = append(cuts, words[pos]) })
	var st State
	for i := 0; ; {
		var tok Token
		tok, st = Next(src, i, len(src), st)
		if tok.Kind == KindEnd {
			break
		}
		i = tok.End
		words = append(words, string(src[tok.Start:tok.End]))
		c.Feed(src, tok, len(words)-1)
	}
	if got, want := strings.Join(cuts, " "), "select insert with update merge"; got != want {
		t.Errorf("cuts at %q, want %q", got, want)
	}
}

// A statement led by a verb outside the original allow-list, or a second SET
// after an UPDATE's own, starts its own statement; the clause forms of the
// same words still continue the statement above.
func TestStatementAtLeaderVerbs(t *testing.T) {
	prevs := []string{"select 1", "update t set a = 1", "delete t", "declare @x int", "exec p", "set nocount on"}
	nexts := []string{
		"throw 50000, 'x', 1", "return", "goto lbl", "break", "continue", "revert", "setuser",
		"disable trigger tr on t", "enable trigger tr on t", "readtext t.c @p 0 1", "writetext t.c @p 'x'",
		"updatetext t.c @p 0 0 'x'", "add signature to p by certificate c", "copy into t from 'u'",
		"add counter signature to p by certificate c", "add sensitivity classification to t.c with (rank = high)",
		"set nocount off",
	}
	for _, p := range prevs {
		for _, n := range nexts {
			lines := [][]rune{[]rune(p), []rune(n)}
			r, _, _, _, ok := StatementAt(lines, 1, 0)
			if !ok || r != 1 {
				t.Errorf("%q then %q: statement starts at row %d, want 1", p, n, r)
			}
		}
	}
	for _, src := range []string{
		"select * from t where throw = 1",
		"select a from t order by revert",
		"update t set revert = 1 where id = 2",
	} {
		lines := [][]rune{[]rune(src)}
		if r, c, _, _, ok := StatementAt(lines, 0, len(lines[0])); !ok || r != 0 || c != 0 {
			t.Errorf("%q: statement starts at %d:%d, want 0:0", src, r, c)
		}
	}
	for _, src := range []string{
		"alter table t\ndisable trigger x",
		"alter table t\nenable trigger x",
		"alter table t\nadd c int",
		"alter database d\nset recovery simple",
		"merge t using s on 1 = 1\nwhen matched then update set a = 1",
		"create trigger tr on t\nafter update as select 1",
		"copy into t\nfrom 'u'",
		"alter table t\nadd counter int",
	} {
		lines := [][]rune{[]rune(strings.Split(src, "\n")[0]), []rune(strings.Split(src, "\n")[1])}
		if r, _, _, _, _ := StatementAt(lines, 1, 0); r != 0 {
			t.Errorf("%q: second line starts its own statement (row %d), want it to continue", src, r)
		}
	}
}

// A SELECT's TOP n WITH TIES, even before a parenthesized item, is no CTE:
// Ctrl+Enter ran "SELECT TOP (5)" alone. A CTE named ties still is one, after
// a TOP count only with "AS (".
func TestStatementAtWithTies(t *testing.T) {
	for _, tt := range []struct {
		src  string
		want int // the cursor's (end of text) statement's start column
	}{
		{"select top (5) with ties (a) from t order by a", 0},
		{"select top 5 percent with ties (a + b) as x from t order by 1", 0},
		{"select 1 with ties as (select 1 x) select x from ties", 9},
		{"select 1 with ties (x) as (select 1) select x from ties", 9},
		{"with ties (x) as (select 1) select x from ties", 0},
		{"select top 5 with ties as (select 1 x) select x from ties", 13},
	} {
		lines := [][]rune{[]rune(tt.src)}
		if _, c, _, _, ok := StatementAt(lines, 0, len(lines[0])); !ok || c != tt.want {
			t.Errorf("%q: statement starts at column %d, want %d", tt.src, c, tt.want)
		}
	}
}

// A SET statement after an UPDATE STATISTICS or an ALTER is its own statement:
// absorbed, Ctrl+Enter then F5 ran both.
func TestStatementAtSetAfterAlterAndStatistics(t *testing.T) {
	for _, src := range []string{
		"update statistics t",
		"update statistics t with fullscan",
		"update statistics t (s) with fullscan, norecompute",
		"alter table t add c int",
		"alter table t set (lock_escalation = auto)",
		"alter table t add constraint fk foreign key (a) references p (a) on delete set null",
		"alter index i on t rebuild",
		"alter index i on t set (allow_page_locks = on)",
		"alter view v as select 1 as a",
		"alter database d set recovery simple",
		"alter database d set single_user with rollback immediate",
		"alter database d modify name = e",
		"alter database d collate Latin1_General_CI_AS",
		"alter database scoped configuration set maxdop = 1",
		"alter server configuration set process affinity cpu = 0",
		"alter server role r add member u",
		"alter fulltext index on t set change_tracking auto",
		"alter fulltext index on t enable",
		"alter external data source s set location = 'x'",
	} {
		for _, next := range []string{"set nocount on", "set @x = 1"} {
			lines := [][]rune{[]rune(src), []rune(next)}
			if r, _, _, _, ok := StatementAt(lines, 1, 0); !ok || r != 1 {
				t.Errorf("%q then %q: statement starts at row %d, want 1", src, next, r)
			}
		}
	}
	for _, src := range []string{
		"alter table t\nset (lock_escalation = auto)",
		"alter index i on t\nset (allow_page_locks = on)",
		"alter availability group ag\nset (required_synchronized_secondaries_to_commit = 1)",
		"alter table t add foreign key (a) references p (a) on delete\nset null",
		"alter database [d]\nset recovery simple",
		"alter database modify\nset recovery simple",
		"alter database $(db)\nset recovery simple",
		"alter database scoped configuration for secondary\nset maxdop = 1",
		"alter server configuration\nset process affinity cpu = 0",
		"alter fulltext index on dbo.t\nset stoplist off",
		"alter external data source s\nset location = 'x'",
		"alter external library l\nset (content = 'x')",
		"alter procedure p as\nset nocount on",
		"update t\nset a = 1",
	} {
		a, b, _ := strings.Cut(src, "\n")
		if r, _, _, _, _ := StatementAt([][]rune{[]rune(a), []rune(b)}, 1, 0); r != 0 {
			t.Errorf("%q: SET starts its own statement, want it to continue", src)
		}
	}
}

// A Service Broker statement is its own statement: absorbed, Ctrl+Enter then
// F5 on the SELECT above it took the RECEIVE, up to its FROM, too.
func TestStatementAtServiceBroker(t *testing.T) {
	brokers := []string{
		"receive * from q", "receive top (1) * from q", "receive message_body, conversation_handle from q",
		"receive [message_body] from q", "receive @h = conversation_handle from q into @t where conversation_handle = @g",
		"send on conversation @h message type m (@body)", "end conversation @h", "end conversation @h with cleanup",
		"move conversation @h to @g", "get conversation group @g from q",
	}
	for _, p := range []string{
		"select 1 from t", "select * from t where a = 1", "select case when a = 1 then 2 else 3 end from t",
		"update t set a = 1", "delete t", "declare @x int", "exec p", "set nocount on", "begin tran", "if @@rowcount > 0",
	} {
		for _, b := range brokers {
			lines := [][]rune{[]rune(p), []rune(b), []rune("select 2 from u")}
			for row := range lines {
				r, _, er, _, ok := StatementAt(lines, row, 0)
				if !ok || r != row || er != row {
					t.Errorf("%q then %q: statement at row %d is rows %d-%d (ok %v), want that row", p, b, row, r, er, ok)
				}
			}
		}
	}
	// The same words as names, and a module's body after AS, continue the
	// statement.
	for _, src := range []string{
		"select a,\nreceive * 2 from t",
		"select distinct\nreceive from t",
		"select top 5\nreceive, a from t",
		"select a from t where\nreceive * 2 > 1",
		"select a from t where a = 1 and\nreceive = 1",
		"select case when a = 1 then 1 else\nreceive * 2 end from t",
		"select * from\nreceive r where a = 1",
		"select * from t\nreceive inner join u on receive.a = u.a",
		"delete t from t\nreceive where receive.a = 1",
		"declare\nreceive cursor for select 1",
		"exec\nreceive @a",
		"alter table t add\nreceive int",
		"create procedure\nreceive @a int as select 1",
		"grant\nreceive on q to u",
		"select a from t\nsend join u on send.a = u.a",
		"select a from t join u\nsend on send.a = t.a",
		"select a\nget from t",
		"select case when a = 1 then 2\nend conversation from t",
		"restore database d from disk = 'x' with\nmove 'a' to 'b'",
		"create procedure p as\nreceive * from q",
		"create procedure p as\nsend on conversation @h",
		"waitfor (\nreceive * from q), timeout 100",
		"waitfor (\nget conversation group @g from q)",
	} {
		a, b, _ := strings.Cut(src, "\n")
		if r, _, _, _, _ := StatementAt([][]rune{[]rune(a), []rune(b)}, 1, 0); r != 0 {
			t.Errorf("%q: second line starts its own statement, want it to continue", src)
		}
	}
}
