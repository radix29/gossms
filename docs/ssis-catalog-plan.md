# SSIS catalog (SSISDB)

Scope: create, browse, deploy to, configure, run and monitor the SSIS catalog from Object Explorer, as SSMS does. Library code goes in gosmo, dialogs in gossms.

## What I found
- win10cli's 2025 instance has Integration Services 17.0 and `SSISDBBackup.bak`, no SSISDB, and CLR off. SQL2016 and SQL2017 have no backup file, so a catalog can be tested on 2025 only.
- SSMS's create steps are known (read from its library on win10cli): CLR on, restore the backup, database master key, trust the SSIS assembly, `sp_ssis_startup`, cleanup login, daily maintenance job. I write our own T-SQL for the same steps.
- From Microsoft's documentation, still to be confirmed live: SSISDB refuses deploy, validate and execute under a SQL login. `sa` from Linux could then browse and edit folders and environments only. Windows sign-in works on win10cli over ssh (`radu_`, sysadmin), so those tests run there.

## 1. gosmo
- `ssis_catalog.go`: detect Integration Services, the backup file and the catalog's state; create, drop, read and set properties. Creation reports each step; on failure it says what was left, and never drops a database it did not restore.
- `ssis_folder.go`, `ssis_project.go`, `ssis_environment.go`: list, create, rename, move, delete; deploy and export `.ispac`; versions and restore; parameters; environment variables and references; permissions.
- `ssis_execution.go`: validate, execute, stop; operations, messages, executable statistics.
- Sensitive values and passwords stay out of scripts and error text. Exact-statement tests, plus livedb tests.

## 2. Object Explorer and catalog wizard
- An `Integration Services Catalogs` node beside SQL Server Agent: SSISDB > folder > Projects > packages, and Environments. Hidden on Azure SQL Database, Fabric and Linux.
- **Create Catalog** wizard: checks (sysadmin, CLR, backup file, Agent), CLR consent, startup procedure option, password typed twice, summary, progress, Script. It reminds you to back up the master key.
- Catalog Properties: encryption algorithm, retention, version limit, logging level. Delete Catalog asks for the name to be typed.

## 3. Managing content
- Folder, project and environment dialogs, with Permissions pages; environment variables in an editable grid with sensitive values masked.
- **Deploy Project** wizard: local `.ispac` or a project in a catalog, destination folder, review, result.
- Configure (parameters, connection managers, references), Validate, Versions, Export, Move.

## 4. Running and monitoring
- Execute Package dialog: parameters, environment, logging level, 32-bit, Script, and "Create job", which opens New Job with an SSIS step.
- Active Operations with Stop, and reports: dashboard, executions, validations, operations, with drill-down to messages.
- Under a SQL login, the refused commands are greyed with the reason.

## 5. Verify and document
- Create the catalog on win10cli through the wizard and leave it there. This turns CLR on for that instance and adds one login, one startup procedure and one Agent job.
- Fixture: a small `.ispac` with parameters, built by hand, as the host has none. Drive the built binary on win10cli for deploy, execute and stop, and from Linux for the rest; compare with SSMS where it is available.
- Vet, staticcheck, deadcode and full tests in both repos, one after another. Update `ARCHITECTURE.md`, `docs/db-rules.md` (login rule, rights), README line and F1. No commits: those are yours.

## Order
- Four deliveries, each usable and for you to commit: 1 with 2, then 3, then 4, then 5's leftovers. Each delivery is live-tested before the next.

## Your call
- **Left out:** Scale Out, Always On support for SSISDB, customized logging levels, legacy `msdb` packages, and importing single packages. The first two have no test system here; say so if you want any of the others.
- **CLI:** no `gossms ssis` commands in this work. I suggest them as a follow-up.
- **Master key password on win10cli:** I plan to generate one and give it to you, never store it in the repo. Tell me if you prefer your own.
