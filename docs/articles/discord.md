# **🚀 goSSMS v1.1.0**
Policy Management, object search, data import/export and much wider IntelliSense.

## ✨ New
- Policy Management, with SSMS policy files
- Search Objects (Ctrl+P)
- Import/Export Data and data scripting
- Deadlocks viewer
- Commit/Rollback and open-transaction marker
- Optional destructive-statement confirmation
- IntelliSense for DDL, SET, joins, parameters, variables
- Bracket matching, Go to Line, Copy As
- Activity Monitor filter
- Azure Storage and host folder listing
- Desktop file dialogs
- AG configuration-only replicas
- CLI `job create/set/delete`

## 🔧 Fixes
- Text damaged or lost in files and imports
- Availability groups: failover, suspend/resume, and a stale delete that dropped the live group
- Replication views
- Statement selection, permissions, DBCC CHECKDB hang

## ⚡ Changes
- Classic is the default theme
- Query tabs named Q1, Q2
- Delete confirmations default to No
- `gosmo` v0.7.2, `tuikit` v0.3.1, `gokit` v0.0.4

## 📦 Install or upgrade
```
brew install radix29/tap/gossms
```
APT, downloads, checksums: <https://github.com/radix29/gossms#installation>

📋 Notes — <https://github.com/radix29/gossms/blob/main/RELEASE.md>
⬇️ Downloads — <https://github.com/radix29/gossms/releases/tag/v1.1.0>
