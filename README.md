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

Database User Details has read-only **General**, **Roles**, **Permissions** and
**Ownership** tabs. They show SQL identity, direct database role memberships
(including implicit `public`), explicit grants/denies and column exceptions,
and owned schemas/database roles, using existing gosmo catalog APIs.
Permissions cover database, schema, supported object, type, certificate and
column scopes; other SQL securable classes are not included.
Each tab explains its scope: this is not an effective-access calculation,
an exhaustive object-ownership inventory, or an external security integration.
Use **Ctrl+PgUp/PgDn** to switch tabs and **F5** to refresh.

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

Browse servers, databases and their objects as a tree. **Tools > Options >
Tree style** switches between **[+]** boxes and classic **lines**, per theme.
The Details pane lists the selected node's children and properties; Enter
opens the selected item. Fabric Warehouse databases show **Query Insights** in
place of **Query Store**.

Tables, views, stored procedures and functions share the same **Used by**
folder. It lists referencing objects with their type, creation date and last modification date in
Details. Unavailable dates show `N/A`. Select a reference to see its read-only
SQL definition, or `N/A` when unavailable; these references have no child folders.
Views, procedures and functions retain their read-only SQL definition above
the list, using the same Details selection, navigation and refresh behavior.
Procedures and functions initially show only their full-size definition while
dependency information loads. If there are no referencing objects, the folder
selector and lower grid stay hidden.

Select a schema under **Security > Schemas** to see **Name**, **Schema ID**,
**Owner** and **Is System** alongside
**Tables**, **Views**, **Procedures**, **Functions** and **Permissions** lists.
Functions of all kinds share one list; Permissions shows explicit schema grants
and denies, not effective permissions. These lists do not open object details.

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

- [Jovan Popovic](https://www.linkedin.com/in/jovan-popovic/) — main author
  of the Microsoft Fabric Data Warehouse support, with numerous contributions
  across the whole application

## License

goSSMS is © 2026 Radu Colceriu and licensed under
[GPL-3.0-or-later](LICENSE). The bundled
[sp_WhoIsActive](https://github.com/amachanic/sp_whoisactive) is © 2007–2026
Adam Machanic and retains its own GPL-3.0 copyright.
