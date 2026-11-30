#Requires -Version 7.0
<#
.SYNOPSIS
    Read-only smoke test for doorward's self-contained routes and embedded assets.

.DESCRIPTION
    Verifies the routes doorward serves itself: the dashboard, the live service
    list, the embedded CSS/JS/font assets, the intentionally unmounted
    /electricity route, and method rejection on the service-list API. No proxy
    backend and no particular services.json is required.

    The dashboard is compared with GET /api/services: the rendered tile count
    must match the number of services returned by the API, an empty list must
    show the empty state, and a populated list must show the filter bar.

    Every request is a GET except one POST to /api/services that must be
    rejected with 405 before any handler can change state, so the test is safe
    to run against a live instance.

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
        [string]$Method = 'Get'
    )

    $uri = [Uri]::new($BaseUri, $Path)

    try {
        $response = Invoke-WebRequest -Uri $uri.AbsoluteUri -Method $Method `
            -UseBasicParsing -SkipHttpErrorCheck -TimeoutSec 10
        return [pscustomobject]@{ Response = $response; Error = $null }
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

Write-Host ''
Write-Host ("doorward smoke test -> {0}" -f $Base) -ForegroundColor Cyan
Write-Host 'Scope: dashboard, service list, embedded assets and reserved routes (no proxy backend).'
Write-Host ''

# ---------------------------------------------------------------------------
# 1. Dashboard shell
# ---------------------------------------------------------------------------
$probe = Get-Http -Path '/'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET / (dashboard)' -Pass $false `
        -Expected '200 text/html with dashboard markers' `
        -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $ct = Get-HeaderValue -Response $r -Name 'Content-Type'
    $markers = @(
        'Dashboard :: Home',
        'id="service-grid"',
        '/css/style.css',
        '/css/icons.css',
        '/js/icons.js',
        '/js/dashboard.js'
    )
    $missing = @($markers | Where-Object { -not $r.Content.Contains($_) })
    $hasCdn = $r.Content.Contains('cdnjs.cloudflare.com')
    $pass = ($r.StatusCode -eq 200) -and ($ct -like 'text/html*') -and
            ($missing.Count -eq 0) -and (-not $hasCdn)
    $missingText = if ($missing.Count -gt 0) { $missing -join ', ' } else { 'none' }
    Write-Check -Name 'GET / (dashboard)' -Pass $pass `
        -Expected '200 text/html; title, grid and local asset links; no CDN reference' `
        -Actual ("status={0}; content-type={1}; missing markers: {2}; cdn reference={3}" -f `
            $r.StatusCode, $ct, $missingText, $hasCdn)
}

# ---------------------------------------------------------------------------
# 2. Live service list
# ---------------------------------------------------------------------------
$apiCount = -1
$probe = Get-Http -Path '/api/services'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /api/services (JSON array)' -Pass $false `
        -Expected '200 application/json returning a JSON array' `
        -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $ct = Get-HeaderValue -Response $r -Name 'Content-Type'
    $parsed = $null
    $parseError = $null
    try {
        $parsed = ConvertFrom-Json -InputObject $r.Content -NoEnumerate
    }
    catch {
        $parseError = $_.Exception.Message
    }

    $isArray = ($null -ne $parsed) -and ($parsed -is [System.Array])
    if ($isArray) { $apiCount = $parsed.Count }

    $shape = if ($null -eq $parsed) { 'none' }
             elseif ($isArray) { 'array' }
             else { $parsed.GetType().Name }
    $pass = ($r.StatusCode -eq 200) -and ($ct -like 'application/json*') -and $isArray
    $detail = if ($parseError) { "parse error: {0}" -f $parseError } else { "shape={0}; count={1}" -f $shape, $apiCount }
    Write-Check -Name 'GET /api/services (JSON array)' -Pass $pass `
        -Expected '200 application/json returning a JSON array' `
        -Actual ("status={0}; content-type={1}; {2}" -f $r.StatusCode, $ct, $detail)
}

# ---------------------------------------------------------------------------
# 3. Dashboard tiles match the API list
# ---------------------------------------------------------------------------
$probe = Get-Http -Path '/'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET / (tiles match API)' -Pass $false `
        -Expected 'rendered tile count equals the API element count' `
        -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $tileCount = [regex]::Matches($r.Content, 'class="tile"').Count
    $hasEmptyState = $r.Content.Contains('No services yet')
    $hasFilterBar = $r.Content.Contains('id="service-filter"')
    $listKnown = $apiCount -ge 0
    $stateMatches = if ($apiCount -eq 0) { $hasEmptyState }
                    elseif ($apiCount -gt 0) { $hasFilterBar }
                    else { $false }
    $pass = ($r.StatusCode -eq 200) -and $listKnown -and
            ($tileCount -eq $apiCount) -and $stateMatches
    Write-Check -Name 'GET / (tiles match API)' -Pass $pass `
        -Expected 'tile count equals API count; empty state at 0, filter bar above 0' `
        -Actual ("status={0}; api count={1}; tiles={2}; empty state={3}; filter bar={4}" -f `
            $r.StatusCode, $apiCount, $tileCount, $hasEmptyState, $hasFilterBar)
}

# ---------------------------------------------------------------------------
# 4-8. Embedded assets
# ---------------------------------------------------------------------------
$probe = Get-Http -Path '/css/style.css'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /css/style.css' -Pass $false `
        -Expected 'HTTP 200 text/css with a non-empty body' `
        -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $ct = Get-HeaderValue -Response $r -Name 'Content-Type'
    $pass = ($r.StatusCode -eq 200) -and ($ct -like 'text/css*') -and ($r.RawContentLength -gt 0)
    Write-Check -Name 'GET /css/style.css' -Pass $pass `
        -Expected '200 text/css with a non-empty body' `
        -Actual ("status={0}; content-type={1}; bytes={2}" -f $r.StatusCode, $ct, $r.RawContentLength)
}

$probe = Get-Http -Path '/css/icons.css'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /css/icons.css' -Pass $false `
        -Expected '200 text/css containing @font-face and Font Awesome 6 Free' `
        -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $ct = Get-HeaderValue -Response $r -Name 'Content-Type'
    $hasFontFace = $r.Content.Contains('@font-face')
    $hasFontName = $r.Content.Contains('Font Awesome 6 Free')
    $pass = ($r.StatusCode -eq 200) -and ($ct -like 'text/css*') -and
            ($r.RawContentLength -gt 0) -and $hasFontFace -and $hasFontName
    Write-Check -Name 'GET /css/icons.css' -Pass $pass `
        -Expected '200 text/css containing @font-face and Font Awesome 6 Free' `
        -Actual ("status={0}; content-type={1}; bytes={2}; @font-face={3}; font name={4}" -f `
            $r.StatusCode, $ct, $r.RawContentLength, $hasFontFace, $hasFontName)
}

$probe = Get-Http -Path '/css/fa-solid-900.woff2'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /css/fa-solid-900.woff2' -Pass $false `
        -Expected '200 font/woff2 with a non-empty body' `
        -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $ct = Get-HeaderValue -Response $r -Name 'Content-Type'
    $pass = ($r.StatusCode -eq 200) -and ($ct -eq 'font/woff2') -and ($r.RawContentLength -gt 0)
    Write-Check -Name 'GET /css/fa-solid-900.woff2' -Pass $pass `
        -Expected '200 font/woff2 with a non-empty body' `
        -Actual ("status={0}; content-type={1}; bytes={2}" -f $r.StatusCode, $ct, $r.RawContentLength)
}

$probe = Get-Http -Path '/js/icons.js'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /js/icons.js' -Pass $false `
        -Expected '200 JavaScript with a non-empty body' `
        -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $ct = Get-HeaderValue -Response $r -Name 'Content-Type'
    $pass = ($r.StatusCode -eq 200) -and ($ct -like '*javascript*') -and ($r.RawContentLength -gt 0)
    Write-Check -Name 'GET /js/icons.js' -Pass $pass `
        -Expected '200 JavaScript with a non-empty body' `
        -Actual ("status={0}; content-type={1}; bytes={2}" -f $r.StatusCode, $ct, $r.RawContentLength)
}

$probe = Get-Http -Path '/js/dashboard.js'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /js/dashboard.js' -Pass $false `
        -Expected '200 JavaScript with a non-empty body' `
        -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $ct = Get-HeaderValue -Response $r -Name 'Content-Type'
    $pass = ($r.StatusCode -eq 200) -and ($ct -like '*javascript*') -and ($r.RawContentLength -gt 0)
    Write-Check -Name 'GET /js/dashboard.js' -Pass $pass `
        -Expected '200 JavaScript with a non-empty body' `
        -Actual ("status={0}; content-type={1}; bytes={2}" -f $r.StatusCode, $ct, $r.RawContentLength)
}

# ---------------------------------------------------------------------------
# 9-10. Reserved and unmounted routes
# ---------------------------------------------------------------------------
$probe = Get-Http -Path '/css/'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /css/ (no directory listing)' -Pass $false `
        -Expected 'HTTP 404' -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    Write-Check -Name 'GET /css/ (no directory listing)' -Pass ($r.StatusCode -eq 404) `
        -Expected '404 (asset directories are never listed)' `
        -Actual ("status={0}" -f $r.StatusCode)
}

$probe = Get-Http -Path '/electricity'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'GET /electricity (intentionally unmounted)' -Pass $false `
        -Expected 'HTTP 404' -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    Write-Check -Name 'GET /electricity (intentionally unmounted)' -Pass ($r.StatusCode -eq 404) `
        -Expected '404 (route exists in no build)' `
        -Actual ("status={0}" -f $r.StatusCode)
}

# ---------------------------------------------------------------------------
# 11. Method rejection (the only non-GET request)
# ---------------------------------------------------------------------------
$probe = Get-Http -Path '/api/services' -Method 'Post'
$r = $probe.Response
if ($null -eq $r) {
    Write-Check -Name 'POST /api/services (method rejected)' -Pass $false `
        -Expected 'HTTP 405' -Actual ("request failed: {0}" -f $probe.Error)
}
else {
    $allow = Get-HeaderValue -Response $r -Name 'Allow'
    Write-Check -Name 'POST /api/services (method rejected)' -Pass ($r.StatusCode -eq 405) `
        -Expected '405 before any handler can change state' `
        -Actual ("status={0}; allow={1}" -f $r.StatusCode, $allow)
}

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
