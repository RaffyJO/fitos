# SPDX-License-Identifier: AGPL-3.0-or-later
#
# End-to-end smoke test against a running stack (compose.dev.yml).
# Everything goes through the web origin, so it exercises the nginx proxy,
# cookies, CSRF and origin checks exactly as a browser would.
#
#   powershell -ExecutionPolicy Bypass -File .\scripts\smoke.ps1

param(
    [string]$BaseUrl = 'http://localhost:5173',
    [string]$Email = '',
    [string]$Password = 'correct-horse-battery'
)

$ErrorActionPreference = 'Stop'
$script:failures = 0

function Invoke-Json {
    param(
        [string]$Method,
        [string]$Url,
        [object]$Body = $null,
        [Microsoft.PowerShell.Commands.WebRequestSession]$Session = $null,
        [hashtable]$Headers = @{}
    )

    $params = @{
        Uri                = $Url
        Method             = $Method
        UseBasicParsing    = $true
        Headers            = $Headers
        TimeoutSec         = 15
    }
    if ($Session) { $params['WebSession'] = $Session }
    if ($null -ne $Body) {
        $params['Body'] = ($Body | ConvertTo-Json -Compress)
        $params['ContentType'] = 'application/json'
    }

    try {
        $response = Invoke-WebRequest @params
        return [pscustomobject]@{ Status = [int]$response.StatusCode; Body = $response.Content }
    }
    catch {
        $webResponse = $_.Exception.Response
        if ($null -eq $webResponse) { throw }
        $reader = New-Object System.IO.StreamReader($webResponse.GetResponseStream())
        $text = $reader.ReadToEnd()
        return [pscustomobject]@{ Status = [int]$webResponse.StatusCode; Body = $text }
    }
}

function Check {
    param([string]$Name, [bool]$Condition, [string]$Detail = '')
    if ($Condition) {
        Write-Host ("  PASS  " + $Name)
    }
    else {
        Write-Host ("  FAIL  " + $Name + "  " + $Detail) -ForegroundColor Red
        $script:failures++
    }
}

if ([string]::IsNullOrWhiteSpace($Email)) {
    $Email = 'smoke-' + (Get-Date -Format 'yyyyMMddHHmmss') + '@example.com'
}

$session = New-Object Microsoft.PowerShell.Commands.WebRequestSession
$origin = $BaseUrl

Write-Host "FitOS smoke test against $BaseUrl" -ForegroundColor Cyan
Write-Host ''

# ---------------------------------------------------------------- static + probes
Write-Host '1. Static app and probes'
$root = Invoke-WebRequest -Uri $BaseUrl -UseBasicParsing -TimeoutSec 15
Check 'SPA HTML served' ($root.StatusCode -eq 200 -and $root.Content -match '<div id="root">')
Check 'CSP header present' ($root.Headers['Content-Security-Policy'] -ne $null)

$health = Invoke-Json -Method GET -Url "$BaseUrl/healthz"
Check 'healthz 200' ($health.Status -eq 200)

$ready = Invoke-Json -Method GET -Url "$BaseUrl/readyz"
Check 'readyz 200' ($ready.Status -eq 200) $ready.Body

$config = Invoke-Json -Method GET -Url "$BaseUrl/api/v1/config"
$configJson = $config.Body | ConvertFrom-Json
Check 'config exposes flags' ($config.Status -eq 200 -and $null -ne $configJson.garmin_enabled)
Check 'garmin disabled by default' ($configJson.garmin_enabled -eq $false)
Check 'ai disabled by default' ($configJson.ai_enabled -eq $false)

# ---------------------------------------------------------------- anonymous access
Write-Host ''
Write-Host '2. Anonymous access is refused'
$anonymousMe = Invoke-Json -Method GET -Url "$BaseUrl/api/v1/auth/me" -Session $session
Check 'GET /me without a session -> 401' ($anonymousMe.Status -eq 401) $anonymousMe.Body

$anonymousExercises = Invoke-Json -Method GET -Url "$BaseUrl/api/v1/exercises" -Session $session
Check 'GET /exercises without a session -> 401' ($anonymousExercises.Status -eq 401)

$unknown = Invoke-Json -Method GET -Url "$BaseUrl/api/v1/nope" -Session $session
Check 'unknown route -> 404' ($unknown.Status -eq 404)

# ---------------------------------------------------------------- cross-origin
Write-Host ''
Write-Host '3. Cross-origin write is rejected'
$crossOrigin = Invoke-Json -Method POST -Url "$BaseUrl/api/v1/auth/login" `
    -Body @{ email = 'a@b.co'; password = 'whatever-123456' } `
    -Headers @{ Origin = 'https://evil.example' }
Check 'foreign Origin -> 403' ($crossOrigin.Status -eq 403) $crossOrigin.Body

# ---------------------------------------------------------------- register
Write-Host ''
Write-Host "4. Register $Email"
$registerBody = @{ email = $Email; display_name = 'Smoke Test'; password = $Password }
$register = Invoke-Json -Method POST -Url "$BaseUrl/api/v1/auth/register" -Body $registerBody `
    -Session $session -Headers @{ Origin = $origin }
Check 'register -> 201' ($register.Status -eq 201) $register.Body

$registered = $register.Body | ConvertFrom-Json
Check 'password hash never returned' ($register.Body -notmatch 'argon2|password_hash')

$me = Invoke-Json -Method GET -Url "$BaseUrl/api/v1/auth/me" -Session $session
$meJson = $me.Body | ConvertFrom-Json
Check 'session cookie authenticates' ($me.Status -eq 200) $me.Body
Check 'role is owner or member' (@('owner', 'member') -contains $meJson.user.role) $meJson.user.role
Check 'settings created with version 1' ($meJson.settings.version -eq 1)

# ---------------------------------------------------------------- catalogue
Write-Host ''
Write-Host '5. Catalogue'
$exercises = Invoke-Json -Method GET -Url "$BaseUrl/api/v1/exercises?q=squat" -Session $session
$exercisesJson = $exercises.Body | ConvertFrom-Json
Check 'search returns seeded exercises' ($exercisesJson.count -ge 2) ("count=" + $exercisesJson.count)
Check 'exercise carries a licence field' ($null -ne $exercisesJson.exercises[0].license)

# ---------------------------------------------------------------- CSRF + settings
Write-Host ''
Write-Host '6. CSRF and settings'
$csrfCookie = $session.Cookies.GetCookies($BaseUrl) | Where-Object { $_.Name -like '*fitos_csrf' }
Check 'CSRF cookie issued' ($null -ne $csrfCookie)

$noCsrf = Invoke-Json -Method PATCH -Url "$BaseUrl/api/v1/me/settings" `
    -Body @{ unit_system = 'imperial'; version = 1 } -Session $session `
    -Headers @{ Origin = $origin }
Check 'PATCH without CSRF header -> 403' ($noCsrf.Status -eq 403) $noCsrf.Body

$withCsrf = Invoke-Json -Method PATCH -Url "$BaseUrl/api/v1/me/settings" `
    -Body @{ unit_system = 'imperial'; version = 1 } -Session $session `
    -Headers @{ Origin = $origin; 'X-CSRF-Token' = $csrfCookie.Value }
Check 'PATCH with CSRF header -> 200' ($withCsrf.Status -eq 200) $withCsrf.Body

$stale = Invoke-Json -Method PATCH -Url "$BaseUrl/api/v1/me/settings" `
    -Body @{ unit_system = 'metric'; version = 1 } -Session $session `
    -Headers @{ Origin = $origin; 'X-CSRF-Token' = $csrfCookie.Value }
Check 'stale version -> 409' ($stale.Status -eq 409) $stale.Body

# ---------------------------------------------------------------- auth failures
Write-Host ''
Write-Host '7. Authentication failures'
$wrong = Invoke-Json -Method POST -Url "$BaseUrl/api/v1/auth/login" `
    -Body @{ email = $Email; password = 'definitely-not-the-password' } `
    -Headers @{ Origin = $origin }
Check 'wrong password -> 401' ($wrong.Status -eq 401) $wrong.Body

$duplicate = Invoke-Json -Method POST -Url "$BaseUrl/api/v1/auth/register" `
    -Body $registerBody -Headers @{ Origin = $origin }
Check 'duplicate email -> 409' ($duplicate.Status -eq 409) $duplicate.Body

# ---------------------------------------------------------------- logout
Write-Host ''
Write-Host '8. Logout'
$logout = Invoke-Json -Method POST -Url "$BaseUrl/api/v1/auth/logout" -Session $session `
    -Headers @{ Origin = $origin; 'X-CSRF-Token' = $csrfCookie.Value }
Check 'logout -> 204' ($logout.Status -eq 204) $logout.Body

$afterLogout = Invoke-Json -Method GET -Url "$BaseUrl/api/v1/auth/me" -Session $session
Check 'session revoked -> 401' ($afterLogout.Status -eq 401) $afterLogout.Body

Write-Host ''
if ($script:failures -eq 0) {
    Write-Host 'All smoke checks passed.' -ForegroundColor Green
    exit 0
}
Write-Host ($script:failures.ToString() + ' smoke check(s) failed.') -ForegroundColor Red
exit 1
