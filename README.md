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
[![Discord](https://img.shields.io/badge/Discord-join-5865F2?style=flat&logo=discord&logoColor=white)](https://discord.gg/JKdf7NQucR)


goSSMS is a terminal-based SQL Server management application. It is distributed
as a single executable and does not require an installer, SQL client tools, or
separate database drivers.

![Demo](demo.gif)

## Installation

```bash
brew install radix29/tap/gossms          # macOS, Linux
winget install 9N8KB271SVXK --source msstore   # Windows (Microsoft Store)

# Debian/Ubuntu (amd64, arm64): add the signed APT repository once, then install
sudo install -d -m 0755 /etc/apt/keyrings
curl -fsSL https://radix29.github.io/apt/gossms.asc \
  | sudo tee /etc/apt/keyrings/gossms.asc > /dev/null
echo "deb [signed-by=/etc/apt/keyrings/gossms.asc] https://radix29.github.io/apt stable main" \
  | sudo tee /etc/apt/sources.list.d/gossms.list > /dev/null
sudo apt-get update && sudo apt-get install gossms
```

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

Highlights: query editor with context-aware IntelliSense (including scalar UDFs)
and results grid, Object Explorer,
Activity Monitor (including blocking trees and Kill Process), a deadlock viewer
(**Tools > Deadlocks**), reports, table data import and export, data scripting, read-only
object, schema, login, user, database role and server role details, and Microsoft Fabric
Data Warehouse support. A footer
function-key bar (**Alt+1..9**, **Alt+0**) follows the focused pane. A query
window marks its open transactions; **Query > Commit/Rollback Transaction** end
them. An option asks before a destructive statement runs. Details are in the wiki.

Execution plans offer Plan, Tree, XML and Summary views with shared operator
properties ([UI rules](docs/ui-rules.md)).
**Show Value** on a JSON or XML cell opens it as an expandable tree (up to 100 KB),
with **Open in New Window** for the text (F1).

## Object Explorer

Browse servers, databases and their objects as a tree. **View > Search Objects**
(**Ctrl+P**) finds one by name, column or definition and goes to it, or opens
its definition at the text found. **Tools > Options >
Tree style** switches between **[+]** boxes and classic **lines**, per theme.
The Details pane lists the selected node's children and properties; Enter
opens the selected item; the Classic theme puts each object's tree icon before
its name, as SSMS 2012 does. **Databases** lists each database's state, recovery
model and allocated sizes. Fabric Warehouse databases show **Query Insights** in
place of **Query Store**. Tables, views, procedures and functions have a
read-only **Used by** folder listing referencing objects.
An **External Data Source** whose Location is a folder on the SQL Server host or in Azure Storage (ADLS Gen2/OneLake) lists it in Details: Enter opens a subfolder, **/..** or Up goes up one, and right-click **Query** on a file opens an OPENROWSET over it (Azure Storage: Fabric DW only) ([limits](docs/open-threads.md)). On Fabric DW **External Data Sources** also starts with **Files**: on a SQL analytics endpoint its Lakehouse's own OneLake Files folder, listed and queried the same way (a Warehouse says it has none); Fabric's own SystemDefinedOneLakeShortcut is hidden ([how](docs/decisions.md#external-data-source-folder-listing-how-it-behaves)).
Table and Schema Details show full-width Properties above folder tabs ([layout](docs/ui-rules.md)).
Principal General and Login Status tabs use property readouts; list tabs retain grids ([UI rules](docs/ui-rules.md)).
View, procedure and function Details show full-width SQL above lower results
tabs: **Columns** or Fabric external-function **Parameters**, then **Used by**.
Fabric external-function headings include **RETURNING** and the return type.
**Ctrl+PgUp/PgDn** switches tabs. **Management > Policy Management** covers
policies, conditions, facets, categories, history, and SSMS's policy files;
Evaluate covers the database, login, server and naming facets and changes
nothing ([details](docs/policy-management.md)).
Other procedures and functions initially
show only SQL and add **Used by** when dependencies are found.

## Supported SQL Server versions

goSSMS supports **SQL Server 2016 SP1 (13.0.4001) and later** on Windows and
Linux, **Azure SQL Database** and **Azure SQL Managed Instance**. Features unavailable on the connected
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

Classic is the default theme. Change it in Tools > Options or on the Connect
dialog. Options also sets SQL format style, column widths, max fetch rows,
IntelliSense and the SQL script folder for Open and first Save (blank uses the
working directory). Saved passwords are encrypted with AES-256-GCM using
`gossms.key` beside the config.

## Documentation

Features, Object Explorer, connection options, completion, verification and
screenshots: **[the wiki](https://github.com/radix29/gossms/wiki)**.

## Links

- [Releases and downloads](https://github.com/radix29/gossms/releases)
- [Release notes](https://github.com/radix29/gossms/blob/main/RELEASE.md)
- [Report an issue](https://github.com/radix29/gossms/issues)
- [Discord server](https://discord.gg/JKdf7NQucR)

## Co-Author

- [Jovan Popovic](https://www.linkedin.com/in/jovan-popovic/) — co-author of
  goSSMS, [gosmo](https://github.com/radix29/gosmo) and
  [tuikit](https://github.com/radix29/tuikit); main author of the Microsoft
  Fabric Data Warehouse support

## Contributors

- [Claudio Ferrari](https://github.com/cferr72)

## License

goSSMS is © 2026 Radu Colceriu and licensed under
[GPL-3.0-or-later](LICENSE). The bundled
[sp_WhoIsActive](https://github.com/amachanic/sp_whoisactive) is © 2007–2026
Adam Machanic and retains its own GPL-3.0 copyright.
