# Registers the ContextX sparse package for the current user.
#
# Flow (single elevation):
#   1. Copy the build layout to C:\Program Files\ContextX\extension — the
#      dllhost AppContainer surrogate refuses to load code from user-writable
#      paths, so this must stay machine-protected.
#   2. Add-AppxPackage -Register -ExternalLocation. The deployment service
#      creates microsoft.system.package.metadata inside the external
#      location, so this step also needs the elevated context.
#   3. Verify with Get-AppxPackage.
# The elevated output is mirrored to %TEMP%\contextx-install.log because an
# elevated child cannot write back to the caller's console.
#
# Usage:
#   pwsh ./install.ps1                # layout default: shell-extension\out\layout
#   pwsh ./install.ps1 -Layout <dir>
param(
    [string]$Layout = ""
)

$ErrorActionPreference = "Stop"
$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
if (-not $Layout) { $Layout = Join-Path $repoRoot "shell-extension\out\layout" }
$Layout = (Resolve-Path $Layout).Path
$installDir = "C:\Program Files\ContextX\extension"
$logFile = Join-Path $env:TEMP "contextx-install.log"

if (-not (Test-Path (Join-Path $Layout "AppxManifest.xml"))) { throw "No AppxManifest.xml in layout $Layout — run build.ps1 first" }

$identity = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
if (-not $identity.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    Write-Host "Elevating (copy + register both need admin)..."
    Remove-Item $logFile -Force -ErrorAction SilentlyContinue
    $inner = @"
`$ErrorActionPreference = 'Continue'
Set-ExecutionPolicy -Scope Process Bypass -Force
robocopy '$Layout' '$installDir' /MIR /NFL /NDL /NJH /NJS | Out-Null
if (`$LASTEXITCODE -ge 8) { 'ROBOCOPY FAILED code ' + `$LASTEXITCODE | Out-File '$logFile' -Encoding utf8; exit 1 }
'Layout copied.' | Out-File '$logFile' -Append -Encoding utf8
try {
    Add-AppxPackage -Register '$installDir\AppxManifest.xml' -ExternalLocation '$installDir' -ErrorAction Stop
    'REGISTER OK' | Out-File '$logFile' -Append -Encoding utf8
} catch {
    ('REGISTER FAILED: ' + `$_.Exception.Message) | Out-File '$logFile' -Append -Encoding utf8
}
"@
    $encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($inner))
    Start-Process -FilePath "powershell.exe" -ArgumentList @("-NoProfile", "-EncodedCommand", $encoded) -Verb RunAs -Wait
    Get-Content $logFile -ErrorAction SilentlyContinue | ForEach-Object { Write-Host $_ }
    if (-not (Test-Path $logFile)) { Write-Host "Elevated step produced no log (UAC declined?)" -ForegroundColor Yellow; exit 1 }
} else {
    robocopy $Layout $installDir /MIR /NFL /NDL /NJH /NJS | Out-Null
    if ($LASTEXITCODE -ge 8) { throw "robocopy failed with exit code $LASTEXITCODE" }
    try {
        Add-AppxPackage -Register (Join-Path $installDir "AppxManifest.xml") -ExternalLocation $installDir -ErrorAction Stop
        Write-Host "REGISTER OK"
    } catch {
        Write-Host ("REGISTER FAILED: " + $_.Exception.Message) -ForegroundColor Red
        exit 1
    }
}

$pkg = Get-AppxPackage -Name "ContextX.MenuExtension"
if ($pkg) {
    Write-Host ""
    Write-Host "Registered successfully:"
    $pkg | Format-List Name, Version, InstallLocation, Status
    Write-Host "Restart Explorer (or reopen the folder window), then right-click a file to look for 'Test Command'."
} else {
    Write-Host "Package not present after registration." -ForegroundColor Red
    exit 1
}
