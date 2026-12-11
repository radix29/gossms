[CmdletBinding()]
param(
    [string]$GossmsPath = (Split-Path -Parent $PSScriptRoot),
    [string]$TuikitPath = (Join-Path (Split-Path -Parent $GossmsPath) 'tuikit-2')
)

$ErrorActionPreference = 'Stop'

function Invoke-Git {
    param([string]$Repo, [string[]]$GitArgs)
    & git --no-pager -C $Repo @GitArgs
    if ($LASTEXITCODE -ne 0) {
        throw "git $($GitArgs[0]) failed in $Repo (exit $LASTEXITCODE)."
    }
}

function Assert-ChangeScope {
    param($Repo)
    $pending = @(
        Invoke-Git $Repo.Path @('diff', '--name-only', 'HEAD', '--')
        Invoke-Git $Repo.Path @('diff', '--cached', '--name-only', '--')
        Invoke-Git $Repo.Path @('ls-files', '--others', '--exclude-standard')
    )
    $unexpected = @($pending | Where-Object {
        $_.Replace('/', '\') -notin $Repo.Files
    })
    if ($unexpected.Count -gt 0) {
        throw "Unlisted changes in $($Repo.Path); review them first: $($unexpected -join ', ')"
    }
}

$repos = @(
    @{
        Name = 'tuikit'; Path = $TuikitPath
        Fork = 'https://github.com/jovanpop-msft/tuikit.git'
        Files = @(
            'ARCHITECTURE.md', 'README.md',
            'controls\datagrid.go', 'controls\datagrid_features_test.go',
            'controls\datagrid_input.go', 'controls\datagrid_overlay.go',
            'controls\datagrid_sort.go', 'controls\datagrid_tooltip.go',
            'controls\datagrid_tooltip_test.go', 'theme\palette.go'
        )
        Message = @'
Add passive grid cell previews and refine report presentation

## Summary
Add opt-in bounded cell tooltips, preserve raw Copy and full-value behavior,
keep previews aligned with grid input and sorting, refine report colors,
and prevent a tooltip panic on four-row terminals.

## Prompting Intent
Prepare the reviewed blocking-monitor support changes for the user's tuikit
fork. The user manually runs this script to create the commit and push it.

## Linked Sources
- README.md and ARCHITECTURE.md
- controls/datagrid_tooltip_test.go and controls/datagrid_features_test.go

## Rationale
Keep preview behavior reusable and opt-in without narrowing library APIs
or changing the grid's multi-selection and clipboard semantics.

Co-authored-by: Copilot <223556219+Copilot@users.noreply.github.com>
Copilot-Session: 2a02b896-30b0-43f4-b4c2-d675adf92f9e
'@
    },
    @{
        Name = 'gossms'; Path = $GossmsPath
        Fork = 'https://github.com/jovanpop-msft/gossms.git'
        Files = @(
            'ARCHITECTURE.md', 'CLAUDE.md', 'CONTRIBUTING.md', 'README.md',
            'docs\db-rules.md', 'docs\decisions.md', 'docs\open-threads.md',
            'docs\testing.md', 'docs\ui-rules.md',
            'internal\fabricdw\blocking.go', 'internal\fabricdw\blocking_test.go',
            'internal\fabricdw\sql\blocking-text.sql', 'internal\fabricdw\sql\blocking.sql',
            'internal\tui\activity_monitor.go', 'internal\tui\activity_monitor_block.go',
            'internal\tui\activity_monitor_block_test.go',
            'internal\tui\activity_monitor_fabric_block_test.go',
            'internal\tui\activity_monitor_input.go', 'internal\tui\activity_monitor_proctab.go',
            'internal\tui\activity_monitor_proctab_test.go',
            'internal\tui\activity_monitor_sources.go', 'internal\tui\activity_monitor_sources_test.go',
            'internal\tui\activity_monitor_toolbar.go', 'internal\tui\detail_browser_table_summary.go',
            'internal\tui\fabricdw\blocking.go', 'internal\tui\fabricdw\blocking_test.go',
            'internal\tui\help_dialog.go', 'internal\tui\live_plan_panel_test.go',
            'internal\tui\status_menu.go', 'internal\tui\status_menu_actions_test.go',
            'internal\tui\status_menu_test.go', 'scripts\Push-BlockingChangesToForks.ps1',
            'todo\sql\workload-with-blocking.yml'
        )
        Message = @'
Add warehouse-scoped blocking monitoring and safer session actions

## Summary
Add Fabric blocking snapshots and chains, compact native blocking rows,
resource-aware wait explanations and bounded SQL previews. Resolve session
actions from the sole marked row, recheck identity around confirmation,
suppress superseded lookups and refresh after termination attempts.
Refine report actions, add regression coverage, and include the canonical
blocking-workload YAML, execution instructions and manual fork-push helper.

## Prompting Intent
Complete and publish the reviewed goSSMS blocking-monitor changes, including
the requested workload fixture and instructions. The user manually runs this
script to create commits and push both forks; the assistant does not do so.

## Linked Sources
- README.md, ARCHITECTURE.md and CLAUDE.md
- docs/ui-rules.md, docs/db-rules.md and docs/testing.md
- todo/sql/workload-with-blocking.yml

## Rationale
Keep Fabric reads warehouse-scoped, preserve native procedure behavior and
full SQL values, and fail closed on ambiguous selection or identity changes.
Reuse one workload fixture rather than inventing replacement scenarios.
Metadata rechecks are not an atomic server session-instance token.

Co-authored-by: Copilot <223556219+Copilot@users.noreply.github.com>
Copilot-Session: 2a02b896-30b0-43f4-b4c2-d675adf92f9e
'@
    }
)

try {
    # Check both repositories before staging or committing either one.
    foreach ($repo in $repos) {
        if ((Invoke-Git $repo.Path @('branch', '--show-current')) -ne 'main') {
            throw "$($repo.Name) must be on main."
        }
        $fetchUrls = @(Invoke-Git $repo.Path @('remote', 'get-url', '--all', 'origin'))
        $pushUrls = @(Invoke-Git $repo.Path @('remote', 'get-url', '--push', '--all', 'origin'))
        if ($fetchUrls.Count -ne 1 -or $fetchUrls[0] -ne $repo.Fork -or
            $pushUrls.Count -ne 1 -or $pushUrls[0] -ne $repo.Fork) {
            throw "$($repo.Name) origin must fetch/push only $($repo.Fork)."
        }
        Assert-ChangeScope $repo
        Invoke-Git $repo.Path @('fetch', '--no-tags', 'origin', 'main')
        Invoke-Git $repo.Path @('merge-base', '--is-ancestor', 'FETCH_HEAD', 'HEAD')
        Write-Host "`n$($repo.Name): $($repo.Path) -> $($repo.Fork)"
        Invoke-Git $repo.Path @('status', '--short')
        Invoke-Git $repo.Path @('diff', '--stat', 'HEAD', '--')
        Write-Host "`nCommit message:`n$($repo.Message)"
    }

    foreach ($repo in $repos) {
        Assert-ChangeScope $repo
        Invoke-Git $repo.Path (@('add', '--') + $repo.Files)
        Invoke-Git $repo.Path @('diff', '--cached', '--check')
        & git --no-pager -C $repo.Path diff --cached --quiet
        $diffExit = $LASTEXITCODE
        if ($diffExit -eq 1) {
            Invoke-Git $repo.Path @('commit', '-m', $repo.Message)
        } elseif ($diffExit -ne 0) {
            throw "Could not inspect staged changes in $($repo.Name)."
        } else {
            Write-Host "$($repo.Name): no new changes to commit."
        }
    }

    foreach ($repo in $repos) {
        if ((Invoke-Git $repo.Path @('branch', '--show-current')) -ne 'main' -or
            @(Invoke-Git $repo.Path @('status', '--porcelain', '--untracked-files=all')).Count -ne 0) {
            throw "$($repo.Name) must still be on main with a clean worktree before either push."
        }
    }
    foreach ($repo in $repos) {
        Invoke-Git $repo.Path @('push', 'origin', 'HEAD:refs/heads/main')
        $head = Invoke-Git $repo.Path @('rev-parse', 'HEAD')
        $remote = @(Invoke-Git $repo.Path @('ls-remote', 'origin', 'refs/heads/main'))
        if ($remote.Count -ne 1 -or ($remote[0] -split '\s+')[0] -ne $head) {
            throw "Could not verify $($repo.Name) fork main matches local HEAD."
        }
        Write-Host "$($repo.Name): fork main verified at $head"
    }
    Write-Host "`nBoth fork main branches updated. No force pushes, tags or upstream pushes."
} catch {
    Write-Warning 'Stopped. Any commits or successful pushes remain; no rollback or force push is attempted.'
    throw
}
