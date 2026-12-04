<#
.SYNOPSIS
  Build the Microsoft Store .msixbundle from prebuilt gossms.exe binaries
  (docs/release/windows_store.md § 3.4).
.EXAMPLE
  scripts\package-msix.ps1 -Version v1.0.0 -X64Exe dist\x64\gossms.exe -Arm64Exe dist\arm64\gossms.exe
.NOTES
  Needs makeappx.exe (Windows SDK), found on PATH or under Windows Kits.
  Output: <OutDir>\gossms_x64.msix, gossms_arm64.msix, gossms.msixbundle (unsigned).
  Either exe may be omitted to build a single-architecture package (no bundle).
#>
param(
  [Parameter(Mandatory)][string]$Version,   # tag (v1.2.3) or 1.2.3
  [string]$X64Exe,
  [string]$Arm64Exe,
  [string]$OutDir = 'dist'
)
$ErrorActionPreference = 'Stop'

# Tag -> MSIX version (§ 3.1): append .0, the Store reserves the last part.
if ($Version -notmatch '^v?(\d+)\.(\d+)\.(\d+)$') { throw "version '$Version' is not vMAJOR.MINOR.PATCH (pre-release tags are not submitted)" }
$msixVersion = "$($Matches[1]).$($Matches[2]).$($Matches[3]).0"

# Absolute paths: Get-PeMachine reads through .NET, which resolves a relative
# path against the process directory, not PowerShell's current location.
if ($X64Exe) { $X64Exe = (Resolve-Path $X64Exe).Path }
if ($Arm64Exe) { $Arm64Exe = (Resolve-Path $Arm64Exe).Path }

$root = Split-Path $PSScriptRoot -Parent
$tmpl = Join-Path $root 'packaging\windows\AppxManifest.xml.in'
$assets = Join-Path $root 'packaging\windows\Assets'

function Find-MakeAppx {
  $c = Get-Command makeappx.exe -ErrorAction SilentlyContinue
  if ($c) { return $c.Source }
  $kits = Join-Path ${env:ProgramFiles(x86)} 'Windows Kits\10\bin'
  $f = Get-ChildItem $kits -Recurse -Filter makeappx.exe -ErrorAction SilentlyContinue |
    Where-Object { $_.FullName -match '\\x64\\' } | Sort-Object FullName -Descending | Select-Object -First 1
  if (-not $f) { throw 'makeappx.exe not found: install the Windows SDK (winget install Microsoft.WindowsSDK.10.0.26100)' }
  $f.FullName
}

# PE machine type, so a mislabelled exe cannot ship under the wrong manifest.
function Get-PeMachine([string]$path) {
  $b = [IO.File]::ReadAllBytes($path)
  $pe = [BitConverter]::ToInt32($b, 0x3C)
  switch ([BitConverter]::ToUInt16($b, $pe + 4)) { 0x8664 { 'x64' } 0xAA64 { 'arm64' } default { 'other' } }
}

$makeappx = Find-MakeAppx
$out = New-Item -ItemType Directory -Force $OutDir | Select-Object -ExpandProperty FullName
$stage = Join-Path ([IO.Path]::GetTempPath()) ("msix_" + [guid]::NewGuid().ToString('N'))
$msixes = @()

try {
  foreach ($arch in 'x64', 'arm64') {
    $exe = if ($arch -eq 'x64') { $X64Exe } else { $Arm64Exe }
    if (-not $exe) { continue }
    if ((Get-PeMachine $exe) -ne $arch) { throw "$exe is not a $arch binary" }

    $dir = Join-Path $stage $arch
    New-Item -ItemType Directory -Force (Join-Path $dir 'Assets') | Out-Null
    Copy-Item $exe (Join-Path $dir 'gossms.exe')
    Copy-Item (Join-Path $root 'LICENSE') $dir
    Copy-Item (Join-Path $assets '*.png') (Join-Path $dir 'Assets')
    $m = (Get-Content $tmpl -Raw).Replace('@VERSION@', $msixVersion).Replace('@ARCH@', $arch)
    [IO.File]::WriteAllText((Join-Path $dir 'AppxManifest.xml'), $m, (New-Object Text.UTF8Encoding $false))

    $pkg = Join-Path $out "gossms_$arch.msix"
    & $makeappx pack /o /d $dir /p $pkg | Out-Host
    if ($LASTEXITCODE) { throw "makeappx pack failed for $arch" }
    $msixes += $pkg
  }
  if (-not $msixes) { throw 'give at least one of -X64Exe, -Arm64Exe' }

  if ($msixes.Count -gt 1) {
    $in = Join-Path $stage 'bundle_in'
    New-Item -ItemType Directory $in | Out-Null
    Copy-Item $msixes $in
    $bundle = Join-Path $out 'gossms.msixbundle'
    & $makeappx bundle /o /d $in /p $bundle /bv $msixVersion | Out-Host
    if ($LASTEXITCODE) { throw 'makeappx bundle failed' }
    Write-Host "bundle: $bundle ($msixVersion)"
  }
} finally {
  Remove-Item $stage -Recurse -Force -ErrorAction SilentlyContinue
}
