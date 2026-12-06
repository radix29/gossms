param(
    [string]$RepoPath = (Split-Path -Parent $PSScriptRoot)
)

$ErrorActionPreference = 'Stop'
$fork = 'https://github.com/jovanpop-msft/gossms.git'

Push-Location -LiteralPath $RepoPath
try {
    git rev-parse --show-toplevel
    if ($LASTEXITCODE -ne 0) {
        throw 'RepoPath must point to the gossms Git repository.'
    }

    git fetch $fork main
    if ($LASTEXITCODE -ne 0) {
        throw 'Could not fetch fork main. Check GitHub authentication and access.'
    }

    git merge-base --is-ancestor FETCH_HEAD HEAD
    if ($LASTEXITCODE -ne 0) {
        throw 'Fork main is not an ancestor of HEAD. Integrate its latest changes before pushing.'
    }

    # Push committed HEAD only; never force or include uncommitted files.
    git push $fork 'HEAD:refs/heads/main'
    if ($LASTEXITCODE -ne 0) {
        throw 'Push failed. Check repository permissions, branch rules and remote changes.'
    }
}
finally {
    Pop-Location
}
