# Microsoft Store listing text

Paste-ready text for the Partner Center listing (`windows_store.md` § 4).
Drafted 2026-12-02 for v1.0.0, refreshed 2026-12-29 for v1.1.0; refresh "What's new" from `RELEASE.md` on each
submission. Limits are Partner Center's: verify them on the live form.

## Product name

goSSMS

## Short description (max 1000 characters)

A terminal app for managing Microsoft SQL Server: browse objects, write and run T-SQL, read execution plans and watch server activity, from one small executable with no installer, client tools or drivers.

## Description (max 10000 characters)

goSSMS is a terminal-based SQL Server management application in the spirit of SQL Server Management Studio. It is a single executable that needs no SQL client tools and no separate database drivers. Start it from Windows Terminal with the command `gossms`.

Connect and explore
- Connect with SQL Server authentication, Windows authentication or Microsoft Entra ID (MFA, device code, service principal, managed identity, Azure CLI and more).
- Object Explorer for databases, tables, views, stored procedures, functions, security, Always On, Extended Events and more, with a Details pane showing columns, keys, constraints, indexes, triggers and statistics.
- Works with SQL Server 2016 SP1 and later on Windows and Linux, Azure SQL Database, Azure SQL Managed Instance and Microsoft Fabric. Features a server does not support are hidden or disabled.

Query and analyze
- Tabbed query editor with T-SQL IntelliSense, SQL formatting and recovery of unsaved tabs after a crash.
- Results in a grid or as text, or written to a file. Export to CSV, TSV, JSON or XML.
- Estimated and actual execution plans, and Live Query Statistics.
- Activity Monitor for live server activity.
- View pictures stored in the database as terminal art.

Automate
- A command-line mode (`gossms help`) runs one command and exits, with text or JSON output, for scripts and AI agents.

Private by design
- No telemetry, no analytics, no account. Connections and settings stay on your computer, and saved passwords are encrypted.
- goSSMS contacts only your servers, Microsoft sign-in for Entra ID, and Azure Storage when you browse a data source there. The Store handles updates.

Open source
- goSSMS is free software under the GPL-3.0-or-later licence. Source code: https://github.com/radix29/gossms

For the best display, run goSSMS in Windows Terminal. You need network access to a SQL Server.

goSSMS is an independent project. It is not affiliated with or endorsed by Microsoft. SQL Server, Azure and Microsoft Fabric are trademarks of Microsoft Corporation.

## What's new in this version (v1.1.0, max 1500 characters)

- Policy Management, including SSMS policy files.
- Search Objects (Ctrl+P).
- Import and export table data, and script data.
- Deadlocks viewer.
- Commit and rollback, with open transactions shown.
- Much wider IntelliSense.
- Classic is now the default theme.
- Fixes for file handling, availability groups and replication.

## Search terms (max 7)

sql server
ssms
t-sql
terminal
database
tui
sql client

## Properties and links

| Field | Value |
|---|---|
| Category | Developer tools |
| Price | Free |
| Privacy policy URL | https://github.com/radix29/gossms/blob/main/docs/privacy.md |
| Website | https://github.com/radix29/gossms |
| Support contact | https://github.com/radix29/gossms/issues |
| Copyright and trademark info | Copyright 2026 radix29 |
| Additional license terms | GPL-3.0-or-later; source at https://github.com/radix29/gossms |
| Age rating | IARC questionnaire, all "no" (expected 3+) |

## Screenshots (at least 1, up to 10, PNG, 1366x768 or larger)

Files in `docs/release/store/`, taken in Windows Terminal on Windows 11 against the HealthClinic database (demo data), in this order, with a caption each:

1. `00_execution_plan.png`: "Estimated and actual execution plans"
2. `01_connect.png`: "Connect with SQL Server, Windows or Entra ID sign-in"
3. `02_object_details.png`: "Browse objects: columns, keys, indexes and statistics at a glance"
4. `03_query_results.png`: "Write and run T-SQL with IntelliSense"
5. `04_activity_monitor.png`: "Watch live server activity"
6. `05_picture_viewer.png`: "View pictures stored in the database as terminal art"

Partner Center shows the first screenshot first, so upload `03_query_results.png` or `00_execution_plan.png` at the front if you want a stronger lead than the dialog.

## Notes for certification

goSSMS is a terminal (console) UI for Microsoft SQL Server. It starts in a console window and is launched by typing `gossms` in a shell (Windows Terminal or PowerShell) or from its Start-menu tile. It needs a SQL Server to connect to for anything beyond the Connect dialog. To test: run `gossms`, press F1 for help, use File > Connect (or the dialog shown at startup), and connect to a SQL Server such as the free 2022 Developer edition or the `mcr.microsoft.com/mssql/server` container image. Command-line mode: run `gossms help` from any shell. The package declares `runFullTrust` because it is a packaged desktop console executable that opens network connections to the SQL Server the user names; besides that it contacts Microsoft Entra sign-in and, when the user browses an external data source in Azure Storage, that storage account. No test server is provided: goSSMS is a client only and ships no server component. To exercise it, install the free SQL Server 2022 Developer edition, or run `docker run -e ACCEPT_EULA=Y -e MSSQL_SA_PASSWORD=<strong password> -p 1433:1433 mcr.microsoft.com/mssql/server:2022-latest`, then connect to `localhost,1433` with the `sa` login (tick Trust server certificate). Without a server the app still launches and shows the Connect dialog, F1 help and the `gossms help` command-line mode.
