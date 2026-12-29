# goSSMS Privacy Policy

Last updated: 2026-12-29

goSSMS is a free, open-source terminal application for Microsoft SQL Server,
published by radix29. Source code:
<https://github.com/radix29/gossms>.

**Summary: goSSMS collects no data about you. It has no telemetry, no
analytics, no advertising and no account. Nothing is sent to the publisher.**

## What goSSMS stores on your computer

- **Settings and connections:** your options, recent connections (the 30 most
  recent) and any named connection profiles, in `config.json`.
- **Saved passwords:** only if you choose to save one. It is encrypted with
  AES-256-GCM using a key file (`gossms.key`) kept beside `config.json`.
- **Log file:** `gossms.log` records application errors and diagnostics. It
  stays on your computer.
- **Recovered query tabs:** unsaved query text is kept in a `recovered` folder
  after a crash, so you can get it back.

Locations: `~/.config/gossms/` on Linux and macOS, `%APPDATA%\gossms\` on
Windows. For the Microsoft Store version, Windows keeps these files under
`%LOCALAPPDATA%\Packages\radix29.goSSMS_<id>\LocalCache\Roaming\gossms\`;
uninstalling the app deletes them. To remove the data otherwise, delete that
folder.

## What goSSMS sends over the network

- **Your own database servers.** goSSMS connects to the SQL Server, Azure SQL,
  Fabric or other servers you choose, using the credentials you enter. Queries
  and results travel only between your computer and those servers. For
  Microsoft Entra sign-in methods, goSSMS also contacts Microsoft's sign-in
  service to authenticate you; Microsoft's privacy statement applies to that
  exchange.
- **Azure Storage.** When you open in Details an external data source whose
  location is in Azure Storage, goSSMS lists its files from that storage
  account, with your Entra sign-in if you have one and anonymously otherwise.
  The token is sent only to Azure's own storage hosts.
- **Update check (not the Microsoft Store version).** When you choose *Help > Check for
  Updates*, goSSMS asks `api.github.com` for the latest release number. It
  runs only when you ask, sends no information about you or your data, and
  GitHub sees the request as it would from any client (see GitHub's privacy
  statement). The Microsoft Store version makes no such request: the Store
  handles its updates.

goSSMS makes no other network connections. It does not upload your queries,
results, server names, schema or settings to the publisher or any third party.

## Data sharing and children

The publisher receives no data, so none is sold, shared or disclosed. goSSMS
is a developer tool and is not directed at children.

## Your control

You can read, edit or delete every file listed above at any time. Deleting
`config.json` and `gossms.key` resets all settings and saved passwords.

## Changes and contact

Changes to this policy are made in this file and visible in its Git history.
Questions: <https://github.com/radix29/gossms/issues>.
