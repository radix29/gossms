<p align="center">
  <img src="gossms_logo.png" alt="goSSMS" width="720"><br/>
  <strong>SQL Server management for Linux, macOS, and Windows</strong>
</p>

# goSSMS
[![Last commit](https://img.shields.io/github/last-commit/radix29/gossms?style=flat)](https://github.com/radix29/gossms/commits/main)
[![License](https://img.shields.io/badge/license-GNU/GPLv3-blue)](LICENSE)
[![Release](https://github.com/radix29/gossms/actions/workflows/release.yml/badge.svg)](https://github.com/radix29/gossms/actions/workflows/release.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/radix29/gossms.svg)](https://pkg.go.dev/github.com/radix29/gossms)
[![Minimum Go version](https://img.shields.io/github/go-mod/go-version/radix29/gossms?label=Go%20%E2%89%A5)](go.mod)
[![Latest release](https://img.shields.io/github/v/release/radix29/gossms?sort=semver)](https://github.com/radix29/gossms/releases)
[![Discord](https://img.shields.io/badge/Discord-join-5865F2?style=flat&logo=discord&logoColor=white)](https://discord.gg/7YVKzB3vZ)


goSSMS is a terminal-based SQL Server management application. It is distributed
as a single executable and does not require an installer, SQL client tools, or
separate database drivers.

![Demo](demo.gif)

## Installation

### 1. Install goSSMS

#### Homebrew — macOS and Linux

```bash
brew install radix29/tap/gossms
```

Apple silicon and Intel; `brew upgrade gossms` tracks new releases.

#### APT — Debian, Ubuntu and derivatives

```bash
sudo install -d -m 0755 /etc/apt/keyrings
curl -fsSL https://radix29.github.io/apt/gossms.asc \
  | sudo tee /etc/apt/keyrings/gossms.asc > /dev/null
echo "deb [signed-by=/etc/apt/keyrings/gossms.asc] https://radix29.github.io/apt stable main" \
  | sudo tee /etc/apt/sources.list.d/gossms.list > /dev/null
sudo apt-get update && sudo apt-get install gossms
```

`amd64` and `arm64`. Details at
[radix29.github.io/apt](https://radix29.github.io/apt).

#### Microsoft Store — Windows

[**Get goSSMS from the Microsoft Store**](https://apps.microsoft.com/detail/9N8KB271SVXK),
or from a terminal:

```powershell
winget install 9N8KB271SVXK --source msstore
```

The Store keeps it up to date and puts `gossms` on your `PATH`, so it starts
from any terminal. Windows 10 and 11, amd64 and arm64. The Store build is
signed, so SmartScreen does not warn. Settings live in the app's own data
folder (see [Configuration](#configuration)).

#### Direct download

Download the latest release for your platform:

**https://github.com/radix29/gossms/releases/latest**

Release binaries are available for:

- Windows (amd64 and arm64)
- Linux (amd64 and arm64)
- macOS (Apple silicon/arm64 and Intel/amd64)

Extract the downloaded archive before running the application.

The binaries themselves are not signed for Windows SmartScreen or macOS
Gatekeeper, so those will warn on first run. Integrity is covered instead by
`checksums.txt`, published with every release and signed by the release
workflow with [cosign](https://github.com/sigstore/cosign) in keyless mode:

```bash
sha256sum -c --ignore-missing checksums.txt
cosign verify-blob \
  --bundle checksums.txt.bundle \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/radix29/gossms/\.github/workflows/release\.yml@' \
  checksums.txt
```

Packages installed through Homebrew, APT or the Microsoft Store are covered
without any of this: Homebrew checks the formula's `sha256`, APT checks the
repository's GPG-signed `Release` file, and the Store signs and verifies its
packages.

### 2. Start goSSMS

Installed through Homebrew, APT or the Microsoft Store, `gossms` is already on
your `PATH`:

```bash
gossms
```

On Linux, both also add a **goSSMS** entry to the desktop's application menu,
which opens it in a terminal.

Otherwise, on Windows, open PowerShell in the extracted folder and run:

```powershell
.\gossms.exe
```

On Linux or macOS, open a terminal in the extracted folder and run:

```bash
chmod +x ./gossms
./gossms
```

`gossms --version` prints the version, commit, build date and licence and exits,
without starting the interface — quote it when reporting a bug.

`gossms script.sql` (one argument naming an existing `.sql` file) starts the
interface with that file open in a query panel; the first server you connect
to connects it too. The Microsoft Store build registers goSSMS for `.sql`
files, so it is offered under *Open with* and a double-click does the same.
On Linux the `.deb` package's desktop launcher declares `.sql` files too, so
goSSMS is offered under *Open with* (making it the default is your choice).

Any other argument runs the command-line mode instead of the interface (start
with `gossms help`; see [Command line](#command-line)); the interface needs a
terminal on both stdin and stdout.

You need a modern terminal with UTF-8 and 256-colour support, plus network access
to a SQL Server instance.

> **Windows: use Windows Terminal.** On Windows 10 and any other setup that still
> runs in the legacy Windows console host (`conhost.exe` — the plain
> PowerShell/cmd window), goSSMS can show visual artifacts: wrong colours,
> misaligned or garbled box-drawing and wide characters, flicker. Run it in
> [Windows Terminal](https://github.com/microsoft/terminal) instead. Install it
> from the [Microsoft Store](https://aka.ms/terminal), with
> `winget install Microsoft.WindowsTerminal`, or from the
> [GitHub releases](https://github.com/microsoft/terminal/releases). Recent
> Windows 11 builds already use it as the default terminal.

### 3. Connect to SQL Server

The Connect to Server dialog opens at startup. **History** (left) lists saved
connections, most recent first; select one and press Enter to connect. Below
about 96 columns History is hidden and the form fills the dialog.

The form has two tabs, **Connection Properties** and **Connection String**
(Ctrl+PgUp/PgDn). **New** clears the form for a new connection;
**Delete** removes the selected history entry and its saved password;
**Profile...** names it for the [command line](#command-line). Tab reaches the
buttons after the last field; Left/Right move along them.

A connection with a profile name shows it in front of its Object Explorer root
label, `finance-prod (server (login, …))`; the status bar keeps the plain
connection label.

Choose SQL Server, Windows Integrated, or a Microsoft Entra ID method. Fields the
method does not use are greyed out.

- **Server Name**: `host`, `host,1500`, `host:1500` or `host\instance`. Give no
  port for a named instance, so SQL Browser resolves it. IPv6: `fe80::1` or
  `[fe80::1]:1433`.
- **Remember Password**: off by default; the password is saved to `config.json`
  only when ticked.
- **Encryption**: Mandatory with **Trust Server Certificate** off by default,
  so the server must present a trusted certificate matching its hostname.
  Enable it only for trusted development environments: it disables server
  certificate validation. Existing saved connections keep their setting.
  **Strict** (TDS 8.0) needs SQL Server
  2022+ or Azure SQL Managed Instance.
  On Windows and macOS, setting `SSL_CERT_FILE` or `SSL_CERT_DIR` (Python and
  some corporate images do) makes validation, including Entra sign-in, use
  those files instead of the system certificate store, so a CA trusted only
  there fails with `certificate signed by unknown authority`. Unset the
  variable, or start goSSMS with `GODEBUG=x509sslcertoverrideplatform=0`.
- **Custom Properties**: extra driver settings as `key=value` pairs separated by
  `;` or `&`, e.g. `ApplicationIntent=ReadOnly`. SSMS's spellings work too
  (`Application Intent=ReadOnly`, `Multi Subnet Failover=True`); giving both
  spellings of one setting is refused.

| Entra method | Fields |
|---|---|
| **MFA** | Browser sign-in; **User** is an optional hint. |
| **Device Code** | Code entered on any device; for SSH or no browser. |
| **Password** | **User** and **Password**. No MFA; deprecated. |
| **Service Principal** | **Client ID** and secret in **Password**. |
| **Managed Identity** | **Client ID** for user-assigned; blank for system-assigned. |
| **Default** | Environment, managed identity, then Azure CLI. |
| **Azure CLI** | The account `az login` signed in. |

Sessions appear on the server as `goSSMS`, `goSSMS - Query` and
`goSSMS - Activity Monitor`.

Connections to a Fabric Data Warehouse (the engine reports EngineEdition 11
and the host is not an Azure Synapse serverless endpoint) use a Fabric tree
layout: only **Databases** and **Security** at the
server root. Server **Security** contains only **Logins** and **Server Roles**.
**Tables** lists user tables without System Tables, FileTables, External Tables,
or Graph Tables folders; individual tables omit Constraints, Triggers, and Indexes.
Individual views show only Columns.
**External Data Sources** appears directly under each database instead of
**External Resources**, without External File Formats or External Libraries.
**Programmability** contains only Stored Procedures, Functions, and External
Functions. **External Functions** lists `sys.objects` entries of type `XF`.
Databases omit Query Store, Service Broker, and Storage; database **Security**
contains only Users, Roles, and Schemas. Context menus drop what Fabric does
not support: Back Up, Restore, Backup History, Rename, Delete and Shrink on a
database; Back Up and Restore on **Databases**; New User on **Users**; Rebuild
All Indexes and Full-Text index on a table. This layout is per connection; other
connected servers keep their usual folders. The Fabric server menu omits
View SQL Server Log.

**Activity Monitor** remains available from Tools, the toolbar and the server
menu on every engine. Fabric DW shows shared server information above two
tabs: **Pool Activity** and **Warehouse Activity**. The warehouse name appears
inside Warehouse Activity, above the CPU chart.
Pool Activity shows **Pool capacity: F64** (or the actual reported value) in
the same section bar above its chart. This is the latest reported workspace
capacity from Query Insights, independent of History, not a live SKU lookup;
missing or unavailable metadata shows **N/A** without hiding historical data.
Both tabs can open without a warehouse;
they explain the missing selection and read nothing until a warehouse is selected
in Object Explorer or specified in the connection. The monitor never silently
chooses a warehouse or falls back to master. Pool Activity shows one workspace
pool usage chart. Above the chart at left, **Pool:** labels a separate dropdown
(**V**) containing only **SELECT** (default), **NONSELECT** and other discovered pools.
Switching pools changes only the
displayed chart, without reloading history. Warehouse Activity
filters request history to the selected warehouse and shows estimated CPU
allocation (CPU-seconds per second), **Data Read (MB)** and memory cache hit by
scanned MB, not live CPU or RAM use. Data Read shows the estimated amount read
during each time interval, split into stacked remote/disk/memory reads, not a
speed or an average. CPU contributions are also stacked.
Each completed query's CPU and scan MB are spread uniformly across
its execution interval. Each bucket receives only its overlapping share.
CPU is divided by the full bucket duration for CPU-s/s; IO shows the attributed MB
without dividing by bucket duration.
Queries crossing either history boundary contribute only their overlap.
Queries still running or not yet reported cannot contribute, and missing,
zero-length or reversed execution intervals cannot be distributed.
`2` means two estimated allocated CPU-seconds per second, not 2% CPU.
Memory Cache Hit uses the same overlap-weighted scan contributions:
`100 * memory MB / (remote + disk + memory MB)` for requests with all three
nonnegative measurements; 100% means all reported scan MB came from memory,
not that RAM is full or every query hit the cache. Missing contributions and
empty denominators remain unknown and add no plotted area; a partial stack is
not a complete total. Both readouts display missing numeric values as `0`, so
displayed zero alone does not establish a measurement or idle activity.
Click a chart for compact pinned values; **D** opens its full diagnostic rows
in a scrollable dialog with copyable values.
An animated ASCII **Loading...** indicator appears above the charts while
connecting or reading; completed empty windows and source errors are distinct.
The green server header shows the saved profile name, or the host before its
first dot, with the green database name directly below.

Pool Usage is `100 * sum(vnodes_used) / sum(max_vnodes_available)` over valid,
deduplicated observations in each bucket, not CPU or CU consumption. This is a
capacity-weighted ratio of reported event maxima, not a time average or peak.
A larger pool limit lowers the percentage for the same vnode use. Pin details
show mean observed used vnodes and limit, valid observation counts and raw sums;
the mean limit is not a claim about the current capacity SKU. Cache-warm vnodes
can be included, and gaps do not imply an idle pool.

Fabric defaults to **24 hours of history**, fixed **5-minute buckets**
and a **15-minute refresh**. Below the tabs, the toolbar uses the same refresh-rate
buttons and Pause/Continue control as the native monitor, with **5, 15 or 30 minutes**,
**Refresh** beside Pause/Continue, and a **History** dropdown on the right
offering **1 h, 2 h, 6 h, 12 h, 24 h**. History stays directly visible
when pausing or continuing; on narrow panels other controls move into More first.
There is no bucket selector. History and refresh apply to both tabs;
the pool selector belongs only to Pool Activity.
The ingestion-lag note appears immediately below the History dropdown.
Both native and Fabric monitors show Refresh time in the computer's local time
with its UTC offset; the refresh rate appears only in the toolbar.
An inactive warehouse stays empty until you explicitly widen History.
The complete history fits the chart without horizontal scrolling or changing
SQL resolution. When several buckets share a screen column, that chart selects
the whole five-minute observation with the largest sum of its plotted series.
CPU/IO series therefore remain from the same observation, preserving real
peaks without inventing combined per-pool maxima. A fitted column shows a
representative peak, not an average of its time span. Short series expand
without inventing observations. Clicking shows the selected source bucket's local
day, three-letter month and time (`03 Dec 17:25`). Press **D** to open full
Details, as the `Press D for details` hint indicates.
The click popup and Details both show the same source bucket's UTC time
immediately below the local time, formatted as `MM-YY HH:mm:ss (UTC)`.
The clicked axis callout shows the same source bucket's local time as the
popup, including when a display column represents several buckets.
Both readouts round values below one to one decimal and larger values to whole
numbers, without scientific notation; unavailable numeric values display as 0
without changing the original observations. X-axis labels retain relative ages
and a local `HH:mm` endpoint. The range header and source bucket identities keep
UTC offsets to distinguish daylight-saving transitions.
Buckets and query bounds remain in UTC. Every window ends 15 minutes behind
server time, rounded down to the minute for ingestion. Buckets count backward
from that cutoff rather than fixed clock-hour or quarter-hour boundaries.
**R** refreshes once even while paused, and **P** pauses/resumes.
Later arrivals are still possible. Gaps are unavailable, not idle zeros.
Source failures are independent and an entirely failed refresh retains an
explicitly stale snapshot. Each read uses its actual Query Insights rights,
without a `VIEW SERVER STATE` prerequisite on Fabric.

Azure SQL Database is identified by the server's reported engine edition, not
its connection address. Object Explorer omits unsupported instance folders,
Service Broker, CLR assemblies/types, FileTables, External Libraries and SQL
Server Audit specifications, plus native Back Up/Restore/Backup History and
New Server Role menu actions. Database triggers, table/view triggers, CHECK
constraints, indexes, Query Store, supported security objects and Storage remain;
Extended Events lives under each database. Object Explorer Details uses the
same folder rules. Managed Instance keeps its separate instance-level features.

Fabric statistics lists use `sys.stats` and `STATS_DATE`, without the unsupported
`sys.dm_db_stats_properties` DMV. Selecting a statistic shows its
`DBCC SHOW_STATISTICS ... WITH STAT_HEADER` results in Object Explorer Details,
without opening a query tab.
If Fabric rejects the `ACE-Cardinality` header with error 16542, Details shows
the statistic's identity and an explanatory note instead of an error.
Unavailable DMV counters in General properties appear as `n/a`; DBCC-backed
Details, Histogram, and Density Vector pages remain available.

Fabric Database Properties omits Files, Filegroups, Query Store, Extended
Properties, Scoped Configurations, and Resource Governance. Unavailable
optional size and backup values in Database General, and row counts, space,
and partitions in Table General/Storage, show `n/a` while the remaining
properties load. Connection failures and cancellations still report an error.

Actual Execution Plan and Live Query Statistics are disabled for Fabric DW
query windows because `SET STATISTICS XML` is unsupported. If those global
options were enabled on another connection, Fabric queries run normally without
plan capture and report the limitation in Messages. Other connections retain
their plan settings and behavior. Without an active query connection, these
controls follow the selected Object Explorer connection. Estimated Execution
Plan remains available for query windows.

Always On peer discovery uses each replica's registered connection: one you
have connected to through **File > Connect** or the prompt below. A unique
short-name alias still uses the original saved address; ambiguous aliases are
refused. Where a dialog or action needs a replica with no saved connection
(Add Replica, New Availability Group, New Endpoint, the availability group and
listener Properties pages, Add Database, Add Listener, failover and the other
group actions, a group's Dashboard, or **Enter** on Object Explorer's "(partial — Enter to connect
to …)" note), goSSMS opens the Connect dialog for it, pre-filled from the connection
you started from; nothing is sent to that instance until you press Connect. A
failed peer connection never retries with another server's credentials.

## Object Explorer

The current database of the active query tab is drawn in bold (bright yellow in
the dark theme, the title color in the others), in every icon style.
Selected nodes use white text on blue; the selected current database uses
yellow text on blue.
**Use Database**, the first item in a database's right-click
menu, changes that tab's existing session without editing its SQL or clearing
its results. It is disabled while busy, for another connection identity, and
on Azure SQL Database, SQL database in Fabric and Synapse dedicated SQL pools,
which require a new connection rather than `USE`. It never reconnects implicitly.

The `[x]` in the top-right corner, after Group by Schema, hides Object Explorer without
disconnecting or clearing its tree. **View > Object Explorer** shows and
focuses it when hidden, or only focuses it when already visible. Reopening
restores its previous width; hidden, it leaves the full width to the panels.

**Group by Schema** (View menu, **Alt+G**, or the button before `[x]` in
the Object Explorer title: `[⋮]` flat, `[Σ]` grouped) lists Tables, Views,
Synonyms, Stored Procedures, Functions and Sequences under one node per schema,
as SSMS does, and so do the System, File, External and Graph Tables folders,
the System Views, Procedures and Functions folders, and the User-Defined Data
Types, Table Types, Types and XML Schema Collections folders. It applies
to every connected server, keeps expanded nodes open, and is off at each
start. Names keep their `schema.` prefix; dragging a schema node into a query
inserts `[schema]`.

Object Explorer Details shows column names, data types, nullability and collation
in separate columns. SQL Server statistics folders show names, row counts,
sampling rates and last-update times; unavailable metadata appears as `N/A`.
On Fabric Warehouse, statistics folders show Name, Auto Created, User Created
and Last Updated from the existing catalog query, without per-statistic header
reads. Select a statistic to load its header and available row counts.
Views, stored procedures, functions and external functions share Name, Created
and Modified columns.
Keys show Name, Type, Enabled, Columns and, for foreign keys, Referenced Table.
Constraints show Name, Enabled, Column, Definition and Not for Replication.
Indexes show Name, Type, Unique, Enabled, Key Columns, Included Columns and Filter;
a filter hidden by metadata permissions appears as `N/A`.
Table and view triggers show Name, Enabled and Events.
Security folders show role owners, visible direct-member counts and dates;
application roles show their default schema and dates. Users show type,
authentication, mapped login, default schema and dates; schemas show owner and
system status. Unavailable user-to-login mappings stay blank.

**Double-click** a row in the Object Explorer Details pane to navigate into that
object. Right-click a folder to create a Schema, Database Role, Application
Role, Server Role, Sequence or Synonym; each dialog checks your permissions first. In a
result grid, double-click a cell for Show Value and click a row number to
select the row; right-click the blank cell above the row numbers (or any cell,
or use File > Export Results) to export the result set on screen, in the order
shown, to a CSV, tab-separated, JSON or XML file. CSV and tab-separated
exports (and Results To File) put a `'` before a text cell starting with `=`,
`+`, `-` or `@`, so a spreadsheet does not run a database value as a formula;
Tools > Options turns that off for a byte-exact file. Show Value on a `varbinary`/`image` cell that holds a picture
(PNG, JPEG, GIF, BMP, TIFF or WebP) opens it in its own tab as terminal art,
as does File > Open of a picture file (recognized by its content, not its
extension), with fit, zoom, pan, brightness and contrast, and Save; pictures render in Unicode block sextants, with
an ASCII mode for fonts that lack them. Right-click any text field — a dialog's
input box, the query editor, the Log Viewer's filter — for Cut, Copy, Paste and
Select All; on read-only text (Messages, Results to Text, a plan's XML, a
read-only property) the menu offers Copy and Select All. Press **F1** for the full keyboard
reference.

## Supported SQL Server versions

goSSMS supports **SQL Server 2016 SP1 (13.0.4001) and later** on Windows and
Linux, and **Azure SQL Managed Instance**. Features that are unavailable on the
connected SQL Server version or engine edition are hidden or disabled. An
older instance still connects, with a warning that some folders and dialogs
will fail.

## Required rights

goSSMS adds no privileges: each action needs the same permission it would in
other clients. Connecting needs `CONNECT SQL`; listing databases may need
`VIEW ANY DATABASE`. Native Activity Monitor and Live Query
Statistics needs `VIEW SERVER STATE` (on SQL Server 2022+, `VIEW SERVER
PERFORMANCE STATE` or `VIEW SERVER SECURITY STATE`); without it a query still
runs and returns its actual plan, but shows no live view.
Fabric's historical Activity Monitor instead uses each Query Insights source's
read rights in the selected warehouse; it has no server-state permission probe.

Where a permission is missing, the action is disabled, the page opens read-only,
or values show as `N/A`.

## Command line

`gossms <group> <command> [arguments] [options]` runs one command and exits,
without the interface: for scripts and AI agents. Results go to stdout as text
or, with `-o json`, a JSON envelope; errors too, with a one-line summary on
stderr and an exit code that names the failure (`docs/cli.md` has the whole
contract). `gossms help` lists the commands; `gossms help <group> <command>`
shows one with examples.

The command line connects through **profiles**: saved connections you name in
the interface. In the Connect dialog select a connection under History,
choose **Profile...**, and give it a name (`dev`, `prod-ro`) and the
**Allowed Operations** — the highest class of statement the command line may
run through it (Read, Write, DDL or Admin, the default). A named connection
shows its name in History, is never dropped from the 30-entry list, and keeps
its name when you reconnect.

```bash
gossms profile list                  # named profiles; --all adds recent connections
gossms profile show dev              # its settings, ceiling, whether its password opens
gossms profile test dev              # connect: version, edition, login, latency
gossms profile test dev -d master -o json
```

The command line only reads the configuration: it never writes `config.json`
or creates the key file, so it is safe to run beside the interface. A
profile's saved password (Remember Password) is used as the interface uses
it. Passwords are never taken on the command line itself — for a profile
without one, pass `--password-env <VAR>` (the name of a variable holding it)
or `--password-stdin`. Overriding the server, port, login, authentication or
Entra tenant/client, or weakening encryption, does not send the saved
password. Entra MFA and Device Code prompt, so the command line refuses them;
use Entra Default, Azure CLI, Service Principal or Managed Identity.

`query` runs T-SQL. Every script is classified first — `read`, `write`,
`ddl` or `admin` — and refused before anything connects when it is above
`--allow` (default `read`) or the profile's Allowed Operations:

```bash
gossms query run -p dev -Q "SELECT TOP 5 name FROM sys.tables"
cat fix.sql | gossms query run -p dev --file - --allow write --transaction rollback  # measure, keep nothing
gossms query run -p dev --file fix.sql --allow write --max-rows-affected 10          # commit only if ≤ 10 rows
gossms query run -p dev --file by-id.sql --param id=42:int                           # through sp_executesql
gossms query run -p dev --file big.sql --out-file rows.csv                           # every row, no limits
gossms query classify --file fix.sql                                                 # the class, no server
gossms query parse -p dev --file fix.sql                                             # syntax only
```

`db` and `object` read the catalog — what a database holds, how an object is
built, what depends on it — without writing T-SQL:

```bash
gossms db list -p dev                              # databases: state, recovery, sizes
gossms object list -p dev -d Sales --type table    # one database's tables
gossms object search -p dev Customer --in column   # columns named like it
gossms object describe -p dev Sales.Customer       # columns, keys, indexes, triggers
gossms object definition -p dev dbo.uspGetOrders   # a module's T-SQL
gossms object dependencies -p dev Sales.Customer --depth 2
```

Sizes come as `sp_spaceused` and the log DMVs report them, with warnings for
what is worth a look (a file under 10 % free, a log that cannot be reused, a
volume running out):

```bash
gossms db files -p dev --all --max-free-pct 10     # files nearly full, every database
gossms db space -p dev Sales --unit gb             # sp_spaceused's summary + log usage
gossms db log-usage -p dev --all                   # log used %, reuse wait, VLFs
gossms db table-sizes -p dev Sales --top 10        # largest tables
gossms server volumes -p dev                       # free space per disk
```

`server` reads the instance — facts, memory, the error log, trace flags and
the `sp_configure` settings beside their engine defaults — and changes
settings, trace flags and database options through the same `--allow`: each
change needs `--allow admin`, `--dry-run` prints the exact T-SQL without
running it, and a real run reports before and after as the server reads them
back:

```bash
gossms server info -p dev                                          # version, uptime, CPUs, memory
gossms server config list -p dev --non-default                     # what differs from the defaults
gossms server config set -p dev maxdop 4 cost-threshold 50 --allow admin --dry-run
gossms server config set -p dev max-memory 12GB --allow admin      # blocked above physical memory
gossms server log -p dev --search Login --search failed --since 2026-10-27
gossms db set -p dev Sales --option RECOVERY=FULL --allow admin
```

`plan` returns a query's execution plan as a digest — costliest operators,
missing indexes, warnings, estimated against actual rows — or as the
`.sqlplan` the plan viewer opens; `script` answers Object Explorer's Script
As text; `data` reads, profiles, exports and loads table rows:

```bash
gossms plan estimated -p dev --file slow.sql                       # compiles, runs nothing
gossms plan actual -p dev --file slow.sql --transaction rollback   # runs it, keeps nothing
gossms script object -p dev Sales.Customer --as create             # the TUI's Script As text
gossms script db -p dev Sales --objects --include-permissions       # the TUI's Generate Scripts...
gossms data top -p dev Sales.Customer --rows 20 --columns CustomerID,AccountNumber
gossms data profile -p dev Sales.Customer                          # nulls, distinct, min/max per column
gossms data export -p dev Sales.Customer --out-file customers.jsonl
gossms data import -p dev Staging.Customer --in-file customers.jsonl --allow write  # bulk copy, all or nothing
```

`monitor` shows what the server is doing — sessions, blocking chains, waits,
the costliest cached statements and their plans, Query Store's history and
`system_health`'s deadlocks — and ends a session; `xevent capture` records
events for a fixed time in a short-lived event session it always drops:

```bash
gossms monitor blocking -p dev                                     # head blockers and their chains
gossms monitor waits --interval 10 -p dev                          # what it waits on now
gossms monitor top-queries --by cpu --top 10 -p dev                # then plan cached <plan_handle>
gossms monitor querystore -p dev -d Sales --regressed              # slower in the last 24 hours
gossms monitor deadlocks --deadlock-file ./deadlocks -p dev        # .xdl graphs SSMS opens
gossms monitor kill 87 --confirm 87 --allow admin -p dev           # the spid, twice
gossms xevent capture --template batches --duration 60 --allow admin -p dev
```

They need `VIEW SERVER STATE` (Query Store: `VIEW DATABASE STATE`) and say
so with exit 9 rather than answering an empty list.

`security`, `job`, `maint` and `db create/drop` are the administration:
logins, users, roles and permissions; SQL Server Agent jobs; backup,
restore, consistency checks, index and statistics maintenance. Each change
is `admin` (index rebuilds and statistics: `ddl`) with a `--dry-run`, and
whatever overwrites or destroys — dropping a database, restoring over one,
`backup --init` — also needs `--confirm` with its name:

```bash
gossms security permissions report_reader -p dev -d Sales          # explicit grants; --effective
gossms security grant SELECT --on SCHEMA::Sales --to report_reader -p dev -d Sales --allow admin --dry-run
gossms job history nightly_etl --failed -p dev                     # failed runs and their messages
gossms job start nightly_etl --wait 600 --allow admin -p dev       # start, wait for the outcome
gossms maint backup Sales --copy-only --checksum --allow admin -p dev
gossms maint restore Sales_copy --from /var/opt/mssql/backup/Sales.bak --move-to-default --allow admin -p dev
gossms maint index-fragmentation -p dev -d Sales                   # with a rebuild/reorganize suggestion
gossms maint checkdb Sales --allow admin -p dev                    # corruption: a warning, never a repair
```

Every call above `read`, and every refusal, appends one line to the audit
log, `audit.jsonl` beside `config.json` — T-SQL hashed, never a password. It
is always on, and a change it cannot record is refused.

For an AI agent, `gossms agent guide --brief -p dev` is the manual to put in
its system prompt — rules, output contract, the command index, and what the
profile's login can see; `gossms agent schema` is the same catalog as JSON
to build tool definitions from.

Output is `text` (default), `json`, `jsonl`, `csv`, `tsv` or `markdown`
(`-o`); stdout is capped (`--max-rows`, `--max-col-width`,
`--max-output-bytes`) and says when it was cut. The classifier is a
guardrail, not the security boundary: give an agent's profile a login with
only the rights it needs.

## Configuration

Settings and the 30 most recent connections (named profiles are kept on top
of those) are saved automatically in:

- Linux/macOS: `~/.config/gossms/config.json`
- Windows: `%APPDATA%\gossms\config.json`
- Windows, Microsoft Store install: Windows keeps the app's writes in
  `%LOCALAPPDATA%\Packages\radix29.goSSMS_<id>\LocalCache\Roaming\gossms\`.
  It starts from an existing `%APPDATA%\gossms\config.json` (a zip install's),
  but its changes stay in its own copy, and uninstalling the app deletes that
  copy.

Tools > Options sets icon style, color theme (Dark, the default, Light, mc
— blue panels, grey dialogs and cyan menus after mc's default skin in a modern
terminal's colours — or mc - retro, the same skin in the original VGA colours),
the default SQL style for Edit > Format Document (Standard upper-cases
keywords; Lowercase lower-cases them, puts FROM, WHERE, GROUP BY, HAVING
and ORDER BY alone on their lines with the joins indented under FROM, and
writes `expr AS name` as `name = expr` — the Edit menu's cascade formats once in either), grid and text
column widths, indent size, Max fetch rows (rows kept per result
set in grid, text and file mode, 0 = unlimited; reaching it cancels the rest
of the script, later GO batches included, and the results status line says so),
IntelliSense, and whether CSV/TSV exports neutralize spreadsheet formulas (on). Unsaved query tabs are recovered to the `recovered` folder beside
`config.json` after a crash.

Built-in completion distinguishes Fabric Warehouse/SQL analytics endpoint AI
functions from SQL Server/Azure SQL/Fabric SQL database embeddings and chunking.
Argument suggestions include `OPENROWSET(BULK)` options by engine, file format
and parser version, AI `ON ERROR`, and JSON null-handling and return clauses.
Selecting `OPENROWSET` starts `OPENROWSET(BULK '')` with the caret inside the quotes.
`SINGLE_BLOB`, `SINGLE_CLOB` and `SINGLE_NCLOB` are not offered on Fabric
Warehouse/SQL analytics endpoints. Known database compatibility levels also
filter chunking; service policies, permissions and external-model setup remain
the server's authority.

Security-statement completion covers `GRANT`, `DENY` and `REVOKE`: permission
lists, `ON <class>::` securables, object columns, users/roles/logins, `TO`/`FROM`,
and grant/revoke options. SQL Server/Azure SQL permission names come from
`sys.fn_builtin_permissions`; Fabric Warehouse uses its documented vocabulary
and omits server-level permissions. Security metadata loads lazily and refreshes
with Ctrl+R. Suggestions reflect visible metadata, not authorization; SQL Server
still validates permissions, and an unlisted principal can be entered manually.

Saved passwords are encrypted with AES-256-GCM using `gossms.key` in the same
folder; delete both files to reset. Editing a connection's server, port, user,
authentication or encryption settings by hand invalidates its saved password.

## Links

- [Releases and downloads](https://github.com/radix29/gossms/releases)
- [Release notes](https://github.com/radix29/gossms/blob/main/RELEASE.md)
- [Report an issue](https://github.com/radix29/gossms/issues)
- [Discord server](https://discord.gg/7YVKzB3vZ) — questions, feedback and release announcements

## Contributors

- [Jovan Popovic](https://www.linkedin.com/in/jovan-popovic/) — Microsoft
  Fabric Data Warehouse support

## License

goSSMS is © 2026 Radu Colceriu and licensed under
[GPL-3.0-or-later](LICENSE). The bundled
[sp_WhoIsActive](https://github.com/amachanic/sp_whoisactive) is © 2007–2026
Adam Machanic and retains its own GPL-3.0 copyright.
