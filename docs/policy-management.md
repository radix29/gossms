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
- **Manage Policy Categories**: editable grid, Name and Mandate Database
  Subscriptions, with a blank row to add. `<Default>` is listed first and is not
  a row in `syspolicy_policy_categories`.
- **Condition**, General: Name, Facet (fixed after creation), Expression grid
  (AndOr, Field, Operator, Value), property description below. Row menu: Insert,
  Delete, Group, Ungroup Clauses. "..." on Field or Value opens Advanced Edit:
  free text plus a function and property list.
  Operators for Boolean: `=`, `!=`. For the CompatibilityLevel enum: `=`, `>=`,
  `>`, `<=`, `<`, `!=`, `IN`, `NOT IN`. Boolean and enum values are drop-downs.
- **Condition**, other pages: Description (text, created/modified by and date);
  Properties adds Dependent Policies (Name, Enabled, History, Created).
- **Policy**, General: Name, Enabled, Check condition (tree by facet, plus New
  condition), Against targets, Evaluation Mode, Server restriction. Enabled is
  greyed for On demand. On schedule adds a required Schedule with Pick and New.
  Each target set has a checkbox and one line per level ("Every Table / in Every
  Database"); each "Every" is a menu: Every, or New condition. With one target set
  it starts ticked, with several (Multipart Name) all start clear.
- **Policy**, Description: Category (with New), Description, help hyperlink text
  and address (Test Link), created/modified.
- **Facet Properties** (read-only): Description, Applicable target types,
  Properties with descriptions; pages Dependent Policies and Dependent Conditions.
- **View History**: the Log File Viewer with Policy History ticked. Columns: Date,
  Policy Name, Target, Details, Message, and more to the right.
- **Import**: Files to import, Replace duplicates with items imported (off),
  Policy state: Preserve (default), Enable all, Disable all.
- **Evaluate**: Policy Selection and Evaluation Results pages; per-target View
  shows each clause with expected and actual value.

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

## Scripts

- `execution_mode`: 0 on demand, 2 on change: log only (both seen in scripts).
- CREATE of a policy emits object set, target sets and levels, `GO`, then the
  policy. It does not include the condition. DROP deletes the policy, then its
  object set, by id.
- Editing emits `sp_syspolicy_update_target_set` and `_level` for every target
  set, then `sp_syspolicy_update_policy` with the changed fields.
- An enum value is `Function/Enum` with two string constants: the .NET type name
  and the member name.
- Export is SML-IF XML. It includes the condition, object set, target sets and
  levels. In its URIs `_` is written `__` and `/` is `_/`; carriage returns in
  the expression are `<?char 13?>`.

`condition_*.sql`, `policy_*` came from SSMS itself. `dmf_variants.sql` (rename,
categories, configuration, multi-target object sets) and `facet_modes.txt` came
from the same library in the SQLPS module, version 17.0, not SSMS's 18.100.
