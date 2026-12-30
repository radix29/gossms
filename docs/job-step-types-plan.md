# SSIS and Analysis Services job steps

Scope: create and edit SSIS, ANALYSISQUERY and ANALYSISCOMMAND steps in New Job, Job Properties and `gossms job create`. Replication steps stay read-only, and Linux still offers T-SQL only.

## 1. win10cli setup
- ssh there is an administrator, 47 GB is free, and there is no install media: download SQL 2025 Enterprise Developer with `curl.exe`.
- Add features `IS,AS` to the default instance (17.0) by quiet setup over ssh; use Remmina if setup needs a desktop. SQL2016 and SQL2017 are not touched.
- SSAS: tabular mode, `radu_` and `NT SERVICE\SQLSERVERAGENT` as administrators. Setup may ask for a restart; I ask you before any reboot.
- Fixtures: a small tabular database and a file-system `.dtsx`. No SSISDB catalog: it needs CLR and a master key, and file packages prove the step runs.

## 2. gosmo
- `Redefine` never sends an empty `Database`. The 17.0 `sp_update_jobstep` source turns N'' into NULL, so an Analysis Services step's database could be cleared: send it for those two subsystems, after checking live.
- Same source: an omitted `@additional_parameters` is written as NULL, so `Alter` may lose it. Confirm live; if so, send the stored value.
- Tests: scripted SQL and livedb, on 2016, 2017 and 2025.

## 3. Step dialog (`agent_job_step_type.go`, `_panel.go`, `_props_steps.go`)
- Add the three types to `editableSubsystems`, with SSMS's names; proxies load per type as now.
- Analysis Services: a required Server row (msdb refuses the step without one) and a free-text Database row, as the T-SQL list holds the wrong databases. Command is plain text.
- SSIS: the raw argument line (`/FILE "..." /CHECKPOINTING OFF /REPORTING E`), with a hint. No package picker or option tabs.
- Changing type clears Server (msdb checks it against `sysservers` for other types, Msg 14234) and Database; carry both through Revert, Script Changes and reorder.
- Turn `TestJobStepsNeverWritesAnSSISStep` into a replication-step test; add tests per type, there-and-back type changes and label width.

## 4. CLI (`job create`)
- `--step-type ssis|as-query|as-command`, plus `--as-server` and `--as-database`: server required for the `as-*` types, both refused for others (exit 2). `-d` is not used for them.
- `job show` gains a `server` column on `steps`. Update the schema golden, dry-run fidelity test and `docs/cli.md`.

## 5. Verify and document
- Live: run one job per type on 2025 and check its history, then an SSIS step under a proxy. Check whether `$(` stops these types as it does the others, and adjust the warning.
- Drive the built binary: create, edit, change type, script, reorder. Compare a step made here with the same one in SSMS 22.
- gosmo and gossms: vet, staticcheck, deadcode, full tests, one after another. Update `docs/decisions.md`, `ARCHITECTURE.md` and the win10cli memory. No commits: those are yours.

## Your call
- "All of this" is read as my last proposal, so replication is out. Raw-command editing of those steps would be a small addition; say so if you want it.
