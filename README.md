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

```bash
brew install radix29/tap/gossms          # macOS, Linux
winget install 9N8KB271SVXK --source msstore   # Windows (Microsoft Store)
```

**APT (Debian/Ubuntu, amd64/arm64):** see
[radix29.github.io/apt](https://radix29.github.io/apt) for the repository setup.

**Direct download:** Windows, Linux and macOS archives (amd64 and arm64) at
**https://github.com/radix29/gossms/releases/latest**. Extract and run
`./gossms` (`gossms.exe` on Windows). Binaries are not signed for SmartScreen or
Gatekeeper, so expect a warning on first run; `checksums.txt` is signed with
[cosign](https://github.com/sigstore/cosign) (verification steps in the wiki).

## Getting started

```bash
gossms                # start the interface; the Connect dialog opens first
gossms script.sql     # start with a .sql file open
gossms --version      # version, commit, build date (quote it in bug reports)
```

Any other argument runs the [command line](#command-line) instead. You need a
UTF-8, 256-colour terminal and network access to a SQL Server. **On Windows use
[Windows Terminal](https://aka.ms/terminal)**; the legacy console host
(`conhost.exe`) shows visual artifacts.

Pick a connection from History or fill in the form (SQL Server, Windows
Integrated or Microsoft Entra ID authentication), then press **F1** for the
keyboard reference. Connection options, Entra methods, encryption and Fabric
specifics are in the wiki.

Fabric Warehouse's Activity Monitor includes a procedure-free **Block** tab:
request-level blocking chains, idle head blockers and SQL text where visible
to the workspace role. Refresh sends local SQL directly to the selected
warehouse; it installs no procedure in master or tempdb. Native SQL Server
keeps its existing procedure-backed Block tab. Fabric's native TempDB metrics
remain unavailable. A Fabric session waiting on multiple blockers appears under
each; its descendants expand only once. Repeated waits on the same blocker use
the longest-waiting request.

Both Block tabs use compact, connected tree branches. Show Value and Copy use
the session ID without the decoration; SQL text omits the native procedure's XML
wrapper. Right-click that cell for **Kill Process...**: a fresh session
lookup and confirmation precede the actual KILL, then the popup closes and the
grid refreshes from the server. Rollback may keep a session visible for longer.
Hover a lock wait type for its plain-English name, purpose, compatibility and
blocking session, with resource-specific explanations where available. Hover
previews stop at 400 characters or six wrapped lines. Wait resource values remain
raw, with no tooltip or object metadata lookup; use Copy or Show Value for full text.

The right workspace has one continuous frame in every colour theme, shared by
its tabs and active panel. Its border follows keyboard focus, including when
all panels are closed.

The bottom footer has a status-message line and, like Midnight Commander's
function-key bar, ten numbered buttons of equal width whose labels change with
the focused pane: Object Explorer, query editor/results, Details, or a report.
**1Help** always opens the existing help dialog and **10Quit** always quits; the
pane's actions fill the buttons between, and unused ones stay blank. Labels are
CamelCase without spaces (**NewQuery**, **EstPlan**, **ObjectExplorerDetails**).
A label too wide for its button steps down through shorter forms, ending at four
characters (**ObjectExplorerDetails**, **OEDetails**, **Details**, **Dtls**);
**Close** stays whole.
**Alt+1..9** and **Alt+0** (the tenth) press the buttons.
Only when even the four-character forms do not fit do the actions pack to the
left in order, shortened the same way, and the last visible **More** hold the
remaining ones (listed by full label), which keep their
button numbers (for example, **6 Save**, **10 Quit**); **Alt+digit** activates a
matching item. Only numbers present in the open menu work there; absent numbers
do nothing.
**3NewQuery** opens a blank query from reports, Explorer and Details; query panels
use **3New**, after Execute/Stop. Every report has **2Close**, **3NewQuery**,
**4ObjectExplorerDetails** and **5Refresh**; unsupported actions stay disabled.
**ObjectExplorerDetails**
appears only when Explorer is visible and Details is not the displayed panel.
When Explorer is hidden, **ObjectExplorer** reveals it before the final **Quit** action.
**Quit** uses the normal unsaved-change and transaction checks. If it does not fit,
it remains the last action inside More, still numbered 10. Overflow depends only on available width,
not a fixed item count.
Explorer keeps its common actions first, then conditional Properties and ObjectExplorerDetails,
with Quit last. Query Reconnect precedes this optional navigation tail.
Explorer keeps Refresh at 5 and Monitor at 6 when connected. Query Reconnect and
Details Refresh follow their other actions, before optional Properties,
navigation and final Quit. Reports keep the fixed order above.
Click the message line for history. MC Retro uses a black footer with cyan action fields.
Dark and Light use neutral footer bases with contrasting action fields; MC uses
a dark base and cyan fields, keeping each number visually separate from its label.

## Object Explorer

Tree branches have one fixed blank column inside the left border in every theme;
profile roots stay at the first inner column.

**Tools > Options > Tree style** picks how the tree is drawn, separately for
each color theme: **[+]** (expander boxes, the default for Dark and Light) or
**lines** (classic mc tree branches, the default for mc and mc - retro),
aligned with Estimated Plan's Tree tab. Below the profile level, child connectors
start beneath the parent's first content character, without extra expansion markers.
Every profile root starts with `/ Profile (server)` in all icon styles. Its child
stem starts one column to the right of `/`, preserving the fixed branch gutter.
Symbols uses `/Name` for fixed folders and the original glyphs for objects.
Portable keeps `/Name` for expandable rows without icons; None shows names only,
and Emoji keeps its existing child icons.
Selection, expansion and activation policies are unchanged. In lines style,
click an expandable child's own connector to toggle it; roots have no
single-click expander and still toggle by double-click or keyboard.
Stopped event sessions keep a `(Stopped)` suffix in lines style with Portable icons.

In Object Explorer Details, Enter opens the selected child or folder, using the
same navigation as double-click. Property rows do not navigate on Enter.
The footer's **2Enter** does the same. **Up** is omitted at the server root;
Details does not offer Connect or Disconnect.
Children with a default tree action also use it: Query Store reports open their
full chart/report panel, log files open Log Viewer, and Extended Events targets
open View Target Data when supported. XEvent Profiler templates use the same
permission-gated Launch Session action as the tree. Event rows are not tree children.
MC Retro prefixes fixed UI folders with `/` (`/Tables`, `/Views`, `/Security`);
database objects and schema groups keep their names. Other themes omit the prefix.
In MC Retro, fixed folders remain white; ordinary objects and Property/Value text
use light gray, matching ordinary Object Explorer text. Query results are unchanged.
MC Retro also emphasizes the names and values of key `Name` and size properties
in orange. Other themes retain ordinary text; this is independent of selection.
Tables, Views and Stored Procedures include their supported fixed subfolders
in Details, also when grouped by schema. Query Store report names use the same
emphasis color without a folder prefix; its seven reports remain listed even
when optional state metadata cannot be read.

MC Retro's Object Explorer Details has a fixed `/..` parent row below the
headings. Double-click its first cell, or press Up from the first data row and
then Enter, to select the parent in Object Explorer and update Details. Down
returns to the first data row; at the server root, navigation is inert.
The parent row is never copied or counted as data. Other built-in themes keep
the header separator without parent-row keyboard navigation.
When the parent row is enabled, an empty Details table selects `/..` automatically
so Enter returns immediately; a newly opened nonempty table selects its first row.

Fabric Warehouse and SQL analytics endpoint databases show **Query Insights**
in place of **Query Store** in Object Explorer. The folder lists the visible
views in the `queryinsights` schema. Choose **Select Top 100 Rows**, press Enter
or double-click a view to open and execute its preview in a normal query tab.
Duration-based previews omit zero-duration noise but retain failed/canceled
requests and failed/killed sessions. Views without a suitable duration metric
remain unfiltered; the generated SQL is editable.

## Supported SQL Server versions

goSSMS supports **SQL Server 2016 SP1 (13.0.4001) and later** on Windows and
Linux, and **Azure SQL Managed Instance**. Features unavailable on the connected
version or engine edition are hidden or disabled. An older instance still
connects, with a warning that some folders and dialogs will fail.

## Required rights

goSSMS adds no privileges: each action needs the permission it would in other
clients. Where one is missing, the action is disabled, the page opens read-only,
or values show as `N/A`.

## Command line

`gossms <group> <command> [arguments] [options]` runs one command and exits,
for scripts and AI agents; `-o json` gives a JSON envelope. It connects through
named **profiles** (Connect dialog > **Profile...**), each with a ceiling on the
statements it may run (Read, Write, DDL, Admin). Start with `gossms help` or
`gossms help <group> <command>`; the full contract is in `docs/cli.md` and the
wiki.

## Configuration

Settings and the 30 most recent connections are saved automatically:

- Linux/macOS: `~/.config/gossms/config.json`
- Windows: `%APPDATA%\gossms\config.json` (the Store build keeps its own copy
  under `%LOCALAPPDATA%\Packages\radix29.goSSMS_<id>\`)

Tools > Options sets theme, SQL format style, column widths, max fetch rows,
IntelliSense and more. Saved passwords are encrypted with AES-256-GCM using
`gossms.key` beside the config.

## Documentation

Features, Object Explorer, connection options, completion, verification and
screenshots: **[the wiki](https://github.com/radix29/gossms/wiki)**.

## Links

- [Releases and downloads](https://github.com/radix29/gossms/releases)
- [Release notes](https://github.com/radix29/gossms/blob/main/RELEASE.md)
- [Report an issue](https://github.com/radix29/gossms/issues)
- [Discord server](https://discord.gg/7YVKzB3vZ)

## Contributors

- [Jovan Popovic](https://www.linkedin.com/in/jovan-popovic/) — Microsoft
  Fabric Data Warehouse support

## License

goSSMS is © 2026 Radu Colceriu and licensed under
[GPL-3.0-or-later](LICENSE). The bundled
[sp_WhoIsActive](https://github.com/amachanic/sp_whoisactive) is © 2007–2026
Adam Machanic and retains its own GPL-3.0 copyright.
