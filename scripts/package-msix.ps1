[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Tag,
    [Parameter(Mandatory)][string]$X64Executable,
    [Parameter(Mandatory)][string]$Arm64Executable,
    [Parameter(Mandatory)][ValidateNotNullOrEmpty()][string]$IdentityName,
    [Parameter(Mandatory)][ValidateNotNullOrEmpty()][string]$Publisher,
    [Parameter(Mandatory)][ValidateNotNullOrEmpty()][string]$PublisherDisplayName,
    [Parameter(Mandatory)][string]$OutputDirectory
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\msix-version.ps1"
$version = ConvertTo-MsixVersion $Tag

function Assert-ConsoleExecutable {
    param([string]$Path, [uint16]$Machine)

    $stream = [IO.File]::OpenRead((Resolve-Path -LiteralPath $Path).Path)
    $reader = [IO.BinaryReader]::new($stream)
    try {
        if ($reader.ReadUInt16() -ne 0x5A4D) { throw "Not a PE executable: $Path" }
        $stream.Position = 0x3C
        $peOffset = $reader.ReadUInt32()
        $stream.Position = $peOffset
        if ($reader.ReadUInt32() -ne 0x4550 -or $reader.ReadUInt16() -ne $Machine) {
            throw "Wrong PE architecture: $Path"
        }
        $stream.Position = $peOffset + 24 + 68
        if ($reader.ReadUInt16() -ne 3) { throw "Expected a console executable: $Path" }
    } finally {
        $reader.Dispose()
    }
}

Assert-ConsoleExecutable $X64Executable 0x8664
Assert-ConsoleExecutable $Arm64Executable 0xAA64
$packageRoot = Join-Path $PSScriptRoot '..\packaging\windows\msix'
$template = Get-Content -LiteralPath "$packageRoot\Package.appxmanifest.template.xml" -Raw
foreach ($name in 'StoreLogo.png', 'Square44x44Logo.png', 'Square150x150Logo.png') {
    if (-not (Test-Path -LiteralPath "$packageRoot\Assets\$name" -PathType Leaf)) {
        throw "Missing package asset: $name"
    }
}

$sdkRoot = Join-Path ${env:ProgramFiles(x86)} 'Windows Kits\10\bin'
$makeAppx = Get-ChildItem -LiteralPath $sdkRoot -Directory |
    Where-Object { $_.Name -match '^\d+\.\d+\.\d+\.\d+$' } |
    Sort-Object { [version]$_.Name } -Descending |
    ForEach-Object { Join-Path $_.FullName 'x64\MakeAppx.exe' } |
    Where-Object { Test-Path -LiteralPath $_ -PathType Leaf } |
    Select-Object -First 1
if (-not $makeAppx) { throw 'Install the Windows 10/11 SDK with MakeAppx.exe.' }

$output = [IO.Path]::GetFullPath($OutputDirectory)
New-Item -ItemType Directory -Path $output -Force | Out-Null
$staging = Join-Path ([IO.Path]::GetTempPath()) ("gossms-msix-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $staging | Out-Null
try {
    $bundleInput = Join-Path $staging 'bundle'
    New-Item -ItemType Directory -Path $bundleInput | Out-Null
    $paths = @()
    foreach ($arch in 'x64', 'arm64') {
        $stage = Join-Path $staging $arch
        New-Item -ItemType Directory -Path $stage | Out-Null
        $executable = if ($arch -eq 'x64') { $X64Executable } else { $Arm64Executable }
        Copy-Item -LiteralPath $executable -Destination "$stage\gossms.exe"
        Copy-Item -LiteralPath "$packageRoot\Assets" -Destination $stage -Recurse
        $values = @{
            IDENTITY_NAME = $IdentityName
            PUBLISHER = $Publisher
            PUBLISHER_DISPLAY_NAME = $PublisherDisplayName
            VERSION = $version
            ARCHITECTURE = $arch
        }
        $manifest = $template
        foreach ($key in $values.Keys) {
            $manifest = $manifest.Replace("{{$key}}", [Security.SecurityElement]::Escape($values[$key]))
        }
        [IO.File]::WriteAllText("$stage\AppxManifest.xml", $manifest, [Text.UTF8Encoding]::new($false))
        $filename = "gossms_${Tag}_${version}_${arch}.msix"
        & $makeAppx pack /d $stage /p "$bundleInput\$filename" /o
        if ($LASTEXITCODE -ne 0) { throw "MakeAppx pack failed for $arch." }
        Copy-Item -LiteralPath "$bundleInput\$filename" -Destination $output -Force
        $paths += Join-Path $output $filename
    }
    $bundle = Join-Path $output "gossms_${Tag}_${version}.msixbundle"
    & $makeAppx bundle /d $bundleInput /p $bundle /bv $version /o
    if ($LASTEXITCODE -ne 0) { throw 'MakeAppx bundle failed.' }
    $paths += $bundle
    Write-Output 'UNSIGNED: Store ingestion only; not for direct sideload distribution.'
    foreach ($path in $paths) {
        Write-Output "$path`nSHA256: $((Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash)"
    }
} finally {
    Remove-Item -LiteralPath $staging -Recurse -Force
}
