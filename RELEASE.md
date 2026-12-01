# Release Notes

What changed in the current goSSMS release. Detail, and every earlier release,
is in [CHANGELOG.md](CHANGELOG.md). Questions and feedback:
[goSSMS on Discord](https://discord.gg/7YVKzB3vZ).

## v1.0.0 — 2026-12-01

### New

- Object Explorer shows the active query database in bold; **Use Database** switches it.
- Richer Object Explorer Details: columns, keys, constraints, indexes, triggers, statistics, security.
- Azure SQL Database support in Object Explorer.
- IntelliSense: `GRANT`/`DENY`/`REVOKE`, `QUALIFY` and `OVER` completion.
- Microsoft Store packaging.
- Activity Monitor article.

### Fixes

- Names compared by database collation.
- Stricter CLI parameter and safety checks (dates, money, GUIDs, `char`, `ANSI_DEFAULTS`, `ALTER TABLE`).
- Plan tree and scrollbar drag gestures.
- Readable selection colors and emoji icons across themes.
- Unqualified object completion inserts schema-qualified names.

### Changes

- `gosmo` v0.5.0, `tuikit` v0.2.0.
- Fabric Warehouse uses the bank icon; `master` keeps the database icon.
