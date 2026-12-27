# Feature suggestions: goSSMS against SSMS and PostgreSQL tools

Written 2026-12-26. Suggestions only; nothing here is scheduled or decided.

Compared with SSMS 22, pgAdmin 4, DBeaver, DataGrip, pgcli and pg_activity.
goSSMS's side comes from its docs and a source search; the other tools from
general product knowledge and a few web searches. No tool was driven for this,
so check a behaviour before copying it. Windows-only features (COM, DCOM, WMI,
SSIS packages, Configuration Manager, event log) are left out.

Priority: **P1** daily work, expected of any client. **P2** frequent DBA work.
**P3** occasional or niche. Size: **S**, **M**, **L**.

## Where goSSMS already compares well

Execution plans (four views, compare, live), Query Store, Activity Monitor with
blocking trees, Extended Events, Always On, security and keys, Agent, a
command line with a safety model, and one portable binary. The largest gaps are
in **working with data**, **finding things** and **everyday editor comfort**,
not in administration.

## The ten worth doing first

1. Show open-transaction state in the query window (S)
2. Object search / go to anything (M)
3. Query history and session restore (M)
4. Filter and find in the results grid (M)
5. Go to definition and object info from the editor (M)
6. Edit table data in a grid (L)
7. Generate Scripts with object selection and data (M)
8. Import data from a file in the UI (M)
9. Table designer, or at least New-object templates (S to L)
10. Guard against `UPDATE`/`DELETE` without `WHERE` (S)

## Query editor

| P | Size | Suggestion | Seen in |
|---|---|---|---|
| P1 | S | **Transaction indicator**: `@@TRANCOUNT` in the panel header or status bar, with Commit and Rollback actions. The count is already tracked for the close prompt but not shown. | DataGrip, DBeaver |
| P1 | M | **Query history**: every executed batch with time, server, database, duration, rows and error; searchable, reopenable. Local file, size-capped, with an off switch, since statements can hold secrets. | pgAdmin, DataGrip, psql |
| P1 | M | **Session restore and autosave**: reopen tabs on start. Unsaved text is saved on a crash, hang-up or terminate signal, but not on power loss or a killed machine. | SSMS 21+, DBeaver |
| P1 | S | **Recent files** in the File menu. | SSMS |
| P1 | M | **Go to definition** (F12) and **object info** (Alt+F1: columns, keys, indexes, size) for the name at the cursor. | SSMS, DataGrip |
| P1 | S | **Destructive-statement warning** for `UPDATE`/`DELETE` without `WHERE`, `TRUNCATE`, `DROP`. The command line's classifier already does most of the reading. | DataGrip, pgcli |
| P2 | S | **Parameter help** while typing a function or procedure call; hover or keyed quick info for a column's type. | SSMS |
| P2 | M | **Snippets**: built-in (`ssf`, `CREATE PROCEDURE` skeleton) and user-defined. | SSMS, DataGrip |
| P2 | S | **Saved queries** by name, runnable from a picker, with parameters. | pgcli named queries |
| P2 | M | **Query options** per window: `SET` options, isolation level, lock and execution timeouts, `NOCOUNT`. | SSMS |
| P2 | M | **SQLCMD mode**: `:setvar`, `:r`, `:connect`, `$(var)`. Deployment scripts depend on it. | SSMS |
| P2 | S | **Re-run every N seconds** (watch). | psql `\watch` |
| P2 | M | **Parse only** and error underlining: run `PARSEONLY`/`NOEXEC` on demand, mark the line. | SSMS |
| P3 | M | **Code folding** of `BEGIN…END`, regions and statements. | SSMS, DataGrip |
| P3 | L | **Rename symbol**: aliases and variables within a batch. | DataGrip |
## Results grid and data

| P | Size | Suggestion | Seen in |
|---|---|---|---|
| P1 | M | **Filter rows** by column value, and **find in results**. Sorting exists; filtering does not. | DBeaver, DataGrip |
| P1 | L | **Edit data**: "Edit Top N Rows" for keyed tables, pending changes marked, **preview the DML**, apply in one transaction, refuse on lost update. | SSMS, pgAdmin, DataGrip |
| P2 | S | **Copy as** INSERT, `IN (...)` list, Markdown, JSON, CSV. Export to file covers some formats, not the clipboard. | pgAdmin, DBeaver |
| P2 | S | **Selection summary** in the status bar: count, sum, avg, min, max. | DBeaver, DataGrip |
| P2 | M | **Record view**: one row as name/value pairs, for wide tables. | psql `\x`, DBeaver |
| P2 | M | **Follow a foreign key** from a cell to the referenced row, and back to referencing rows. | DataGrip, DBeaver |
| P2 | S | **Pin a result tab** so the next run does not replace it; **compare two result sets**. | DataGrip |
| P3 | M | **Chart a result set**. tuikit already has the chart widgets. | DBeaver, pgAdmin |
| P3 | M | **Spatial preview** for geometry/geography, through the picture viewer. | SSMS, pgAdmin |
| P3 | M | **XLSX export**. | DBeaver |

## Object Explorer and schema work

| P | Size | Suggestion | Seen in |
|---|---|---|---|
| P1 | M | **Search for objects** by name, column name or module text, across databases, jumping to the node. `gossms object search` can be the starting point. | SSMS, DataGrip |
| P1 | M | **New Table / View / Procedure / Function / Trigger** open a template script. Cheapest answer to "how do I create a table". | SSMS |
| P1 | L | **Table designer**: columns, types, nullability, identity, defaults, keys, checks; always shows the script; warns when it must rebuild the table. | SSMS, pgAdmin |
| P2 | M | **Generate Scripts choices**: pick objects and types, schema and/or data, DROP options, one file per object. Today it scripts everything. | SSMS |
| P2 | M | **Script table data** as INSERT (part of the above, also on a table's menu). | SSMS |
| P2 | L | **Schema compare** of two databases with a synchronisation script. gosmo's scripter is most of the way there. | pgAdmin Schema Diff, DBeaver PRO |
| P2 | M | **Dependency tree** in both directions, expandable. | SSMS |
| P3 | L | **Data compare** of two tables with a sync script. | DBeaver PRO |
| P3 | L | **ER diagram** for a schema, using box-drawing or the picture viewer; export to Mermaid or DOT is a much cheaper first step. | pgAdmin, DBeaver |
| P3 | S | **Save folder filters** in config. Currently per-session by decision, as in SSMS. | — |

## Import, export and moving databases

| P | Size | Suggestion | Seen in |
|---|---|---|---|
| P1 | M | **Import from file** dialog (CSV, TSV, JSONL): column mapping, type guessing, new or existing table, preview. `gossms data import` already loads. | SSMS Import Flat File, DBeaver |
| P2 | M | **Copy data between servers** (table or query to table) with bulk copy. | SSMS Import/Export, DBeaver |
| P3 | L | **BACPAC export and import**. Microsoft's SqlPackage runs on all three systems; calling an installed copy is cheaper than writing the format. | SSMS |
| P3 | M | **Copy database** through backup and restore between two connections. | SSMS |

## Connections

| P | Size | Suggestion | Seen in |
|---|---|---|---|
| P1 | S | **Connection colour** on tabs and status bar, to mark production. Connect dialog Name/Color rows were left out by the author's decision; worth asking again for the safety value. | SSMS, DBeaver |
| P2 | S | **Read-only connection** switch: the UI refuses writes, as command-line profiles cap them. | DataGrip |
| P2 | M | **Server groups** and History filtering for people with many servers. Favorites and a filter box are currently out by decision. | SSMS Registered Servers |
| P3 | L | **Multi-server query**: run a script on a group, results with a server column. | SSMS CMS |
| P3 | M | **SSH tunnel** to reach a server behind a bastion. | DBeaver, DataGrip, pgAdmin |
| P3 | S | **Import saved connections** from SSMS or VS Code export files. Passwords excluded. | DBeaver |

## Monitoring, performance and reports

| P | Size | Suggestion | Seen in |
|---|---|---|---|
| P1 | M | **Standard reports** for server and database: disk usage, top tables, backup age, last CHECKDB, index usage. `db space` and `db table-sizes` already compute some. | SSMS Reports, pgAdmin dashboard |
| P2 | M | **Health check** page: missing, unused, duplicate indexes; stale statistics; fragmentation; percentage autogrowth; VLF count; risky settings. Each with a script, none applied automatically. | pgHero, DBeaver |
| P2 | M | **Top queries from the plan cache** in the UI, for servers without Query Store. `monitor top-queries` has it. | pg_activity, SSMS reports |
| P2 | M | **Deadlock viewer**: graph of victim, resources and statements from `system_health`. `monitor deadlocks` reads them; the UI shows only XML. | SSMS |
| P2 | S | **Client statistics** and a readable summary of `STATISTICS IO/TIME` (per-table reads, totals, compared across runs). | SSMS |
| P2 | M | **Plan advice**: rank costly operators; flag estimate/actual gaps, spills, implicit conversions, lookups. Build on the existing warnings. | explain.dalibo, DataGrip |
| P3 | M | **Alerts in Activity Monitor**: highlight or ring on blocking or CPU thresholds. | pg_activity, SSMS |
| P3 | L | **Workload digest** of an XE file: top statements by duration, reads, errors. | pgBadger |

## Administration not covered

| P | Size | Suggestion |
|---|---|---|
| P2 | M | **Index and statistics maintenance** dialog across many objects, with thresholds. The UI rebuilds and reorganizes indexes, but updates statistics only one at a time from Properties. |
| P2 | S | **Check Database** (CHECKDB) from the UI; only `gossms maint checkdb` runs it today. |
| P3 | M | **Maintenance plan alternative**: generate Agent jobs for backup, CHECKDB and index work. |
| P3 | M | **Change Data Capture** and **Change Tracking** management in one place. |
| P3 | M | **Log shipping** status and configuration. |
| P3 | M | **Dynamic data masking, data classification** viewing and editing. |
| P3 | L | **SSIS catalog** (SSISDB) browsing and execution reports; it is plain T-SQL. |
| P3 | M | **Restore gaps**: page restore; per-file destinations (left out by decision, listed for completeness). |

## Changes to existing behaviour

- **Command palette**: one key to find any menu item, object, tab or setting.
  Reduces reliance on memorised chords, several of which terminals swallow.
- **User-defined key bindings**, for the same reason.
- **Discoverability**: F1 is one long page. Add search, or context help that
  opens at the focused pane's section.
- **First-run certificate errors**: when a self-signed certificate fails under
  Mandatory encryption, offer "trust and retry" on the error itself.
- **Command-line parity both ways**: several reads exist only on one side
  (search, top queries, deadlocks, data profile, table sizes). Surface them in
  the UI.
- **MCP server mode** (`gossms mcp`): expose the command line's commands with
  the same profiles, ceilings and audit log to AI agents. This suits goSSMS
  better than a built-in chat assistant like SSMS's Copilot.

## Not suggested

Already settled in `docs/decisions.md`: replication configuration, audit record
viewing, principal browse picker, population schedules, Windows event log, and
the two items declined from pgms (backup history list, Locks tab). Azure portal
style provisioning is also outside a database client's job.

## Sources

- [SSMS 22 release notes](https://learn.microsoft.com/en-us/ssms/release-notes-22)
- [pgAdmin 4 9.20 announcement](https://www.postgresql.org/about/news/pgadmin-4-v920-released-3481/)
- [pg_activity](https://github.com/dalibo/pg_activity)
