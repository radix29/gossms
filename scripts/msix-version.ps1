function ConvertTo-MsixVersion {
    param([Parameter(Mandatory)][string]$Tag)

    if ($Tag -cnotmatch '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\z') {
        throw 'Store versions require a stable tag in the exact vMAJOR.MINOR.PATCH form.'
    }
    $parts = @($Matches[1], $Matches[2], $Matches[3])
    $numbers = foreach ($part in $parts) {
        $number = 0
        if (-not [int]::TryParse($part, [ref]$number) -or $number -gt 65535) {
            throw 'MSIX version components must be between 0 and 65535.'
        }
        $number
    }
    if ($numbers[0] -ge 65535) {
        throw 'The mapped major version (MAJOR + 1) must not exceed 65535.'
    }
    '{0}.{1}.{2}.0' -f ($numbers[0] + 1), $numbers[1], $numbers[2]
}
