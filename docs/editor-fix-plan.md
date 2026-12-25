# Editor bugs: fix plan

Bug hunt of 2026-12-25 over gossms, gosmo and tuikit. Found 7 bugs: 5 in gossms, 2 in tuikit;
none in the gosmo code the editor uses (`tsql`, name quoting). Delete this file when the last item lands.

**Confirmed by** throwaway unit tests on the real editor, panel and splitter. Not yet seen in the
built binary or on a server: reproduce each there before fixing it.

## Selects or writes the wrong text

1. **Done** (2026-12-25): XML, JSON and text panels no longer edit as T-SQL. Checked in the built binary, both ways.
2. **Ctrl+Enter takes the next `SET` too** (gossms, `sqltext/statement.go`, `advance`). After `UPDATE STATISTICS t`,
   `ALTER TABLE` or `ALTER INDEX`, a following `SET NOCOUNT ON` is selected, so F5 runs both.
   Fix: `UPDATE STATISTICS` owns no `SET`. In an `ALTER`, `SET` is a clause only before `(`, or once for the
   kinds with a bare `SET` (DATABASE, SERVER, FULLTEXT, EXTERNAL; check the docs for others).
3. **Service Broker statements are not boundaries** (gossms, same file). `SELECT 1 FROM t` then `RECEIVE * FROM q`
   selects through `RECEIVE *`; `SEND`, `END`/`MOVE`/`GET CONVERSATION` are also absorbed.
   Fix: make them leaders, all but `RECEIVE` only before `ON`/`CONVERSATION`. `RECEIVE` is unreserved: keep it a column name.
   Items 2 and 3 also feed Format Document (`StatementCutter`): rerun its golden tests.

## Wrong place or layout

4. **A lone CR in a message shifts the Messages pane** (gossms, `setMessages`). After `PRINT 'a'+CHAR(13)+'b'`,
   red lines and jump-to-line are off by one: the editor splits at the CR, the line maps do not.
   Fix: `textenc.NormalizeEOL(m.Text)` before splitting.
5. **Word wrap can put the caret inside a character** (tuikit, `clampToVisualRow`). Down or a click past a wrapped row
   ending in a flag or `❤️` lands mid-cluster, and typing splits it.
   Fix: clamp to the start of the row's last cluster (`core.PrevGrapheme`), not `end-1`.
6. **Enter turns tab indentation into single spaces** (tuikit, `keyEnter`). `\t\tfoo` gives a next line of two spaces.
   Shows in XML, JSON and text, which keep tabs. Fix: copy the leading whitespace itself, then add the bonus spaces.
7. **Enter after a comment ending in "from", "where" or "(" indents** (gossms, `sqledit.IndentRule`). Minor.
   Fix: lex the text and return 0 when it ends in a comment or string.

## Order and checks

- tuikit 5 and 6 first, then 1, 4, 7, then 2 and 3 together. A failing regression test before each fix.
- Add a caret-on-cluster-boundary check to tuikit's `editor_monkey_test.go`; it would have caught 5.
- Per repo: `gofmt`, `go vet`, `staticcheck`, `deadcode -test`, full tests once at the end; then drive the binary.
