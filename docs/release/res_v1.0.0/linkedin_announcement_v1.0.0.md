# 🚀 goSSMS v1.0.0 is here: now in the Microsoft Store, with Microsoft Fabric Data Warehouse support

![goSSMS v1.0.0](proposal_01_store_fabric_v1.0.0.png)

goSSMS is a free, **open source**, terminal-based SQL Server management tool. It runs on **macOS, Linux and Windows** as a single executable, with no installer, client tools or separate database drivers. It supports SQL Server 2016 SP1 and later.

🎯 **The goal: functional parity with SQL Server Management Studio.** v1.0.0 is the **first stable release**, and it comes with two big news items.

## 🪟 1. goSSMS is now in the Microsoft Store

Windows users no longer need to download and unzip anything. Install goSSMS from the [Microsoft Store](https://apps.microsoft.com/detail/9N8KB271SVXK), or from a terminal:

```powershell
winget install 9N8KB271SVXK --source msstore
```

- **Updates handled by the Store**, so you always get the latest release.
- **`gossms` on your PATH**: open Windows Terminal and type `gossms`.
- **No SmartScreen warning**: the Store build is signed.
- **Windows 10 and 11**, on both amd64 and arm64.
- Still **no telemetry, no account**. Connections and settings stay on your computer.

## 🏭 2. Microsoft Fabric Data Warehouse support

Connect to a Fabric Data Warehouse (`*.datawarehouse.fabric.microsoft.com`) and goSSMS adapts to what the service offers, instead of showing you things that will fail.

- **A Fabric-specific Object Explorer**: Databases and Security, external data sources and functions, and none of the folders Fabric lacks. Context menus drop actions it does not support.
- **Statistics that work**: lists read through `sys.stats`, with `DBCC SHOW_STATISTICS` details.
- **Details and property pages** show `N/A` for metadata Fabric does not expose, rather than erroring.
- **Fabric T-SQL in the editor**: `QUALIFY`, FROM-first queries, named `WINDOW` clauses, `ANY_VALUE(DISTINCT ...)`, and highlighting and completion for `MEDIAN`, `QUANTILE`, `APPROX_MEDIAN` and `APPROX_QUANTILE`.
- **Estimated execution plans** still work; Actual Plan and Live Query Statistics are disabled where Fabric does not support them.
- Detection is by **engine edition**, not by host name.

Azure SQL Database, Azure SQL Managed Instance and SQL database in Fabric are recognised the same way.

## ✨ Also in v1.0.0

- **Active database in Object Explorer**: the current database of the query tab is shown in bold, and **Use Database** switches it.
- **Richer Object Explorer Details**: columns, keys, constraints, indexes, triggers, statistics and security.
- **IntelliSense** for `GRANT`, `DENY` and `REVOKE`, plus `QUALIFY` and `OVER`.
- **Stricter command-line checks** for dates, money, GUIDs and `char` values.
- Readable selection colors across all themes, and fixes to plan tree and scrollbar drags.

## 📦 Install or upgrade

### Windows: Microsoft Store

```powershell
winget install 9N8KB271SVXK --source msstore
```

### macOS and Linux: Homebrew
Already installed? `brew upgrade gossms`.

```bash
brew install radix29/tap/gossms
```

### Debian, Ubuntu and derivatives: APT

```bash
sudo install -d -m 0755 /etc/apt/keyrings
curl -fsSL https://radix29.github.io/apt/gossms.asc \
  | sudo tee /etc/apt/keyrings/gossms.asc > /dev/null
echo "deb [signed-by=/etc/apt/keyrings/gossms.asc] https://radix29.github.io/apt stable main" \
  | sudo tee /etc/apt/sources.list.d/gossms.list > /dev/null
sudo apt-get update && sudo apt-get install gossms
```

### Direct download
Windows (amd64, arm64), Linux (amd64, arm64) and macOS (arm64, amd64) from the release page. Extract, then run `.\gossms.exe` (Windows) or `chmod +x ./gossms && ./gossms` (Linux, macOS).

The direct-download Windows binaries are not code-signed, so SmartScreen may warn on first run (**More info**, then **Run anyway**). `checksums.txt` is signed with [cosign](https://github.com/sigstore/cosign) for verification. The Store, Homebrew and APT installs are verified by their package managers.

## Links

- 🪟 [goSSMS in the Microsoft Store](https://apps.microsoft.com/detail/9N8KB271SVXK)
- ⬇️ [Direct downloads](https://github.com/radix29/gossms/releases)
- 💻 [GitHub repository](https://github.com/radix29/gossms): source code and issues
- ⭐ **Star and watch** the repo on GitHub (Watch > Custom > Releases) to get notified about new releases
- 📖 [Wiki and screenshots](https://github.com/radix29/gossms/wiki)
- 💬 [Join the Discord](https://discord.gg/JKdf7NQucR): questions, feedback and release announcements
- 📜 [License: GPL-3.0-or-later](https://github.com/radix29/gossms/blob/main/LICENSE)
- 📋 [Release notes](https://github.com/radix29/gossms/blob/main/RELEASE.md)

Feedback, bug reports and contributions are always welcome!

> 🤖 **Disclaimer:** goSSMS is developed with the help of AI.

#goSSMS #SQLServer #MicrosoftFabric #FabricDataWarehouse #MicrosoftStore #OpenSource #DatabaseTools #TerminalUI #macOS #Linux #Windows
