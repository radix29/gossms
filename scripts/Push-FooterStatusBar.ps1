[CmdletBinding(SupportsShouldProcess, ConfirmImpact = 'High')]
param(
    [string]$GossmsPath = (Split-Path -Parent $PSScriptRoot),
    [string]$TuikitPath = (Join-Path (Split-Path -Parent $GossmsPath) 'tuikit')
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$branch = 'footer-status-bar'

function Invoke-RepoGit {
    param([string]$Path, [string[]]$GitArguments)

    $output = & git -C $Path @GitArguments
    if ($LASTEXITCODE -ne 0) {
        throw "git $($GitArguments -join ' ') failed in $Path (exit $LASTEXITCODE)."
    }
    return $output
}

# Pin the reviewed bases so other local commits cannot enter this publication.
$repos = @(
    @{
        Name = 'tuikit'
        Path = $TuikitPath
        Base = '220180ca12a131df0e59ca6711b52559a9ee682e'
        Fork = 'https://github.com/jovanpop-msft/tuikit.git'
        Files = @(
            'ARCHITECTURE.md'
            'controls\menu_box.go'
            'controls\menu_cascade_test.go'
            'controls\menu_item.go'
            'controls\tool_row.go'
            'controls\tool_row_test.go'
            'controls\treeview.go'
            'controls\treeview_branches_style_test.go'
            'controls\treeview_test.go'
            'layout\panel_manager.go'
            'layout\panel_manager_combo_test.go'
            'layout\splitter.go'
            'layout\splitter_test.go'
            'theme\contrast_test.go'
            'theme\palette.go'
            'theme\palette_test.go'
            'theme\styles.go'
        )
        Message = @'
feat(controls): support contextual footer status bars

## Summary
Add numbered status actions, ordered More overflow, live action gates and
palette-owned footer colors. Preserve TreeView defaults with an opt-in inactive
selection policy; prevent invisible tab dropdowns and empty splitters owning input.

## Prompting Intent
Support the goSSMS contextual footer and fix issues found during strict review,
without including unrelated chart changes or narrowing existing library behavior.

## Linked Sources
- https://github.com/jovanpop-msft/gossms/blob/footer-status-bar/research-status-menu.md
- ARCHITECTURE.md

## Rationale
Keep generic rendering and input mechanics in tuikit, opt in to behavior changes,
and retain live checks for actions held by overflow menus.

Co-authored-by: Copilot <223556219+Copilot@users.noreply.github.com>
Copilot-Session: ec8628be-6583-4e9a-ac11-57f0f4a15db3
'@
    }
    @{
        Name = 'gossms'
        Path = $GossmsPath
        Base = '0ac8ea7d71f7c66a92a2afe3a5668050058e514e'
        Fork = 'https://github.com/jovanpop-msft/gossms.git'
        Files = @(
            'ARCHITECTURE.md'
            'README.md'
            'docs\testing.md'
            'docs\ui-rules.md'
            'internal\tui\ag_dashboard.go'
            'internal\tui\ag_dashboard_draw.go'
            'internal\tui\ag_dashboard_test.go'
            'internal\tui\app.go'
            'internal\tui\app_events.go'
            'internal\tui\app_focus_test.go'
            'internal\tui\detail_browser_object_pane.go'
            'internal\tui\detail_browser_table_pane_test.go'
            'internal\tui\explorer_loaders.go'
            'internal\tui\help_dialog.go'
            'internal\tui\object_explorer.go'
            'internal\tui\object_explorer_test.go'
            'internal\tui\panel_overlay_routing_test.go'
            'internal\tui\planview\planview_draw.go'
            'internal\tui\query_panel_input.go'
            'internal\tui\status_menu.go'
            'internal\tui\status_menu_actions_test.go'
            'internal\tui\status_menu_test.go'
            'internal\tui\toolbar_test.go'
            'research-status-menu.md'
            'scripts\Push-FooterStatusBar.ps1'
        )
        Message = @'
feat(tui): add the contextual footer status bar

## Summary
Add ordered context-sensitive footer actions, adaptive Details labels, numbered
shortcuts and More overflow. Preserve action guards and Explorer focus semantics,
fix reverse traversal, and avoid selection-sized allocations during footer paints.

## Prompting Intent
Implement the agreed footer layouts, strictly review the changes, and publish
only this feature to footer-status-bar on the goSSMS and tuikit forks.

## Linked Sources
- research-status-menu.md
- README.md
- ARCHITECTURE.md
- docs/ui-rules.md
- docs/testing.md
- internal/tui/help_dialog.go

## Rationale
Reuse tuikit mechanics and existing guarded commands. Keep numbering and action
order stable while adapting labels and overflow to available terminal space.
Keep local development replaces unchanged; gosmo is not modified.

Co-authored-by: Copilot <223556219+Copilot@users.noreply.github.com>
Copilot-Session: ec8628be-6583-4e9a-ac11-57f0f4a15db3
'@
    }
)

# Complete read-only preflight for both repositories before changing either.
foreach ($repo in $repos) {
    $root = Invoke-RepoGit $repo.Path @('rev-parse', '--show-toplevel')
    if ($root.Replace('/', '\') -ne [IO.Path]::GetFullPath($repo.Path).TrimEnd('\')) {
        throw "$($repo.Path) must be the repository root."
    }
    $origin = Invoke-RepoGit $repo.Path @('remote', 'get-url', 'origin')
    if ($origin -notin @(
        "https://github.com/radix29/$($repo.Name).git",
        "git@github.com:radix29/$($repo.Name).git"
    )) {
        throw "Unexpected origin for $($repo.Name): $origin"
    }
    $currentBranch = Invoke-RepoGit $repo.Path @('branch', '--show-current')
    $head = Invoke-RepoGit $repo.Path @('rev-parse', 'HEAD')
    if ($currentBranch -ne 'main' -or $head -ne $repo.Base) {
        throw "$($repo.Name): expected main at reviewed base $($repo.Base); found $currentBranch at $head."
    }
    if (@(Invoke-RepoGit $repo.Path @('diff', '--cached', '--name-only')).Count) {
        throw "$($repo.Name) has staged changes. Resolve them before running this script."
    }
    if (@(Invoke-RepoGit $repo.Path @('branch', '--list', $branch)).Count) {
        throw "$($repo.Name): local branch $branch already exists; it will not be overwritten."
    }
    if (@(Invoke-RepoGit $repo.Path @('ls-remote', '--heads', $repo.Fork, "refs/heads/$branch")).Count) {
        throw "$($repo.Name): fork branch $branch already exists; it will not be overwritten."
    }
    $tracked = @(Invoke-RepoGit $repo.Path (@('diff', '--name-only', 'HEAD', '--') + $repo.Files))
    $untracked = @(Invoke-RepoGit $repo.Path (@('ls-files', '--others', '--exclude-standard', '--') + $repo.Files))
    $repo.Changed = @($tracked + $untracked | ForEach-Object { $_.Replace('/', '\') } | Sort-Object -Unique)
    if (-not $repo.Changed.Count) {
        throw "$($repo.Name): no footer changes found."
    }
    Write-Host "`n$($repo.Name) -> $($repo.Fork) [$branch]"
    $repo.Changed | ForEach-Object { Write-Host "  $_" }
}

if (-not $PSCmdlet.ShouldProcess(
    'jovanpop-msft/tuikit and jovanpop-msft/gossms',
    "Create $branch, commit only the listed files, and push both branches"
)) {
    return
}

try {
    foreach ($repo in $repos) {
        $head = Invoke-RepoGit $repo.Path @('rev-parse', 'HEAD')
        $currentBranch = Invoke-RepoGit $repo.Path @('branch', '--show-current')
        if ($head -ne $repo.Base -or $currentBranch -ne 'main' -or
            @(Invoke-RepoGit $repo.Path @('diff', '--cached', '--name-only')).Count) {
            throw "$($repo.Name) changed after preflight; stopping."
        }
        Invoke-RepoGit $repo.Path @('switch', '-c', $branch) | Out-Host
        Invoke-RepoGit $repo.Path (@('add', '--') + $repo.Changed) | Out-Host
        $staged = @(Invoke-RepoGit $repo.Path @('diff', '--cached', '--name-only') |
            ForEach-Object { $_.Replace('/', '\') })
        if ($staged.Count -ne $repo.Changed.Count -or
            @($staged | Where-Object { $_ -notin $repo.Changed }).Count) {
            throw "$($repo.Name): staged files do not match the footer file list."
        }
        Invoke-RepoGit $repo.Path @('commit', '-m', $repo.Message) | Out-Host
        $commit = Invoke-RepoGit $repo.Path @('rev-parse', 'HEAD')
        $parents = (Invoke-RepoGit $repo.Path @('rev-list', '--parents', '-n', '1', $commit)) -split '\s+'
        if ($parents.Count -ne 2 -or $parents[1] -ne $repo.Base) {
            throw "$($repo.Name): unexpected commit ancestry; refusing to push."
        }
        $committed = @(Invoke-RepoGit $repo.Path @('diff-tree', '--no-commit-id', '--name-only', '-r', $commit) |
            ForEach-Object { $_.Replace('/', '\') })
        if ($committed.Count -ne $repo.Changed.Count -or
            @($committed | Where-Object { $_ -notin $repo.Changed }).Count) {
            throw "$($repo.Name): unexpected committed files; refusing to push."
        }
        Invoke-RepoGit $repo.Path @('push', $repo.Fork, "${commit}:refs/heads/$branch") | Out-Host
        $remote = Invoke-RepoGit $repo.Path @('ls-remote', '--heads', $repo.Fork, "refs/heads/$branch")
        if (-not $remote -or ($remote -split '\s+')[0] -ne $commit) {
            throw "$($repo.Name): remote branch verification failed."
        }
        Write-Host "Published: https://github.com/jovanpop-msft/$($repo.Name)/tree/$branch"
    }
}
catch {
    Write-Warning 'Stopped without resetting, stashing or force-pushing. Earlier steps may have succeeded; inspect both repositories before retrying.'
    throw
}
