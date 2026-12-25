# Editor bugs: fix plan

Bug hunt of 2026-12-25 over gossms, gosmo and tuikit. Found 7 bugs: 5 in gossms, 2 in tuikit;
none in the gosmo code the editor uses (`tsql`, name quoting). Delete this file when the last item lands.

**Confirmed by** throwaway unit tests on the real editor, panel and splitter. Not yet seen in the
built binary or on a server: reproduce each there before fixing it.

## Selects or writes the wrong text

1. **Done** (2026-12-25): XML, JSON and text panels no longer edit as T-SQL. Checked in the built binary, both ways.
2. **Done** (2026-12-25): a `SET` after `UPDATE STATISTICS` or an `ALTER` is its own statement for Ctrl+Enter.
3. **Done** (2026-12-25): Service Broker statements (`RECEIVE`, `SEND`, `END`/`MOVE`/`GET CONVERSATION`) are their own for Ctrl+Enter.

## Wrong place or layout

4. **Done** (2026-12-25): a lone CR or CRLF in a message no longer shifts the Messages pane's red lines and go-to-line.
5. **Done** (2026-12-25): with word wrap on, Down or a click past a wrapped row no longer lands inside a character.
6. **Done** (2026-12-25): Enter copies tab indentation as tabs in XML, JSON and text, not one space per tab.
7. **Done** (2026-12-25): Enter after a comment, string or quoted name ending in "from", "where" or "(" no longer indents.

## Order and checks

- All seven are done. A failing regression test before each fix.
- Per repo: `gofmt`, `go vet`, `staticcheck`, `deadcode -test`, full tests once at the end; then drive the binary.
