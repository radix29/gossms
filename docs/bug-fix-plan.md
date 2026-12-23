# Fixable bugs left: gossms, gosmo, tuikit

[C] = confirmed in current code by reading it; [R] = recorded in open-threads, reproduce first. Listed in implementation order.

- **W1. Login Properties > User Mapping offers roles the server refuses** [C] (`login_props.go`): lock rows as New Login does, so no half-applied mapping.
- **W2. IntelliSense picks the wrong statement after a CTE-like `WITH`** [C] (`sqlparse/prefix_cache.go`): record the deciding token's end, not the keyword's.
- **W3. Connect dialog at 80x15 selects a hidden authentication method** [R] (tuikit drop-down): clip or flip the list and its hit area together. `listGeometry` already flips and clips, so this may be stale.
- **W4. Database Properties > Script Changes omits QUOTED_IDENTIFIER** [R]: find where the statement is dropped.
- **W5. Plan Operator Properties value column shrinks to 0-1 characters** [R] (`planview`): set a minimum value width.
- **W8. Keys bypass toolbar gates; Activity Monitor F5 does nothing** [R] (`activity_monitor_input.go`): route keys by cell ID. Activity Monitor `p` and `+`/`-` already follow the toolbar.

## How each gets fixed

- A regression test that fails first, then the fix; library bugs are fixed in the library.
- Verify: `go test ./...`, `go vet`, `staticcheck`, `deadcode`, then drive the built binary; W1 also on the live server.
- Delete each item from `open-threads.md` / `~/go/gosmo/OPEN-THREADS.md` as it closes.
- Also delete stale entries: CLI fixture failures (tests pass now), Help Home/End, Details-icon column scroll (both handled in code), DataGrid column scroll without a cell cursor (fixed in tuikit `c5f7e31`).
