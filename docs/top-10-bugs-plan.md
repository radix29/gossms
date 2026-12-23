# Fix plan: top 10 known bugs in gossms, gosmo and tuikit

Status: proposed 2026-12-23, items 1 to 9 fixed, the rest open. Most severe first. Taken from `open-threads.md` and checked against today's source; "reproduced" means I triggered it. Items that only need an unavailable server are left out.

1. **Fixed 2026-12-23: a result set followed by `DBCC CHECKDB` hangs until Cancel** (gossms; reproduced on win10cli).
   - Cause: go-mssqldb's message queue holds 15. `runBatch` waits in `NextResultSet` while the driver waits for queue space. DBCC alone, or with few messages, completes.
   - Fix: in `internal/query/executor.go`, one goroutine per batch moves messages into an unbounded queue that `runBatch` reads. gosmo's `backup.go` loop is not affected: the driver only falls behind after a result set, and BACKUP/RESTORE batches return none (checked live with `STATS = 1`).
2. **Fixed 2026-12-23: on Windows, a config read during a save starts with empty settings** (gokit, gossms; reproduced on win11cli with the file held open by another process).
   - Fix: `fileutil.ReadFile` retries sharing violations for up to 500 ms (Windows error 32 is not `fs.ErrPermission`). The config, key and tracked-query reads use it.
3. **Fixed 2026-12-23: delete confirmations open on [Yes]** (tuikit, gossms; confirmed in code).
   - Fix: `ShowConfirmScriptDefaultNo` in tuikit, used for single and multiple deletes. Deletes asked through plain `ShowConfirm` (Agent objects, full-text index, Database Mail log, saved connections and XEvent view settings) use `ShowConfirmDefaultNo`.
4. **Fixed 2026-12-23: New Login and New User offer roles the server will refuse**, so the dialog fails after creating the principal (gossms; confirmed in code).
   - Fix: New Login's Server Roles and User Mapping and New User's Membership lock those rows with `gate.MayChangeServerRoleMembers` / `MayChangeDatabaseRoleMembers`, as the Properties pages do.
5. **Fixed 2026-12-23: role membership rights are misjudged** (gosmo, gossms; confirmed in code).
   - Members of a fixed role, role owners and holders of ALTER on one role saw a read-only page. gosmo now probes ALTER per user-defined role; Login > Server Roles and User > Membership decide per row, and a role's own Members page asks about that role.
   - The banner and the CLI's `security role` help wrongly said securityadmin confers ALTER ANY SERVER ROLE: corrected.
6. **Fixed 2026-12-23: `WITH c AS (...) INSERT ... SELECT c.|` offers no CTE columns** (gossms; reproduced).
   - Fix: in `sqlparse/statement.go`, the INSERT/UPDATE/DELETE/MERGE right after a CTE list stays in the same statement. `INSERT INTO #t` and `OUTPUT ... INTO #t` there are kept from reading as a `SELECT ... INTO #t` (`sqlparse/binding.go`).
7. **Fixed 2026-12-23: no functions offered after `DECLARE @x int =`, `IF`, `WHILE`, `PRINT`** (gossms; reproduced), nor after a procedure's `RETURN`.
   - Fix: `clauseScan` knows these expression positions; `IF` and `WHILE` are conditions. Completion also starts a new statement at `IF`, `WHILE` and `PRINT`, so the query above no longer lends its columns.
   - `RETURN` followed by a line break in a procedure is still read as a bare one (`sqlparse/return_value.go`).
8. **Fixed 2026-12-23: expanding a database that was dropped elsewhere says "Access denied"** (gossms; confirmed in code).
   - Fix: when access is refused, the database and snapshot loaders look the name up (`databaseGone` in `explorer_databases.go`); if it is not found, the leaf says it no longer exists. A failed lookup keeps the refusal.
9. **Fixed 2026-12-23: `ServerResourceStats` accepts every Azure edition**, though its view exists only on Managed Instance (gosmo; confirmed in code).
   - Fix: it and `LatestServerResourceStats`, which reads through it, are gated on `IsManagedInstance()`.
10. **Large grids show `999…` in the id column after Ctrl+End** (tuikit; confirmed in code: only the first 200 rows are measured).
    - Fix: also measure the visible rows after a scroll. Only widen, never touch a user-set width, and never during a drag.

## Order and checks
- Do 1 to 5 first, then 6 to 10, one item at a time, each with a regression test that fails before the fix.
- Offline suites were green in all four repos before starting. After each item run the affected ones, plus `-race` for 1 and `scripts/wintest.sh` for 2.
- Drive the built binary for 1, 3, 4, 5, 8 and 10. Items 4 and 5 need throwaway logins on win10cli. Item 9 can only be unit-tested.
- Delete each fixed entry from `open-threads.md`. You commit.

## Stale entries to remove from `open-threads.md`
- Already fixed: Help viewer Home/End, the grid's leftover horizontal scroll, and the CLI/catalog fixture failures (those suites pass).
- Recheck first: Script Changes omitting QUOTED_IDENTIFIER. It did not reproduce at page level with three options changed.
