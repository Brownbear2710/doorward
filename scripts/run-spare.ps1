#Requires -Version 7.0
<#
.SYNOPSIS
    Build doorward and run it on spare port 8080 for a pre-flight test.

.DESCRIPTION
    Refuses to start if port 8080 is already listening, builds doorward.exe when
    it is missing (or when -Rebuild is supplied), then runs the binary in the
    foreground with PORT=8080. PM2 and port 80 are never touched.

    Open a second terminal and run the smoke command printed by this script.

.PARAMETER Rebuild
    Rebuild doorward.exe even if it already exists.

.EXAMPLE
    pwsh -NoProfile -File .\scripts\run-spare.ps1

.EXAMPLE
    pwsh -NoProfile -File .\scripts\run-spare.ps1 -Rebuild
#>
[CmdletBinding()]
param(
    [switch]$Rebuild
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$Root = Split-Path -Parent $PSScriptRoot
$Exe = Join-Path $Root 'doorward.exe'
$Smoke = Join-Path $PSScriptRoot 'smoke.ps1'
$Port = 8080

function Test-PortListening {
    param(
        [Parameter(Mandatory)][int]$PortNumber
    )

    try {
        $connections = Get-NetTCPConnection -State Listen -LocalPort $PortNumber -ErrorAction SilentlyContinue
        return ($null -ne $connections -and @($connections).Count -gt 0)
    }
    catch {
        # Fallback for systems without the NetTCPIP module.
        $client = $null
        try {
            $client = [System.Net.Sockets.TcpClient]::new()
            $task = $client.ConnectAsync('127.0.0.1', $PortNumber)
            return ($task.Wait(500) -and $client.Connected)
        }
        catch {
            return $false
        }
        finally {
            if ($null -ne $client) { $client.Dispose() }
        }
    }
}

Write-Host ''
Write-Host 'doorward spare-port runner' -ForegroundColor Cyan
Write-Host ("  project: {0}" -f $Root)
Write-Host ("  port:    {0}" -f $Port)
Write-Host ''

# Refuse before building so an accidental second instance is caught immediately.
if (Test-PortListening -PortNumber $Port) {
    $owner = Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue |
        Select-Object -First 1 -ExpandProperty OwningProcess
    $ownerText = if ($owner) {
        $process = Get-Process -Id $owner -ErrorAction SilentlyContinue
        if ($process) { "{0} (PID {1})" -f $process.ProcessName, $owner } else { "PID $owner" }
    }
    else { 'unknown' }

    Write-Host ("ERROR  port {0} is already in use by {1}." -f $Port, $ownerText) -ForegroundColor Red
    Write-Host '       Stop that process (or the previous spare instance) and run this script again.'
    Write-Host '       This runner never touches PM2 or port 80.'
    exit 1
}

if (-not (Test-Path (Join-Path $Root 'go.mod'))) {
    Write-Host 'ERROR  doorward/go.mod was not found; the Go service has not been created yet.' -ForegroundColor Red
    Write-Host '       This runner only builds the existing module; it does not scaffold one.'
    exit 1
}

if ($Rebuild -or -not (Test-Path $Exe)) {
    $goCommand = Get-Command go -ErrorAction SilentlyContinue
    $goExe = if ($goCommand) {
        $goCommand.Source
    }
    elseif (Test-Path 'D:\2_Software\Ins\Go\bin\go.exe') {
        'D:\2_Software\Ins\Go\bin\go.exe'
    }
    else {
        $null
    }

    if (-not $goExe) {
        Write-Host 'ERROR  Go was not found on PATH (expected D:\2_Software\Ins\Go\bin\go.exe).' -ForegroundColor Red
        exit 1
    }

    Write-Host ("Building {0} with {1} ..." -f $Exe, $goExe)
    Push-Location $Root
    try {
        & $goExe build -o $Exe .
        $buildExit = $LASTEXITCODE
    }
    finally {
        Pop-Location
    }

    if ($buildExit -ne 0) {
        Write-Host ("ERROR  go build failed with exit code {0}." -f $buildExit) -ForegroundColor Red
        exit $buildExit
    }

    if (-not (Test-Path $Exe)) {
        Write-Host 'ERROR  go build reported success but doorward.exe is missing.' -ForegroundColor Red
        exit 1
    }
}
else {
    Write-Host 'Using the existing doorward.exe (pass -Rebuild to force a rebuild).'
}

Write-Host ''
Write-Host ("Dashboard:     http://localhost:{0}/" -f $Port)
Write-Host ("File Browser:  http://localhost:{0}/filebrowser/" -f $Port)
Write-Host ("ASCII Studio:  http://localhost:{0}/ascii/" -f $Port)
Write-Host ''
Write-Host 'Run the smoke test from a second terminal:' -ForegroundColor Yellow
Write-Host ("  pwsh -NoProfile -File `"{0}`" -Base http://127.0.0.1:{1}" -f $Smoke, $Port) -ForegroundColor Yellow
Write-Host ''
Write-Host 'Starting doorward in the foreground. Press Ctrl+C to stop.'
Write-Host ''

$previousPort = $env:PORT
$exitCode = 0
Push-Location $Root
try {
    $env:PORT = [string]$Port
    & $Exe
    $exitCode = if ($null -eq $LASTEXITCODE) { 0 } else { $LASTEXITCODE }
}
finally {
    Pop-Location
    if ($null -eq $previousPort) {
        Remove-Item Env:PORT -ErrorAction SilentlyContinue
    }
    else {
        $env:PORT = $previousPort
    }
}

exit $exitCode
