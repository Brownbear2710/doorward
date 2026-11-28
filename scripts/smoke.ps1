#Requires -Version 7.0
<#
.SYNOPSIS
    Read-only route smoke test for the doorward front door.

.DESCRIPTION
    Verifies the routes doorward must reproduce from the Express home-dashboard:
    the dashboard, File Browser and ASCII Studio proxies, the bare /ascii
    redirect, the intentionally unmounted /electricity route, and the Vite HMR
    WebSocket. Only GET requests and one WebSocket handshake are performed, so
    the test is safe to run repeatedly and never mutates server state.

.PARAMETER Base
    Origin to test. Defaults to http://localhost (the port-80 deployment).
    Use http://127.0.0.1:8080 for a spare-port instance.

.EXAMPLE
    pwsh -NoProfile -File .\scripts\smoke.ps1

.EXAMPLE
    pwsh -NoProfile -File .\scripts\smoke.ps1 -Base http://127.0.0.1:8080
#>
[CmdletBinding()]
param(
    [string]$Base = 'http://localhost'
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------
$script:Passed = 0
$script:Failed = 0

function Write-Check {
    param(
        [Parameter(Mandatory)][string]$Name,
        [Parameter(Mandatory)][bool]$Pass,
        [string]$Expected = '',
        [string]$Actual = ''
    )

    if ($Pass) {
        $script:Passed++
        Write-Host ("PASS  {0}" -f $Name) -ForegroundColor Green
    }
    else {
        $script:Failed++
        Write-Host ("FAIL  {0}" -f $Name) -ForegroundColor Red
        if ($Expected) { Write-Host ("      expected: {0}" -f $Expected) -ForegroundColor DarkGray }
        if ($Actual) { Write-Host ("      actual:   {0}" -f $Actual) -ForegroundColor DarkGray }
    }
}

function Get-HeaderValue {
    param(
        [Parameter(Mandatory)]$Response,
        [Parameter(Mandatory)][string]$Name
    )

    $value = $Response.Headers[$Name]
    if ($null -eq $value) { return $null }

    $first = @($value) | Select-Object -First 1
    if ($null -eq $first) { return $null }

    return [string]$first
}

function Get-Http {
    param(
        [Parameter(Mandatory)][string]$Path,
        [switch]$NoRedirect
    )

    $uri = [Uri]::new($BaseUri, $Path)
    $splat = @{
        Uri                = $uri.AbsoluteUri
        Method             = 'Get'
        UseBasicParsing    = $true
        SkipHttpErrorCheck = $true
        TimeoutSec         = 10
    }

    if ($NoRedirect) {
        # PS 7 emits a non-terminating "maximum redirection" error even with
        # -SkipHttpErrorCheck, but still returns the 301/302 response object.
        $splat['MaximumRedirection'] = 0
        $splat['ErrorAction'] = 'SilentlyContinue'
    }

    try {
        return [pscustomobject]@{ Response = (Invoke-WebRequest @splat); Error = $null }
    }
    catch {
        return [pscustomobject]@{ Response = $null; Error = $_.Exception.Message }
    }
}

# ---------------------------------------------------------------------------
# Validate the target
# ---------------------------------------------------------------------------
$Base = $Base.TrimEnd('/')
$BaseUri = $null
try {
    $BaseUri = [Uri]$Base
}
catch {
    Write-Host ("FAIL  invalid -Base value: {0}" -f $Base) -ForegroundColor Red
    exit 1
}

if (-not $BaseUri.IsAbsoluteUri -or $BaseUri.Scheme -notin @('http', 'https')) {
    Write-Host ("FAIL  -Base must be an absolute http(s) URL, got: {0}" -f $Base) -ForegroundColor Red
    exit 1
}

$wsScheme = if ($BaseUri.Scheme -eq 'https') { 'wss' } else { 'ws' }
$wsUri = [Uri]::new(("{0}://{1}/ascii/" -f $wsScheme, $BaseUri.Authority))

Write-Host ''
Write-Host ("doorward smoke test -> {0}" -f $Base) -ForegroundColor Cyan
Write-Host ("WebSocket target    -> {0}" -f $wsUri.AbsoluteUri) -ForegroundColor Cyan
Write-Host 'Note: PORT (default 8080, PM2 sets 80) is a process setting and cannot be probed over HTTP.'
Write-Host ''

# ---------------------------------------------------------------------------
# Dashboard
# ---------------------------------------------------------------------------
$probe = Get-Http -Path '/'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET / (dashboard)' -Pass $false `
        -Expected 'HTTP 200 with dashboard HTML' -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $markers = @('Dashboard :: Home', 'http://10.28.95.1', '/filebrowser', '/ascii/')
    $missing = @($markers | Where-Object { -not $r.Content.Contains($_) })
    $pass = ($r.StatusCode -eq 200) -and ($missing.Count -eq 0)
    $missingText = if ($missing.Count -gt 0) { $missing -join ', ' } else { 'none' }
    Write-Check -Name 'GET / (dashboard)' -Pass $pass `
        -Expected '200 + title and all three tile URLs' `
        -Actual ("status={0}; content-type={1}; missing markers: {2}" -f `
            $r.StatusCode, (Get-HeaderValue -Response $r -Name 'Content-Type'), $missingText)
}

# ---------------------------------------------------------------------------
# File Browser proxy (baseURL /filebrowser)
# ---------------------------------------------------------------------------
$probe = Get-Http -Path '/filebrowser/'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /filebrowser/' -Pass $false `
        -Expected 'HTTP 200 from File Browser on 2711' -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $ct = Get-HeaderValue -Response $r -Name 'Content-Type'
    $pass = ($r.StatusCode -eq 200) -and ($ct -like 'text/html*') -and ($r.RawContentLength -gt 0)
    Write-Check -Name 'GET /filebrowser/' -Pass $pass `
        -Expected '200 text/html with a non-empty body' `
        -Actual ("status={0}; content-type={1}; bytes={2}" -f $r.StatusCode, $ct, $r.RawContentLength)
}

# /filebrowser/health only works if the /filebrowser prefix reaches File Browser
# untouched; a stripped prefix would hit File Browser's /health instead.
$probe = Get-Http -Path '/filebrowser/health'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /filebrowser/health (prefix preserved)' -Pass $false `
        -Expected 'HTTP 200 JSON from File Browser' -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $ct = Get-HeaderValue -Response $r -Name 'Content-Type'
    $pass = ($r.StatusCode -eq 200) -and ($ct -like 'application/json*') -and
            ($r.Content -match '"ok"')
    Write-Check -Name 'GET /filebrowser/health (prefix preserved)' -Pass $pass `
        -Expected '200 application/json containing "ok"' `
        -Actual ("status={0}; content-type={1}; body={2}" -f $r.StatusCode, $ct, $r.Content.Trim())
}

# ---------------------------------------------------------------------------
# ASCII Studio proxy (Vite base /ascii/)
# ---------------------------------------------------------------------------
$probe = Get-Http -Path '/ascii/'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /ascii/' -Pass $false `
        -Expected 'HTTP 200 from Vite on 2710' -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $marker = 'src="/ascii/src/main.tsx"'
    $ct = Get-HeaderValue -Response $r -Name 'Content-Type'
    $pass = ($r.StatusCode -eq 200) -and ($ct -like 'text/html*') -and $r.Content.Contains($marker)
    Write-Check -Name 'GET /ascii/' -Pass $pass `
        -Expected ("200 text/html containing {0}" -f $marker) `
        -Actual ("status={0}; content-type={1}; marker present={2}" -f `
            $r.StatusCode, $ct, $r.Content.Contains($marker))
}

foreach ($path in @('/ascii/src/main.tsx', '/ascii/@vite/client')) {
    $probe = Get-Http -Path $path
    $r = $probe.Response
    if ($null -eq $r) {
        Write-Check -Name ("GET {0}" -f $path) -Pass $false `
            -Expected 'HTTP 200 text/javascript' -Actual ("request failed: {0}" -f $probe.Error)
        continue
    }

    $ct = Get-HeaderValue -Response $r -Name 'Content-Type'
    $pass = ($r.StatusCode -eq 200) -and ($ct -like 'text/javascript*') -and ($r.RawContentLength -gt 0)
    Write-Check -Name ("GET {0}" -f $path) -Pass $pass `
        -Expected '200 text/javascript with a non-empty body' `
        -Actual ("status={0}; content-type={1}; bytes={2}" -f $r.StatusCode, $ct, $r.RawContentLength)
}

# ---------------------------------------------------------------------------
# Bare /ascii redirect (must not be swallowed by the prefix proxy)
# ---------------------------------------------------------------------------
$probe = Get-Http -Path '/ascii' -NoRedirect
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /ascii (redirect)' -Pass $false `
        -Expected 'HTTP 301 with Location /ascii/' -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $location = Get-HeaderValue -Response $r -Name 'Location'
    $resolved = $null
    if ($location) {
        try { $resolved = [Uri]::new($BaseUri, $location) } catch { $resolved = $null }
    }
    $pass = ($r.StatusCode -eq 301) -and ($null -ne $resolved) -and
            ($resolved.PathAndQuery -eq '/ascii/')
    Write-Check -Name 'GET /ascii (redirect)' -Pass $pass `
        -Expected '301 with Location /ascii/' `
        -Actual ("status={0}; location={1}" -f $r.StatusCode, $location)
}

$probe = Get-Http -Path '/ascii?smoke=1' -NoRedirect
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /ascii?smoke=1 (query preserved)' -Pass $false `
        -Expected 'HTTP 301 with Location /ascii/?smoke=1' `
        -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $location = Get-HeaderValue -Response $r -Name 'Location'
    $resolved = $null
    if ($location) {
        try { $resolved = [Uri]::new($BaseUri, $location) } catch { $resolved = $null }
    }
    $pass = ($r.StatusCode -eq 301) -and ($null -ne $resolved) -and
            ($resolved.PathAndQuery -eq '/ascii/?smoke=1')
    Write-Check -Name 'GET /ascii?smoke=1 (query preserved)' -Pass $pass `
        -Expected '301 with Location /ascii/?smoke=1' `
        -Actual ("status={0}; location={1}" -f $r.StatusCode, $location)
}

# ---------------------------------------------------------------------------
# Parity: /electricity is not mounted
# ---------------------------------------------------------------------------
$probe = Get-Http -Path '/electricity'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /electricity (intentionally unmounted)' -Pass $false `
        -Expected 'HTTP 404' -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    Write-Check -Name 'GET /electricity (intentionally unmounted)' -Pass ($r.StatusCode -eq 404) `
        -Expected '404 (router exists but is not mounted)' `
        -Actual ("status={0}" -f $r.StatusCode)
}

# ---------------------------------------------------------------------------
# Static dashboard asset
# ---------------------------------------------------------------------------
$probe = Get-Http -Path '/css/style.css'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /css/style.css' -Pass $false `
        -Expected 'HTTP 200 text/css' -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $ct = Get-HeaderValue -Response $r -Name 'Content-Type'
    $pass = ($r.StatusCode -eq 200) -and ($ct -like 'text/css*') -and ($r.RawContentLength -gt 0)
    Write-Check -Name 'GET /css/style.css' -Pass $pass `
        -Expected '200 text/css with a non-empty body' `
        -Actual ("status={0}; content-type={1}; bytes={2}" -f $r.StatusCode, $ct, $r.RawContentLength)
}

# ---------------------------------------------------------------------------
# Vite HMR WebSocket
# ---------------------------------------------------------------------------
$ws = $null
$cts = $null
$wsState = 'not connected'
$wsError = $null

try {
    $ws = [System.Net.WebSockets.ClientWebSocket]::new()
    # Vite's HMR server rejects handshakes without the 'vite-hmr' subprotocol,
    # so offer the same one the browser's HMR client uses.
    $ws.Options.AddSubProtocol('vite-hmr')
    $cts = [System.Threading.CancellationTokenSource]::new([TimeSpan]::FromSeconds(5))
    $null = $ws.ConnectAsync($wsUri, $cts.Token).GetAwaiter().GetResult()
    $wsState = [string]$ws.State
}
catch {
    $wsError = $_.Exception.GetBaseException().Message
}
finally {
    if ($null -ne $ws) { $ws.Dispose() }
    if ($null -ne $cts) { $cts.Dispose() }
}

$wsPass = ($null -eq $wsError) -and ($wsState -eq 'Open')
$wsActual = if ($wsError) { "error: $wsError" } else { "state=$wsState" }
Write-Check -Name 'WS /ascii/ (Vite HMR handshake)' -Pass $wsPass `
    -Expected '101 Switching Protocols (ConnectAsync succeeds)' -Actual $wsActual

# ---------------------------------------------------------------------------
# Summary
# ---------------------------------------------------------------------------
$total = $script:Passed + $script:Failed
Write-Host ''
Write-Host ("Summary: {0} passed, {1} failed, {2} total" -f $script:Passed, $script:Failed, $total)
if ($script:Failed -gt 0) {
    Write-Host 'RESULT: FAIL' -ForegroundColor Red
    exit 1
}

Write-Host 'RESULT: PASS' -ForegroundColor Green
exit 0
