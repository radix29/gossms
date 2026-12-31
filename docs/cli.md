# Command line

The command-line contract: how gossms is invoked without its interface, how it
parses arguments, what it writes and how it exits. Agents and scripts depend on
every rule here, so a change to one is a change to this file in the same
commit.

**This document grows per phase.** It states only what is implemented; the
command tree, output formats and safety model arrive with the phases that build
them. Today (through phase 8) the commands are `version`, `help`, `agent
guide/schema/context`, `profile list/show/test`, `db
list/info/files/space/log-usage/table-sizes/set`, `db scoped-config
list/get/set`, `server info/memory/volumes/log`, `server config
list/get/set/reset`, `server traceflag list/on/off`, `object
list/search/describe/definition/dependencies/indexes/stats`, `query
classify/run/parse`, `plan estimated/actual/cached`, `script object/db`,
`data top/sample/count/profile/export/import`, `monitor
sessions/blocking/waits/top-queries/querystore/deadlocks/kill`, `xevent
sessions/capture` and `security logins list/users list/roles
list/role-members/permissions/grant/deny/revoke`, `security role
add-member/remove-member`, `job list/show/history/start/stop/create/set/delete` and `maint
backup/backup-history/restore/checkdb/index-fragmentation/index-rebuild/update-stats`,
and `sqlpackage`, which has a syntax of its own (§ sqlpackage); the formats `text`, `json`, `jsonl`, `csv`, `tsv` and
`markdown`. Every command but `version`, `help`, `agent guide/schema`,
`profile list/show`, `query classify` and `sqlpackage /Action:Inspect` connects to a server, and so does
`agent guide` given a profile.

Code: `cmd/gossms/main.go` (mode switch), `internal/cli` (`Main`, help),
`internal/cli/spec` (the command tree as data), `internal/cli/args` (the
parser), `internal/cli/output` (envelope, renderers, exit codes),
`internal/cli/connect` (connection options and resolution),
`internal/cli/safety` (the T-SQL classifier and its check),
`internal/cli/audit` (the audit log),
`internal/cli/sqlpackage` (that command's reader, help and actions),
`internal/cli/cmd` (the handlers), `internal/cli/agent` (`agent guide` and
`agent schema`, built from the tree). The command tree itself is
`internal/cli/tree.go`.

## Modes

| Invocation | Behaviour |
|---|---|
| `gossms` (no argument at all) | Starts the interactive UI — but only with **both stdin and stdout on a terminal**. Otherwise it exits `1` at once, with one stderr line pointing at `gossms agent guide` |
| `gossms --version` / `-version` / `-v` | The version block, byte-identical to every earlier release (`release.yml`'s Homebrew test matches it). Extra arguments are ignored |
| `gossms <file>.sql` (one argument, an existing regular file, extension in any case) | Starts the interactive UI with the file open in a query panel, under the same terminal check. The panel waits disconnected for the Connect dialog's first connect. This is how Windows launches a double-clicked `.sql` under the MSIX file type association, and how Linux launches one through the launcher's `Exec=gossms %f` (`packaging/linux/gossms.desktop`). A missing file, a directory or any further argument goes to the command line |
| `gossms <anything else>` | The command line. The interactive UI is never started, the TUI's log file is never opened, and the terminal is never put in raw mode |

The rule: **no argument means the UI, any argument means the command line**;
the exceptions are the version flags, kept for compatibility, and a lone `.sql`
file, which no command or option is spelled like.

Without the terminal check, bare gossms with piped stdio inside a terminal
session would open `/dev/tty` (`CONIN$` on Windows) and wait for keys no one
sends. On Windows, `term.IsTerminal` is console-mode based: under mintty
without ConPTY the stdio are pipes and the UI is refused, which is also the
case where tcell could not have read keys.

## Syntax

```text
gossms <command> [arguments] [options]
gossms <group> <command> [arguments] [options]
gossms <group> <sub-group> <command> [arguments] [options]
gossms help [<group>] [<command>...]
gossms <command> --help
```

- The command is the deepest path the positional words spell. Global options
  may precede it (`gossms -o json version`).
- A group alone (`gossms <group>`) is a usage error whose hint lists its
  commands.
- Only options and no command (`gossms -p dev`, `gossms --quiet`) is a usage
  error — *no command given* — listing the commands. This holds whatever
  options later phases add.

### Options

- `--name value` and `--name=value` are the same; a short alias is `-x value`
  or `-x=value`.
- A bool is `--name`, or `--no-name` for false; it takes no value
  (`--quiet=yes` is an error).
- A list option may repeat and/or take comma-separated items; one with a fixed
  vocabulary (`object list --type`) refuses an item outside it.
- A non-list option given twice is an error — there is no "last one wins".
- `-` is a value or a positional argument (stdin where a file is expected),
  never an option; so is a negative number (`-1`). A value may start with `-`
  but not `--`; spell such a value `--name=--value`.
- `--` ends the options: every later token is positional.
- An option absent from the command line takes its environment variable (where
  one is defined), else its default.

### Response files

`@path` (relative to the working directory) is replaced by the file's lines,
which avoids shell quoting:

- A line starting with `-` is one option: split at its first whitespace into
  option and value, unless written `--name=value`.
- Any other line is one token, so command words go on separate lines.
- Blank lines are skipped; a UTF-8, UTF-16 or UTF-32 byte-order mark and CRLF line ends are tolerated.
- No recursion: `@x` inside a response file is a literal token. So is `@x`
  after `--`, and `@x` as the value of an option that takes one.

```text
version
-o json
```

In PowerShell, quote it (`gossms '@args.txt'`): a bare `@name` is PowerShell's
splatting operator, a parse error before gossms runs.

### Errors

Everything the parser refuses is `USAGE_ERROR`, exit `2`: unknown command or
option, missing or extra arguments, a missing value, a value the type rejects
(not an integer, not in the enum), a repeated option, an unreadable response
file. **Unknown options are never ignored.** Where a command or option name is
close (edit distance ≤ 2), the hint is a did-you-mean: `Did you mean
\`gossms version\`?`.

## Global options

| Option | Alias | |
|---|---|---|
| `--output <text\|json\|jsonl\|csv\|tsv\|markdown>` | `-o` | Output format (default `text`). The list grows only as renderers are implemented — a format is never advertised before it works |
| `--quiet` | `-q` | Text and markdown: leave out the header block. A JSON envelope is always whole |
| `--verbose` | | Diagnostic logging to stderr. No short alias: `-v` is `--version` |
| `--no-color` | | Accepted; nothing is coloured yet |
| `--help` | `-h` | The command's help (text) |
| `--max-rows <n>` | | Rows kept per result set on stdout (default 200; `0` keeps all) |
| `--max-col-width <n>` | | Characters kept per cell (default 256; `0` keeps all) |
| `--max-output-bytes <n>` | | Cap on stdout (default 1048576; `0` is no cap) |
| `--null-text <text>` | | How text and markdown show NULL (default `NULL`) |
| `--no-headers` | | Leave out column headers (text, csv, tsv) |
| `--csv-neutralize-formulas` | | csv and tsv: prefix `'` to a text cell a spreadsheet would run as a formula (§ `csv` and `tsv`) |
| `--no-messages` | | Leave out PRINT and informational messages |
| `--out-file <path>` | | Write every row to a file; stdout gets the summary |
| `--force` | | Replace an existing `--out-file`, a `plan` command's `--plan-file` or a `script` command's `--script-file` |

The output options are global: every command's answer goes through the same
limits, so `profile list --max-rows 5` is cut like a query's result
(§ Limits). `--headers` and `--messages` are the positive spellings; there is
no `--include-messages`.

## Help

`gossms --help`, `gossms help`, `gossms help <group> [<command>...]` (a
sub-group's command is `gossms help server config get`) and
`<command> --help` print plain text for people, outside the envelope, exit `0`.
All of it is generated from the command tree: usage line, description,
arguments, options, global options, examples.

The first line of the top-level help is the pointer for AI agents: *AI
agents: run `gossms agent guide` for complete usage instructions.* The
no-command usage error (`gossms -p dev`) and bare gossms's no-terminal
refusal name it too. `TestCommandMentionsParse` fails on any `gossms …` named
in a hint, help text, example or message that the tree cannot parse, so a
pointer can never name a command that does not exist.

Help with `--output json` is the command schema of the same topic — exactly
what `gossms agent schema [<group> [<command>]]` prints (§ Agent schema).
Help in any other format is refused (`USAGE_ERROR`).

### Agent guide

`gossms agent guide` is the manual an AI agent reads before its first call,
printed outside the envelope, exit `0`. Sections, in this fixed order (each id
is also a `--topic`):

| Id | Section | Source |
|---|---|---|
| `overview` | What gossms is | `internal/cli/agent/guide/overview.md` |
| `rules` | Rules you must follow | `guide/rules.md` |
| `calling` | How to call it | `guide/calling.md` |
| `output` | Output contract | `guide/output.md` |
| `exit-codes` | Exit codes | generated from the exit-code table |
| `commands` | The command index: command, operation class, summary. In `--brief`, one row per group naming its commands (a sub-group's as `config list`), a non-`read` one marked with its class, and the group's summary — so the brief guide stays under its cap as commands are added | generated from the command tree |
| `recipes` | Explore a schema, read data, check space, change server settings, tune a slow query, script and export, make a safe data fix, diagnose a slow server | `guide/recipes.md` |

The first lines are the title and `gossms <version> · CLI schema <n>`, so a
cached guide can be told stale.

| Option | |
|---|---|
| `--brief` | The condensed guide for a system prompt (under 6,000 bytes, about 1,500 tokens): no recipes, each hand-written section up to its `<!-- full -->` line, the exit codes as one line |
| `--topic <id\|group>` | One section; or a command group (`db`, `object`, `query`, …): each of its commands, a sub-group's included, with description, class, usage, arguments, its own options and examples. The connection options are named once at the top |
| `-o markdown` | The default for this command (whatever `--output`'s global default is) |
| `-o text` | The same content as plain lines: headings underlined, tables aligned, code indented, no markup |
| `-o json` | `{"schemaVersion", "gossmsVersion", "title", "brief", "topic", "sections": [{"id", "title", "body"}]}`, `body` in markdown, `topic` null for the whole guide. Not the envelope: its `data` holds only strings |

`jsonl`, `csv` and `tsv` are refused (`USAGE_ERROR`).

**Your environment.** Given a profile or `--server` — on the command line or
through `GOSSMS_PROFILE` — the guide takes every connection option, connects,
and adds a last section, id `environment`, titled `Your environment (profile:
<name>)`: `agent context`'s answer for the same connection, its record as a
list and each set as a table (in `--brief`, each table's first 15 rows and a
count of the rest). It is added after a `--topic`'s section too. When the
context fails the guide still prints, the section names the error code,
message and hint, the summary line goes to stderr and the exit code is the
error's — an agent never takes a guide without its environment for one with
it.

Only the rules and the recipes are prose that can go stale, and
`TestAgentGuideMentionsParse` renders every topic, brief and full, and fails
on any backticked `gossms …` or code-block line starting `gossms ` that names
a missing command or does not parse — so a recipe can name only implemented
commands.

### Agent schema

`gossms agent schema` prints the machine-readable catalog an agent builds tool
definitions from: JSON, outside the envelope, exit `0`. It is JSON for `-o
text` (the default) and `-o json`; any other format is `USAGE_ERROR`. The
output options do not apply. A group, or a group and a command, narrows
`groups` and `commands` to what is under it; an unknown one is `USAGE_ERROR`
with a did-you-mean.

| Key | |
|---|---|
| `schemaVersion` | The envelope's version (`version`'s `cliSchema`) |
| `gossmsVersion` | The build's version, so a cached catalog can be told stale |
| `formats` | The `--output` values |
| `exitCodes[]` | `exit`, `code`, `meaning` — the whole § Exit codes table |
| `globals[]` | The global options, shaped as a command's `options[]` |
| `groups[]` | `name`, `summary` of each command group |
| `commands[]` | `path` (`"object list"`), `summary`, `description` (null when none), `operationClass` (`read\|write\|ddl\|admin`), `arguments[]` {`name`, `help`, `format`, `required`, `repeat`}, `options[]`, `examples[]` |

An option is `name` (`"--max-rows"`), `short` (`"-o"` or null), `type`
(`bool\|string\|int\|enum\|list\|repeat`), `enum` (`[]` when none; on a
list, each item's values), `default` typed by `type` (a bool, a number, a
string, an array for a list; null when none), `negation` (a bool's
`--no-<name>`, null otherwise), `env` (null when none) and `help`. Every key
is always present. Hidden commands are left out.

All of it is generated from the command tree and the exit-code table; nothing
is hand-written. `TestAgentSchemaListsEveryCommand` fails on a command missing
from it, and `internal/cli/testdata/agent_schema.json.golden` pins the whole
document (`go test ./internal/cli -run AgentSchemaGolden -update` once a
change is meant).

## Profiles

A profile is a saved connection the user has named in the TUI: the Connect
dialog's **Profile...** button, on the History row selected, sets the following.
On the **[NEW]** row that **New** adds, it names the connection being typed
instead, saved under that name once it connects:

- **Profile Name** — letters, digits, `-`, `_`, `.`, starting with a letter or
  digit (a leading `-` would read as an option), at most 64 characters, unique
  ignoring case. Clearing it makes the entry a plain recent connection again.
- **Allowed Operations** — the ceiling (`max_allow`): `read`, `write`, `ddl`
  or `admin` (the default, and what a missing field means). The safety model
  that enforces it arrives with `query run`; a value this build does not know
  reads as `read`.

Both are stored on the connection in `config.json` (`profile`, `max_allow`),
outside the data a saved password is sealed to, so naming a connection never
invalidates its password. A named connection is exempt from the 30-entry
recent-connections trim, and reconnecting through the Connect dialog keeps its
name and ceiling.

A command takes the profile **name**, ignoring case; the generated name of an
unnamed recent connection (`server,port,database,user`, as `profile list --all`
shows it) is accepted too, so a connection can be used before it is named.

**The command line only reads the configuration** (`config.LoadReadOnly`): it
never writes `config.json`, never creates `gossms.key`, never sweeps temp
files, never re-seals a password, and never opens `gossms.log`. A running TUI
writes `config.json` atomically, so a command sees the old file or the new one.
Without the key file every saved password stays sealed (`password:
unreadable`). A `config.json` that exists but cannot be read or parsed is
`GENERAL_ERROR`, not an empty list.

## Connecting

A command that connects takes these options (`profile test`, `agent
context`, `agent guide`, the `db`, `server` and `object` commands, `query run`,
`query parse`). The precedence is **command line > environment variable > profile >
default**.

Every one but `profile test` names the profile with `--profile <name>`
(`-p`, env `GOSSMS_PROFILE`); `profile test` takes it positionally. Without one the
call is ad hoc: `--server` is required and there is no ceiling beyond
`--allow`.

| Option | Alias | Env variable | |
|---|---|---|---|
| `--server <host[\instance][,port]>` | `-S` | `GOSSMS_SERVER` | The Connect dialog's syntax |
| `--port <n>` | | | When `--server` names none; naming two different ports is a usage error |
| `--database <name>` | `-d` | `GOSSMS_DATABASE` | Initial database |
| `--auth <method>` | | `GOSSMS_AUTH` | `sql`, `windows`, `entra-default`, `entra-password`, `entra-msi`, `entra-sp`, `entra-azcli`; `entra-interactive` and `entra-device-code` are refused |
| `--user <name>` | `-U` | `GOSSMS_USER` | Login (sql, windows, entra-password) |
| `--tenant-id <id>` | | `GOSSMS_TENANT_ID` | Entra tenant |
| `--client-id <id>` | | `GOSSMS_CLIENT_ID` | Entra client: service principal, user-assigned managed identity |
| `--password-env <VAR>` | | | Name of the variable holding the password or client secret |
| `--password-stdin` | | | First line of stdin is the password or client secret |
| `--encrypt <optional\|mandatory\|strict>` | | `GOSSMS_ENCRYPT` | Connection encryption |
| `--trust-server-certificate` | | | Skip certificate validation (development only) |
| `--host-name-in-certificate <name>` | | | Name the certificate must carry |
| `--application-intent <readwrite\|readonly>` | | | Written into the connection's extra properties |
| `--connect-timeout <sec>` | | | 1 to 30, default 15 |

They are options of the commands that connect, not globals: `gossms version
--server x` is an unknown option.

- **No password on the command line, ever** (but for `sqlpackage`, § sqlpackage) — it would reach process lists,
  shell history and agent logs. A profile's saved password (Remember
  Password) is used as the TUI uses it; otherwise `--password-env` or
  `--password-stdin` (not both). SQL Server Authentication, Entra Password and
  Entra Service Principal with no password are refused before dialling
  (`AUTH_FAILED`, a hint naming both options). Windows Authentication without
  one is integrated sign-in.
- **A saved password goes only where it was saved for.** An override of the
  server (ignoring case), port, user, authentication method, Entra tenant or
  client — from an option or its environment variable — or one that weakens
  TLS (`--encrypt` lower than saved, `--trust-server-certificate` turned on,
  another `--host-name-in-certificate`) leaves the saved password out. The
  database, a stronger `--encrypt`, `--no-trust-server-certificate` and
  `--application-intent` keep it.
- A field the method does not read is not sent, as in the Connect dialog
  (`--tenant-id` with `entra-msi` is dropped).
- **Entra MFA and Device Code are refused** (`AUTH_FAILED`): they prompt a
  person, and the token cache lives one process, so every call would prompt
  again.
- The session's `program_name` is `goSSMS - CLI`.

A failed connect maps to an exit code by error type and number, never by
message text: the server refusing the login (Msg 18456 and its relatives) or
Entra refusing the credential is `AUTH_FAILED`; a database the login cannot
open (Msg 4060, or 4063 when the server falls back to the login's default
database) `NOT_FOUND`; the attempt outliving `--connect-timeout` (or a
network timeout) `TIMEOUT`; anything else `CONNECTION_FAILED`.

## Output

Results go to **stdout** in the `--output` format; errors too, so the caller
parses one stream. On an error, stderr also gets one line,
`gossms: <CODE>: <message>`. Output is UTF-8 without a BOM, `\n` line ends on
every OS, independent of the locale. Windows PowerShell 5.1 and PowerShell 7
both decode a native command's output with `[Console]::OutputEncoding` (the
OEM code page by default; PowerShell 7's UTF-8 `$OutputEncoding` covers only
what is piped *into* gossms), so a
script that captures non-ASCII output sets it to UTF-8 first; a console window
shows it correctly either way. Library logging is discarded unless
`--verbose`, so nothing else appears on stderr.

### The envelope

Every command returns the same envelope: a header (status, command, server,
database, duration, rows affected, out file), then a record (`data`, for
answers such as `version`), result sets, or both (`query classify`: a summary
record and one row per statement), then messages, warnings and errors.

`status` is `ok`, `error`, `blocked` or `cancelled`. The first error decides
the exit code.

### `text`

`KEY: value` header lines, then sections separated by a blank line. Section
markers are fixed so a caller can split the output.

```text
STATUS: OK
COMMAND: version
DURATION_MS: 0

VERSION: v1.1.0
COMMIT: 72a0e3c
CLI_SCHEMA: 1.0
```

- `SERVER` and `DATABASE` appear only when set; `ROWS_AFFECTED` only when the
  server reported a count, `OUT_FILE` only with `--out-file`; `RESULT_SETS: n`
  only when there are sets.
- A record prints as `KEY: value` lines; the key is the JSON key in
  `UPPER_SNAKE` (`cliSchema` → `CLI_SCHEMA`). A null value prints `KEY:`, as
  an empty one does.
- A multi-line record value (`object definition`'s `definition`, the only
  one) is not a `KEY:` line: it follows the record as its own section,
  `=== DEFINITION (n lines) ===` and then exactly n lines, line breaks kept
  (`\r\n` printed as `\n`) and never cut by `--max-col-width`. A reader takes
  the n lines after the marker without scanning them — the text may hold a
  line that looks like a marker. Markdown fences it as a code block. A null
  one prints no section.
- A result set is `=== RESULT n (r rows, truncated: no) ===` (or `r of t rows,
  truncated: yes`); a command that returns several fixed sets names each,
  `=== RESULT 2: indexes (…) ===`. Then a header row, a `-+-` rule and the rows, aligned by
  display width; the last column is unpadded. NULL prints `--null-text`. A
  set cut by a limit is followed by its `NOTE:` line (§ Limits); a set sent to
  `--out-file` is its marker only, `(n rows, sent to --out-file)`.
- Then `=== MESSAGES ===` and `=== WARNINGS ===` when non-empty, and each error
  as an `ERROR_CODE:` / `MESSAGE:` / `HINT:` block; a SQL Server error adds
  `SQL_ERROR_NUMBER:`, `SEVERITY:`, `STATE:`, `LINE:` and (inside a module)
  `PROCEDURE:` after `ERROR_CODE:`.
- Every value is one line: line breaks and tabs become spaces, so no value can
  forge a marker. An empty value prints `KEY:` — no line ends in a space.
- Control characters never reach the terminal as themselves: ESC, BEL and the
  other C0 controls, DEL, the C1 range (not NEL) and the bidi overrides
  (U+202A–U+202E, U+2066–U+2069) print as their JSON spelling (`\u001b`,
  `\u202e`) in `text` and `markdown`, in every value, column name, message and
  verbatim block. `json` and `jsonl` spell DEL, the C1 range (NEL too) and the
  bidi overrides the same way always, terminal or not (`encoding/json` escapes
  only C0); the value decodes unchanged.

### `json`

```json
{
  "schemaVersion": "1.0",
  "status": "ok",
  "command": "version",
  "server": null,
  "database": null,
  "durationMs": 0,
  "rowsAffected": null,
  "outFile": null,
  "data": {
    "version": "v1.1.0",
    "commit": "72a0e3c",
    "cliSchema": "1.0"
  },
  "resultSets": [],
  "messages": [],
  "warnings": [],
  "errors": []
}
```

- Keys always appear in this order, and every key is always present (`null` or
  `[]`) — except `data`, which appears only for a record answer, its fields in
  the command's fixed order. A `data` value is a string, or `null` where the
  command says so (`object definition` of an encrypted module).
- `rowsAffected` is the sum of the DML row counts the server reported, `null`
  when it reported none; `outFile` the `--out-file` written, else `null`.
- An error is `{"code", "message", "hint"}`; a message `{"type", "text"}`; a
  warning a string. An error with a SQL Server error behind it is `{"code",
  "sqlErrorNumber", "severity", "state", "line", "procedure", "message",
  "hint"}` (`procedure` `null` outside a module).
- A result set is `{"name", "columns": [{"name", "type", "nullable"}], "rows",
  "rowCount", "totalRowCount", "truncated", "truncatedBy", "rowsAffected"}`.
  `name` says what a command's fixed set holds (`object describe`'s
  `columns`, `keys`, …); `null` for a script's sets.
  `rowCount` is the rows in this output, `totalRowCount` the rows the server
  returned; `truncatedBy` is `max-rows` or `max-output-bytes` (the last limit
  that removed rows), `null` when whole. With `--out-file` the rows are in the
  file and `rows` is `[]`.
- A cell is typed by its column's SQL type: `int`, `bigint`, `smallint`,
  `tinyint`, `real`, `float` a number (an integer beyond ±2^53−1 is a string,
  as a parser would round it); `bit` `true`/`false`; NULL `null`;
  everything else — `decimal`, `numeric` and `money` included, which most
  parsers would round as a float — the grid's text as a string. A column of
  type `json` (`xevent capture`'s `data`) holds a document, written as a
  JSON value and never cut by `--max-col-width`; other formats show its
  text.
- Two-space indent, no HTML escaping, one trailing newline.
- `schemaVersion` (also `gossms version`'s `cliSchema`) changes only when the
  structure breaks compatibility.

A usage error is rendered in the format the raw command line asks for
(`-o json`), although parsing failed.

### `jsonl`

One JSON object per line, written as the rows arrive:

```text
{"_resultSet":{"index":1,"name":null,"columns":[{"name":"id","key":"id","type":"int","nullable":false}]}}
{"id":1}
{"id":2}
{"_summary":{"schemaVersion":"1.0","status":"ok",…,"resultSets":[{"name":null,"columns":[…],"rowCount":2,"totalRowCount":2,"truncated":false,"truncatedBy":null,"rowsAffected":null}],…}}
```

- Each set starts with a `_resultSet` line; each row is an object keyed by
  column, its values typed as in `json`. A key is the column name; a nameless
  column is `column<n>`, and a duplicate (or a name that would read as
  `_resultSet`/`_summary`) gets `_<n>` appended, `n` its 1-based position —
  the `_resultSet` line maps every name to its key.
- The last line is `_summary`: the `json` envelope with each set's rows left
  out. It is always written, also on an error or a cancel.

### `csv` and `tsv`

Rows only on stdout, written by the TUI's Results To File writer: RFC 4180,
NULL an empty field, the empty string `""` (`docs/decisions.md` § SQL NULL in
results), every set (header row, then rows) separated by a blank line. TSV is
the same with a tab, quoting a field that holds a tab, quote or line break.
Cells are never clipped. Bytes are kept exactly, except that stdout on a
terminal spells control characters out as in `text`; `--out-file` and a pipe
keep every byte. Everything else — the header block, each set's
marker and truncation note, messages, warnings, errors — goes to **stderr** as
the text format's summary, on success too; the exit code carries the status. That stderr summary honours `--no-messages`.

`--csv-neutralize-formulas` (off by default) guards a file meant for a
spreadsheet against formula injection: a text cell, header included,
starting with `=`, `+`, `-`, `@`, a tab or a carriage return gets a leading
`'` (OWASP's rule), which Excel and LibreOffice hide. A numeric column (int,
bigint, smallint, tinyint, real, float, decimal, numeric, money,
smallmoney) is exempt, so `-5` stays a number. It applies to stdout and to a
`.csv`/`.tsv` `--out-file`. Off keeps the bytes lossless, which `data import`
relies on; on, `data import` reads the `'` back as part of the value
(`docs/decisions.md` § CSV/TSV formula neutralization).

### `markdown`

The text envelope with each set as a GitHub table, after a blank line: `|`
and `\` escaped, `&`, `<` and `>` as `&amp;`, `&lt;` and `&gt;` (GitHub
renders HTML in a cell, so an `xml` value would otherwise vanish), line
breaks as `<br>` — the only markup a cell holds, so a value containing the
text `<br>` reads `&lt;br&gt;`. The inline-Markdown characters
`` ` `` `*` `_` `[` `]` `!` `~` are backslash-escaped, so a value cannot
render as an image, a link, emphasis or code once posted; the cost is that
the raw source reads `order\_id` for a column named `order_id`. Read raw,
the source shows the entities and escapes.
`--no-headers` does not apply (a GitHub table needs its header row).

### Limits

Rows past a limit are dropped from the output, never from the run: the whole
script runs, and `totalRowCount` stays exact.

- **`--max-rows n`** keeps each set's first `n` rows on stdout and counts the
  rest. The rows kept are held in memory until the command ends, so `0` on a
  large result holds every row; `--out-file` and `-o jsonl` keep none.
  `NOTE: Output truncated by --max-rows 200. Use --max-rows 0 or --out-file to
  get all rows.`
- **`--max-col-width n`** cuts a cell to `n` characters (Unicode code points)
  and marks the rest: `…[+12,345 chars]`. A cell is cut only when that saves
  more characters than the marker adds, so a cut cell is always shorter than
  the whole one and a cell up to about `n + 12` characters is kept whole. Text, markdown, json and jsonl only;
  csv, tsv and `--out-file` are lossless. A typed number or bit is never cut.
- **`--max-output-bytes n`** caps stdout. Text, json, markdown, csv and tsv
  drop whole trailing rows — the last set's first — until the document fits,
  so JSON is never cut inside a value; `NOTE: Output truncated by
  --max-output-bytes …`. If even no rows fit (a huge message), the rowless
  document is written anyway, with a warning. `jsonl` stops writing rows at
  the cap; its `_summary` line is exempt.

### `--out-file`

`--out-file <path>` writes every row — no row, column-width or byte limit — to
the file, in the format its extension names: `.csv`, `.tsv`, `.jsonl` (rows,
then the summary line), `.json`, `.md`, `.txt` (the whole envelope); anything
else is a usage error. `--null-text`, `--no-headers` and `--no-messages` apply
as on stdout. stdout gets the summary in the `-o` format, its sets with no rows
and `outFile` naming the path.

- It is checked before the command runs: an unknown extension, a directory, or
  an existing file without `--force` is `USAGE_ERROR` (never a prompt).
- The rows go to a temporary file beside the target, renamed over it only when
  the command succeeds. On an error or a cancel the destination is left as it
  was, and a warning says so.
- A `.json`, `.md` or `.txt` file is rendered at the end, so its rows are held
  in memory; prefer `.csv`, `.tsv` or `.jsonl` for large results.

## Exit codes

| Code | Name | Meaning |
|---|---|---|
| 0 | `OK` | Success (output may still be truncated; check `truncated`) |
| 1 | `GENERAL_ERROR` | Unexpected or internal error (a recovered panic: stack on stderr under `--verbose`) |
| 2 | `USAGE_ERROR` | Invalid or unknown arguments |
| 3 | `CONNECTION_FAILED` | Server unreachable, TLS or network error |
| 4 | `AUTH_FAILED` | Login failed or credentials are missing |
| 5 | `SQL_ERROR` | The server returned an error (severity 11 or higher) |
| 6 | `TIMEOUT` | Command or connect timeout |
| 7 | `BLOCKED` | Refused by the safety model or a missing `--confirm` |
| 8 | `NOT_FOUND` | Profile, database or object does not exist |
| 9 | `PERMISSION_DENIED` | The login lacks the required permission |
| 10 | `PARTIAL` | Some batches succeeded and some failed |
| 11 | `UNSUPPORTED` | The server's version or edition does not support the operation |
| 130 | `CANCELLED` | Ctrl+C or SIGINT |

All are defined now so a caller's handling never depends on the phase it met;
today's commands produce every one, 11 (`UNSUPPORTED`) only where a catalog
read refuses the server's version. The table is `output.ExitCodes`, the one
place a code's number is spelled.

**Ctrl+C** (also on Windows) cancels the running command's context: the result
is `CANCELLED`, exit `130`, whatever error the command itself returned. A
second Ctrl+C kills the process.

## Commands

| Command | Answer |
|---|---|
| `version` | Record: `version`, `commit`, `built`, `platform`, `license`, `gosmo` — the fields `gossms --version` prints — plus `cliSchema` |
| `help [<group>] [<command>...]` | Help text (§ Help) |
| `agent guide [--brief] [--topic <topic>] [-p <profile>] [connection options]` | The manual for AI agents, outside the envelope (§ Agent guide) |
| `agent schema [<group>] [<command>...]` | The command catalog as JSON, outside the envelope (§ Agent schema) |
| `agent context [--target-database <name>] [-p <profile>] [connection options]` | Connects (§ Connecting). Header `DATABASE` is the connection's. Record: `profile` (null ad hoc), `serverName`, `productVersion`, `majorVersion`, `edition`, `login`, `isSysadmin` (null when the server permissions were not probed), `database`, `databaseRoles` (the fixed roles held there, comma-separated), `targetDatabase` (`--target-database` in its catalog spelling, else the connection's database), `defaultAllow` (`read`), `maxAllow` (the ceiling `--allow` cannot pass; `admin` ad hoc), `maxAllowSource` (`profile`, `default` — the profile sets none —, or ad hoc). Named sets — `databases`: `name`, `state`, `accessible` (HAS_DBACCESS: false for a database not ONLINE, whoever asks; NULL when the server does not say), `is_system`; `missing_permissions`: `permission`, `scope` (`server`, or `database [name]`), `commands`, `effect` — each permission a command needs that the login is known to lack (an alternative granted counts: 2022's VIEW SERVER/DATABASE PERFORMANCE STATE, CREATE/ALTER ANY DATABASE or CREATE DATABASE in master for the files' visibility, CREATE DATABASE in master for `db create`/`maint restore`; for `server log` and `server traceflag on/off`, membership in securityadmin or sysadmin; for the `job` commands, sysadmin or a role in msdb — SQLAgentUserRole, SQLAgentReaderRole, SQLAgentOperatorRole — probed in msdb for a login that is not sysadmin, a warning when msdb cannot be probed or opened); one the server answers nothing for is left out. The rows of `db set`, `db scoped-config set`, `maint backup` and `maint checkdb`, which act on a `<database>` argument, answer for `--target-database` (missing: `NOT_FOUND`, exit 8; one the login cannot open lists none of them, with a warning); every other database row answers for the connection's database. IMPERSONATE ANY LOGIN (`security permissions --effective`) is listed when denied, though IMPERSONATE on one principal, or db_owner for a user, still lets `--effective` reach it. The table rights the `data` commands need (SELECT; INSERT, and ALTER for `--truncate-first`) are not listed: the database-scope probe reads 0 for a login granted them per schema or table, so a 0 is no known lack — their help states them, and the server's refusal is exit 9; `profiles`: `name`, `server`, `database`, `max_allow`. A probe or read that fails is a warning, not an error |
| `profile list [--all]` | Set: `name`, `kind` (`profile`, or `recent` with `--all`), `server`, `port` (NULL when not set), `database`, `auth` (the `--auth` spelling), `user`, `max_allow` (NULL for a recent connection), `password` (`saved`, `none`, `unreadable`). Profiles sorted by name, then recent connections most recent first. An empty list carries a message saying how to make a profile |
| `profile show <name>` | Record: `name`, `kind`, `generatedName`, `server`, `port`, `database`, `auth`, `user`, `tenantId`, `clientId`, `encrypt`, `trustServerCertificate`, `hostNameInCertificate`, `extraProperties` (keys only — a value may be a secret), `maxAllow`, `password`. A password that cannot be opened adds a warning |
| `profile test <name> [connection options]` | Connects (§ Connecting). Header `SERVER`/`DATABASE` name the target, also on failure. Record: `profile`, `serverName`, `productVersion`, `productLevel`, `edition`, `platform`, `login`, `connectedDatabase` (the header's `DATABASE` is the one asked for), `auth`, `passwordSource` (`profile`, `env:<VAR>`, `stdin`, `none`), `maxAllow`, `latencyMs` (the whole connect). A dropped saved password adds a warning |
| `db list [-p <profile>] [connection options] [--include-system] [--state <state>]` | Set, by name: `name`, `database_id`, `state`, `recovery_model`, `compatibility_level`, `collation` (NULL for a database not ONLINE), `read_only`, `size_mb`, `data_mb`, `log_mb`, `created`, `is_system`, `snapshot_of` (the source's name; NULL for a database that is not a snapshot). System databases — the four built-ins and a replication distribution database — only with `--include-system`; snapshots are listed. Sizes are allocated file sizes from `sys.master_files`, so they answer in any state (tempdb's are its startup sizes); NULL where the login cannot see the files (VIEW ANY DEFINITION), and a failed size read is a warning, not an error. `--state` is `state_desc` lower-cased |
| `db info <name> [-p <profile>] [connection options]` | Header `DATABASE` is `<name>`. Record: `name`, `databaseId`, `state`, `recoveryModel`, `compatibilityLevel`, `collation`, `catalogCollation`, `readOnly`, `created`, `isSystem`, `isDistributor`, `snapshotOf`, `sizeMb`, `dataMb`, `logMb`, `dataUnallocatedMb`, `logAvailableMb`, then the `ALTER DATABASE SET` options: `owner`, `userAccess`, `pageVerify`, `containment`, `snapshotIsolation`, `readCommittedSnapshot`, `autoClose`, `autoShrink`, `autoCreateStats`, `autoUpdateStats`, `autoUpdateStatsAsync`, `parameterization`, `isTrustworthy`, `dbChaining`, `isBrokerEnabled`, `isEncrypted`, `delayedDurability`, `targetRecoveryTimeSeconds`, `acceleratedDatabaseRecovery`, `isLedger`. A part that could not be read is empty with a warning saying why — the space-used pair needs the database ONLINE and enterable; the rest answers from the server catalog in any state. An unknown database is `NOT_FOUND`, exit 8 |
| `db files <name>\|--all [--type data\|log\|filestream\|fulltext] [--filegroup <fg>] [--sort-by name\|size\|used\|free-pct] [--max-free-pct <n>] [--unit kb\|mb\|gb] [-p <profile>] [connection options]` | Set, database then `file_id` order: `database` (with `--all`), `logical_name`, `type`, `filegroup`, `physical_path`, `size_<u>`, `used_<u>`, `free_<u>`, `free_pct`, `growth` (`10 %`, `none`, or a size: KB under `--unit kb`, else MB), `max_size_<u>` (text: `unlimited`, or a size), `volume_free_pct`. Read inside the database (`sys.database_files`, `FILEPROPERTY`), so tempdb's sizes are current; one it cannot read inside is listed from `sys.master_files` (§ Storage). A FILESTREAM or full-text container's used, free, growth and max size are NULL. A snapshot lists its own sparse files. `--max-free-pct` (0–100) keeps files whose free % is known and at most it. `volume_free_pct` needs VIEW SERVER STATE (NULL with a warning without) |
| `db space <name>\|--all [--unit kb\|mb\|gb] [-p <profile>] [connection options]` | Set, one row per database: `database`, `total_<u>`, `data_size_<u>`, `data_used_<u>`, `unallocated_<u>`, `reserved_<u>`, `data_<u>`, `index_<u>`, `unused_<u>` — `sp_spaceused`'s figures and arithmetic, equal to its output in KB — then `log_size_<u>`, `log_used_<u>`, `log_used_pct` from `sys.dm_db_log_space_usage` (as `db log-usage` shows them; NULL with one warning without VIEW SERVER STATE). A snapshot shows its source's figures as of creation, log NULL, with a warning |
| `db log-usage <name>\|--all [--unit kb\|mb\|gb] [-p <profile>] [connection options]` | Set, one row per database: `database`, `log_size_<u>`, `log_used_<u>`, `log_used_pct` (`sys.dm_db_log_space_usage`'s), `log_reuse_wait_desc`, `vlf_count`, `vlf_active` (`sys.dm_db_log_info`, from 2016 SP2; NULL with a warning before). Without VIEW SERVER STATE: `PERMISSION_DENIED`, exit 9. `--all` skips snapshots (no log); a named snapshot is `NOT_FOUND`, exit 8 |
| `db table-sizes <name> [--top <n>] [--schema <s>] [--sort-by reserved\|rows\|data\|index\|unused] [--unit kb\|mb\|gb] [-p <profile>] [connection options]` | Set, largest first (default `reserved`; schema, then name break ties): `schema`, `table`, `rows`, `reserved_<u>`, `data_<u>`, `index_<u>`, `unused_<u>` — each row equal to `EXEC sp_spaceused 'schema.table'` in KB, internal tables (XML, spatial, full-text indexes) included. `--top` default 20, 0 for every table (a cut, not a truncation). Needs no VIEW DATABASE STATE. A memory-optimized table's sizes are NULL with a warning |
| `db set <name> --option <KEY=VALUE>... [--timeout <sec>] [--rollback-immediate --confirm <name>] --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin`, gated as `config set`. Header `DATABASE` is `<name>` (not on the server: exit 8). One `ALTER DATABASE … SET` per `--option`, in the order given, through gosmo: `RECOVERY=FULL\|SIMPLE\|BULK_LOGGED` (`SetRecoveryModel`), `COMPATIBILITY_LEVEL=<n>` (`SetCompatibilityLevel`; 100 up to the server's major × 10, steps of 10 — Azure and an unread version are left to the server), `READ_ONLY=ON\|OFF` (`SetReadOnly`), `QUERY_STORE=ON\|READ_WRITE\|READ_ONLY\|OFF` (`ON` is `READ_WRITE`; the Query Store options read are re-sent with the new state, so nothing else changes), and `SetDatabaseOption`'s 21: `PAGE_VERIFY=CHECKSUM\|TORN_PAGE_DETECTION\|NONE`, `CURSOR_DEFAULT=LOCAL\|GLOBAL`, `CONTAINMENT=NONE\|PARTIAL`, the rest `ON\|OFF`. Keys and values ignore case; an unknown key (the hint lists them), a value the key does not take, a key given twice or a level above the server's is exit 2 before anything runs. No transaction (ALTER DATABASE cannot run in one): the first failure stops the run, the changes before it stay, the `change` set shows every key with its `after`, a warning names those not attempted, exit 5. `READ_COMMITTED_SNAPSHOT`, `CONTAINMENT` and `READ_ONLY` need the database to themselves and wait for its other sessions, bounded by `--timeout` (default 60, 0 none; `TIMEOUT`, exit 6, the hint naming `--rollback-immediate`); `--rollback-immediate` (only with one of them, else exit 2) sends `WITH ROLLBACK IMMEDIATE` to those and needs `--confirm` equal to `<name>` as given (`BLOCKED`, exit 7, without — §6.3); `--confirm` alone is exit 2. Needs ALTER on the database (Msg 5011: `PERMISSION_DENIED`, exit 9). `--dry-run`: `dryRun: "true"`, `tsql`; set `planned_change`: `option`, `current`, `new` (a warning for a key that would wait). A run: `dryRun: "false"`; set `change`: `option`, `before`, `requested`, `after`, from `sys.databases` (+ `sys.database_query_store_options`) read before and after — values spelled as the statement takes them; an `after` that is not the `requested`, and Query Store's actual state differing from the desired one, are warnings. `USER_ACCESS`, `OFFLINE`, `ONLINE` are not offered |
| `db create <name> [--collation <c>] [--recovery simple\|full\|bulk-logged] [--compat <n>] --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin` (`query run` classes `CREATE DATABASE` so too), gated as `config set`. gosmo `CreateDatabase`: `CREATE DATABASE [<name>] [COLLATE <c>]`, the files model's at the instance's default paths, then `ALTER DATABASE … SET RECOVERY` and `SET COMPATIBILITY_LEVEL` for the options given — not one transaction (CREATE DATABASE cannot run in one): when a `SET` fails the database stays, the record shows it, a warning says so, exit 5. A name already in `sys.databases` (any case, snapshots included) is exit 2 before anything runs; `--compat` is 100 up to the server's major × 10, steps of 10, else exit 2 (Azure and an unread version left to the server). Without CREATE DATABASE / CREATE ANY DATABASE (Msg 262): `PERMISSION_DENIED`, exit 9. Record: `name`, `state`, `recoveryModel`, `compatibilityLevel`, `collation`, `dryRun` — on a real run read back from `sys.databases` (header `DATABASE` is `<name>`; a value other than the one asked for is a warning); on `--dry-run` what the database would be (`state` null; model's recovery model and level, the server's collation, unless given) and `tsql` |
| `db drop <name> --confirm <name> [--close-connections] --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin`, gated as `config set`. `--confirm` must equal `<name>` exactly as given, else `BLOCKED`, exit 7, before connecting (§6.3; a dry run too). Header `DATABASE` is `<name>` (not on the server: exit 8). Refused before anything is sent: a system database or a replication distribution database (`BLOCKED`, 7); the connection's own database (exit 2: connect with `-d master`); a database in an availability group (7, the hint naming the group's `REMOVE DATABASE`; read only when HADR is enabled); a database with snapshots (7, naming them — `db drop` drops a snapshot like any database). Record, read before the drop: `name`, `databaseId`, `state`, `recoveryModel`, `sizeMb` (`sys.master_files`), `lastFullBackup` (msdb's last full backup, copy-only included; null when none, with a warning, and for a snapshot), `closeConnections`, `dryRun` (+ `tsql`); a real run adds `dropped` (`sys.databases` no longer holds the name). A database not ONLINE is a warning: SQL Server deletes the files of an ONLINE database only. gosmo `Database.Drop`, from master: without `--close-connections` a database in use is Msg 3702 (the server waits ~20 s first), `BLOCKED`, 7, the hint naming `--close-connections`; with it, `SET SINGLE_USER WITH ROLLBACK IMMEDIATE` and the `DROP` in one batch, which disconnects the database's sessions and rolls back their open transactions (put back to its access mode if the drop then fails). Msg 3709 (a snapshot made since) and 3752 (joined to an availability group) are `BLOCKED` too. Without CONTROL on the database / ALTER ANY DATABASE (Msg 3701): `PERMISSION_DENIED`, exit 9 |
| `db scoped-config list <name> [-p <profile>] [connection options]` | Header `DATABASE` is `<name>`. Set, by name: `name`, `value`, `value_for_secondary`, `is_default`, `type` — `sys.database_scoped_configurations` read inside the database, values as the view holds them, as text: a switch (`type` `bit`) reads `1`/`0`, a number its digits, a keyword (`nvarchar`) the keyword. `value_for_secondary` is NULL where readable secondaries use the primary's value; `is_default` is NULL on 2016 (no `is_value_default`). The database must be ONLINE (exit 8) and the login need a user in it (exit 9), as `db table-sizes` |
| `db scoped-config get <name> <setting>... [-p <profile>] [connection options]` | The list's row for each setting, in the order given (a repeat once); a name ignores case, an unknown one is `NOT_FOUND`, exit 8, the hint naming up to 3 that contain it |
| `db scoped-config set <name> <setting> <value> [--for-secondary] --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin`, gated as `config set`. `ALTER DATABASE SCOPED CONFIGURATION [FOR SECONDARY] SET <setting> = <value>` inside the database (gosmo `SetDatabaseScopedConfig`). The value is checked against the setting's `type` before anything runs (exit 2): a switch takes `ON`/`OFF` (`1`/`0` are sent as `ON`/`OFF` — the statement refuses a number there, Msg 102), a number a whole number ≥ 0 (its range is the server's: Msg 12108, exit 5), a keyword letters, digits and `_` (a quoted value — a URL — is not supported). `PRIMARY` only with `--for-secondary` (the server's Msg 12109 otherwise), making secondaries follow the primary. `--for-secondary` is accepted for a database in no availability group (stored, used once it is a readable secondary); a setting with no secondary value is Msg 12110, exit 5, with a hint. Needs ALTER ANY DATABASE SCOPED CONFIGURATION (Msg 15247: `PERMISSION_DENIED`, exit 9); on a readable secondary the database is read-only (Msg 3906, exit 5; the hint sends the change to the primary). `--dry-run`: record `dryRun: "true"`, `tsql` (`USE` + the statement); set `planned_change`: `name`, `replica` (`primary`\|`secondary`), `current`, `new`. A run: record `dryRun: "false"`; set `change`, from the view read before and after: `name`, `replica`, `before`, `requested`, `after`. Both sets spell values as the statement does (`ON`/`OFF`, `PRIMARY` for a NULL secondary value); an `after` that is not the `requested` is a warning |
| `server info [-p <profile>] [connection options]` | Record: `serverName`, `productVersion`, `majorVersion`, `edition` (as `agent context`), `productLevel`, `engineEdition`, `platform` (null when `@@VERSION` names none), `collation`, `isClustered`, `isHadrEnabled`, `startTime` (the server's local wall clock, no zone), `uptimeSeconds` (by the server's clock), `logicalCpus`, `numaNodes`, `physicalMemoryMb`, `defaultDataPath`, `defaultLogPath`, `defaultBackupPath`. `startTime` through `physicalMemoryMb` need VIEW SERVER STATE (2022+: VIEW SERVER PERFORMANCE STATE): without it they are null with one warning, exit 0 |
| `server memory [-p <profile>] [connection options]` | Named sets — `memory`, one row: `physical_mb`, `available_os_mb` (`sys.dm_os_sys_memory`), `max_server_memory_mb`, `min_server_memory_mb` (the running values), `committed_mb`, `target_mb` (Memory Manager's Total and Target Server Memory), `page_life_expectancy_s` (Buffer Manager's, instance-wide), `memory_grants_pending` (both null when the server does not publish the counter); `clerks`: `clerk`, `size_mb`, the 10 clerk types holding the most, largest first. Warnings: max server memory unlimited, available OS memory under 5 % of physical, memory grants pending. Without VIEW SERVER STATE: `PERMISSION_DENIED`, exit 9 |
| `server traceflag list [-p <profile>] [connection options]` | Set, by flag: `flag`, `global`, `session` — every trace flag on now (`DBCC TRACESTATUS(-1)`, which any login may run). A startup flag (`-T`) shows as `global`, the DBCC does not tell them apart; `session` is this command's own session, so 0 for another session's flag. None on is an empty set |
| `server traceflag on <flag>... --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin`, gated as `config set`. `DBCC TRACEON(<flag>, -1)` for each flag in order (a repeat once): always global, since a session flag would die with the command's connection — there is no `--global`. A flag that is not a positive whole number is exit 2 before connecting; the upper bound is the server's (Msg 2560, exit 5, with a hint; 17698 on 17). Needs sysadmin: Msg 2571 is `PERMISSION_DENIED`, exit 9. `--dry-run`: record `dryRun: "true"`, `tsql`; set `planned_change`: `flag`, `current`, `new`. A run: record `dryRun: "false"`; set `change`, from `TRACESTATUS` read before and after: `flag`, `before`, `requested`, `after`. The first refused flag stops the run (exit 5) with the `change` set still read back. Warnings: the flag is lost at restart (a lasting one is a startup parameter, `-T` or `mssql-conf traceflag`), when one is on; a flag the second read does not show — the server skips a startup-only flag (834) with no error |
| `server traceflag off <flag>... --allow admin [--dry-run] [-p <profile>] [connection options]` | `DBCC TRACEOFF(<flag>, -1)`; otherwise as `traceflag on`. A flag still on afterwards is a warning; one set at startup comes back at the next restart |
| `server log [--lines <n>] [--search <text>]... [--since <time>] [--archive <n>] [--agent] [-p <profile>] [connection options]` | Set, oldest first: `date` (the server's local time, no zone: the log records none), `process` (`level` with `--agent`: 1 error, 2 warning, 3 information), `text` — one log file read by `xp_readerrorlog`, filtered on the server. `--search` (up to twice) keeps entries holding the text, case-insensitively, both when given twice (AND). `--since` is `YYYY-MM-DD[THH:MM[:SS]]` in the server's local time; a `Z` or an offset is exit 2. `--lines` keeps the last *n* matching entries (default 100, 0 for all). `--archive` picks the file (0 current, 1 the one before…), one per run: a `--since` before the file's start needs a higher one; an archive the server does not keep is exit 8, the hint naming the range. A sysadmin reads through `xp_readerrorlog`; any other login through `sp_readerrorlog` (gosmo falls back on the refusal), which needs securityadmin, VIEW SERVER STATE or (2022 on) VIEW ANY ERROR LOG — else exit 9 — and reads the whole file before `--since` applies |
| `server volumes [--unit kb\|mb\|gb] [-p <profile>] [connection options]` | Set, by volume: `volume` (mount point, else OS label, else the lowest file path), `total_<u>`, `free_<u>`, `free_pct`, `db_files` — every volume holding a database file of any database (`sys.master_files` × `sys.dm_os_volume_stats`). Implausible figures (total 0, free over total) are left out with a warning. Without VIEW SERVER STATE: `PERMISSION_DENIED`, exit 9 |
| `server config list [--name <text>] [--non-default] [--advanced] [-p <profile>] [connection options]` | Set, by name (case-insensitive): `name`, `alias` (the short name `config get` takes; NULL for none), `configured` (`value`), `running` (`value_in_use`), `default`, `min`, `max`, `dynamic`, `advanced` — every `sys.configurations` row, advanced ones whatever `show advanced options` is. `default` is the engine's default on the server's major (gosmo's table, from Microsoft's `sp_configure` reference), not what Setup or `mssql-conf` writes; NULL where gosmo has none (an option a CU added, Azure), with one warning naming them (the engine-written `version high/low part of SQL Server` aside). `--name` contains, case-insensitive, no wildcards; `--advanced` keeps advanced options; `--non-default` keeps those whose **configured** value differs from the default (min server memory configured 0 runs as 16 and is not listed), leaving out an option with no default |
| `server config get <name>... [-p <profile>] [connection options]` | `config list`'s set for each setting named, in the order given (a repeat once). A name is an alias — `maxdop`, `cost-threshold`, `max-memory`, `min-memory`, `adhoc`, `backup-compression`, `backup-checksum`, `remote-dac`, `clr`, `xp-cmdshell`, `contained-auth`, `blocked-threshold` — or a full `sys.configurations` name, both case-insensitive; anything else is `NOT_FOUND`, exit 8, the hint naming up to 3 names or aliases containing it. Record (context): `logicalCpus`, `numaNodes`, `logicalCpusPerNumaNode` (two decimals when uneven) for MAXDOP and cost threshold; `physicalMemoryMb`, `committedMemoryMb` (Total Server Memory) for max/min server memory; none for other settings. Without VIEW SERVER STATE they are null with one warning, exit 0 |
| `server config set <name> <value> [<name> <value>…] --allow admin [--dry-run] [--accept-risk] [--override] [-p <profile>] [connection options]` | Class `admin` (as `traceflag on/off`; every other `server` command is `read`): refused before connecting without `--allow admin`, `--dry-run` included (BLOCKED, exit 7, record `detectedClass`, `allowedClass`). A name as in `config get`. A value is a whole number in the option's unit; an option whose name ends `(MB)` also takes `MB`/`GB`/`TB`, one ending `(KB)` `KB`/`MB` (case-insensitive; `1.5GB` = 1536, `1.3MB` is refused). Exit 2 before anything runs: an odd argument count, a setting named twice, a unit elsewhere, a value outside `min`–`max` (the option's default aside: a self-configuring option's 0 lies below its reported minimum). Blocked (exit 7) unless `--accept-risk`: max or min server memory above physical memory, max below min server memory (values set in the same call count), MAXDOP above the logical CPUs, and any of these when the figure is unreadable (no VIEW SERVER STATE); a value equal to the default never is. All changes go in one `gosmo` `ApplyConfiguration` batch (`show advanced options` enabled only when needed and restored; one `RECONFIGURE`, `WITH OVERRIDE` under `--override`). Needs ALTER SETTINGS (Msg 15247: `PERMISSION_DENIED`, exit 9). `--dry-run`: record `dryRun: "true"`, `tsql` (the batch, verbatim); set `planned_change`: `name`, `current`, `new`, `dynamic`, `advanced`, `enables_show_advanced` (whether the batch's first step fires here). A run: record `dryRun: "false"`; set `change`, read back from `sys.configurations`: `name`, `before`, `requested`, `after_configured`, `after_running`, `restart_required` (running ≠ configured; min server memory 0 running 16 aside). Warnings: new max server memory below committed memory, a value waiting for a restart, a value not taken. A failed batch is exit 5 with the `change` set still read back; a refused `RECONFIGURE` leaves every change configured but not running — pending for the next `RECONFIGURE` — and the hint says so |
| `server config reset <name>... --allow admin [--dry-run] [--override] [-p <profile>] [connection options]` | `config set` to each setting's `default` (as `config list` shows it; a repeat once). A setting with no default (`default` NULL) is `UNSUPPORTED`, exit 11, hint: use `config set`. Output, gate and blocks as `config set` |
| `object list [-p <profile>] [connection options] [--type <kind>,…] [--schema <s>] [--name <text>] [--include-system]` | Set, by kind (in `--type`'s order: `table`, `view`, `procedure`, `function`, `trigger`, `synonym`, `sequence`, `type`, `schema`), then schema and name, case-insensitively: `schema` (NULL for a schema row), `name`, `type`, `is_system`. The objects of the connection's database (`-d`, or the profile's). `--schema` is equal and `--name` contains, both case-insensitive and without wildcards (Object Explorer's filter); a schema row matches either by its own name. A trigger is a table's or view's DML trigger; a type is an alias, table or CLR type. Without `--include-system`, what SQL Server ships is left out: system tables, the `sys` and `INFORMATION_SCHEMA` schemas' views, the `sys` schema's procedures, functions and CLR types (geography, geometry, hierarchyid), and the system schemas (guest, INFORMATION_SCHEMA, sys, the fixed roles') |
| `object search <text> [-p <profile>] [connection options] [--in name\|definition\|column]` | Set: `schema`, `name`, `type`, and with `--in column` `column`, `data_type`. Case-insensitive, `%`/`_`/`[` literal. `name` (default): tables, views, procedures, functions and triggers whose name contains the text. `definition`: the modules whose T-SQL contains it — an encrypted or CLR module has none. `column`: the columns of tables and views whose name contains it. Empty text is a usage error |
| `object describe <object> [-p <profile>] [connection options]` | `<object>` is `schema.name`, a name alone when one schema has it (two or more: usage error listing them; none: `NOT_FOUND` with similar names), or `database.schema.name` for the connection's own database. A system base table (`sys.sysschobjs`, type `system_table`), which SQL Server exposes only over the dedicated admin connection, is a usage error here and in every command that reads a table (`object indexes`/`stats`, the `data` commands, `maint index-rebuild`/`update-stats`). Record: `schema`, `name`, `type` (the kind word, or the `type_desc` lower-cased for a kind without a folder: `primary_key_constraint`), `typeDesc`, `objectId`, `created`, `modified`, `parent` (a trigger's or constraint's table), then per kind — table `rowCount` (from partition metadata); view `isSchemaBound`; function `returns` (the type, or `TABLE`); trigger `isEnabled`, `events`; synonym `baseObject`; sequence `dataType`, `startValue`, `increment`, `minValue`, `maxValue`, `isCycling`, `cache`, `currentValue`. Named sets — table: `columns`, `keys`, `indexes`, `check_constraints`, `triggers`; view: `columns`, `indexes`, `triggers`; procedure or function: `parameters`. `columns`: `column_id`, `name`, `data_type`, `nullable`, `identity` (`IDENTITY(seed,increment)`; a view's column `IDENTITY`), `computed` (the expression, `PERSISTED` marked), `default`, `collation`, `primary_key`. `keys`: the primary key, unique constraints, then foreign keys — `name`, `type`, `columns`, `references` (`[schema].[table] (cols)`), `on_delete`, `on_update`, `disabled`, `not_trusted`. `indexes`: `name`, `type`, `unique`, `primary_key`, `key_columns` (`DESC` marked), `included_columns`, `filter`, `disabled`. `check_constraints`: `name`, `column` (NULL table-level), `definition`, `disabled`, `not_trusted`. `triggers`: `name`, `enabled`, `events`. `parameters`: `ordinal`, `name`, `data_type`, `is_output`, `has_default` (NULL for a T-SQL module: the catalog records defaults only for CLR ones). A computed, default or check expression the login cannot see (no VIEW DEFINITION) is NULL, counted in a warning; a user-defined type it holds no permission on reads as its base system type (`nvarchar(25)`, empty for a CLR type), counted in a warning — also in `parameters`, `returns`, a sequence's `dataType` and `object search --in column`. A filtered index whose filter the login cannot see has `filter` NULL — as an unfiltered index has — and a warning naming it |
| `object definition <object> [-p <profile>] [connection options]` | `<object>` as for `describe`. Record: `schema`, `name`, `type`, `definition` — the module's T-SQL as stored, multi-line (§ `text`). A view, procedure, function or DML trigger; any other kind is a usage error, exit 2. An encrypted module (or one the login lacks VIEW DEFINITION on) and a CLR module have `definition` null and a warning, exit 0. The stored text, not a generated script |
| `object dependencies <object> [--direction uses\|used-by\|both] [--depth n] [-p <profile>] [connection options]` | `<object>` as for `describe`. Record: `schema`, `name`, `type`, `direction` (default `both`), `depth` (default 1, 1–5; outside it a usage error). Set `dependencies`, one row per edge, breadth first, `uses` before `used-by`: `direction`, `level`, `via` (the object at the level before; the root at level 1), `schema`, `name`, `type`, `schema_bound`, `caller_dependent` (an unqualified name resolved as the owner would: its schema, then dbo). An object reached twice is followed once, so a cycle ends; a table's self-reference (its filtered index or statistic) is left out; another database's objects and missing ones are not listed. Needs SELECT on `sys.sql_expression_dependencies`, which `public` lacks and db_datareader and db_owner have: without it, or with a DENY on it, `PERMISSION_DENIED`, exit 9. Without VIEW DEFINITION on the database (db_datareader alone) both reads answer no rows rather than refuse, so an empty set comes with a warning that there may be dependencies the login cannot see, exit 0 |
| `object indexes <object> [--fragmentation limited\|sampled\|detailed] [-p <profile>] [connection options]` | A table or view (any other kind: usage error, exit 2). Record: `schema`, `name`, `type`, `fragmentationMode` with `--fragmentation`. Set `indexes`, index_id order, a heap first (`name` NULL, `type` `HEAP`): `name`, `index_id`, `type`, `unique`, `primary_key`, `key_columns` (`DESC` marked), `included_columns`, `filter`, `disabled`, `hypothetical`, `user_seeks`, `user_scans`, `user_lookups`, `user_updates`, `last_user_seek/scan/lookup/update` (NULL: none since the server started). Without VIEW SERVER STATE (2022+: VIEW SERVER PERFORMANCE STATE) the usage columns are NULL and a warning says so, exit 0. A spatial index and a memory-optimized table's indexes are not tracked by `sys.dm_db_index_usage_stats` at all: their usage columns are NULL and a separate warning names them. `--fragmentation` (off by default: it reads the index) adds `avg_fragmentation_pct`, `page_count`, `fragment_count`, `avg_page_space_used_pct` (NULL in `limited`, which does not read the leaf; all four NULL for the heap). A filter the login cannot see (no VIEW DEFINITION) is NULL, as no filter is, with a warning naming the index |
| `object stats <object> [-p <profile>] [connection options]` | A table or view. Record: `schema`, `name`, `type`. Set `statistics`, by name: `name`, `stats_id`, `columns`, `origin` (`index`, `auto`, `user`), `filter`, `last_updated`, `rows`, `rows_sampled`, `sample_pct`, `steps`, `modification_counter`, `no_recompute`, `incremental`. A statistic never computed, or one the login may not read (`sys.dm_db_stats_properties` needs SELECT on the columns or ownership), has `last_updated` through `modification_counter` NULL, counted in a warning. A filter the login cannot see (no VIEW DEFINITION) is NULL, as no filter is, with a warning naming the statistic |
| `query run` (T-SQL input) `[-p <profile>] [connection options] [run options]` | The script's result sets, then messages; `ROWS_AFFECTED` in the header. `--param` sends it through `sp_executesql` (§ Parameters). A wrapped run (§ Transactions) adds a record: `maxRowsAffected` (with `--max-rows-affected`), `transaction`. A refused script is BLOCKED with the record `detectedClass`, `allowedClass`, `statements`. `--dry-run` answers as `query classify --allow` (§ Running T-SQL) |
| `query parse` (T-SQL input) `[-p <profile>] [connection options] [--timeout <sec>]` | Record: `valid`, `batchCount` (batches checked; a `GO n` batch is parsed once), `detectedClass`; each syntax error is a `SQL_ERROR` with its script line (§ Running T-SQL) |
| `plan estimated` (T-SQL input) `[-p <profile>] [connection options] [--plan-format summary\|tree\|xml] [--top <n>] [--plan-file <path>] [--timeout <sec>]` | Record: `planType` (`estimated`), `detectedClass`, `statementCount`, `planFile` when written; `--plan-format xml` adds the verbatim `planXml`. Named sets per format (§ Execution plans) |
| `plan actual` (T-SQL input) `[-p <profile>] [connection options] [run options but --statistics] [--plan-format summary\|tree\|xml] [--top <n>] [--plan-file <path>]` | Runs the script as `query run` does, under `SET STATISTICS XML ON`. Record: `planType` (`actual`), `detectedClass`, `statementCount`, `planXml`/`planFile` as for `plan estimated`, then a wrapped run's `maxRowsAffected`, `transaction`; `ROWS_AFFECTED` in the header. The format's sets, then `result_sets`: one row per set the script returned, its rows counted, not returned (§ Execution plans). Refused, blocked and `--dry-run` answers as `query run`'s |
| `plan cached <plan_handle> [--statement-start <n>] [--statement-end <n>] [--plan-format summary\|tree\|xml] [--top <n>] [--plan-file <path>] [-p <profile>] [connection options]` | Record: `planType` (`cached`), `planHandle` (`0x`, upper-case hex), `statementStart`, `statementEnd`, `statementCount`, `planXml`/`planFile` as for `plan estimated`; the format's sets, the actual columns NULL (§ Execution plans) |
| `script object <object> [-p <profile>] [connection options] [--as <verb>] [--script-file <path>]` | `<object>` as for `object describe`. Record: `object` (`[schema].[name]`), `type`, `verb`, `script` (verbatim), `scriptFile` when written (§ Scripting) |
| `script db <name> [-p <profile>] [connection options] [--as create\|drop\|drop-and-create] [--objects [--include-permissions]] [--script-file <path>]` | Record: `database`, `verb`, `objects` and `notes` with `--objects`, `script` (verbatim), `scriptFile` when written (§ Scripting) |
| `data top <object> [-p <profile>] [connection options] [--rows <n>] [--columns <list>] [--where <expr>] [--order-by <list>] [--timeout <sec>]` | `<object>` a table or view, as for `object describe`. Record: `object` (`[schema].[name]`), `type`, `tsql` (verbatim: the SELECT sent); then its rows (§ Data) |
| `data count <object> [-p <profile>] [connection options] [--where <expr>] [--approximate] [--timeout <sec>]` | Record: `object`, `type`, `rows` (NULL when the count failed), `method` (`exact`, `approximate`), `tsql` for an exact count (§ Data) |
| `data sample <object> [-p <profile>] [connection options] [--rows <n>] [--columns <list>] [--where <expr>] [--timeout <sec>]` | As `data top`, the rows a random sample (§ Data) |
| `data profile <object> [-p <profile>] [connection options] [--columns <list>] [--where <expr>] [--top-values <n>] [--timeout <sec>]` | Record: `object`, `type`, `tsql` (the aggregate SELECTs, `GO` between); set `columns` (`column type rows nulls null_pct distinct min max min_len max_len`), and with `--top-values` set `top_values` (`column value count`) (§ Data) |
| `data export <object> \| (T-SQL input) --out-file <path> [-p <profile>] [connection options] [--columns <list>] [--where <expr>] [--order-by <list>] [--param …] [--timeout <sec>]` | Every row to `--out-file` (required; format by extension). Record: object form `object`, `type`, `tsql`; T-SQL form `detectedClass`, `statementCount`; each set's `totalRowCount` and `outFile` (§ Data) |
| `data import <table> --in-file <path\|-> [-p <profile>] [connection options] --allow write [--in-format csv\|tsv\|jsonl] [--delimiter <char>] [--encoding <name>] [--no-header [--columns a,b]] [--truncate-first --confirm <table>] [--no-check-constraints] [--fire-triggers] [--tablock] [--dry-run] [--timeout <sec>]` | Bulk-loads the file into the table; `--truncate-first` needs `--allow ddl`. Record: `object`, `type`, `inFile`, `format`, `truncateFirst`, `rows`, `dryRun`, `tsql` (the TRUNCATE, on a dry run); set `columns` (`file_column column type action`) (§ Data) |
| `monitor sessions [--active] [--session-database <db>] [--login <l>] [--program <p>] [--include-system] [-p <profile>] [connection options]` | Set `sessions`, by spid (§ Monitoring): `spid`, `login`, `host`, `program`, `database`, `status`, `command`, `open_tran`, `cpu_ms`, `reads`, `writes`, `logical_reads`, `elapsed_ms`, `blocked_by`, `wait_type`, `wait_ms`, `wait_resource`, `text` |
| `monitor blocking [-p <profile>] [connection options]` | Set `blocking`, in tree order (§ Monitoring): `head`, `depth`, `cycle`, `spid`, `blocked_by`, `wait_type`, `wait_ms`, `wait_resource`, `login`, `host`, `program`, `database`, `open_tran`, `text`. No blocking is an empty set, exit 0 |
| `monitor waits [--top <n>] [--interval <sec>] [--all] [-p <profile>] [connection options]` | Record: `since`, `elapsedMs`. Sets `waits` (`wait_type`, `category`, `waiting_tasks`, `wait_ms`, `signal_ms`, `resource_ms`, `pct`, `avg_ms`) and `categories` (`category`, `waiting_tasks`, `wait_ms`, `signal_ms`, `resource_ms`, `pct`) (§ Monitoring) |
| `monitor top-queries [--by cpu\|reads\|writes\|duration\|executions] [--avg] [--top <n>] [--plan-database <db>] [-p <profile>] [connection options]` | Record: `rankedBy`, `ranking` (`total`, `average`). Set `queries`, highest first: `n`, `database`, `executions`, `cpu_ms`, `avg_cpu_ms`, `duration_ms`, `avg_duration_ms`, `logical_reads`, `avg_logical_reads`, `logical_writes`, `avg_logical_writes`, `last_execution`, `cached_at`, `query_hash`, `plan_handle`, `statement_start`, `statement_end`, `text` (§ Monitoring) |
| `monitor querystore [--report top\|regressed\|variation\|forced\|waits] [--regressed] [--metric <m>] [--stat avg\|max\|min\|stdev\|total] [--since <t>] [--until <t>] [--top <n>] [--min-exec <n>] [--min-regression-pct <n>] [--wait-category <c>] [-p <profile>] [connection options]` | The connection's database. Record: `report`, `from`, `to`, `baselineFrom`/`baselineTo` (regressed), `metric`, `statistic`, `unit`. Set `queries`: `n`, `query_id`, `object`, `executions`, `plans`, `forced_plan_id`, `last_execution`, `value`, + `baseline_value`, `baseline_executions`, `regression`, `regression_pct` (regressed) or `variation` (variation), `text`; `--report waits` puts set `categories` (`category`, `executions`, `value`) first (§ Monitoring) |
| `monitor deadlocks [--since <t>] [--until <t>] [--top <n>] [--deadlock-format summary\|xml] [--deadlock-file <dir>] [-p <profile>] [connection options]` | Record: `source` (`event_file`, `ring_buffer`), `from`, `to` (UTC), `deadlocksInWindow`; `deadlock1`… (verbatim) with `--deadlock-format xml`; `deadlockFile` when written. Set `deadlocks`: `n`, `time_utc`, `victims`, `processes`, `databases`, `objects`; in `summary` set `processes`: `n`, `spid`, `ecid`, `victim`, `login`, `host`, `program`, `database`, `isolation`, `lock_mode`, `wait_resource`, `transaction`, `statement` (§ Monitoring) |
| `monitor kill <spid> --confirm <spid> --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin`. Record: `dryRun`, `tsql` (dry run), `killed`, `ended` (after a real KILL). Set `session`: the target's `monitor sessions` row (§ Monitoring) |
| `xevent sessions [-p <profile>] [connection options]` | Set `sessions`, by name: `name`, `scope` (`server`, `database`), `running`, `startup`, `started`, `dropped_events`, `targets`, `events`, `file` (§ Extended Events) |
| `xevent capture --allow admin [--template <t>] [--duration <sec>] [--max-events <n>] [--session-database <db>] [--login <l>] [--program <p>] [--min-duration-ms <n>] [--dry-run] [-p <profile>] [connection options]` | Class `admin`. Record: `template`, `session`, `durationSeconds`, `dryRun`, `tsql` (dry run), `eventsSeen`, `eventsKept`, `sessionDropped`. Set `events`, oldest first: `time_utc`, `event`, `session_id`, `database`, `login`, `program`, `host`, `duration_ms`, `cpu_ms`, `logical_reads`, `writes`, `row_count`, `result`, `error`, `severity`, `text`, + `data` (type `json`) under `-o jsonl` (§ Extended Events) |
| `security logins list [--include-disabled] [--type sql\|windows\|windows-group\|external\|external-group\|certificate\|asymmetric-key] [-p <profile>] [connection options]` | Set `logins`, by name (server order): `name`, `type` (`type_desc`), `disabled`, `system` (`##…##`), `default_database`, `default_language`, `policy_checked`, `expiration_checked`, `created`, `modified`. Disabled logins only with `--include-disabled`. Without VIEW ANY DEFINITION the login sees itself and the fixed roles: a short list, not an error |
| `security users list [-p <profile>] [connection options]` | The connection database's users (`-d`). Set `users`, by name: `name`, `type`, `login` (the login the SID matches; NULL for none), `login_disabled`, `orphaned` (1: a SQL user with authentication `INSTANCE` and no login; 0: has a login, or needs none; NULL: a Windows user with no login of its own, and every row on Azure SQL Database), `default_schema`, `authentication`, `mapped_to` (certificate or key), `created`, `modified` |
| `security roles list [--scope database\|server] [-p <profile>] [connection options]` | Set `roles`, by name: `name`, `scope`, `fixed`, `owner`, `member_count`, `members` (direct members, comma-separated; a member role not expanded). `--scope` defaults to `database` (the connection's); `server` lists the server roles. `--scope`, not `--server`: that is the connection option |
| `security role-members <role> [--scope database\|server] [-p <profile>] [connection options]` | Record: `role` (catalog spelling), `scope`, `fixedRole`. Set `members`, by name: `name`, `type` (`SERVER_ROLE`/`DATABASE_ROLE` for a nested role, not expanded). A role missing from the scope asked is `NOT_FOUND`, exit 8, the hint naming the other scope when it has a role of that name |
| `security permissions <principal> [--scope database\|server] [--effective] [-p <profile>] [connection options]` | `<principal>`: a user, then a database role, then an application role, of the connection's database; with `--scope server` a login, then a server role. Not found: exit 8, the hint naming the other scope, or the user a login maps to here. Record: `principal`, `principalType`, `scope`, `mode` (`explicit`, `effective`), `memberOf` (direct roles; null for none). Explicit (default): set `permissions` — `class` (`DATABASE`, `SCHEMA`, `TABLE`, `VIEW`, `PROCEDURE`, …, `SERVER`), `schema`, `name`, `column`, `permission`, `state` (`GRANT`, `GRANT_WITH_GRANT_OPTION`, `DENY`): the principal's own entries, securables then columns; what it holds through a role is not among them. `--effective`: set `permissions` — `entity` (`database`, `server`), `permission`: `fn_my_permissions` on the database (or server) under `EXECUTE AS USER`/`LOGIN`, roles and DENY resolved; grants on schemas and objects are not part of it. A role (database, server or application) → exit 2 (SQL Server cannot impersonate one); no IMPERSONATE (Msg 15517/15406) → `PERMISSION_DENIED`, exit 9 |
| `security grant\|deny\|revoke <permission>[,<permission>…] --on <securable> --to <principal>` (revoke: `--from`) `[--columns a,b] [--with-grant-option]` (grant) `[--cascade]` (deny, revoke) `[--grant-option-only]` (revoke) `[--confirm <securable>] --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin`, gated as `config set`. `--confirm` repeats the `--on` value as given, and is needed only when the statement would take the principal's column entries with it (§ Security): `BLOCKED`, exit 7, naming them; confirmed, a warning names them. `<permission>`: one or more words (`VIEW DEFINITION` unquoted works), several comma-separated, upper-cased; one statement each, in order. `--on`: `SERVER` (server scope: the principal is a login or server role; gosmo `Server.ApplyPermission`, `USE master;` in the batch), `DATABASE` or `DATABASE::<name>` (must be the connection's, else exit 2), `SCHEMA::<s>`, `OBJECT::<name>` or a bare `<name>` (a one-part name across schemas, as `object describe`; the class from `sys.objects.type`: table, view, procedure, scalar/inline/table function, sequence, synonym — anything else, such as a constraint, exit 2), `TYPE::<name>` (data, table or CLR type; one part across schemas), `CERTIFICATE::<name>`; the class prefix is case-insensitive, and a bare `SERVER`/`DATABASE` is the class (`OBJECT::Server` for an object of that name). Every securable but `SERVER` is in the connection's database (`-d`); each is read first (missing: exit 8). A permission the class does not take is exit 2 before anything is sent, the hint listing gosmo's allowlist for the class. `--columns` only on a table, view or table-valued function, each table/view column read first (missing: exit 8; spelled as the catalog does). The principal resolves as `security permissions` does (a login named in database scope: exit 8 naming its user). Record: `verb`, `permission`, `class`, `schema`, `name`, `columns`, `principal`, `principalType`, `scope` (from `--on`), `modifier` (`WITH GRANT OPTION`, `CASCADE`, `GRANT OPTION FOR`, or null), `dryRun` (+ `tsql`). Set `permissions` (as `security permissions`' explicit set): the principal's entries on the securable, columns included — after the change, or with `--dry-run` as they stand. A requested change the set does not show is a warning: SQL Server answers a GRANT/DENY/REVOKE naming sa, dbo, the securable's owner or the caller itself with an informational message and records nothing. Of several permissions, a failure stops the rest, the ones before it stay (a warning names them). Server refusals: Msg 15151/15247 (just read, so denied) and 4613 → `PERMISSION_DENIED`, exit 9; 4611 (held WITH GRANT OPTION, no `--cascade`) → exit 5 with a hint |
| `security role add-member\|remove-member <role> <member> [--scope database\|server] --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin`, no `--confirm`. `ALTER ROLE … ADD/DROP MEMBER` in the connection's database, or with `--scope server` `ALTER SERVER ROLE`. The role and the member (a user, database role or application role; server scope: a login or server role) are read first: missing is exit 8 with `role-members`' and `permissions`' hints. Record: `role`, `scope`, `member`, `memberType`, `wasMember`, `dryRun` (+ `tsql`); a real run adds `isMember`, read back. A member already in the role (adding) or not a direct member (removing) is a warning, the statement still sent. Msg 15151/15247 → `PERMISSION_DENIED`, exit 9 |
| `job list [--enabled] [--category <name>] [--failed-since <time>] [-p <profile>] [connection options]` | Set `jobs`, by name: `name`, `enabled`, `category`, `owner`, `state` (`idle`, `executing`, `waiting_for_worker`, `between_retries`, `suspended`, `waiting_for_step`, `performing_completion_actions`, `unknown`; only `executing`/`idle` without sysadmin or with Agent stopped), `last_run`, `last_outcome` (`failed`, `succeeded`, `retry`, `cancelled`, `in_progress`; NULL for a job that never ran), `last_duration_s`, `next_run`. Every time is the server's local wall clock, as msdb records it. `--category` matches ignoring case. `--failed-since` keeps the jobs with a failed run (an outcome row with status failed) that started at or after the time — read from the run history (gosmo `SearchJobHistory`), so a failure a later success hid is found — and adds `failed_runs` and `last_failure`. A time with no zone is server local; with `Z` or an offset it is converted through the server's current UTC offset. The job reads take sysadmin or an msdb Agent role (§ Agent jobs), else exit 9 |
| `job show <name> [-p <profile>] [connection options]` | Record: `name`, `jobId`, `enabled`, `description`, `category`, `owner`, `state`, `startStep`, `lastRun`, `lastOutcome`, `lastDurationS` (the three null for a job that never ran), `nextRun`, `created`, `modified`, `notifyEmail` (`never`, `on_success`, `on_failure`, `on_completion`), `notifyEmailOperator`, `deleteJob` (same values). Sets `steps`: `step_id`, `name`, `subsystem`, `database`, `on_success`, `on_fail` (`quit with success`, `quit with failure`, `go to next step`, `go to step n`), `retry_attempts`, `retry_interval_min`, `last_run`, `last_outcome`, `last_duration_s`, `proxy`, `proxy_id`, `output_file`, `command`; `schedules`: `schedule_id`, `name`, `enabled`, `frequency` (SSMS's wording), `start_date`, `end_date`. Missing: exit 8 |
| `job history <name> [--top 20] [--since <time>] [--failed] [-p <profile>] [connection options]` | Record `job`. Set `history`, newest first: `run_date`, `step_id` (0 = the run's outcome row), `step_name`, `outcome`, `duration_s`, `message`. A step that started a second after its run sorts above that run's outcome row. `--top` caps rows (≥ 1), `--since` as `job list --failed-since`, `--failed` keeps failed rows (failed runs and failed steps) |
| `job start <name> [--step <n\|name>] [--wait <sec>] --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin`, no `--confirm`. `sp_start_job` through gosmo. Read first: missing job or step (by number, by name, or the one name matching ignoring case) is exit 8, the hint listing the steps; already running is exit 7, nothing sent; Agent not running (`sys.dm_server_services`; an unknown status is left to the server) is exit 11, dry run too. Record: `job`, `step`, `stepId` (null without `--step`), `enabled` (a disabled job starts, with a warning), `state`, `wait`, `dryRun`, then `tsql` or `started`. `--wait` (1–86400) reads the job every 2 s until a run newer than the last one is recorded and the job is idle, then adds `finished`, `outcome`, `lastRun`, `lastDurationS`, `waitedS` and the set `history` (that run's rows); a failed run is exit 0 with `outcome` `failed` and a warning quoting the failed step's message. Still running at the bound: `finished` false, exit 6, the job left running. Ctrl+C stops the waiting (exit 130), never the job. Agent's Msg 22022 refusals: already running or a start already pending (the job still reads idle) → 7, Agent stopped → 11; Msg 14262 → 8 |
| `job stop <name> --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin`, no `--confirm`. `sp_stop_job` through gosmo. Missing: exit 8; Agent not running: exit 11. Record: `job`, `state` (as read before), `dryRun`, then `tsql`, or `stopped` and `stateAfter` (read right after; stopping is asynchronous). A job not running is exit 0, `stopped` false, a warning — nothing is sent when the read says idle, and the server's Msg 22022 "not currently running" is answered alike |
| `job create <name>` (T-SQL input) `[--no-enabled] [--description <text>] [--category <name>] [--owner <login>] [--step-name <name>] [--step-type tsql\|cmdexec\|powershell\|ssis] [--proxy <name>] [--success-exit-code <n>] [--schedule once\|daily\|weekly\|monthly\|agent-start] [--schedule-name <name>] [--at <HH:MM[:SS]>] [--every <n>] [--days mon,…] [--day-of-month <n>] [--start-date <date>] [--repeat-minutes <n>] --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin`, no `--confirm`. One step — T-SQL, run in the connection's database (`-d`, the header's `DATABASE`), or `--step-type cmdexec`/`powershell`/`ssis` — and at most one schedule: `sp_add_job` + `sp_add_jobserver` (one transaction), `sp_add_jobstep`, `sp_add_jobschedule`, through gosmo. A name another job has, an empty or over-long name, empty T-SQL, a timing option without `--schedule` or one its kind does not take, and a `once` time already past by the server's clock: exit 2, nothing sent. `--proxy` on a T-SQL step, `--success-exit-code` off a cmdexec one: exit 2. An unknown `--category` or `--owner`, or a `--proxy` not active for the step's type: exit 8, nothing created. Another type than T-SQL on Linux: exit 11. Record: `job`, `jobId`, `enabled`, `description`, `category`, `owner`, `step`, `schedule` (SSMS's wording, null for none), `dryRun` — read back on a real run; on `--dry-run` as it would be, `jobId` null, then `tsql`. A real run adds `job show`'s sets `steps` and `schedules`. When the step or the schedule fails the job stays: the record and the sets show what was created, a warning says what is missing and how to delete it (§ Agent jobs) |
| `job set <name> [--enabled\|--no-enabled] [--new-name <new>] --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin`, no `--confirm`. One `sp_update_job` through gosmo; nothing asked, or an empty or over-long new name: exit 2. Missing: exit 8; a name another job has: exit 2; renaming a `syspolicy_*` job: exit 7. Record: `job` (as it was named), `jobId`, `state`, `dryRun`, then `tsql`. Set `change`: `option` (`enabled`, `name`), `before`, `requested`, `after` (read back); a dry run has `planned_change`: `option`, `current`, `new` |
| `job delete <name> --confirm <name> --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin`. `sp_delete_job` through gosmo. `--confirm` must equal `<name>` exactly as given, else `BLOCKED`, exit 7, before connecting. Missing: exit 8. Record, the job as it stood: `job`, `jobId`, `enabled`, `category`, `owner`, `state`, `lastRun` (null: never ran), `dryRun`, then `tsql`, or `deleted` (whether it is gone when read back). Set `schedules`: `schedule_id`, `name`, `deleted_with_job` (no other job the login can see uses it) |
| `maint backup <database> [--to <path\|url>…] [--type full\|diff\|log] [--compression\|--no-compression] [--copy-only] [--checksum] [--init --confirm <database>] [--credential <name>] --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin` (query run classes BACKUP so too), gated as `config set`; `--confirm` only with `--init`, which overwrites the sets the file holds (missing or not the name as given: `BLOCKED`, exit 7, before connecting; `--confirm` without `--init`: exit 2). `BACKUP DATABASE` (full; diff `WITH DIFFERENTIAL`) or `BACKUP LOG` through gosmo, always `WITH STATS = 10`: the percent and page messages go to stderr under `--verbose` only. `--to` repeats to stripe; a path is on the server, written by the service account; an `https` URL is `TO URL` (`--credential` for the storage-key form, refused with only files). Without `--to`: the instance's default backup directory (`InstanceDefaultBackupPath`) + `<database>_<type>_<UTC yyyymmdd_hhmmss>.bak` (`.trn` for log), joined with the directory's own separator, `\/:*?"<>\|` in the name made `_`. Neither compression flag: the server's `backup compression default`. Refused before sending, by gosmo's `Database.BackupRefusal` (the rules the TUI's Back Up dialog greys its types by): tempdb or a snapshot (exit 2), `--type diff`/`log` of master (exit 2), `--type log` on SIMPLE recovery (exit 2), `--type diff` with no differential base and `--type log` with no log chain (exit 2; read from `sys.database_recovery_status` and `sys.master_files` for those two types only — a read that fails or a primary file the login cannot see leaves the rule to the server), `--compression` on an edition without it (Express, Web: `UNSUPPORTED`, exit 11), Azure SQL Database (exit 11). Record: `database`, `type`, `to` (the files, comma-separated), `compression` (`on`, `off`, `default`), `copyOnly`, `checksum`, `init`, `dryRun` (+ `tsql`); a real run adds the new set read back with `RESTORE HEADERONLY` — `setNumber` (its `WITH FILE`), `backupStart`, `backupFinish`, `sizeBytes`, `compressedBytes`, `compressed`, `hasChecksums` (a failed read-back is a warning and nulls: the backup succeeded). A refused BACKUP reports its cause, not the closing Msg 3013: 4214/3035 (no full backup to base a log or differential on, when the pre-flight could not tell), 4208, 3201 (the file cannot be opened there), 3231 (part of a striped media set), 4030 (sets not expired) → exit 5 with a hint; 1844 → 11; 262 → `PERMISSION_DENIED`, exit 9 (db_backupoperator, db_owner, sysadmin) |
| `maint backup-history <database>\|--all [--last] [--type full\|diff\|log] [--since <time>] [--top 50] [-p <profile>] [connection options]` | Exactly one of `<database>` or `--all` (exit 2). Set `backups`, newest first: `database`, `type` (`full`, `diff`, `log`, or msdb's other kinds: `file`, `partial`, `differential_file`, `differential_partial`), `copy_only`, `start`, `finish`, `duration_s`, `size_mb`, `set_number` (`WITH FILE`), `devices` (every file of a striped set, comma-separated; null for a Managed Instance's automated backups), `first_lsn`, `last_lsn` (msdb's numeric(25,0), the log chain), `user`, `server`. `<database>`: gosmo `BackupHistory` (a dropped database still has its history; neither history nor a database: exit 8). `--all`: one msdb read per database (not tempdb, not snapshots). `--last` (gosmo `LastBackups`): one row per database and type (`full`, `diff`, `log`), `recovery_model` after `database`, the rest null when msdb holds none (or `--since` drops it); warnings name the databases with no full backup, and those in FULL or BULK_LOGGED recovery with none of the log. `--type`, `--since` (as `job list --failed-since`: server local, or zoned through the server's offset), `--top` (≥ 1; caps rows, `truncated` set; not with `--last`, exit 2) |
| `maint restore [<database>] --from <path\|url>… [--file-number <n>] [--with-move <logical>=<path>…\|--move-to-default] [--replace] [--norecovery\|--standby <undo file>] [--close-connections] [--checksum] [--verify-only] [--confirm <database>] --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin` (query run classes RESTORE, VERIFYONLY included, so too). One backup set per call: no restore chain is planned — a full restore with `--norecovery`, then each differential or log restore, call by call. Before connecting: `--from` required; `<database>` required unless `--verify-only`; `--confirm` given and not the name as given → 7; `--with-move` not `<logical>=<path>` or naming a file twice, `--with-move` with `--move-to-default`, `--norecovery` with `--standby`, a restore option with `--verify-only` → exit 2. After connecting, the target is read: a system database (master, msdb, model, tempdb, by `database_id` 1–4, so `MASTER` on a case-sensitive server is a user database) → `BLOCKED`, exit 7. The media is read next, in a dry run too (`RESTORE HEADERONLY`; a failed read reports its cause, not Msg 3013): set `backup` lists every set on it (`set_number selected database type copy_only start finish size_mb compressed checksums server version`). Several sets and no `--file-number` → exit 2 (RESTORE would read set 1, the oldest); no such set → 8. `--verify-only`: `RESTORE VERIFYONLY … WITH FILE = n [, CHECKSUM]` and nothing else — record `from setNumber backupType sourceDatabase checksum dryRun` (+ `valid` on a real run), a `<database>` other than the set's is a warning, `--checksum` on a set backed up without checksums → 2. Otherwise: a full set's file list (`RESTORE FILELISTONLY WITH FILE = n`) and set `files` (`logical_name type filegroup size_mb backup_path target_path`; `target_path` NULL for a differential or log set). Each file goes to its `--with-move` path (a logical name the set lacks → 8), else with `--move-to-default` into `InstanceDefaultDataPath`/`InstanceDefaultLogPath` — renamed `<database>_<logical><ext>` under a new name (gosmo's `RestoreRelocation`, shared with the TUI's Restore dialog) — else, over an existing database, that database's own file of the name (SQL Server overwrites its files where they are: probed on 17), else the path the backup recorded. `--with-move`/`--move-to-default` on a differential or log set → 2. Refused before sending: two files on one path → 2; a path another database's file holds (`sys.master_files`, compared without case) → 7, hinting `--move-to-default`; Azure SQL Database → 11. Over an existing database: `--confirm` with its name (exit 7 without, dry run included) — except a differential or log set onto a database left RESTORING, which overwrites nothing; a snapshot or the connection's own database → 2; a database in an availability group → 7. Record `database from setNumber backupType sourceDatabase backupFinish targetExists recovery (recovery\|norecovery\|standby) replace closeConnections checksum dryRun` (+ `tsql`), a real run adds `state` read back (`RESTORING` after `--norecovery`). Always `WITH STATS = 10`, the messages on stderr under `--verbose`. `--close-connections` is gosmo's in-batch SINGLE_USER (killed sessions on a Managed Instance). Server refusals by cause: 3154 (backup of another database: `--replace`), 3159 (log tail not backed up), 5133/3156 (a directory missing there), 3117 (no `--norecovery` before), 4305/4326, 3132/3231, 3241/3254, 3187/3183/3189, 3201 → exit 5 with a hint; 3101 (in use) and 1834/3176 → 7 hinting `--close-connections`/`--move-to-default`; 3169 (newer version) → 11; 262 → `PERMISSION_DENIED`, exit 9 (CREATE DATABASE, dbcreator, db_owner, sysadmin — the media reads need it too) |
| `maint checkdb [<database>] [--physical-only] [--no-index] [--extended-logical-checks] [--data-purity] [--maxdop <n>] --allow admin [--dry-run] [-p <profile>] [connection options]` | Class `admin` (query run classes DBCC CHECKDB so too). `<database>` defaults to the connection's. `DBCC CHECKDB (N'db'[, NOINDEX]) WITH NO_INFOMSGS, ALL_ERRORMSGS, TABLERESULTS[, …]` through gosmo, never retried. Before connecting: `--physical-only` with `--data-purity` or `--extended-logical-checks`, `--maxdop` outside 1–64 → exit 2. Missing → 8; not ONLINE → 2. Record `database physicalOnly noIndex extendedLogicalChecks dataPurity maxdop dryRun` (+ `tsql`); a real run adds `allocationErrors consistencyErrors` (from the 8989 summary row; without one, the rows counted) and `minimumRepair` (the heaviest `repair_level` named: `repair_rebuild` < `repair_allow_data_loss`; NULL when clean). Set `errors` (`error level state message repair_level object_id index_id partition_id alloc_unit_id file page slot`, the 8990/8989 summaries left out; ids NULL where zero); empty = clean. **Corruption is not a failure:** `STATUS: ok`, exit 0, and a warning with the counts and the least repair. No repair option, ever (D2: SINGLE_USER, and `REPAIR_ALLOW_DATA_LOSS` deletes what it cannot fix). Msg 7983 (neither sysadmin nor db_owner) → `PERMISSION_DENIED`, exit 9 |
| `maint index-fragmentation [--min-percent 10] [--min-pages 1000] [--mode limited\|sampled\|detailed] [--schema <s>] [--top 50] [-p <profile>] [connection options]` | Class `read`, the connection's database (`-d`). One `sys.dm_db_index_physical_stats(db, NULL, …)` read, thresholds filtered on the server (gosmo `Database.FragmentationStats`): user tables' and indexed views' indexes, heaps and disabled indexes out, partitions folded. Set `indexes`, most fragmented first: `schema object object_type (table\|view) index index_id type partitions avg_fragmentation_pct page_count fragment_count avg_page_space_used_pct suggestion`; `avg_page_space_used_pct` NULL under `limited` (no leaf read); `suggestion` = `none` under 5 %, `reorganize` to 30 %, `rebuild` above — Microsoft's guideline, advice only. `--schema` case-insensitive, after the read; `--top` 0 keeps all (`truncated` when cut). Record `mode minPercent minPages`. Without VIEW DATABASE STATE → exit 9 with a hint |
| `maint index-rebuild <schema.table> [--index <name>] [--reorganize] [--online] [--maxdop <n>] [--fill-factor <n>] --allow ddl [--dry-run] [-p <profile>] [connection options]` | Class `ddl` (ALTER INDEX). A table or indexed view in the connection's database (another kind → 2). `ALTER INDEX <index>\|ALL ON … REBUILD [WITH (FILLFACTOR, ONLINE = ON, MAXDOP)]` or `REORGANIZE`. Before connecting: `--reorganize` with `--online`/`--maxdop`/`--fill-factor`, `--maxdop` outside 1–64, `--fill-factor` outside 1–100 → 2. Before sending: `--online` on an edition without online index operations (gosmo `SupportsOnlineIndexOperations`: Enterprise/Developer, Azure SQL Database, Managed Instance) → exit 11, dry run too; no index (a heap) → 2; `--index` missing → 8 listing the indexes (exact name, else case-insensitive); `--reorganize` of a disabled index → 2. Record `schema name type index (NULL = all) operation (rebuild\|reorganize) online maxdop fillFactor dryRun` (+ `tsql`). Set `indexes`: `index index_id type disabled fragmentation_before_pct fragmentation_after_pct page_count` — a LIMITED read before (dry run too; disabled indexes NULL) and after a real run (`page_count` the newer read's); a failed read is a warning and NULLs. A rebuild of a disabled index enables it (warning). Msg 1088 on the write (the object was just read) → `PERMISSION_DENIED`, exit 9 (ALTER on the object); 1712 → 11; 1222, 1973, 2552 → 5 with a hint |
| `maint update-stats <schema.table>\|--all [--statistic <name>] [--fullscan\|--sample-percent <n>\|--resample] --allow ddl [--dry-run] [-p <profile>] [connection options]` | Class `ddl` (UPDATE STATISTICS; the classifier puts `sp_updatestats`/`sp_createstats` in `ddl` too). Exactly one of `<object>` or `--all` (exit 2). `<object>` (table or indexed view): `UPDATE STATISTICS <object> [<statistic>] [WITH FULLSCAN\|SAMPLE n PERCENT\|RESAMPLE]`; none of the three = the server's sample (gosmo `UpdateStatistics`/`Statistic.Update`, whose zero value sends no WITH). `--statistic` any statistic (an index's has the index's name), missing → 8 listing them. Record `schema name type statistic sampling (default\|fullscan\|sample n percent\|resample) dryRun` (+ `tsql`); set `statistics` `statistic origin last_updated [previous_update] rows rows_sampled modifications` — as read before a dry run, read back after a real run with `previous_update` beside. `--all`: `EXEC sys.sp_updatestats [@resample = 'resample']` in the connection's database (stale statistics only); with `--fullscan`/`--sample-percent`/`--statistic` → 2; a read-only database or snapshot → 2; record `database sampling dryRun`. Two sampling options → 2. Msg 1088 → 9 (ALTER on the object); 15247 from `sp_updatestats` → 9 (db_owner or sysadmin) |
| `sqlpackage /Action:Inspect /SourceFile:<file>` | A DACPAC or BACPAC, offline (§ sqlpackage). Record: `file`, `name`, `version`, `description`, `platform`, `schemaVersion`, `collationLcid`, `caseSensitive`, `containsData`, `created`, `createdBy`, `sourceServer`, `modelChecksum` (`ok`, `wrong`), `rows`, `dataBytes`, `sound`. Sets: `objects` (`type`, `count`), `tables` with rows (`schema`, `table`, `rows`, `files`, `large_values`, `bytes`), `parts` (`name`, `bytes`, `compressed_bytes`), and when there are any `unknown` (`type`, `object`, `problem`) and `damage` (`problem`) |
| `query classify` (T-SQL input) `[--allow <class>]` | Record: `detectedClass`, `allowedClass` (with `--allow`), `flags`, `statementCount`, and `statements` when blocked; then a set, one row per statement: `batch`, `repeat` (`GO n`), `line`, `class`, `leader`, `object`, `reason` (why the class is above the leader's), `flags`. Needs no connection. With `--allow`, a script it would refuse is `BLOCKED`, exit 7 (§ Safety) |

No command ever prints a password or secret.

### T-SQL input

Every `query` command takes its script from exactly one of:

| Option | Alias | |
|---|---|---|
| `--sql <text>` | `-Q` | Inline T-SQL |
| `--file <path>` | `-i` | A file; `-` reads stdin. UTF-8 (a BOM is dropped), or UTF-16 or UTF-32 with a byte-order mark |
| `--sql-base64 <b64>` | | Base64 of the UTF-8 text, padded or not |

None, or more than one, is `USAGE_ERROR`; so are an unreadable file, text
that is not valid UTF-8 (or, behind a UTF-16 mark, not valid UTF-16 or UTF-32), and a script
over 64 MB. `--file -` with `--password-stdin` is refused: both read stdin.
Prefer `--file -` or `--sql-base64` to `--sql` for anything but one line — no
shell quoting can damage them.

## Discovery

The `db`, `object` and `server` commands read the catalog; they are all `read` and
never take `--allow` — except `server config set/reset`, `server traceflag
on/off`, `db set`, `db scoped-config set`, `db create` and `db drop`, which
are `admin` (as are `monitor kill` and `xevent capture`).

- **Where they look.** An `object` command reads the connection's database —
  the profile's, or `-d/--database` — and the header's `DATABASE` names it.
  There is no per-command database argument; `db info <name>` names one only
  because a database is its subject.
- **Object names.** `<object>` is split with the T-SQL lexer, so a
  `[bracketed]` or `"quoted"` part keeps its dots and doubled `]]`:
  `Sales.[Order.Detail]`. Two parts are `schema.name`; three,
  `database.schema.name`, only when the database is the connection's
  (compared under the server collation: `healthclinic` is `[HealthClinic]`
  unless the server is case-sensitive), else a usage
  error naming `-d`. Four parts, an empty part (`db..name`), or anything but
  parts and dots is a usage error.
- **A name alone** is looked up in every schema: one match is that object; two
  or more is `USAGE_ERROR` listing them as `schema.name`; none is `NOT_FOUND`
  with up to five objects whose names contain it in the hint. It never assumes `dbo`. Names
  compare by the database's catalog collation, so in a `_CS_` one
  `sales.customer` is not `Sales.Customer` (the hint then names it).
- **Permissions.** What the login cannot see is left out, as SQL Server's
  metadata visibility does: a table without VIEW DEFINITION is not listed, not
  an error. A command whose read the server refuses outright is
  `PERMISSION_DENIED`, exit 9; a part of an answer that could not be read is
  NULL with a warning, exit 0. `agent context` lists the permissions the login
  is known to lack and the commands each one affects.

## Storage

`db files`, `db space`, `db log-usage`, `db table-sizes` and `server volumes`
report sizes. They are `read`, and the figures are the server's own: `db space`
and `db table-sizes` use `sp_spaceused`'s arithmetic, and the log figures are
`sys.dm_db_log_space_usage`'s, so under `--unit kb` each equals what the
procedure or DMV prints. The TUI's database and table panes split space by
allocation-unit type instead, so their data and index figures can differ.

- **Units.** `--unit kb|mb|gb` (lower-case; default `mb`) names the columns —
  `size_mb` becomes `size_gb` — and sets their text: `kb` integers (`bigint`),
  `mb`/`gb` two decimals (`decimal(18,2)`, a string in JSON as `db list`'s
  `size_mb`). `*_pct` columns always have two decimals. Filters and sorting
  compare the exact KB, never the rounded text.
- **One database or all.** `db files`, `db space` and `db log-usage` take
  exactly one of `<name>` or `--all`; neither or both is `USAGE_ERROR`.
  `--all` walks every database, system ones included, in catalog order, with a
  `database` column first. `db table-sizes` takes `<name>` only.
- **A database that cannot be read inside** — not ONLINE, or no user for the
  login. Named: `db space`, `db log-usage` and `db table-sizes` fail, exit 8
  (`NOT_FOUND`) for its state and 9 (`PERMISSION_DENIED`) for the login's
  access; `db files` lists its files from `sys.master_files` with `filegroup`,
  `used`, `free`, `free_pct` NULL and a warning, exit 0 (the paths are what is
  needed when a database is in trouble; without VIEW ANY DEFINITION
  `master_files` shows none, and only the warning remains). Under `--all` each
  such database is one warning, and the others are reported.
- **Warnings** have fixed thresholds and no options, and are raised only for the
  rows shown: a data or log file under 10 % free inside it, at 90 % or more of
  a capped `max_size`, or growing by a percentage; a file on, or a volume, under
  10 % free; a log whose `log_reuse_wait_desc` is not `NOTHING` (transient
  waits such as `CHECKPOINT` included). They are facts to look at, not
  judgements.
- **Permissions.** `db log-usage` and `server volumes` need VIEW SERVER STATE
  (2022+: VIEW SERVER PERFORMANCE STATE) — the log DMVs are server-scoped
  despite their names — and fail, exit 9, without it. `db files`'
  `volume_free_pct` and `db space`'s log columns are NULL with a warning
  instead. `agent context` lists both.

## Server configuration

`server config list/get/set/reset` read and change the `sp_configure`
settings (`sys.configurations`). `list` and `get` are `read`; `set` and
`reset` are `admin` and go through § Writes.

- **Names.** A setting is an alias or a full `sys.configurations` name, both
  ignoring case, the alias tried first. A full name with spaces is one
  argument, so the shell needs quotes: `"max worker threads"`. An unknown name
  is `NOT_FOUND`, exit 8, the hint naming up to 3 names or aliases that
  contain it. The aliases:

  | Alias | Setting |
  |---|---|
  | `maxdop` | `max degree of parallelism` |
  | `cost-threshold` | `cost threshold for parallelism` |
  | `max-memory` | `max server memory (MB)` |
  | `min-memory` | `min server memory (MB)` |
  | `adhoc` | `optimize for ad hoc workloads` |
  | `backup-compression` | `backup compression default` |
  | `backup-checksum` | `backup checksum default` |
  | `remote-dac` | `remote admin connections` |
  | `clr` | `clr enabled` |
  | `xp-cmdshell` | `xp_cmdshell` |
  | `contained-auth` | `contained database authentication` |
  | `blocked-threshold` | `blocked process threshold (s)` |

- **Defaults.** `default` is the engine's own default on the server's major
  version: gosmo's table, built from Microsoft's `sp_configure` reference and
  checked against live 2016, 2017 and 2025 instances. It is not what Setup or
  `mssql-conf` writes (Setup recommends MAXDOP and max server memory since
  2019), nor what an instance was installed with. It is NULL where gosmo has
  no entry (an option a CU added, Azure), with one warning naming those
  options; such an option is left out of `--non-default`, and `reset` refuses
  it (`UNSUPPORTED`, exit 11: use `set`). `--non-default` compares the
  configured value (`value`), not the running one.
- **Units.** A value is a whole number in the option's own unit. An option
  whose name ends `(MB)` also takes `MB`, `GB` or `TB`; one ending `(KB)`,
  `KB` or `MB` (case-insensitive). The result must be whole: `1.5GB` is 1536,
  `1.3MB` is exit 2, as is a unit on any other option.
- **Range.** A value outside `min`–`max` is exit 2 before anything runs,
  except the option's default: a self-configuring option's 0 (`max worker
  threads`, `locks`) lies below the minimum the server reports.
- **Blocks.** Exit 7 (`BLOCKED`) unless `--accept-risk`, a fixed list: max or
  min server memory above physical memory; max below min server memory
  (values set in the same call count); MAXDOP above the logical CPUs; and
  any of these when the figure cannot be read (no VIEW SERVER STATE: it fails
  closed). A value equal to the option's default is never blocked, so `reset
  max-memory` goes through. Warnings, facts only: a new max server memory
  below the memory committed now, a value that waits for a restart.
- **One batch.** Every change of a call runs in one gosmo
  `ApplyConfiguration` batch: `show advanced options` turned on only if an
  advanced option needs it and put back after, each `sp_configure`, one
  `RECONFIGURE` (`WITH OVERRIDE` under `--override`, for a value the plain
  form refuses, such as `recovery interval (min)` above 60). A refused
  `RECONFIGURE` leaves every change of the batch configured but not
  running, pending for anyone's next `RECONFIGURE`; the change set shows it
  and the hint says so.
- **Restart.** `restart_required` is 1 when the running value is not the
  configured one after the batch — a non-dynamic option, or one `RECONFIGURE`
  did not install. `min server memory (MB)` configured 0 runs as 16 and is not
  flagged.

## Running T-SQL

`query run` runs the script on **one session**, as a query window does: temp
tables, `SET` options and `USE` carry across its `GO` batches; nothing carries
across calls. The order is fixed: read and classify the script, check it
against `--allow` and the profile's ceiling (§ Safety) — a refusal is exit 7
**before anything connects** — then connect, run, and answer.

| Option | |
|---|---|
| `--allow <read\|write\|ddl\|admin>` | Highest class the script may reach (default `read`); the profile's ceiling caps it |
| `--dry-run` | Classify and check without connecting: `query classify`'s answer with `allowedClass` (the effective class); exit 7 when a run would be refused |
| `--transaction <auto\|commit\|rollback>` | § Transactions (default `auto`: each statement commits itself) |
| `--max-rows-affected <n>` | § Transactions |
| `--continue-on-error` | Send every batch even after one fails. The default stops after the first failing batch (within a batch SQL Server decides), with a warning naming how many batches were sent |
| `--timeout <sec>` | How long the script may run: 0 to 2147483647, default 60, `0` no limit (above the range: `USAGE_ERROR`, exit 2); `--connect-timeout` bounds the connect. Past it the run is cancelled: `TIMEOUT`, exit 6 |
| `--statistics <io,time>` | `SET STATISTICS IO`/`TIME ON` for the run; their output is in `messages` |
| `--param <name>=<value>:<type>` | § Parameters; repeat for each parameter |

Every row goes through the output options (§ Output): the whole script runs
whatever `--max-rows` keeps, so a later `UPDATE` still runs and
`totalRowCount` stays exact.

- **Errors.** A SQL Server error of severity 11 or more goes to `errors` with
  its number, severity, state, script line and procedure, not to `messages`.
  It is `SQL_ERROR` (exit 5) — `PERMISSION_DENIED` (exit 9) when the server
  says the login lacks a permission. A missing object stays `SQL_ERROR`:
  `NOT_FOUND` is for what the command line names. With
  `--continue-on-error`, some batches failing and some succeeding is
  `PARTIAL` (exit 10), listed first. A connection lost mid-run is
  `CONNECTION_FAILED` (exit 3); the statement that was running may have
  finished.
- **Rows affected.** `rowsAffected` sums the counts of statements that
  returned no rows (`INSERT`, `UPDATE`, `DELETE`, `MERGE`, `SELECT INTO`,
  triggers' statements). A `SELECT`'s count is not a change, and neither —
  the protocol cannot tell them apart — is a DML statement's with an `OUTPUT`
  clause. `SET NOCOUNT ON` sends no counts. Each count is also a message.
- **Ctrl+C** cancels the run and closes the session; the server rolls back an
  open transaction. Exit 130.

`query parse` sends `SET PARSEONLY ON`, then every batch (so every syntax
error is reported in one call), then `OFF`. The server checks syntax and runs
nothing, so it needs no `--allow`. **Names are not resolved**: a missing
table or column is no error here, only at run time. A script naming
`PARSEONLY`, `NOEXEC` or `SHOWPLAN_*` anywhere outside literals and comments —
`OFF` included, which would switch the mode off and run the rest — is
BLOCKED, exit 7.

### Parameters

`--param name=value:type` (repeatable) runs the script through
`sp_executesql` with `@name` declared as `type`, so a value is never pasted
into the T-SQL:

```bash
gossms query run -p dev --file by-id.sql --param id=42:int --param "who=O'Brien:nvarchar(50)"
# sends: EXEC sp_executesql N'<by-id.sql>', N'@id int, @who nvarchar(50)', @id = N'42', @who = N'O''Brien';
```

- The name runs to the first `=`, the type starts after the last `:`, so a
  value may contain both (`at=12:30:00:time(0)`) and commas. A leading `@` on
  the name is optional.
- **Names and types are matched, never escaped** — they are T-SQL in the
  declaration list. A name is a regular identifier (no `@@`, no brackets). A
  type is a system type from a closed list, with its own argument form:
  `bigint int smallint tinyint bit money smallmoney real date datetime
  smalldatetime uniqueidentifier xml sql_variant sysname`; `decimal(p[,s])`,
  `numeric(p[,s])`; `float(n)`, `time(n)`, `datetime2(n)`,
  `datetimeoffset(n)`; `char nchar varchar nvarchar binary varbinary` with
  `(n)` or `(max)`, required (a bare `nvarchar` declares length 1). Anything
  else — a user type, `OUTPUT`, a second declaration — is `USAGE_ERROR`.
- The value is sent as a Unicode string literal and the server converts it to
  the declared type, as it does a client's string parameter; a value that
  does not convert is `SQL_ERROR` (Msg 8114, line 0 as the server reports
  it) — except `money`/`smallmoney`, whose conversion drops commas and takes
  a currency sign (`12,50` would be 1250.00), so they are checked first
  (below). `binary`/`varbinary` take `0x` and hex digits instead (nvarchar does
  not convert to binary). There is no NULL value: write `NULL` in the script.
- **Dates are ISO 8601 only** — `date datetime smalldatetime datetime2
  datetimeoffset` take `YYYY-MM-DD`, optionally followed by `T` or a space
  and `hh:mm[:ss[.fffffff]]`, and for `datetimeoffset` a `Z` or `±hh:mm`
  after the time; `date` takes no time. `datetime` and `smalldatetime` take
  at most 3 fractional digits (`.fff`; trailing zeros don't count): the
  server refuses more after connecting. The value is sent as `YYYYMMDD`, or
  `YYYY-MM-DDThh:mm:ss[.f…]` with a time: forms the server reads the same
  under every `DATEFORMAT` and language. (Sent as written, `2026-01-02` is
  1 February in `datetime` for a login whose language is British, German or
  French; `01/02/2026` swaps for every type.) Another form, or a day or time
  that does not exist, is `USAGE_ERROR`. A `time` takes `hh:mm[:ss[.fffffff]]`
  alone (24-hour), sent as `hh:mm:ss[.f…]`: the server's conversion would
  run a date or datetime as its clock part (`2026-01-02` as `00:00:00`) and
  read `10:00 PM`, so any other form is `USAGE_ERROR`. A `bit` is `0`, `1`,
  `true` or `false` (any case).
- **A value that would change is refused before connecting** (`USAGE_ERROR`):
  an empty or blank value for any type but `char varchar nchar nvarchar
  sysname xml sql_variant` (the server would turn it into `0` or
  `1900-01-01`); a string longer than `(n)` (`sysname` is 128) — UTF-16 units
  for `nchar`/`nvarchar`, characters for `char`/`varchar` (exact for ASCII;
  bytes are checked once connected, below); a `binary`/`varbinary` value of
  more than `n` bytes; a `decimal`/`numeric` value with more decimals than
  the scale or more digits before the point than precision minus scale (a
  bare `decimal` is `decimal(18,0)`, `(p)` is `(p,0)`; leading and trailing
  zeros do not count); a `money`/`smallmoney` value that is not
  `[+-]digits[.digits]` (no grouping comma, no currency sign), has more than
  four decimals (trailing zeros do not count), or is out of the type's range — the check `data import`
  uses; a `uniqueidentifier` that is not one GUID, 8-4-4-4-12 hex digits
  with optional braces (the server keeps the first 36 characters, so a
  second pasted GUID or trailing text would be dropped). `sp_executesql`
  would silently truncate, round or misread these.
  `float`, `real` and the time types still round to their own precision.
- **A `char`/`varchar` value with a non-ASCII character is checked once
  connected**, before anything is sent: the server converts it in the
  session database's default collation, turning a character its code page
  lacks into `?` and cutting a value over `(n)` bytes (in a UTF-8 or
  double-byte code page `é` or `日` is more than one), with no error. Either
  is `USAGE_ERROR` naming the character, or the byte count and code page —
  the check `data import` uses. A collation whose code page cannot be checked
  (a Unicode-only one) refuses any such value. `--dry-run` does not connect,
  so it passes such a value unchecked; an ASCII value needs no server.
- The script must be **one batch, sent once** (no `GO`, no `GO n`):
  `sp_executesql` runs a single batch. Inside it, as in any dynamic SQL, `USE`
  and `SET` last only until the script ends, and a `#temp` table it creates is
  gone afterwards. An error inside it still names its script line.
- The script is **classified as written**, not as the `sp_executesql` that
  carries it (which alone would fail closed to `write`).

### Transactions

`--transaction rollback`, `--transaction commit` and `--max-rows-affected`
wrap the whole script — every batch, one session — in one transaction:
`SET XACT_ABORT ON; BEGIN TRANSACTION` first, then the script, which stops at
the first failing batch (`--continue-on-error` is refused, exit 2: an error
under `XACT_ABORT` rolls the transaction back, and the later batches would
commit on their own). The record's `transaction` says how it ended:

| `transaction` | When |
|---|---|
| `rolled-back` | `rollback`; any error; `--max-rows-affected` exceeded; a timeout or Ctrl+C |
| `committed` | `commit`, or `--max-rows-affected` within the limit, and every batch succeeded |
| `ended-by-script` | The transaction was gone when the script finished: a procedure or dynamic SQL committed or rolled it back (Msg 266) |
| `unknown` | The `COMMIT` was sent and its answer never came (connection lost, or Ctrl+C): all of it was kept or none, so check the data. `CONNECTION_FAILED`, exit 3 (130 on Ctrl+C) |

- The check refuses (exit 7) a script that controls transactions itself
  (`BEGIN TRAN`, `COMMIT`, `ROLLBACK`, `SAVE TRAN`, `SET
  IMPLICIT_TRANSACTIONS ON`, and `SET ANSI_DEFAULTS ON`, which sets it) or
  holds a statement SQL Server refuses inside
  one (flag `not-in-transaction`): `CREATE`/`ALTER`/`DROP DATABASE` (every
  form) and `FULLTEXT`, `BACKUP`, `RESTORE`, `RECONFIGURE`, `KILL`, `DBCC
  SHRINKFILE`/`SHRINKDATABASE`, `CREATE`/`ALTER`/`DROP EVENT SESSION`, and a
  resumable index operation (`RESUMABLE = ON` anywhere; `ALTER INDEX …
  RESUME`/`PAUSE`/`ABORT`) — nested behind `IF` too.
- **The guarantee covers the script's own statements, not procedure
  bodies.** A procedure's `COMMIT` ends the wrapper and commits what came
  before it, and what follows runs in autocommit. This is found afterwards
  and reported as `SQL_ERROR` "the script ended the wrapping transaction"
  (exit 5): check the data.
- **A sequence is not rolled back.** `NEXT VALUE FOR` takes its value
  outside the transaction, so the values a rolled-back run took are gone.
  The run is not refused; a run that rolls back carries a warning naming the
  lines (flag `sequence-advance`).
- **Nor is an identity value, or a sequence a column default advances.** An
  `INSERT` into a table with an `IDENTITY` column moves the identity on, and
  one into a table whose column defaults to `NEXT VALUE FOR s` advances `s`;
  a rollback undoes the rows, not the numbers, so a rolled-back trial run
  leaves a gap in both. Neither is flagged: the script never names the
  sequence, and finding either would mean reading each target's columns.
- `--max-rows-affected <n>` commits only when `rowsAffected` stays at or
  under `n`; over it the transaction is rolled back and the answer is
  BLOCKED, exit 7. With `--transaction rollback` it rolls back either way.
  It can only trust what the server counts, so it refuses (exit 7, before
  connecting) a script with `SET NOCOUNT ON`, dynamic SQL, a procedure call
  not on the read allow-list, an `OUTPUT` clause, or `RECEIVE`, `WRITETEXT`,
  `UPDATETEXT`, or `TRUNCATE TABLE`, `DROP TABLE`, or `ALTER TABLE …
  SWITCH`, `… DROP COLUMN` or `… ALTER COLUMN` of a permanent table (flag
  `uncounted`: `RECEIVE`'s count follows the rows it returns, so it reads
  like a `SELECT`'s, and the others report none — a `TRUNCATE` of any size
  would pass any limit, and an `ALTER COLUMN` rewrites every row, rounding
  `decimal`/`datetime2` or turning characters a code page lacks into `?`).
  `ALTER COLUMN … ADD/DROP ROWGUIDCOL` and similar options change no data
  but are refused too; a bare `DROP c` is a constraint and passes. A `#temp`
  table is exempt: what it held, the script put there.
- **The server counts a write's own target only.** A trigger's changes are
  hidden by the `SET NOCOUNT ON` most triggers open with, and a foreign key's
  `ON DELETE`/`ON UPDATE` action (`CASCADE`, `SET NULL`, `SET DEFAULT`) is
  never counted, nor are the edges a graph edge constraint's `ON DELETE
  CASCADE` removes with a node (SQL Server 2019+; no foreign key, so
  `sys.foreign_keys` does not show it): a one-row `DELETE` of a parent can
  remove thousands of children and report `(1 rows affected)`. So after connecting, before the
  script is sent, `--max-rows-affected` reads every `INSERT`, `UPDATE`,
  `DELETE` and `MERGE` target — nested behind `IF` or `WHILE` too, an alias
  resolved to its table, a synonym to its base — and refuses (BLOCKED, exit
  7, `statements` naming each write and what it found) one with an enabled
  DML trigger the statement fires, referenced by an enabled foreign key
  whose action for it is not `NO ACTION`, or — a `DELETE` or `MERGE` of a
  node table — named by an enabled `ON DELETE CASCADE` edge constraint. It
  fails closed: a view, a name the login cannot see or that is found
  nowhere, and a linked server's table are refused too, and so is an
  `UPDATE`, `DELETE` or `MERGE` of a table foreign keys reference when the
  login cannot see them all, and a `DELETE` or `MERGE` of a node table when
  the login cannot see every table (there is no catalog flag for "no edge
  constraint names it", so the list is trusted only under the rule below). SQL Server shows a key
  (or an edge constraint) only to a login with a permission on its own
  table, yet runs its cascade without one; the list is trusted for a table no key references, for
  `dbo`, and for a login holding `VIEW DEFINITION`, `SELECT`, `INSERT`,
  `UPDATE`, `DELETE`, `REFERENCES`, `ALTER` or `CONTROL` on the database
  (`db_datareader` counts) with none of those denied to it on an object,
  schema or the database. Grant `VIEW DEFINITION` on the database, or run
  with `--transaction rollback` first and check the child (or edge) tables. A CTE, a
  derived table or a rowset function as the target is refused already before
  connecting (and so under `--dry-run`, which never connects), and so is an
  alias the target matches only ignoring case (`DELETE t FROM dbo.Other T`:
  under a `_CS_` collation `t` is the table `dbo.t`, not the alias; match the
  case). A table variable or `#temp` table carries neither and passes. A
  name is looked for in the run's database and every database a `USE` in the
  script names, compared under the server collation (a three-part name in its own), a one-part name in every
  schema: a same-named table with a trigger elsewhere refuses too. When the
  limit cannot hold a script, run it without: `--transaction rollback`
  first, and check the changed tables themselves, since its `rowsAffected`
  misses the same rows.

## Execution plans

`plan estimated` sends every batch under `SET SHOWPLAN_XML ON` on one
session: the server compiles each statement, returns its plan and runs
nothing. So it needs no `--allow` and the profile's ceiling does not apply,
whatever the script does; `detectedClass` says what running it would need.

- **Refusals.** `PARSEONLY`, `NOEXEC` or `SHOWPLAN_*` anywhere in the
  script, `OFF` included, is BLOCKED, exit 7, before connecting (as `query
  parse`). Without SHOWPLAN in the database the server answers Msg 262:
  `PERMISSION_DENIED`, exit 9, with a hint naming the grant. A statement that
  uses a `#temp` table (or any object) the script creates earlier fails with
  Msg 208, as in SSMS — nothing ran to create it; the error's hint says so.
  Every batch is sent, so every compile error is reported in one call; the
  plans of the batches that compiled are still returned.
- **No `--param`.** Under SHOWPLAN_XML the server plans an `sp_executesql`
  call as the `EXEC` alone (one `EXECUTE PROC` statement, no operators), not
  the statement inside, so a parameterized plan would be empty.
- **`--plan-format summary`** (default), four named sets:
  `statements` — `n`, `type`, `cost` (estimated subtree cost), `est_rows`,
  `actual_rows`, `elapsed_ms`, `cpu_ms`, `dop`, `grant_kb`, `warnings` (the
  statement's and its operators'), `text` (one line, cut to 200 characters);
  `operators` — every operator (`--top <n>` keeps the n costliest), highest
  own estimated cost first across all statements (the plan viewer's
  ranking; a trivial statement's lone operator, 100% of its statement, does
  not outrank a costly scan elsewhere): `stmt`, `node`, `physical`,
  `logical`, `object`, `cost_pct` (share of its statement, as the plan viewer
  shows it), `est_rows` (per execution), `actual_rows`, `elapsed_ms`, `parallel`, `mode`,
  `warnings`, `misestimate` (actual rows over all executions more than 10×
  the estimate for as many, either way; NULL when the operator did not run,
  or returned fewer rows than estimated and a merge join above may have
  stopped reading it early);
  `missing_indexes` — `stmt`, `impact`, `database`, `table`, `equality`,
  `inequality`, `include`, `create_statement` (the plan viewer's one-line
  `CREATE NONCLUSTERED INDEX`, its name a placeholder); `warnings` — `stmt`,
  `node`, `operator` (both NULL for a statement's own), `warning`. The actual
  columns are NULL on an estimated plan.
- **`tree`**: one set, `tree`, every operator in preorder statement by
  statement, with `depth` and `parent` (node id) before the operator columns
  — a column, since text keeps each row on one line.
- **`xml`**: the plan document as the verbatim field `planXml` — one
  `ShowPlanXML` document per batch, joined by a line break, as the plan viewer
  holds it.
- **`--plan-file <path>`** writes that document, UTF-8, exactly as the query
  editor's File > Save Execution Plan As does; `.sqlplan` opens in SSMS and
  in gossms's plan viewer. An existing file is `USAGE_ERROR` before
  connecting unless `--force`. It is written only when the command
  succeeds; otherwise a warning says it was not.
- A row count the server sends for the showplan set is dropped: nothing ran.

`plan actual` runs the script — it is `query run` with the plan captured
(`SET STATISTICS XML ON` around the script, on the same session). Everything
`query run` checks applies unchanged: the class against `--allow` and the
ceiling, `--transaction`, `--max-rows-affected`, `--param`,
`--continue-on-error`, `--timeout`, `--dry-run` (§ Running T-SQL, §
Transactions); only `--statistics` is `query run`'s alone. A write needs
`--allow write`; `--transaction rollback` gives a write's real plan without
keeping the change.

- **Refusals.** As `query run`'s, plus `SET STATISTICS XML` anywhere in the
  script, `ON` or `OFF` (in a list too: `SET STATISTICS IO, XML ON`):
  BLOCKED, exit 7, before connecting — the script's `OFF` would lose the
  plans of what follows. Without SHOWPLAN in the database the run fails with
  Msg 262: `PERMISSION_DENIED`, exit 9, with a hint naming the grant (found
  live on 17: the statement does not run).
- **Rows are counted, not returned.** Set `result_sets`, after the format's
  sets: `n`, `rows`, `columns` (the names, comma-separated), one row per set
  the script returned, empty ones included. `query run` is for the rows.
  `ROWS_AFFECTED` and the messages are `query run`'s, less the count the
  server sends for each plan set.
- **Plans.** One per statement that ran a query plan, in the order they ran:
  a trivial `SELECT 1` or a `PRINT` has none (no plan at all: a warning,
  `statementCount` 0). The formats are `plan estimated`'s; on an actual plan
  the actual columns are filled — `statements` `actual_rows`, `elapsed_ms`,
  `cpu_ms`; `operators` and `tree` `actual_rows` (over all executions),
  `elapsed_ms` (the operator's, which in row mode includes its children's)
  and `misestimate`. An operator the server reports no runtime for (a
  Compute Scalar folded into its parent) has them NULL; when it is a
  statement's root, the statement's `actual_rows` are the operator's below
  it, which it passes through unchanged.
- **A failed run** answers the plans the server sent before it stopped, with
  the error; a batch cut by `--timeout` loses its own plans (the server had
  not yet sent them), earlier batches' stay. `--plan-file` is written only
  when the command succeeds.

`plan cached <plan_handle>` reads a plan the server already holds, from
`sys.dm_exec_text_query_plan` (text: `dm_exec_query_plan` fails on a plan
nested over 128 levels): the estimated plan it compiled and keeps reusing, no
runtime figures. The handle and `--statement-start`/`--statement-end` are
`monitor top-queries`' `plan_handle`, `statement_start`, `statement_end`
(byte offsets into the batch; 0 and -1, the defaults, are the whole batch).
`0x` is optional; a handle that is not hex or over 64 bytes, and a bad
offset, are exit 2 before connecting. A plan that has left the cache, or a
statement not compiled yet (deferred compile), is `NOT_FOUND`, exit 8, the
hint saying to rank again, and `--plan-file` is not written. Formats, `--top`
and `--plan-file` are `plan estimated`'s. Needs VIEW SERVER STATE (exit 9).

## Scripting

`script object` and `script db` answer the text Object Explorer's Script As
generates — the same table (`internal/scripting`) and gosmo's default script
options (headers, schema-qualified names, `IF NOT EXISTS` guards,
`ANSI_PADDING`, extended properties) — so the script equals what the TUI's
Script <Object> as ▸ <verb> ▸ File... writes for the same object. Nothing is
run; both are class `read`.

- **Kinds** (`script object`): table, view, procedure (T-SQL or CLR),
  function, DML trigger, sequence, synonym — the objects `object describe`
  resolves that Object Explorer scripts. A constraint, default or other
  child of a table is a usage error, exit 2, whose hint names the table to
  script instead (its CREATE carries it); an object SQL Server ships is exit
  2. Database- and server-level objects (users, roles, schemas, types, logins
  …) are not covered. A table's or indexed view's CREATE carries its
  user-created statistics (gosmo's `ScriptOptions.Statistics`), not the
  auto-created ones nor an index's own; one whose filter the login cannot see
  (no VIEW DEFINITION) is a comment naming it.
- **`--as`** (default `create`): `create`, `alter`, `drop`,
  `drop-and-create`, `select`, `insert`, `update`, `delete`, `execute`, each
  where Object Explorer offers it — every kind `create`, `drop`,
  `drop-and-create`; `alter` a view, procedure, function or trigger;
  `select`/`insert`/`update`/`delete` a table or view; `execute` a procedure;
  `select` a function. A verb the kind lacks is exit 2, the message listing
  the kind's verbs. `script db` takes `create`, `drop`, `drop-and-create`.
- **`script db --objects`** scripts the database's objects instead of its own
  CREATE (gosmo's `ScriptDatabaseObjectList`, via `scripting.DatabaseObjects`): a
  script that replays into an empty database — schemas, rules and defaults
  (before the types and tables bound to them), types, sequences, tables
  without their foreign keys and edge constraints, then functions, views, procedures and synonyms ordered by `sys.sql_expression_dependencies`,
  then foreign keys, edge constraints and DML triggers, and database triggers
  last. `--include-permissions` adds the owner, roles, users, memberships
  and every GRANT/DENY (principals first, permissions after every object but
  the database triggers: GRANT is a database DDL event, so a trigger created
  earlier would fire on the script's own GRANTs); it needs
  `--objects`, as `--as` other than `create` is incompatible with it (both exit
  2, before connecting). The script opens with `USE [database]` and a header
  naming what is not scripted (data, server-level and system objects,
  assemblies, full-text, Service Broker, external objects, cross-database
  references) and each dependency cycle that was broken. An encrypted
  module, or one the login has no VIEW DEFINITION on, is a comment in the
  script and listed in the record's `notes`, and so is everything whose
  creation needs it (a foreign key to it, a trigger or view on it); a GRANT on
  it, or on anything else the script does not create (a queue, a certificate,
  a message type), is a comment among the permissions, and a procedure calling it is
  scripted with a header warning. `objects` counts the objects
  scripted — not those, nor the principals and permissions blocks. The
  header's warnings (each broken cycle, each late reference to an object left
  out, each statistic whose filter the login cannot see, and a degraded
  dependency order) are also the envelope's `warnings`.
  Reads every definition, so it takes VIEW DEFINITION as the single-object
  scripts do. Without VIEW DEFINITION on the database the order is read from
  `sys.sql_dependencies` instead, which misses a reference to an object created
  after the module naming it; the first warning says so. A refused catalog read
  keeps `readError`'s hint, which points at the message: the single-object
  hint (a definition's VIEW DEFINITION) does not apply.
- **Output.** The object's script opens with `USE [database]`; a database's
  own script runs in master and has none. In text the script prints after the
  record under `=== SCRIPT (n lines) ===`, line breaks kept and uncut by
  `--max-col-width`; in JSON it is one string.
- **Refusals.** A definition the login cannot read — a module's text, or a
  table's default, check or computed-column expression, all NULL without VIEW
  DEFINITION (SELECT or EXECUTE alone does not give it) — is
  `PERMISSION_DENIED`, exit 9: gosmo refuses rather than script `DEFAULT`
  followed by nothing. A table's DROP names its schema-bound dependents in a
  comment, read from `sys.sql_expression_dependencies`; without VIEW
  DEFINITION on the database that view lists none, and without SELECT on it
  (`public` lacks it) the read is refused, so
  such a login's DROP says instead that they could not be checked (exit 0:
  the script is right, and only the DROP can fail on them). An
  encrypted module has no text to restate: `create`, `alter` and
  `drop-and-create` are `UNSUPPORTED`, exit 11; `drop` works.
- **`--script-file <path>`** also writes the script, as the TUI's File...
  does: the text exactly, UTF-8, LF line ends, replaced atomically. An
  existing file is `USAGE_ERROR` before connecting unless `--force`; nothing
  is written when the script fails. It is not `--out-file`, which is for
  rows.

## Data

`data top`, `data sample`, `data count`, `data profile` and `data export` compose SELECTs
over a table or view and run them on a query session, as `query run` would: cells are the grid's text, JSON
types them, `--max-rows` and `--out-file` apply. They are class `read`; the
login needs SELECT on the object (Msg 229, or 230 for a denied column, is
`PERMISSION_DENIED`, exit 9).
A procedure, function, synonym or other kind is exit 2 (a synonym's hint
names its base object).

- **`data top`** is the TUI's Select Top 1000 Rows: `SELECT TOP (n) *` with
  `--rows` (default 100; 0 returns the columns alone). `--columns a,[b c]`
  lists column names, bracketed where needed; each is matched to the
  object's columns (exactly, else ignoring case when that finds one) and
  sent bracketed in the catalog's spelling, never as written. An unknown
  column is `NOT_FOUND`, exit 8, naming columns that contain it; a column
  named twice, or anything but names and commas, is exit 2. `--rows` above
  `--max-rows` needs `--max-rows 0` or `--out-file` to show every row.
- **`data sample`** is `data top` with `ORDER BY NEWID()`: a uniformly
  random `--rows` of the rows `--where` keeps, different on every call. It
  reads and sorts all of them (a full scan); TABLESAMPLE is not used — it
  samples pages, returns nothing on a small table and refuses a view.
- **`data profile`** is one aggregate SELECT (one per 100 columns) answered
  as set `columns`: `rows` (those `--where` keeps), `nulls`, `null_pct` (two
  decimals, NULL with no rows), `distinct`, `min`, `max`, `min_len`,
  `max_len`. What a column gets follows its type — an alias type's base
  type: numbers, dates and times, strings (`sysname` too), binary, `uniqueidentifier`,
  `sql_variant`, `hierarchyid` and `rowversion` get `distinct`, `min` and
  `max` (`bit` as 0/1, since MIN(bit) is refused); strings also get the
  lengths in characters (`LEN`, trailing spaces not counted), binary in
  bytes (`DATALENGTH`). `varchar(max)`, `nvarchar(max)` and `varbinary(max)`
  get `rows`, `nulls` and the lengths in bytes (`DATALENGTH`, metadata for a
  LOB) but no `distinct`, `min` or `max`, which would read every value and
  send the winners; so `--top-values` skips them. `xml`, `text`, `ntext`, `image`, `geography`,
  `geometry`, `vector`, CLR types and Always Encrypted columns get `rows`
  and `nulls` alone; what a column does not get is NULL. A graph table's
  internal columns are left out, and cannot be named in `--columns`.
  `--top-values n` adds set `top_values`: each column with `distinct`, its
  `n` most frequent values (NULL counts as one) by count, then value, one
  `SELECT TOP (n) … GROUP BY` per column. The ANSI warning "Null value is
  eliminated by an aggregate" is dropped: counting NULLs is the point.
  `COUNT(DISTINCT)` sorts or hashes every column, so on a large table narrow
  it with `--columns` or `--where`.
- **`data count`** is `SELECT COUNT_BIG(*)`, exact. `--approximate` reads
  the table's partition statistics (no scan, no session) and refuses
  `--where`, and a view (exit 2).
- **`data export`** writes every row to `--out-file`, which it requires
  (exit 2 without, before connecting); the extension is the format, as for
  any command (§ `--out-file`), so `.csv`/`.tsv` are the bytes the TUI's
  Results To File writes for the same rows. Give an object — `SELECT *` of
  it with `data top`'s `--columns`, `--where` and `--order-by` and no TOP —
  or the T-SQL in `--sql`/`--file`/`--sql-base64` (with `--param` as
  `query run`'s), which runs as `query run` held at `read`: a script above
  read is `BLOCKED`, exit 7, before connecting, its hint pointing at `query
  run --allow`; mode options are refused as there; the run stops at the
  first failing batch. Every result set goes to the file. An object together
  with T-SQL, or `--columns`/`--where`/`--order-by` without an object, is
  exit 2. A failed export leaves an existing file as it was.
- **`data import`** loads `--in-file` into a table through bulk copy
  (gosmo's `BulkInsert`, the TDS path bcp uses). It is class `write`
  (`--allow write`, gated before connecting as § Writes); `--truncate-first`
  makes it `ddl`. The file is what `data export` writes, one result set:
  `.csv`/`.tsv` with a header row, read with the writer's NULL convention (an
  empty field NULL, `""` the empty string, a bare `NULL` the string), or
  gossms's `.jsonl` (the `_resultSet` line names the columns and their keys;
  numbers are taken as written, `true`/`false` as a bit; `_summary` ends the
  rows; "A whole file" below). A UTF-8 byte order mark at the start of any of them is dropped, so
  Excel's quoted header loads. `.json` is
  refused: export to `.jsonl`. `--in-format` names the format for `--in-file
  -` (stdin, not with `--password-stdin`) or another extension. A blank line
  followed by more rows (a second set), a row with the wrong field count, a
  malformed field, or text that is not in the file's encoding is exit 2 naming
  the line.
  - **A `.csv` or `.tsv` from elsewhere.** `--delimiter` is one ASCII character
    (not a quote or a line break) or `tab`; `--encoding` a name from Import
    Data's list (an unknown one is exit 2, listing them), and without it a
    UTF-16 byte order mark is followed, else UTF-8. `--no-header` reads the
    first row as data: the file's columns are `column1`, `column2`… and load by
    position into the columns `--columns` names, or into every column but the
    computed, `rowversion` and `GENERATED ALWAYS` ones; a different number of
    them is exit 2. `--columns` without `--no-header`, or any of the four with a
    `.jsonl`, is exit 2 before connecting.
  - **A whole file.** A `.jsonl` that is not the whole result is exit 2,
    naming the line: its `_summary` has a `status` other than `ok` or a set
    with `truncated` true, or a cell ends in `--max-col-width`'s marker
    (`…[+n chars]`). `query run -o jsonl` redirected to a file is cut to 200
    rows and 256 characters a cell by default; `data export` never is. With
    `--truncate-first` the file is read to its end before connecting, so the
    refusal comes before the TRUNCATE (stdin through a temporary copy). A
    file with no `_summary` loads, with a warning. A value whose own text
    ends in the marker is refused too: load it from `.csv`. A `.csv` or
    `.tsv` carries no mark of any of this, so a cut one loads as it is
    (`query run -o csv` keeps 200 rows too).
  - **Columns.** Each file column is matched to the table's by name, exactly,
    else the one match ignoring case; a name the table lacks, or two naming
    one column, is exit 2. Computed, `rowversion` and `GENERATED ALWAYS`
    columns in the file are skipped with one warning, so an export of the
    table loads back into it; the table's columns the file lacks take their
    defaults. Set `columns` lists each file column with `action` `load` or
    `skipped (…)`, then the defaulted columns (`file_column` NULL, `default`).
  - **Conversion.** Each cell is parsed for its column's type (an alias
    type's base type) before it is sent, and checked as the driver does not:
    range, precision and scale (a fractional digit the column cannot keep is
    an error, not rounding; trailing zeros do not count, so `12.5000` loads
    into `decimal(10,2)` and `10:00:00.1230000` into `time(3)`; a
    `smalldatetime` refuses any seconds, a `datetime` milliseconds off its
    1/300 s grid — ending in other than 0, 3 or 7), length in the column's unit, `char` text
    encoded to the database's code page and refused by name where it or the
    column's code page lacks a character. The first cell that fails is exit
    2, `line n, column [c]: …`. `sql_variant`, CLR types (`geography`,
    `geometry`, `hierarchyid`), `vector` and Always Encrypted columns are
    `UNSUPPORTED`, exit 11, before loading. A one-column CSV writes a NULL as
    `""`, so it loads every `""` as an empty string, with a warning; `.jsonl`
    keeps them apart.
  - **The load** is one batch, all or nothing: a bad cell, a constraint the
    rows break or a cancel leaves the table as it was (`rows` `0`). NULLs stay
    NULL (KEEPNULLS: a column's default does not replace them); an identity
    column in the file keeps the file's values. CHECK and FOREIGN KEY
    constraints are checked unless `--no-check-constraints` (bcp's default,
    which leaves them untrusted); INSERT triggers fire only with
    `--fire-triggers`; `--tablock` takes a bulk-update lock. `--timeout`
    (default 60 s) bounds the load.
  - **Permissions.** INSERT on the table; ALTER as well to keep identity
    values, or to load with `--no-check-constraints` (or without
    `--fire-triggers`) into a table that has constraints (triggers). The
    server answers a missing INSERT, and a missing ALTER for identity values,
    with Msg 1088 ("does not exist or you do not have permissions"); the
    table was just resolved, so it is `PERMISSION_DENIED`, exit 9, as is Msg
    5304 for the unchecked-constraints case (all live on 17).
  - **`--truncate-first`** runs `TRUNCATE TABLE` before the load. It needs
    `--allow ddl`, ALTER on the table (Msg 1088 without, exit 9), and
    `--confirm` with the table exactly as given (`BLOCKED`, exit 7, before
    connecting otherwise). A TRUNCATE cannot share the bulk load's
    transaction, so a load that fails after it leaves the table empty — the
    hint says so.
  - **`--dry-run`** reads and converts the whole file (a bad cell fails it as
    it would the load), counts `rows`, and loads nothing; with
    `--truncate-first`, `tsql` is the TRUNCATE gosmo would send. A bulk load
    itself has no T-SQL to show.
- **Fragments.** `--where` is spliced as `WHERE (<expr>` + line break + `)`,
  `--order-by` (top only) as `ORDER BY <list>` + line break, so a trailing
  `--` comment ends at its line. A fragment that is blank or leaves a
  string, quoted name or block comment open is exit 2. The composed SELECT
  must classify as one read `SELECT` in one batch with no `;` outside a
  literal or comment and no flag (dynamic SQL, a procedure call), else
  `BLOCKED`, exit 7, before connecting — the record names the statements
  found; `data profile` checks each SELECT it sends. The check keeps a
  fragment from adding a statement; what the
  condition reads is the login's permissions' business.

## Monitoring

`monitor` reads what the server is doing — the DMVs behind SSMS's Activity
Monitor and its performance reports, through gosmo — and `monitor kill` ends
a session. Every `monitor` command is `read` except `kill`, which is `admin`.

- **Permissions.** Every command but `querystore` asks for VIEW SERVER STATE
  before it reads anything, and is `PERMISSION_DENIED`, exit 9, without it —
  `waits` lets a login with only VIEW SERVER PERFORMANCE STATE through on
  SQL Server 2022 and later, which is all `sys.dm_os_wait_stats` needs there: the server would answer the
  session DMVs with the login's own session only, an empty list that reads as
  "nothing is running". `plan cached` and `xevent sessions` do the same.
  `querystore` needs VIEW DATABASE STATE in the database; the server's
  refusal is exit 9. `agent context` lists all three, and ALTER ANY
  CONNECTION for `kill`.
- **No helper procedures.** `sessions` and `blocking` come from gosmo's
  `ActiveSessions`, never from `sp_WhoIsActive` or `sp_block`, which the
  TUI's Sessions and Block tabs install: a read command writes nothing, and
  its columns do not depend on what a server has installed.
- **`-d` is the connection.** The filters that name a database are
  `--session-database` (`sessions`) and `--plan-database` (`top-queries`);
  `querystore` reads the connection's database.
- **`sessions`.** User sessions, the CLI's own left out; `--include-system`
  adds the rest. `command`, `wait_*` are the running request's, NULL for an
  idle session; `cpu_ms`, `reads`, `writes`, `logical_reads` the session's
  totals since login, the running request's so far included
  (`sys.dm_exec_sessions` moves them only when a request ends, so alone they
  showed 0 for a query blocked for minutes); `elapsed_ms` how long the
  running request has run, NULL for an idle session. `text` is the running request's batch, or for an idle
  session the batch its connection sent last (what opened an idle session's
  open transaction), its first 512 characters, auto-parameterized when the
  server parameterized it. `blocked_by` counts a parallel request's blocked
  worker, and the `wait_*` columns are then that worker's. `--active`, and
  `--session-database`, `--login`, `--program` (equal, case-insensitive)
  filter.
- **`blocking`.** One `sessions --include-system` read, built into chains in
  gossms: a head blocks and is not blocked; each chain is the head, then the
  sessions it blocks, depth first, by spid at each level; chains by head
  spid. A session blocked by one the read does not show (ended between, or
  `-2`/`-4`) heads its own chain, `blocked_by` kept. A cycle — a deadlock not
  resolved yet — is reported once, from its lowest spid, `cycle` 1 on its
  members only.
- **`waits`.** `sys.dm_os_wait_stats` is cumulative since the instance
  started (or the last `DBCC SQLPERF(… CLEAR)`, which the server does not
  record): the default, `since` the start and `elapsedMs` the uptime.
  `--interval <sec>` (1–300) reads twice and reports the difference, `since`
  the first read's server time; Ctrl+C during it is exit 130 with no second
  read. A wait type new in the second read counts from zero; one whose totals
  fell (cleared between) is left out with a warning. There is no
  `--reset-baseline`: the CLEAR resets every other tool's baseline on the
  server, and `--interval` measures without it. Idle and background waits are
  left out unless `--all` — the TUI's Waits chart's list (`internal/activity`)
  — and so are wait types with no time and no task. `signal_ms` is clamped to
  `wait_ms` (the DMV updates the two apart). `pct` is the share of all wait
  time counted, not only the `--top` rows shown; `categories` sums all eight
  categories over every type counted.
- **`top-queries`.** `sys.dm_exec_query_stats`, one row per cached
  statement, its totals since `cached_at`: a plan leaves the cache at
  eviction, recompile or restart, so this is no fixed window — Query Store
  (`querystore`) is the durable history. Ranked by the total, or with `--avg`
  per execution (not with `--by executions`: exit 2). `--top` is at least 1
  (default 20; there is no 0-for-all). Times are ms with three decimals (the
  DMV keeps µs); handles and `query_hash` are `0x` upper-case hex;
  `database` is NULL when the plan names none the login can see (the hidden
  resource database included). An unknown `--plan-database` is exit 8.
- **`querystore`.** `--report top` (default), `regressed`, `variation`,
  `forced`, `waits`; `--regressed` is `--report regressed` (with another
  `--report`: exit 2). The window is `--since`–`--until`, default the 24
  hours to the server's now: a time with no zone is the server's local wall
  clock, read in the zone of its `SYSDATETIMEOFFSET`; with `Z` or an offset,
  that instant (unlike `server log`: Query Store's times are
  `datetimeoffset`). Every interval that overlaps the window counts whole; an
  empty window is exit 2. `regressed` compares the window's second half with
  its first (the TUI's Regressed Queries); a query with no executions in the
  first half is left out. `--stat` defaults to `total` for `top` and `waits`,
  `avg` otherwise; `--min-regression-pct` is a whole percentage. `waits`
  (2017+) refuses `--metric` and `--min-exec`, and a `--stat` other than
  `avg`/`total` unless `--wait-category` names one; `--metric log-memory` and
  `tempdb` are 2017+. Before 2017 either is `UNSUPPORTED`, exit 11, before
  any read. Query Store OFF or in ERROR, or `master`/`tempdb`, is exit 8 with
  the `db set <db> --option QUERY_STORE=ON` hint; READ_ONLY reads. Plan
  forcing is not offered.
- **`deadlocks`.** The `xml_deadlock_report` events of `system_health`: its
  event_file, the server keeping only those events, else its ring_buffer
  (one the server cut at about 4 MB, its oldest events missing, is a warning).
  `--since`/`--until` are **UTC**, as the events record time: a time with no
  zone is UTC, one with `Z` or an offset converted; `--until` is exclusive;
  default the 24 hours to the server's now. The server still parses every
  event in the files to find them, so on a busy `system_health` the read can
  take a minute or more (538 000 events on a 2016 instance: 70–80 s, the
  same through `sqlcmd`). Newest first, `--top` (default 20);
  `deadlocksInWindow` counts before the cut. A parallel plan's workers share
  a spid and differ by `ecid`. A report that does not decode is a warning,
  left out. `--deadlock-file <dir>` writes each graph as
  `deadlock_<yyyymmdd_hhmmss_mmm>.xdl` (UTC; `_2`… for two in one
  millisecond), creating the directory; every name is checked first, and an
  existing file without `--force` is exit 2 with **no** file written.
  `system_health` missing, stopped, or with no file or ring_buffer target is
  exit 8, the hint naming the fix.
- **`kill`.** `KILL <spid>` through gosmo, so `--dry-run` prints it.
  Before connecting: a spid outside 1–32767 is exit 2; `--confirm` must
  repeat the spid exactly as given (`087` is not `87`), else `BLOCKED`,
  exit 7; then the `admin` gate (§ Writes). Connected: VIEW SERVER STATE is
  asked first (exit 9, nothing sent: without it every other session looks
  ended), then the session is read and shown as set `session` in every later
  outcome. Gone is exit 8; a system session exit 7; **any** of this
  process's connections (client pid and host, not only `@@SPID`: the KILL
  could travel on another pooled one) exit 2. The server's refusals: Msg 6106
  (ended in between) → 8, 6107 → 7, 6104 → 2, 6102 → 9 with an ALTER ANY
  CONNECTION hint. After a real KILL the session is read again: `ended` is
  true when it is gone or its spid now belongs to another login or process;
  false while it rolls back, a warning naming `KILL <spid> WITH STATUSONLY`,
  not waited for.

## Extended Events

- **`xevent sessions`** lists the server's event sessions
  (`sys.server_event_sessions` with `sys.dm_xe_sessions`); `started` (server
  local time) and `dropped_events` are a running session's, NULL for a
  stopped one; `file` is the event_file target's current `.xel`, else its
  `filename`. Engine-private sessions with no definition
  (`hkenginexesession`, `sp_server_diagnostics session`) are not listed. On
  Azure SQL Database it lists the database's sessions, `scope` `database`,
  and needs no VIEW SERVER STATE.
- **`xevent capture` is `admin`**: it creates a server object, and one left
  behind by a killed process is a lasting change. It needs ALTER ANY EVENT
  SESSION — or, from 2022, CREATE, ALTER … ENABLE, ALTER … DISABLE and DROP
  ANY EVENT SESSION, all four — and VIEW SERVER STATE (the buffer is read from
  the DMVs); a known lack is exit 9 with nothing created. Azure SQL Database
  is exit 11.
- **One short-lived session per run**, `gossms_cli_<UTC
  yyyymmddhhmmss>_<4 hex>`: the template's events, one ring_buffer target with
  `max_events_limit` = `--max-events` (1–100000, default 1000: the buffer keeps
  the newest), `MAX_DISPATCH_LATENCY = 1 s`, `STARTUP_STATE = OFF`. Create →
  start → wait `--duration` (1–600, default 30) + 1 s → read → stop and drop,
  **on every exit path**: a failed step, a CREATE that errored but left the
  session (looked up by name), and Ctrl+C (exit 130 after the drop), the
  cleanup under its own 15 s context. A drop that fails is a warning naming
  the session and the `DROP EVENT SESSION` to run; `sessionDropped` says
  which. `xevent sessions` lists any `gossms_cli_` session a killed process
  left.
- **Templates**, gosmo's SSMS ones by name: `standard`, `tsql`, `batches`
  (Query Batch Tracking), `statements` (Query Detail Tracking), `waits`
  (Query Wait Statistics; the CLI adds `session_id > 0`, which the template
  leaves out, so background waits stay out), `connections`, `deadlocks`; and
  `errors` (`error_reported`, severity ≥ 11), defined in gossms. Count Query
  Locks is not offered (a histogram target).
- **Filters are the server's**, ANDed into every event's predicate:
  `client_app_name <> 'goSSMS - CLI'` always (every gossms command-line
  call's events, not only this one's: a capture cannot watch another
  gossms command, and `--program 'goSSMS - CLI'` keeps nothing),
  `--session-database`, `--login`, `--program` (exact names), and
  `--min-duration-ms` on the completed batch, RPC, statement and module
  events only. The actions that fill the columns are added to every event.
- **Events**, oldest first (by time, then `event_sequence`): durations and
  CPU µs → ms with three decimals (`wait_info`'s duration is already ms);
  `text` is the batch, statement, message, deadlock graph, `sql_text`, else
  the wait type. Under `-o jsonl` each row adds `data`, `{"fields":{…},
  "actions":{…}}`, a column of type `json` (§ `json`). Fewer kept than
  `eventsSeen` (the target's processed count), or a truncated ring buffer
  (about 4 MB), is a warning: shorten `--duration` or filter tighter.
- **`--dry-run`** reads and checks as a run does, then prints the CREATE,
  START, STOP and DROP as `tsql`; nothing is created.

## Security

`security` reads and changes who may do what, through gosmo; the reads are
`read`, every change `admin`. Each is reversible, with `--dry-run` its
safeguard, so none takes `--confirm` but a permission change that would lose
column entries (below).

- **Scope.** A principal is a user, then a database role, then an
  application role, of the connection's database (`-d`); with `--scope
  server` (the reads, `role add-member/remove-member`) a login, then a server
  role. `grant`, `deny` and `revoke` have no `--scope`: it follows `--on`
  (`SERVER` → a login or server role). A name not found is exit 8 with a hint
  naming the other scope when it has the name, or the user a login maps to
  here — the likeliest slip is a login name in database scope.
- **Metadata visibility.** A login without VIEW DEFINITION (VIEW ANY
  DEFINITION on the server) sees no other principal, so naming one is exit
  8, not 9 — the server hides it rather than refusing.
- **`permissions`** lists the principal's explicit entries (securables, then
  columns) and `memberOf`, since what a role gives is not an entry of the
  member's. `--effective` reads `fn_my_permissions` under `EXECUTE AS` at
  database or server level only — a schema SELECT given through a role does
  not show — and needs IMPERSONATE on the principal (or sysadmin/db_owner):
  Msg 15517/15406 is exit 9. A role cannot be impersonated, so `--effective`
  for one is exit 2 before anything is sent.
- **`grant`/`deny`/`revoke`.** `<permission>` is checked against gosmo's list
  for the securable's class before anything is sent (exit 2, the hint listing
  the ones it takes); several, comma-separated, are one statement each, in
  order, and a failure after the first warns which stayed. `--columns` are
  read against the table's or view's columns first. The answer's
  `permissions` set is read back; **a change it does not show is a warning**:
  SQL Server answers a statement naming sa, dbo, the securable's owner or the
  caller itself with an informational message only and records nothing.
  Msg 4611 (dependent grants) is exit 5 hinting `--cascade` or
  `--grant-option-only`.
- **Column entries.** SQL Server clears the same permission's entries on
  single columns when a statement names the whole table, view or table-valued
  function, whoever granted them and without a message: REVOKE all of them,
  DENY the GRANTs, GRANT the DENYs (the columns become readable),
  `--grant-option-only` their grant option. The opposite statement does not
  bring them back, so that is `BLOCKED`, exit 7, naming the columns — with
  `--dry-run` too — until `--confirm` repeats the `--on` value; `--columns`
  avoids it. A wrong `--confirm` is refused before connecting. A statement
  the server will refuse anyway (Msg 4611, no `--cascade`) is not asked about.
- **Role membership** reads the role and the member first; already a member
  (or not one, for `remove-member`) is a warning, and the statement is still
  sent. `isMember` is read back.
- **Permissions.** Granting needs CONTROL on the securable, the permission
  WITH GRANT OPTION, or db_securityadmin (CONTROL SERVER or securityadmin on
  the server); membership needs ALTER ANY ROLE (a fixed role: db_owner). The
  server's refusal is exit 9 with the hint. `agent context` lists ALTER ANY
  ROLE when the login is known to lack it; the grant rights depend on the
  securable and are left to the server.

## Agent jobs

`job` reads SQL Server Agent's jobs from msdb and starts, stops, creates,
changes or deletes one; `list`, `show` and `history` are `read`, the others `admin`, and
only `delete` takes `--confirm`.

- **sysadmin or an msdb Agent role.** gosmo reads msdb's job tables for a
  sysadmin, and for anyone else msdb's `sysjobs_view` and `sp_help_job*`
  procedures, which apply msdb's own visibility, as SSMS shows it:
  SQLAgentUserRole sees and starts or stops the jobs the login owns,
  SQLAgentReaderRole sees every job and starts or stops its own, and
  SQLAgentOperatorRole sees, starts and stops every job. A job the login
  cannot see is exit 8, a start or stop Agent refuses (Msg 14393) exit 9,
  and a login in none of the roles is exit 9 on every `job` command.
  `agent context` lists the `job` commands when the login is known to be in
  neither sysadmin nor an Agent role. Without sysadmin a step under a proxy
  the login is not granted shows its `proxy_id` but no `proxy`, with a warning
  on `show`, and `state` tells only
  `executing` from `idle`.
- **Times are the server's local wall clock**, as msdb stores them, with no
  zone. A `--since`/`--failed-since` with a zone (`Z`, `+01:00`) is turned
  into the server's local time first (one clock read); one without is taken
  as server local.
- **Agent not running** is exit 11 for `start` and `stop` (a dry run too);
  the reads still work. Agent answers every refusal with Msg 22022, told
  apart by its text: already running, or a start already pending (the
  job still reads idle, so the read cannot catch it) → exit 7, Agent
  stopped → 11, not running (on `stop`) → the idle answer below.
- **`start` is asynchronous.** Without `--wait` it returns once Agent has the
  request. `--wait <sec>` (1–86400) reads the job every 2 s until a run newer
  than the one read before is recorded and the job is idle, then reports the
  outcome and that run's `history` rows. A failed run is exit 0 with a
  warning quoting the failed step's message (the command did its job); the
  bound passing is exit 6, `TIMEOUT`, the job still running; Ctrl+C is 130
  and the job keeps running. Already running is exit 7, nothing sent; a
  disabled job starts, with a warning.
- **`stop`** of a job the read shows idle sends nothing: `stopped` false and a
  warning, exit 0. Otherwise `sp_stop_job`, then `stateAfter`, which can
  still read executing: stopping is asynchronous too.
- **`create`** makes a job with one step (its command is the T-SQL input;
  stored as given, neither run nor checked — `query parse` checks T-SQL) and at
  most one schedule of its own, named after the job unless `--schedule-name`. The timing
  options, in the server's local time:

  | `--schedule` | Needs | Takes |
  |---|---|---|
  | `once` | `--start-date` | `--at` |
  | `daily` | | `--at`, `--every` (days), `--repeat-minutes`, `--start-date` |
  | `weekly` | `--days` | the same, `--every` in weeks |
  | `monthly` | `--day-of-month` (a month without it is skipped) | the same, `--every` in months |
  | `agent-start` | | none |

  `--at` defaults to 00:00; `--repeat-minutes` repeats from `--at` to the end
  of the day; `--start-date` defaults to the server's today. The job, the step
  and the schedule are three writes, not one transaction: a refused step or
  schedule leaves the job, and the answer says what it holds. With Agent
  stopped the job is still created, and a schedule adds a warning. More steps
  or a shared schedule are not offered: use the TUI, or `query run`.

  `--step-type cmdexec`, `powershell` or `ssis` makes the command an operating
  system command, a PowerShell script or the arguments of `dtexec`, run on the server's host as the Agent service
  account or `--proxy`. Agent refuses one without a proxy when the job's owner
  is not sysadmin. A cmdexec step succeeds on `--success-exit-code` (0). Windows
  only: msdb on Linux takes such a step but Agent there cannot run it, so the
  command refuses it.

  Agent reads `$(` in a command of any type as one of its tokens, in strings
  and PowerShell comments too (not in `--` or `/* */` comments). Such a step is
  stored but does not start, unless each is an escape macro
  (`$(ESCAPE_NONE(DATE))`); a dry run and a real run both warn of it.
- **`set`** enables, disables or renames, in one call. Disabling stops the
  schedules, not a run under way (a warning says so). A rename keeps
  schedules, history and alerts; a script that starts the job by name breaks.
- **`delete`** has no undo: steps, run history and every schedule no other job
  uses go too, and a run under way is ended (a warning says so). The dry run
  lists the schedules. A `syspolicy_*` job can be deleted, with a warning.
- **`create`, `set` and `delete` work with Agent stopped.** `create` needs
  sysadmin or an Agent role, and sysadmin for another `--owner` (exit 9);
  `set` and `delete` need sysadmin or the job's ownership: another's job is exit 9 (Msg 14525), except that
  SQLAgentOperatorRole may enable or disable it (`set` without `--new-name`).
  A job a master server sent (Msg 14274) is exit 7.

## Maintenance

`maint` backs up and restores databases, checks their consistency and
maintains indexes and statistics, through gosmo. `backup-history` and
`index-fragmentation` are `read`; `backup`, `restore` and `checkdb` are
`admin`; `index-rebuild` and `update-stats` are `ddl` — each the class
`query run` gives the T-SQL it sends (§ Safety).

- **Backup.** `--to` is a path on the server, written by the SQL Server
  service account (Msg 3201 when it cannot), or an https URL; repeated, it
  stripes. Without it the file goes to the instance's default backup
  directory. A backup of tempdb or a snapshot, or a log backup of a SIMPLE
  database, is exit 2 before anything is sent; a differential or log backup with no full
  before it is the server's 3035/4214, exit 5, with a hint. The new set is
  read back from the file (`setNumber`, sizes, `compressed`,
  `hasChecksums`). `--init` overwrites the media and needs `--confirm`. Needs
  BACKUP DATABASE / BACKUP LOG (db_backupoperator, db_owner, sysadmin).
- **`backup-history`** reads msdb, so a dropped database keeps its history.
  `--last` is one row per database and type with the recovery model, warning
  of a database with no full backup, or in FULL/BULK_LOGGED recovery with no
  log backup.
- **Restore** is one backup set per call: the media is read first, a dry run
  included (`backup`: every set it holds, `selected` marking the one used;
  `files`: each file's planned path). Several sets need `--file-number`
  (exit 2 without — RESTORE would read set 1, the oldest). Files go where the
  backup recorded them, or, over an existing database without a move, to
  *that* database's own paths; `--move-to-default` puts each into the
  instance's default directories as `<database>_<logical name>`, the way to
  restore a copy beside the original. A planned path another database's file
  holds is exit 7 before sending. Over an existing database it needs
  `--confirm` (§ Writes); a database in an availability group is exit 7, the
  system databases are exit 7, the connection's own database exit 2. Chains
  are the caller's: `--norecovery` (or `--standby`) and then the next
  differential or log restore. `--verify-only` is RESTORE VERIFYONLY and
  nothing else. Reading the media needs CREATE DATABASE, `--verify-only`
  included; restoring over a database needs dbcreator, sysadmin or db_owner of
  it. Only the shared-access-signature form of a URL works (a credential
  named for the container): gosmo's media reads take no credential.
- **`checkdb`** runs `DBCC CHECKDB … WITH NO_INFOMSGS, ALL_ERRORMSGS,
  TABLERESULTS` on the database (default the connection's; not ONLINE: exit
  2). The `errors` set holds the error rows, the per-table and database
  summaries left out, with object ids (the message names the object);
  `allocationErrors`, `consistencyErrors` and `minimumRepair` come from them.
  **Corruption is exit 0 with a warning** naming the minimum repair level:
  the command did its job. There is no repair option. Needs db_owner or
  sysadmin (Msg 7983, exit 9).
- **`index-fragmentation`** is one `sys.dm_db_index_physical_stats` read of
  the connection's database, user tables and indexed views, heaps left out,
  partitions folded, most fragmented first, each row with a `suggestion`,
  Microsoft's guideline and advice only: `reorganize` from 5 to 30 %,
  `rebuild` above, `none` below. Needs VIEW DATABASE STATE (Msg 297, exit 9).
- **`index-rebuild`** rebuilds or (`--reorganize`) reorganizes one index or
  all of a table's or indexed view's, reporting LIMITED fragmentation before
  and after. `--online` where the edition has no online index operations
  (not Enterprise, Developer, Azure SQL Database or Managed Instance) is exit
  11, a dry run included. Rebuilding a disabled index enables it (a
  warning); reorganizing one is exit 2.
- **`update-stats`** updates one object's statistics, or one
  (`--statistic`, an index's named as the index); none of `--fullscan`,
  `--sample-percent`, `--resample` is the server's default sample. `--all` is
  `sp_updatestats` for the database (`--resample` only), which needs db_owner
  (Msg 15247, exit 9); one object's needs ALTER on it (Msg 1088, exit 9).
- **Permissions.** `agent context` lists BACKUP DATABASE, BACKUP LOG, CREATE
  DATABASE (in master, or CREATE ANY DATABASE), db_owner and VIEW DATABASE
  STATE when the login is known to lack them, with the commands each breaks;
  `--target-database <name>` makes the `backup` and `checkdb` rows answer for
  the database they will act on.

## sqlpackage

`gossms sqlpackage` takes the command line of Microsoft's sqlpackage, so that one
which works there works with `gossms` in front. Today the only action is
`Inspect`, which is ours; the others are read and checked in full, then refused
(exit 2) until their step of `docs/sqlpackage-plan.md`.

- `sqlpackage` must be the first word. Nothing of § Syntax and § Global options
  holds after it: no `-o`, no `--max-rows`, and no limit on the answer.
- A parameter is `/Name:value`, `-Name:value` or `--Name:value`, by its name or
  short name, in any case. The dashes are for Git Bash on Windows, which rewrites
  a word that starts with a slash as a path. A switch is `:True` or `:False`,
  alone for true, or `/Quiet+` and `/Quiet-`.
- `/p:Name=Value` is a property, `/v:Name=Value` a SQLCMD variable. Of a variable
  given twice the first value counts, as with Microsoft's, with a warning; any
  other parameter given twice is an error, as is an unknown one.
- What gossms knows but does not support is accepted at its default and refused at
  any other value. `/ThreadMaxStackSize:` and `/p:Storage=` are accepted
  without effect, with a warning.
- `@file` (or `/@file`) is a response file in Microsoft's form, not that of
  § Response files: words parted by white space, `"…"` around those that hold any,
  `#` at the start of a word for a comment. A backslash is only a backslash. A file
  can name another, relative to the working directory.
- `/?` is help, `/Action:Inspect /?` that of an action, `/version` the version.
- Ours: `/OutputFormat:text|json`; `/SourceProfile:`, `/TargetProfile:`;
  `/SourcePasswordEnv:<VAR>`, `/SourcePasswordStdin` and the same for the target;
  `/ConfirmDatabase:`; `/p:AllowUnsupportedObjects`, `/p:SnapshotIsolation`.
- **Secrets.** `/SourcePassword:`, `/TargetPassword:`, `/AccessToken:` and a
  connection string with a password are accepted, with a warning on stderr. No
  message shows one, nor the text after one that was cut at a space. The password
  from a variable or from the first line of stdin is the better way.

**Inspect** reads the whole package: the checksum of the model, every row against
its table's columns, and every part to its end. A damaged one is `GENERAL_ERROR`,
exit 1, with what could be read still shown, `sound` false and all the damage in
its set. A model element that gossms does not know, or a row count other than that
of `Origin.xml` (the source catalog's count), is a warning.

## Safety

`internal/cli/safety` puts every statement into an operation class by its
leading keywords:

| Class | Examples | Needs |
|---|---|---|
| `read` | `SELECT` (a Fabric warehouse's FROM-first `FROM … [SELECT …]` too), `USE`, `SET` session options, `DECLARE`, `PRINT`, `RAISERROR` (not `WITH LOG`), `EXECUTE AS`, catalog procedures on the read allow-list (`sp_help`, `sp_helptext`, `sp_spaceused`, `sp_who2`, …; Agent's `msdb.dbo.sp_help_job*`), qualified as below, `DBCC SHOW_STATISTICS`/`SQLPERF`/`OPENTRAN`/`INPUTBUFFER`/`TRACESTATUS`/`USEROPTIONS` | nothing (the default) |
| `write` | `INSERT`, `UPDATE`, `DELETE`, `MERGE`, transaction control (`BEGIN TRAN`, `COMMIT`, …), Service Broker (`SEND`, `RECEIVE`, `BEGIN DIALOG`, `MOVE`/`GET`/`END CONVERSATION`), `WRITETEXT`/`UPDATETEXT`, `NEXT VALUE FOR` (even in a `SELECT`: it advances the sequence), `COPY INTO` (Fabric Warehouse, Synapse), a procedure not on the read allow-list, dynamic SQL, `OPENQUERY`/`OPENROWSET` | `--allow write` |
| `ddl` | `CREATE`/`ALTER`/`DROP` of objects, `TRUNCATE`, `SELECT … INTO`, `DISABLE`/`ENABLE TRIGGER` (of a table or database trigger), `ADD [COUNTER] SIGNATURE`, `ADD`/`DROP SENSITIVITY CLASSIFICATION`, `UPDATE STATISTICS`, and the system procedures that do what those statements do: `sp_updatestats`, `sp_createstats`, `sp_autostats`, `sp_rename`, `sp_refreshview`, `sp_refreshsqlmodule`, `sp_recompile`, `sp_add`/`update`/`dropextendedproperty`, `sp_[un]bindrule`, `sp_[un]bindefault`, `sp_settriggerorder`, `sp_tableoption`, `sp_indexoption`, `sp_changeobjectowner`, `sp_addtype`/`sp_droptype`, the plan-guide procedures | `--allow ddl` |
| `admin` | `ALTER DATABASE`, `ALTER SERVER`, server-scoped triggers (create, alter, drop, enable, disable `… ON ALL SERVER`), logins, users, roles, keys and certificates, `GRANT`/`DENY`/`REVOKE`, `BACKUP`, `RESTORE`, `KILL`, `SHUTDOWN`, `RECONFIGURE`, `CHECKPOINT`, `SETUSER`, `RAISERROR … WITH LOG` (it writes the error log, as `xp_logevent` does), `sp_configure`, `sp_addmessage`/`altermessage`/`dropmessage`, `sp_rename` of a `DATABASE` and `sp_settriggerorder` of a `SERVER` trigger (or with a variable there), `xp_` procedures not on the read list, every procedure msdb ships however it is qualified (below), `DBCC` not on the read list | `--allow admin` |

`query classify --file <path>` shows each statement's class and why. The
classifier reads the script with gossms's one lexer (`internal/sqltext`), so a
keyword in a comment, literal or quoted identifier
means nothing. It fails closed: an unrecognised statement, dynamic SQL and a
procedure not on the read allow-list are `write` at least, and a class keyword
anywhere in a statement raises it (`SELECT 1` followed by `DISABLE TRIGGER`
on the next line, which the statement splitter merges, is `ddl`; so is a
merged `UPDATE STATISTICS`, never `UPDATE`'s `write`). The verbs and their
classes are one table that both the leading-keyword rule and the floor read,
so a statement nested behind `IF`, `ELSE`, `WHILE` or `BEGIN` keeps the class
it has alone (`IF @x = 1 SETUSER 'u'` is `admin`). A verb that is also a
common name is matched only as its phrase (`SEND ON CONVERSATION`, `ADD
SIGNATURE`, as `NEXT VALUE FOR`), so a column named `send` or `add` stays
`read`. It is a
guardrail, not the security boundary: that is the login's permissions.

A read allow-list procedure is `read` only under a name the server resolves to
the real one. A system `sp_` procedure (`sp_who`, `sp_help`, …) takes no
schema, `dbo` or `sys`, with any database part (`sp_who`, `master..sp_who`,
`db.sys.sp_who`); `evil.sp_who` is the user's own procedure and `write`. An
`xp_` one (`xp_readerrorlog`, `xp_fixeddrives`, `xp_msver`) is `read` only
unqualified (`xp_msver`, `db..xp_msver`), as `sys.` or as `master.dbo.`,
because `dbo.xp_…` in any other database is that database's own procedure
(`write`). An Agent procedure (`sp_help_job`, `sp_help_jobhistory`,
`sp_help_jobstep`, `sp_help_jobactivity`, `sp_help_jobschedule`,
`sp_help_schedule`) lives in msdb, so it is `read` only as `msdb.dbo.<name>` or
`msdb..<name>`: unqualified it resolves to the current database's own
procedure, which the classifier, running without a connection, cannot rule
out, so it is `write`. `sp_WhoIsActive`, `sp_block` and `sp_monitor` are not on
the list: the first two are user code (sp_WhoIsActive writes to its
`@destination_table`), and `sp_monitor` updates `master.dbo.spt_monitor`.
`sp_spaceused` with `@updateusage` (named, or as its second argument) set to
anything but the literal `'false'` runs `DBCC UPDATEUSAGE` and is `admin`.

A procedure msdb ships (`sp_send_dbmail`, `sp_purge_jobhistory`,
`sp_delete_backuphistory`, `sysmail_*`, the Agent ones, …; the list was taken
from `msdb.sys.procedures` on SQL Server 17) is `admin` however it is
qualified: after `USE msdb`, which is `read`, the bare name is msdb's own, and
the classifier cannot know the session's database. So is any `sp_` procedure
called as `msdb.<schema>.<name>`. The Agent reads above are the exception.

A run's check refuses, in this order, the first of:

1. a script above the allowed class — the lower of `--allow` and the profile's
   ceiling (`max_allow`, which no `--allow` raises). The refusal names the
   statements above it: `STATEMENTS: UPDATE Sales.Customer (line 1)`;
2. `SET PARSEONLY`, `SET NOEXEC` or `SET SHOWPLAN_*` `ON`: modes the command
   line runs itself;
3. with a transaction, and with `--max-rows-affected`, what it cannot hold or
   count (§ Transactions).

A refusal is `STATUS: BLOCKED`, `ERROR_CODE: BLOCKED`, exit 7, with
`DETECTED_CLASS`, `ALLOWED_CLASS` and `STATEMENTS` among the record's fields
and a hint naming the `--allow` that would do — or saying that the profile's
ceiling is what refuses.

## Writes

The commands that change a server through gosmo — `server config
set/reset`, `server traceflag on/off`, `db set`, `db scoped-config set`,
`db create`, `db drop`, `data import`, `monitor kill`, `xevent capture`,
`security grant/deny/revoke`, `security role add-member/remove-member`,
`job start/stop/create/set/delete`, `maint backup`, `maint restore`, `maint checkdb`,
`maint index-rebuild` and `maint update-stats` — share one layer
(`internal/cli/cmd/write.go`). Each is class `admin`, except `data import`
(`write`, `ddl` with `--truncate-first`) and `maint index-rebuild` and
`update-stats` (`ddl`). `data import` answers a load
count, `monitor kill` the session and whether it ended, `xevent capture` the
events it caught, `db create` the database read back, `db drop` the
database as it stood, `security grant/deny/revoke` the principal's entries on
the securable, `security role` the membership read back, `job start/stop`
the job's state (with `--wait`, the run's outcome), `job create` the job read
back, `job delete` the job as it stood, `maint backup` the set
read back from its file, `maint restore` the database's state, `maint
checkdb` what the check found, `maint index-rebuild` the indexes'
fragmentation before and after and `maint update-stats` the statistics read
back — not a
before/after change set (§ Commands, § Data,
§ Monitoring, § Extended Events).

- **The gate.** `--allow` and `--dry-run` are options of the writing
  commands and `query run`, not global ones: a read command does not take
  them. Before connecting, the command's class is checked against `--allow`
  (default `read`) capped by the profile's `max_allow`, with `query run`'s
  wording: a refusal is `BLOCKED`, exit 7, with `detectedClass` and
  `allowedClass` and a hint naming the `--allow` that would do, or the
  ceiling that refuses. Nothing is dialed. A dry run is gated too, so
  `--dry-run` still needs `--allow admin`.
- **Dry run.** `--dry-run` connects and reads what the command checks, then
  runs the write under gosmo's `WithScript`, which captures the statements
  instead of sending them. The status stays `OK`; the record gains `dryRun:
  "true"` and `tsql`, gosmo's exact batch (verbatim in text), and the set is
  `planned_change`. Every writing run carries `dryRun`, `"false"` on a real
  one, after the command's own fields. That `tsql` is what the real run then
  sends, statement for statement: `TestDryRunFidelity`
  (`internal/cli/cmd/dryrun_fidelity_test.go`) runs each writer both ways over
  gosmotest servers and compares the dry run's `tsql` with the script of the real
  run's writes (less the `schedule_id` read-back around `job create`'s
  `sp_add_jobschedule`, and a bulk load's row count with `rows`). Every writing
  command writes through gosmo directly: the real run's writes are what
  gosmo's statement observer reports gosmotest accepted, rendered as
  `WithScript` renders them. A new writing command adds a case to
  `fidelityCases` — `TestDryRunFidelityCoversEveryWriter` fails on a
  command with `--dry-run` and none. `query run` and `plan
  actual` are exempt: their `--dry-run` classifies and prints no T-SQL.
- **Before and after.** A real run reads the state again after writing and
  reports a `change` set — `before`, `requested`, `after` — so the answer is
  the server's, not the request echoed. An `after` that is not the requested
  value is a warning.
- **Failures.** A write the server refuses is exit 5 (`SQL_ERROR`) with the
  `change` set still read back, so what landed shows; the first failure stops
  a multi-step run. A refusal for permission is `PERMISSION_DENIED`, exit 9,
  with a hint naming the permission — Msg 15247 included, which gosmo reads
  as "missing or denied" (`NOT_FOUND` for a read): a writing command has just
  read the name, so each maps it to `PERMISSION_DENIED` itself (`server config
  set` once did not, and answered exit 8) — Msg 1088 too, for `maint
  index-rebuild` and `update-stats`. A refused `ALTER DATABASE`, `BACKUP` or `RESTORE` (a media read too) reports the
  error that says why — its code too (a BACKUP refused Msg 262 is
  `PERMISSION_DENIED`) — not the contentless Msg 5069 or 3013 that ends it. A value
  gosmo refuses before sending is exit 2.
- **Flags that lift a check** are per command and lift only gossms's own
  checks, never the server's:
  - `--accept-risk` (`server config set/reset`): past a blocked value
    (§ Server configuration).
  - `--override` (`server config set/reset`): `RECONFIGURE WITH OVERRIDE`.
  - `--confirm <name>` (`db set`, with `--rollback-immediate`): the database's
    name exactly as given. `--rollback-immediate` rolls back and disconnects
    every other session in the database, so without a matching `--confirm`
    it is `BLOCKED`, exit 7, before connecting.
  - `--confirm <table>` (`data import`, with `--truncate-first`): the table
    exactly as given, likewise.
  - `--confirm <spid>` (`monitor kill`, always): the spid exactly as given.
  - `--confirm <name>` (`db drop`, always): the database's name exactly as
    given. `--close-connections` does not stand in for it.
  - `--confirm <name>` (`job delete`, always): the job's name exactly as given.
  - `--confirm <database>` (`maint backup`, with `--init`): the database's name
    exactly as given; `--init` overwrites every backup set the file holds.
  - `--confirm <database>` (`maint restore`, when the database exists): the
    name exactly as given — a restore overwrites it, with or without
    `--replace`. Not needed for a differential or log restore onto a database
    left RESTORING, nor with `--verify-only`; `--close-connections` does not
    stand in for it.

  The global `--force` keeps its one meaning: replace an existing file the
  command writes — `--out-file`, `--plan-file`, `--script-file`, or the
  files `--deadlock-file` writes.
- **Permissions.** `agent context` lists ALTER SETTINGS, sysadmin, ALTER,
  ALTER ANY DATABASE SCOPED CONFIGURATION, ALTER ANY CONNECTION, ALTER ANY
  EVENT SESSION (met by 2022's four narrow rights together), CREATE DATABASE
  (in master, or CREATE ANY DATABASE), BACKUP DATABASE, BACKUP LOG, ALTER ANY
  ROLE, IMPERSONATE ANY LOGIN and db_owner when the login is known to lack
  them, with the commands each breaks (§ Security, § Agent jobs,
  § Maintenance). IMPERSONATE on one principal and the grant rights depend on
  the principal or securable and are not probed: the server's refusal is
  exit 9 with a hint.

## Audit log

Every call that reaches a class above `read`, and every refusal (`BLOCKED`),
appends one JSON line to `audit.jsonl` beside `config.json`
(`os.UserConfigDir()/gossms/`), created owner-only (`0600`). Reads are not
logged. The log is always on: no option, environment variable or profile
field turns it off (`internal/cli/audit`).

```json
{"ts":"2026-10-30T09:12:44.031Z","profile":"dev","server":"devsrv,1500","database":"app","login":"agent","command":"query run","class":"write","dryRun":false,"args":["--sql=sha256:5f1c…","--profile=dev","--allow=write"],"sqlSha256":"5f1c…","outcome":"ok","exit":0}
```

- `class` is what the call reached: the script's class for `query run` and
  `plan actual`, the command's for a writing command; for a refusal, the
  class detected. `outcome` is the envelope's status, `exit` the exit code.
- `server`, `database` and `login` are the connection's, read without
  connecting, so a refusal has them too: `login` is the login name, or
  `(integrated)` / `(entra)` for a method without one.
- `args` is the command line rebuilt from the parse — positional arguments,
  then each option given (on the command line or by its environment
  variable) as `--name=value` — so a response file or a short alias records
  alike. The options that carry T-SQL or data — `--sql`, `--sql-base64`,
  `--param`, `--where` — are recorded as `sha256:<hex>` of their value;
  `sqlSha256` is the hash of the script as read (the file's text for
  `--file`, whose path is recorded as given). A password never reaches the
  command line (`--password-env` names a variable; `--password-stdin` reads
  stdin), so it never reaches the log. `sqlpackage` does take one: its line has
  `***` for every secret, and only the names of its `/p:` and `/v:`.
- Lines are appended under the file's lock (`config.json`'s `WithLock`), so
  calls running at once never interleave.
- **A change the log cannot record is not made.** Before a call above
  `read` connects — after its `--allow` check, its dry run included — the
  log is opened for appending; if that fails the call is refused with
  `GENERAL_ERROR`, exit 1, naming the reason. Reads still run. Should the
  append itself then fail, the result carries a warning.
- The log is rotated by size: the line that would take `audit.jsonl` past
  10 MiB first renames it to `audit.jsonl.1` — replacing an older `.1`, the
  one generation kept — and starts a new file, under the same lock, so no
  line is lost or split across the two. A line longer than the cap still
  lands in an empty log. A rename that fails fails the append (the line is
  not written past the cap), which surfaces as the warning above.

## The import rule

`internal/cli` never imports `internal/tui`, any `tuikit` package, or tcell:
the command line runs without a screen. The lexer it shares with the editor is
the stdlib-only `internal/sqltext`. See `ARCHITECTURE.md` § Why split this way.
