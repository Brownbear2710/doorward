#Requires -Version 7.0
<#
.SYNOPSIS
    Run the doorward browser end-to-end suite (Playwright for Go).

.DESCRIPTION
    Installs the pinned Playwright CLI, its driver and a headless Chromium
    (idempotent), then runs the tagged e2e tests in .\e2e. The suite builds the
    doorward binary, points it at in-process stub backends on random loopback
    ports, and drives a real Chromium against it. It never touches port 80,
    pm2, or the live File Browser / ASCII Studio instances.

    The Playwright version is read from .\e2e\go.mod so the CLI always matches
    the module the tests compile against. No system Node.js or npm is needed:
    the pinned module downloads its own Node.js runtime and driver.

.PARAMETER NoInstall
    Skip the driver/browser install step and run the tests only. Use after a
    previous successful run (or when the browser is already installed).

.EXAMPLE
    pwsh -NoProfile -File .\scripts\e2e.ps1

.EXAMPLE
    pwsh -NoProfile -File .\scripts\e2e.ps1 -NoInstall
#>
[CmdletBinding()]
param(
    [switch]$NoInstall
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

function Resolve-Go {
    $command = Get-Command go -ErrorAction SilentlyContinue
    if ($null -ne $command) { return $command.Source }

    $fallback = 'D:\2_Software\Ins\Go\bin\go.exe'
    if (Test-Path -LiteralPath $fallback) { return $fallback }

    throw 'Go was not found. Add it to PATH or install it at D:\2_Software\Ins\Go.'
}

function Get-PlaywrightVersion {
    param([Parameter(Mandatory)][string]$GoMod)

    $match = Select-String -Path $GoMod `
        -Pattern 'github\.com/mxschmitt/playwright-go\s+(v\S+)' |
        Select-Object -First 1
    if ($null -eq $match) {
        throw ("could not read the playwright-go version from {0}" -f $GoMod)
    }
    return $match.Matches[0].Groups[1].Value
}

$repoRoot = Split-Path -Parent $PSScriptRoot
$e2eDir = Join-Path $repoRoot 'e2e'
$go = Resolve-Go
$version = Get-PlaywrightVersion -GoMod (Join-Path $e2eDir 'go.mod')

Push-Location $e2eDir
try {
    if (-not $NoInstall) {
        $installArgs = @('install')
        # --with-deps installs Linux system libraries; Playwright rejects it on
        # Windows, where the runner image already provides the runtime.
        if (($env:CI -or $env:GITHUB_ACTIONS) -and -not $IsWindows) {
            $installArgs += '--with-deps'
        }
        $installArgs += 'chromium'

        Write-Host ("Installing Playwright {0} driver and Chromium (idempotent)..." -f $version) `
            -ForegroundColor Cyan
        & $go run ("github.com/mxschmitt/playwright-go/cmd/playwright@{0}" -f $version) @installArgs
        if ($LASTEXITCODE -ne 0) {
            Write-Host ("Playwright install failed with exit code {0}." -f $LASTEXITCODE) -ForegroundColor Red
            exit $LASTEXITCODE
        }
    }

    Write-Host 'Running doorward e2e suite...' -ForegroundColor Cyan
    & $go test -tags=e2e -count=1 -v ./...
    exit $LASTEXITCODE
}
finally {
    Pop-Location
}
