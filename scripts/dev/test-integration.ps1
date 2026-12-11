
[CmdletBinding()]
param(
    [string]$EnvFile,
    [switch]$Race,
    [switch]$ConsoleBrowser,
    [switch]$P09Browser,
    [string]$ChromiumExecutable,
    [string]$EvidenceDirectory,
    [string]$Timeout = '30m'
)

$ErrorActionPreference = 'Stop'
Import-Module (Join-Path $PSScriptRoot 'environment.psm1')
$EnvFile = Get-DevelopmentEnvPath $EnvFile
$backend = (Resolve-Path (Join-Path $PSScriptRoot '../../backend')).Path
$compose = Get-DevelopmentComposeArgs $EnvFile

Invoke-WithDevelopmentEnvironment $EnvFile {
    param($settings)

    $services = @('mysql', 'mongo')
    if ($env:P08_MAILPIT_URL) { $services += 'mailpit' }
    & docker @compose up -d --wait @services
    if ($LASTEXITCODE -ne 0) { throw 'The local test dependencies did not become healthy.' }
    if (!$settings['OPEN_AUTH_INTEGRATION_MYSQL_DSN']) {
        $env:OPEN_AUTH_INTEGRATION_MYSQL_DSN = $settings['OPEN_AUTH_MYSQL_DSN']
    }
    if ($ConsoleBrowser) {
        $env:OPEN_AUTH_P04_BROWSER = '1'
    }
    if ($P09Browser) {
        $env:OPEN_AUTH_P09_BROWSER = '1'
    }
    if ($ConsoleBrowser -or $P09Browser) {
        if ($ChromiumExecutable) { $env:OPEN_AUTH_P04_CHROMIUM = $ChromiumExecutable }
        if ($EvidenceDirectory) { $env:OPEN_AUTH_P04_EVIDENCE = $EvidenceDirectory }
    }
    try {
        $flags = @('-mod=readonly', '-count=1', '-v', ('-timeout=' + $Timeout))
        if ($Race) { $flags += '-race' }
        & go -C $backend test @flags ./...
        if ($LASTEXITCODE -ne 0) { throw 'Integration tests failed.' }
    } finally {
        if ($ConsoleBrowser -or $P09Browser) {
            Remove-Item -Path Env:OPEN_AUTH_P04_BROWSER, Env:OPEN_AUTH_P09_BROWSER, Env:OPEN_AUTH_P04_CHROMIUM, Env:OPEN_AUTH_P04_EVIDENCE -ErrorAction SilentlyContinue
        }
        if (!$settings['OPEN_AUTH_INTEGRATION_MYSQL_DSN']) {
            Remove-Item Env:OPEN_AUTH_INTEGRATION_MYSQL_DSN -ErrorAction SilentlyContinue
        }
    }
}
