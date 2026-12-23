# IntelliSense and syntax coloring plan

Status: proposed 2026-12-23; W1 to W7 done 2026-12-23. Gaps were found by reading the code, not by driving the binary; reproduce each one first.

## Steps, in order

- **W1. Local variables and parameters (done).** `@` offered only table variables.
  - Offer scalar `DECLARE`s from the cursor's GO batch, the enclosing routine's parameters, and common `@@` globals (`@@ROWCOUNT`, `@@TRANCOUNT`, ...), with the type as detail.
  - Only names declared before the cursor. After FROM/JOIN keep table variables only. No server reads.
  - Code: `sqlparse/variable.go`, `completion_variables.go`.
- **W2. JOIN conditions from foreign keys (done).** After `JOIN dbo.Orders o ON`, offer `o.CustomerId = c.Id` first.
  - gosmo: add a bulk foreign-key read; today's `Table.ForeignKeys` is one table per call.
  - Match keys in both directions; cover composite keys, self-joins and several keys between the same tables. Use aliases and bracket names as needed.
  - A failed read must not block the other suggestions.
  - Only right after `ON`, in an empty condition; nothing for MERGE, parenthesised joins or `ON (`.
  - Code: gosmo `Database.ForeignKeys`; `sqlparse/query.go` (`Join`), `completion_joins.go`.
- **W3. Procedure parameters after `EXEC dbo.Proc` (done).** Offer `@name = `, with type and OUTPUT as detail, skipping those already supplied.
  - gosmo's `Database.Parameters` already reads one procedure: load on first use, cache with the inventory, reload on Ctrl+R.
  - User procedures only, one- to three-part names; nothing for system or temporary procedures, synonyms and linked servers.
  - Code: `sqlparse/procedure_call.go`, `completion_parameters.go`.
- **W4. Column-list expansion (done).**
  - W4a: expand `SELECT *` and `o.*` into columns, using the existing relation resolution.
  - W4b: "all columns" inside `INSERT INTO t (`, without identity, computed or rowversion columns. `CatalogColumn` lacks the identity and computed flags, so gosmo must add them.
  - Ctrl+Space right after the star, or in the INSERT list, which now offers the target's columns instead of tables. Hidden columns, sparse columns under a column set and graph pseudo-columns follow the server's `*`.
  - A list that may be incomplete is not offered: unresolved sources, PIVOT, linked servers, a derived table's `x = expr`. No "all columns" for a view, a `SELECT ... INTO #t` or a MERGE's INSERT.
  - Code: gosmo `CatalogColumn`; `sqlparse/select_shape.go`, `sqlparse/insert_columns.go`, `completion_column_lists.go`.
- **W5. Scalar UDFs in routine bodies (done).** `dbo.` in a procedure's or function's body offered nothing; a scalar function's RETURN offered built-ins only.
  - A "schema." is a type's only where the position takes a type, no longer where a name offered there (`CHAR`) is also one.
  - RETURN's value is found from the routine's header with W1's scoping: scalar functions only, not procedures or table-valued functions.
  - Not covered, in or out of a routine: a DECLARE's initializer, IF, WHILE and PRINT ([open-threads.md](open-threads.md)).
  - Code: `sqlparse/return_value.go`, `completion_return.go`, `qualifiedTypeCandidates`.
- **W6. Bracket matching (done).** Highlight the partner of the `()` or `BEGIN`/`END`/`CASE` at the caret, ignoring strings and comments.
  - tuikit: a general match hook and a palette style. gossms: the SQL matching. Check every theme.
  - The caret touches a token on either side; a closer on its left wins, then an opener on its right. Marked only while the editor has focus; selection and search hits draw over it.
  - An unpaired token marks nothing. `BEGIN TRY`/`CATCH` pairs only with the same `END`; `BEGIN TRAN`, `BEGIN DIALOG` and `END CONVERSATION` are no blocks. Nothing pairs across GO.
  - Query editor in SQL and the Agent job step editor's T-SQL steps, not the definition panes.
  - Code: tuikit `Editor.SetPairFinder`, `EditorPairBg`/`EditorPairText`; `sqledit/pairs.go`.
- **W7. Unknown-object marking (done).** Underline table names missing from a loaded inventory.
  - Off by default (Tools > Options). Stale caches, dynamic objects and missing permissions still cause false positives.
  - Never starts a load: nothing is marked until completion or Ctrl+R has loaded the database, or the other one a three-part name means.
  - Checked against every name a FROM can name (synonyms, queues and shipped tables too), not the completion catalog. A bare name counts as known in any schema.
  - Left alone: CTEs, aliases, temp tables, function calls, linked servers, template placeholders, objects the script creates, the name at the caret. `USE` is followed; `sp_rename` turns marking off for the script.
  - Names are read off the UI goroutine after a 400 ms pause in typing.
  - Code: gosmo `Database.TableSourceNames`; tuikit `Editor.SetUnderliner`; `sqlparse/table_names.go`, `query_panel_names.go`.

## Not planned

- Snippets and signature popups: W3 covers much of the need, and another overlay costs too much in a terminal.

## For every step

- Ambiguous context offers nothing rather than a guess; results must stay correct in case-sensitive databases.
- Add provider tests and fuzz seeds, then drive the built binary per [testing.md](testing.md). W2 to W4 also need the live server, W6 a tmux check.
- Update F1 help for visible changes.
- Each step ships alone. gosmo and tuikit additions come before the gossms code that uses them.
