# Policy Management: SSMS reference

What SSMS 22 shows and emits for Management ▸ Policy Management, recorded on
SQL Server 2025 (17.0.1165.4), 2026-12-22. It is the baseline the gossms
implementation is compared with. Generated scripts and an exported policy are
in gosmo's `testdata/policy/ssms/`.

## Object Explorer

Policies ▸ (System Policies ▸ …, user policies); Conditions ▸ (System
Conditions ▸ …, user conditions); Facets ▸ flat list by display name. A disabled
policy has a red x on its icon.

| Node | Menu (Start PowerShell and Reports omitted) |
|---|---|
| Policy Management | Disable, Enable, Manage Categories, View History, Refresh, Properties |
| Policies | New Policy, Evaluate, Import Policy, View History, Filter, Refresh |
| Conditions | New Condition, Filter, Refresh |
| Facets | Refresh |
| User policy | New Policy, Evaluate, View History, Enable, Disable, Export Policy, Script Policy as (CREATE To, DROP To), Delete, Refresh, Properties |
| System policy | Evaluate, View History, Export Policy, Script Policy as, Refresh, Properties |
| User condition | New Condition, Script Condition as, Delete, Refresh, Properties |
| System condition | Script Condition as, Refresh, Properties |
| Facet | New Policy, New Condition, Refresh, Properties |

There is no Rename on any menu, and Name is read-only in Condition Properties.
F2 was not tested. The rename procedures exist (`dmf_variants.sql`).
Filter on Policies offers Name (Contains) and Creation Date (Equals).

gossms departs from this in the tree: user policies and conditions do have
Rename, Conditions can also be filtered on Creation Date, the two System folders
have the filter too, and Enable is withheld from a policy evaluated on demand,
which the server refuses to enable. System objects are protected in gossms, as
in SSMS, and not by the server: it deletes and renames one like any other.

Details columns: Policies has Name, Category, Created, State (`True`/`False`).
System Policies, Conditions and Facets have Name only.

gossms's grids show more: a policy's evaluation mode, check condition and facet,
a condition's facet and expression, a facet's modes, property count and targets.
A selected facet lists its dependent conditions and policies, which SSMS has
only in Facet Properties.

## Dialogs

- **Policy Management Properties**: Enabled, HistoryRetentionInDays, LogOnSuccess.
  gossms makes Enabled read-only for a policy administrator (§ Permissions) and
  on Express and Azure SQL Edge, where the server refuses to turn it on
  (Msg 34054, from the procedure's source, not run there).
- **Manage Policy Categories**: editable grid, Name and Mandate Database
  Subscriptions, with a blank row to add. `<Default>` is listed first and is not
  a row in `syspolicy_policy_categories`.
  gossms departs from this: the grid also counts each category's policies and
  database subscriptions, `<Default>` is a note (it always applies to every
  database), and the selected category is edited below the grid. Remove is
  refused while a policy or a subscription uses the category, as on the server
  (Msg 34012). A category that holds a system policy keeps its name; the server
  would rename it. One Apply is one transaction. Subscriptions are only counted.
- **Condition**, General: Name, Facet (fixed after creation), Expression grid
  (AndOr, Field, Operator, Value), property description below. Row menu: Insert,
  Delete, Group, Ungroup Clauses. "..." on Field or Value opens Advanced Edit:
  free text plus a function and property list.
  Operators for Boolean: `=`, `!=`. For the CompatibilityLevel enum: `=`, `>=`,
  `>`, `<=`, `<`, `!=`, `IN`, `NOT IN`. Boolean and enum values are drop-downs.
- **Condition**, other pages: Description (text, created/modified by and date);
  Properties adds Dependent Policies (Name, Enabled, History, Created).
  gossms departs from this: the groups are two parenthesis columns, "Reads as"
  shows the whole expression with nested AND and OR in parentheses, a system
  condition is read-only, and there is no Advanced Edit. A clause with a function
  or an element gossms does not know is shown and stored back unchanged. AND
  binds tighter than OR; an OR a stored tree nests directly under an AND is shown
  as a group. An expression is written only when it was edited.
- **Policy**, General: Name, Enabled, Check condition (tree by facet, plus New
  condition), Against targets, Evaluation Mode, Server restriction. Enabled is
  greyed for On demand. On schedule adds a required Schedule with Pick and New.
  Each target set has a checkbox and one line per level ("Every Table / in Every
  Database"); each "Every" is a menu: Every, or New condition. With one target set
  it starts ticked, with several (Multipart Name) all start clear.
- **Policy**, Description: Category (with New), Description, help hyperlink text
  and address (Test Link), created/modified.
  gossms departs from this: the targets are a grid with a line per level, and
  "Selected line applies to" is the "Every" menu. There is no Pick or New for a
  schedule or a category, no New condition and no Test Link: each list offers
  what exists. A server restriction is withheld on change, where the server
  refuses it. A policy with nothing ticked can be saved, and the page says so.
  A description's line ends are stored as CRLF, as SSMS writes them: its text box
  shows a lone LF as nothing, with the lines joined.
- **Facet Properties** (read-only): Description, Applicable target types,
  Properties with descriptions; pages Dependent Policies and Dependent Conditions.
  gossms adds the internal name, the evaluation modes and, for the selected
  property, its operators and values. On a facet, New Condition opens with the
  facet selected; New Policy lists the facet's conditions first and chooses none.
- **View History**: the Log File Viewer with Policy History ticked. Columns: Date,
  Policy Name, Target, Details, Message, and more to the right.
  gossms departs from this: Policy History is its own panel, one per server, with
  a policy selector, All or Failed results, a filter and Export. Details shows
  the clauses that failed with their actual value, and the pane below every
  clause, actual and compared value, where SSMS shows the stored XML. An evaluation
  with no target result (stopped by an error, or never finished) has a row of its
  own. A read takes the newest 1,000 evaluations and 1,000 target results.
- **Import**: Files to import, Replace duplicates with items imported (off),
  Policy state: Preserve (default), Enable all, Disable all.
  gossms departs from this: one file at a time, read and compared before
  anything is imported, with a line for each object in it. There is no Replace
  box: the import asks when it would replace something, and names the other
  policies a changed condition is used by. Policy state starts at Disabled. A
  system policy or condition is never changed. § Policy files has the rest.
- **Evaluate**: Policy Selection and Evaluation Results pages; per-target View
  shows each clause with expected and actual value.
  gossms departs from this: it is one panel per server, with a checklist of the
  policies. From the folder the user policies are ticked and nothing runs until
  asked; from a policy, that one runs. A row per target, what did not pass first,
  with the clauses in the pane below. There is no Apply. § Evaluate has the rest.

## Facets and evaluation modes

`facet_modes.txt` lists the 92 facets the .NET library exposes and their modes.
On demand is always available; `CheckOnSchedule` is On schedule, `CheckOnChanges`
On change: log only, `Enforce` On change: prevent.

The server lists 96. The other four have no entry in the library:
`IServerProtocolSettingsFacet`, `Processor`,
`ISurfaceAreaConfigurationForAnalysisServer`,
`ISurfaceAreaConfigurationForReportingServices`.
`IServerSelectionFacet` (Server Selection) has mode None.

gosmo's embedded catalogue (`PolicyFacetCatalog`) holds each facet's
properties, types and targets. It departs from SSMS in two places:

- Data File Performance and Log File Performance offer no On change: log only.
  The server allows only On schedule and has no events for them.
- Enum properties have only `=` and `!=`. SSMS 22 adds `>=` and the like for
  CompatibilityLevel, which the 17.0 library cannot evaluate.

## Which conditions a policy can use

- Check condition: user conditions only, on a facet with targets.
- Server restriction: conditions on Server, Server Information and Server
  Settings, system ones included. Not on change (Msg 34011).
- A target level: user conditions on the level's own class facet (Database, not
  Database Options) whose expression becomes a query filter: no `IN`, no
  `NOT IN`, no function but `True`, `False` and `Enum`. This is the library's
  rule (`PolicyStore.EnumTargetSetConditions`, `Condition.IsEnumerable`, 17.0);
  the server does not check it. gosmo: `PolicyFacetTargetLevel.Accepts`.
- A target level on change: the Database level only, by name only (Msg 34016,
  unticked targets included). The server checks this when a level is written, not
  when the mode changes, so gossms sends the levels again with a change to such a
  mode. gosmo: `AcceptsOnChange`.
- A login with no Agent role cannot list the schedules. The page still works; a
  stored schedule shows by its id. `PolicyAdministratorRole` is a member of
  `SQLAgentOperatorRole` (13, 14, 17), so a policy administrator can.

## Evaluate

gosmo's `Policy.Evaluate`, a Go version of Microsoft's policy library: SSMS
evaluates in .NET, and the server has no statement for it.

- Covered facets: Database, Database Options, Login, Login Options, Server,
  Server Information, Server Settings, Server Security, Surface Area, Multipart
  Name. Not covered in them: `RemoteDataArchive…` and `DataRetentionEnabled`,
  and for the server `HardwareGeneration`, `ServiceTier`,
  `CmdExecRightsForSystemAdminsOnly` and a few more. Every function is covered
  but `ExecuteSql()` and `ExecuteWql()`.
- Only a target that complies says Passed. A policy says instead Not supported
  (facet, property or function), Does not apply (its server restriction does not
  hold), No targets, or Error; SSMS passes the second and third. A target whose
  values could not be read is an Error, not a violation.
- Targets are the library's: system objects only when the target condition names
  an object or tests `IsSystemObject`, except that Multipart Name with Every
  Database includes the system databases; databases the login cannot enter are
  left out unless named; a category that is not mandated reaches its subscribers
  only.
- It reads and records nothing. SSMS writes what it finds to the history.
- It departs from the library where that is wrong or stops early: a target that
  fails does not stop the others, `GetDate()` is the server's clock, a property
  the login may not read is an error where SMO takes some as false,
  `DefaultFullTextCatalog` is the database's own (the library reads master's),
  and a target condition with a bare `True()` or `False()` works (the library's
  query fails, unreported, and it evaluates no target).
- Comparing text without regard to accents is refused when it holds letters
  outside ASCII: the server's collation rules are not in Go.
- Checked against the 17.0 library on 13, 14 and 17: 201 expressions, every
  covered property of every database and login, and 28 policies' targets
  (gosmo's `TestPolicyEvaluationMatchesLibrary`, `TestLivePolicyFacetValues`,
  `TestLivePolicyEvaluate`).

## Recorded history

- `result_detail` is the condition's XML with `ResultObjType` and `ResultValue`
  added to each element that was evaluated. gosmo: `ParsePolicyResult`; samples
  from the 17.0 library in its `testdata/policy/result_detail_*.xml`.
- Only failures are recorded unless LogOnSuccess is on.
- Retention deletes nothing itself: `sp_syspolicy_purge_history`, run by the Agent
  job the configuration names, does, and skips system policies' history.
- The history can be written without an evaluation, through the
  `sp_syspolicy_log_policy_execution_*` procedures. The live test does, since the
  test instances' server cannot evaluate (their Windows locale, Msg 3991).

## Permissions

Probed on 13, 14 and 17, identical (`TestLivePolicyRightsMatchTheServer`).

| Login | Read | Write | `Enabled` setting |
|---|---|---|---|
| public | yes, except the facets table | no, Msg 229 | no |
| `PolicyAdministratorRole` in msdb | as public | yes | no, Msg 15151 |
| msdb `db_owner`, or CONTROL SERVER | yes | no, Msg 15003 | no |
| `PolicyAdministratorRole` and msdb `db_owner` | yes | yes | yes, but gossms withholds it |
| sysadmin | yes | yes | yes |

- Gates: `gate.PolicyWriteRights` and `gate.PolicyEnableRights`. The node and
  the reads need none.
- `syspolicy_management_facets` needs msdb `db_datareader` or more. The Facets
  folder must not depend on it: a policy administrator is refused (Msg 229).
- The feature is absent on Azure SQL Database and Fabric (no msdb), and on
  Managed Instance, where Microsoft lists it as unsupported (not checked live):
  `oePolicyManagement`.

## Policy files

Export and Import use one XML format, version 3. gosmo reads and writes it
(`ParsePolicyFile`, `FormatPolicyFile`); its output was compared byte for byte
with the 17.0 library's. Probed with that library, 2026-12-22, then checked in
the SSMS 22 window on 17: a gossms file imports, and SSMS's export of the result
is byte for byte the same file, which gossms imports on 17 and 13:

- A file holds one policy, its object set, conditions, category name and Agent
  schedule. It does not say whether the category mandates subscriptions, nor
  whether the schedule is enabled. A new category mandates them, a new schedule
  is enabled.
- Names in URIs: `_` is `__`, `/` is `_/`, `.` is `_.`, `#` is `_a`, `:` is
  `_b`, `?` is `_c`, `@` is `_d`. Texts have control characters as
  `<?char 13?>`.
- The library exports a text of blanks only in a form it cannot import. gosmo
  writes its first character as a code, which it can.
- A condition of the same name is the same when its expression is; another
  description does not count.
- Import refuses a property the facet does not have, an evaluation mode it does
  not support, a condition on the wrong kind of facet, and enabled with on
  demand. It accepts a level condition that the policy dialog does not offer
  (§ Which conditions a policy can use); Microsoft's sample policies have some.
- A failed import in SSMS leaves the schedule it created. gosmo's is one
  transaction.
- A schedule with the same uid is reused by SSMS only when its name and state
  match too, or another is added. gosmo compares only when it runs.
- A policy not evaluated on schedule can keep the uid of a deleted schedule, and
  its file then has the uid alone. Import leaves it out. A policy evaluated on
  schedule is refused instead.
- A file with no target sets imports, over an existing policy too: the policy
  gets every target set of its facet, disabled, and applies to nothing.
- "Enable all" fails in SSMS for a policy evaluated on demand. gossms imports it
  disabled.
- The `sp_syspolicy_*` procedures cut a name over 128 characters short without an
  error, so gosmo refuses one in a file.
- Exporting a policy evaluated on schedule reads the schedule, so a login that
  only reads policies, with no Agent role, is refused it (Msg 229).

## Scripts

- `execution_mode`: 0 on demand, 2 on change: log only (both seen in scripts).
- CREATE of a policy emits object set, target sets and levels, `GO`, then the
  policy. It does not include the condition. DROP deletes the policy, then its
  object set, by id.
- Editing emits `sp_syspolicy_update_target_set` and `_level` for every target
  set, then `sp_syspolicy_update_policy` with the changed fields.
- An enum value is `Function/Enum` with two string constants: the .NET type name
  and the member name.

`condition_*.sql`, `policy_*` came from SSMS itself. `dmf_variants.sql` (rename,
categories, configuration, multi-target object sets) and `facet_modes.txt` came
from the same library in the SQLPS module, version 17.0, not SSMS's 18.100.
