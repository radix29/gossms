# Top 10 fixable bugs: gossms, gosmo, tuikit

[C] = confirmed in current code by reading it; [R] = recorded in open-threads, reproduce first. Ranked by impact.

1. **Columnstore sizes too low** [R] (gosmo `partition.go`): add a separate delta-store read, merged in Go (option 1 in `~/go/gosmo/OPEN-THREADS.md`).
2. **Stale toolbar/menu items run the wrong command** [R] (gossms XE, Query Store, Log Viewer): e.g. XE Stop runs Start; give each command an identity.
3. **Login Properties > User Mapping offers roles the server refuses** [C] (`login_props.go`): lock rows as New Login does, so no half-applied mapping.
4. **Server role script loses a hidden owner** [R] (gosmo `ScriptServerRole`): refuse CREATE or add a warning; keep DROP working.
5. **IntelliSense picks the wrong statement after a CTE-like `WITH`** [C] (`sqlparse/prefix_cache.go`): record the deciding token's end, not the keyword's.
6. **Grid loses column scroll on refresh without a cell cursor** [C] (tuikit `datagrid.go`): skip the cursor-column reveal in that mode.
7. **Connect dialog at 80x15 selects a hidden authentication method** [R] (tuikit drop-down): clip or flip the list and its hit area together.
8. **Database Properties > Script Changes omits QUOTED_IDENTIFIER** [R]: find where the statement is dropped.
9. **Keys bypass toolbar gates; Activity Monitor F5 does nothing** [R] (`activity_monitor_input.go`): route keys by cell ID.
10. **Plan Operator Properties value column shrinks to 0-1 characters** [R] (`planview`): set a minimum value width.

## How each gets fixed

- A regression test that fails first, then the fix; library bugs are fixed in the library.
- Order: 3, 5, 6 (small, confirmed); then 7, 8, 10; then 1, 4; then 2, 9.
- Verify: `go test ./...`, `go vet`, `staticcheck`, `deadcode`, then drive the built binary; 1, 3, 4 also on the live server.
- Delete each item from `open-threads.md` / `~/go/gosmo/OPEN-THREADS.md` as it closes.
- Also delete stale entries: CLI fixture failures (tests pass now), Help Home/End, Details-icon column scroll (both handled in code).
