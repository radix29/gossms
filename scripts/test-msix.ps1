[CmdletBinding()]
param(
    [string]$PackageDirectory,
    [string]$Tag = 'v0.2.2',
    [string]$IdentityName = 'goSSMS.Development',
    [string]$Publisher = 'CN=goSSMS Development',
    [string]$PublisherDisplayName = 'goSSMS Development'
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\msix-version.ps1"

function Assert-Equal {
    param($Actual, $Expected, [string]$Description)
    if ($Actual -cne $Expected) { throw "$Description`: expected '$Expected', got '$Actual'." }
}

foreach ($case in @(
    @('v0.2.2', '1.2.2.0'), @('v0.3.0', '1.3.0.0'), @('v1.0.0', '2.0.0.0'),
    @('v65534.65535.65535', '65535.65535.65535.0')
)) {
    Assert-Equal (ConvertTo-MsixVersion $case[0]) $case[1] 'Version mapping'
}
foreach ($invalid in @(
    'v0.2.2-rc.1', 'v0.2.2+build', '0.2.2', 'v01.2.2', 'V0.2.2', 'v0.2.2.0',
    'v65535.0.0', 'v0.65536.0', 'v0.0.65536', 'v999999999999999999999.0.0', "v0.2.2`n"
)) {
    $rejected = $false
    try { ConvertTo-MsixVersion $invalid | Out-Null } catch { $rejected = $true }
    if (-not $rejected) { throw "Accepted invalid Store tag: $invalid" }
}
Write-Output 'Version conversion assertions passed.'
if (-not $PackageDirectory) { return }

Add-Type -AssemblyName System.IO.Compression.FileSystem
Add-Type -AssemblyName System.Drawing
$version = ConvertTo-MsixVersion $Tag
function Read-ZipXml {
    param($Zip, [string]$Name)
    $entry = $Zip.GetEntry($Name)
    if (-not $entry) { throw "Missing ZIP entry: $Name" }
    $reader = [IO.StreamReader]::new($entry.Open())
    try { [xml]$reader.ReadToEnd() } finally { $reader.Dispose() }
}

foreach ($arch in 'x64', 'arm64') {
    $path = Join-Path $PackageDirectory "gossms_${Tag}_${version}_${arch}.msix"
    $zip = [IO.Compression.ZipFile]::OpenRead($path)
    try {
        $manifest = Read-ZipXml $zip 'AppxManifest.xml'
        $package = $manifest.Package
        Assert-Equal $package.Identity.Name $IdentityName 'Identity'
        Assert-Equal $package.Identity.Publisher $Publisher 'Publisher'
        Assert-Equal $package.Identity.Version $version 'Package version'
        Assert-Equal $package.Identity.ProcessorArchitecture $arch 'Architecture'
        Assert-Equal $package.Properties.PublisherDisplayName $PublisherDisplayName 'Display publisher'
        Assert-Equal $package.Dependencies.TargetDeviceFamily.Name 'Windows.Desktop' 'Device family'
        Assert-Equal $package.Dependencies.TargetDeviceFamily.MinVersion '10.0.17763.0' 'Minimum Windows'
        $app = $package.Applications.Application
        Assert-Equal $app.Id 'goSSMS' 'Application ID'
        Assert-Equal $app.Executable 'gossms.exe' 'Executable'
        Assert-Equal $app.EntryPoint 'Windows.FullTrustApplication' 'Entry point'
        Assert-Equal $app.Subsystem 'console' 'Application subsystem'
        Assert-Equal $app.SupportsMultipleInstances 'true' 'Multiple console instances'
        Assert-Equal $app.VisualElements.AppListEntry 'none' 'Start menu visibility'
        Assert-Equal $app.Extensions.Extension.Category 'windows.appExecutionAlias' 'Extension category'
        Assert-Equal $app.Extensions.Extension.AppExecutionAlias.Subsystem 'console' 'Alias subsystem'
        Assert-Equal $app.Extensions.Extension.AppExecutionAlias.ExecutionAlias.Alias 'gossms.exe' 'Alias'
        Assert-Equal $package.Capabilities.Capability.Name 'runFullTrust' 'Capability'
        if (-not $zip.GetEntry('gossms.exe')) { throw 'Missing executable.' }
        if ($zip.GetEntry('AppxSignature.p7x')) { throw 'Expected an unsigned Store-ingestion package.' }
        foreach ($asset in @{ StoreLogo = 50; Square44x44Logo = 44; Square150x150Logo = 150 }.GetEnumerator()) {
            $entry = $zip.GetEntry("Assets/$($asset.Key).png")
            if (-not $entry) { throw "Missing asset: $($asset.Key)" }
            $stream = $entry.Open()
            $image = [Drawing.Image]::FromStream($stream)
            try {
                Assert-Equal $image.RawFormat.Guid ([Drawing.Imaging.ImageFormat]::Png.Guid) 'PNG format'
                Assert-Equal $image.Width $asset.Value 'Asset width'
                Assert-Equal $image.Height $asset.Value 'Asset height'
            } finally {
                $image.Dispose()
                $stream.Dispose()
            }
        }
    } finally { $zip.Dispose() }
}
$bundle = [IO.Compression.ZipFile]::OpenRead((Join-Path $PackageDirectory "gossms_${Tag}_${version}.msixbundle"))
try {
    $manifest = Read-ZipXml $bundle 'AppxMetadata/AppxBundleManifest.xml'
    Assert-Equal $manifest.Bundle.Identity.Name $IdentityName 'Bundle identity'
    Assert-Equal $manifest.Bundle.Identity.Publisher $Publisher 'Bundle publisher'
    Assert-Equal $manifest.Bundle.Identity.Version $version 'Bundle version'
    $packages = @($manifest.Bundle.Packages.Package)
    Assert-Equal $packages.Count 2 'Bundle package count'
    Assert-Equal (($packages.Architecture | Sort-Object) -join ',') 'arm64,x64' 'Bundle architectures'
    Assert-Equal (@($bundle.Entries | Where-Object FullName -Like '*.msix').Count) 2 'Embedded package count'
    foreach ($package in $packages) {
        Assert-Equal $package.Type 'application' 'Bundle payload type'
        if (-not $bundle.GetEntry($package.FileName)) { throw 'Missing bundled package.' }
    }
} finally { $bundle.Dispose() }
Write-Output 'MSIX packages, assets, aliases and x64/arm64 bundle assertions passed.'
