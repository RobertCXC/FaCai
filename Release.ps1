[CmdletBinding()]
param(
    [switch]$SkipTest,
    [switch]$SkipServer,
    [switch]$SkipDesktop,
    [switch]$Clean
)

& (Join-Path $PSScriptRoot "build.ps1") -Mode Release @PSBoundParameters
