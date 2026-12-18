[CmdletBinding(SupportsShouldProcess)]
param(
    [string]$RepoPath = (Split-Path -Parent $PSScriptRoot),
    [string]$TuikitPath = 'C:\GitHubProjects\tuikit',
    [ValidateNotNullOrEmpty()]
    [string]$GossmsMessage = 'Update goSSMS',
    [ValidateNotNullOrEmpty()]
    [string]$TuikitMessage = 'Update tuikit'
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false

function Invoke-CheckedGit {
    param([string]$Path, [string[]]$GitArguments)

    & git -C $Path @GitArguments
    if ($LASTEXITCODE -ne 0) {
        throw "git $($GitArguments -join ' ') failed in '$Path' (exit code $LASTEXITCODE). Stopping."
    }
}

$repositories = @(
    @{
        Path = $RepoPath
        Fork = 'https://github.com/jovanpop-msft/gossms.git'
        Message = $GossmsMessage
        StageAll = $false
    },
    @{
        Path = $TuikitPath
        Fork = 'https://github.com/jovanpop-msft/tuikit.git'
        Message = $TuikitMessage
        StageAll = $true
    }
)

foreach ($repo in $repositories) {
    $branch = Invoke-CheckedGit $repo.Path @('symbolic-ref', '--quiet', '--short', 'HEAD')
    if ($branch -ne 'main') {
        throw "'$($repo.Path)' must be on main."
    }

    $urls = @(Invoke-CheckedGit $repo.Path @('remote', 'get-url', '--push', '--all', 'fork'))
    if ($urls.Count -ne 1 -or $urls[0] -ne $repo.Fork) {
        throw "'$($repo.Path)' must have exactly one fork push URL: $($repo.Fork)"
    }

    $unmerged = Invoke-CheckedGit $repo.Path @('ls-files', '--unmerged')
    $mergeHead = Invoke-CheckedGit $repo.Path @('rev-parse', '--git-path', 'MERGE_HEAD')
    if (-not [System.IO.Path]::IsPathRooted($mergeHead)) {
        $mergeHead = Join-Path $repo.Path $mergeHead
    }
    if ($unmerged) {
        throw "'$($repo.Path)' has unresolved merge conflicts. Resolve and stage them first."
    }
    $repo.MergeInProgress = Test-Path -LiteralPath $mergeHead
}

foreach ($repo in $repositories) {
    $scope = if ($repo.StageAll) { 'all tracked and untracked changes' } else { 'staged changes only' }
    if (-not $PSCmdlet.ShouldProcess($repo.Path, "Commit $scope, merge fork/main and push to fork/main")) {
        continue
    }

    Invoke-CheckedGit $repo.Path @('fetch', 'fork', 'main')
    $remoteHead = Invoke-CheckedGit $repo.Path @('rev-parse', '--verify', 'FETCH_HEAD')

    if ($repo.MergeInProgress) {
        Invoke-CheckedGit $repo.Path @('commit', '--no-edit')
    }

    if ($repo.StageAll) {
        Invoke-CheckedGit $repo.Path @('add', '--all')
    }

    & git -C $repo.Path diff --cached --quiet --exit-code
    $diffExitCode = $LASTEXITCODE
    if ($diffExitCode -eq 1) {
        Invoke-CheckedGit $repo.Path @('commit', '-m', $repo.Message)
    }
    elseif ($diffExitCode -eq 0) {
        Write-Host "No staged changes in '$($repo.Path)'; skipping commit."
    }
    else {
        throw "Could not inspect staged changes in '$($repo.Path)'."
    }

    Invoke-CheckedGit $repo.Path @('merge', '--ff', '--commit', '--no-edit', '--autostash', $remoteHead)
    if (Invoke-CheckedGit $repo.Path @('ls-files', '--unmerged')) {
        throw "'$($repo.Path)' has conflicts after restoring local changes. Resolve them before pushing."
    }

    Invoke-CheckedGit $repo.Path @('push', 'fork', 'HEAD:refs/heads/main')
}
