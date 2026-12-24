# Registers ALL per-slot sparse packages (ContextX.Menu1..Menu8) in a single
# elevated session. This is the product install shape (Phase 3 experiments
# proved: one package per program slot => independent first-level menu rows).
#
# Precondition: ctxctl gen-manifests <repo>\package\gen  (writes Menu<N>/Package.appxmanifest)
#
# Also removes legacy experiment packages (ContextX.MenuExtension, MenuExtB)
# and their external locations when present.

$ErrorActionPreference = "Stop"
$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$Layout = (Resolve-Path (Join-Path $repoRoot "shell-extension\out\layout")).Path
$genDir = Join-Path $repoRoot "package\gen"
$logFile = Join-Path $env:TEMP "contextx-install-all.log"
$base = "C:\Program Files\ContextX"

if (-not (Test-Path (Join-Path $genDir "Menu1\AppxManifest.xml"))) {
    throw "No generated manifests under $genDir — run: ctxctl gen-manifests <repo>\package\gen"
}

$identity = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
if (-not $identity.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    Write-Host "Elevating (assemble + register 8 slot packages)..."
    Remove-Item $logFile -Force -ErrorAction SilentlyContinue
    $inner = @"
`$ErrorActionPreference = 'Continue'
Set-ExecutionPolicy -Scope Process Bypass -Force
function Log(`$m) { `$m | Out-File '$logFile' -Append -Encoding utf8 }

# Legacy experiment packages from earlier phases
foreach (`$old in @('ContextX.MenuExtension', 'ContextX.MenuExtB')) {
    foreach (`$p in @(Get-AppxPackage -Name `$old)) {
        try { `$p | Remove-AppxPackage -ErrorAction Stop; Log "removed legacy `$old" } catch { Log "legacy `$old removal: " + `$_.Exception.Message }
    }
}

# Assemble external locations ext1..ext8 (each needs its own metadata dir)
for (`$i = 1; `$i -le 8; `$i++) {
    `$dir = "$base\ext`$i"
    robocopy '$Layout' `$dir /MIR /NFL /NDL /NJH /NJS | Out-Null
    if (`$LASTEXITCODE -ge 8) { Log "ROBOCOPY ext`$i FAILED"; exit 1 }
    Copy-Item "$genDir\Menu`$i\AppxManifest.xml" "`$dir\AppxManifest.xml" -Force
}
Log '8 layouts assembled.'
# Stable copy of the demo target outside any per-slot ext dir: config
# entries must not reference extN paths (packages come and go, ext dirs
# get wiped on reinstall).
Copy-Item "$Layout\TestCommand.exe" "$base\TestCommand.exe" -Force

# Dynamic per-program packages keep their OWN DLL copy: refresh every one
# so a DLL fix reaches them without re-registering (manifest unchanged).
if (Test-Path "$base\custom") {
    Get-ChildItem "$base\custom" -Directory | ForEach-Object {
        Copy-Item "$Layout\ContextXMenuWorker.exe" (Join-Path $_.FullName 'ContextXMenuWorker.exe') -Force -ErrorAction Stop
        Copy-Item "$Layout\ContextMenu.dll" (Join-Path $_.FullName 'ContextMenu.dll') -Force -ErrorAction Stop
    }
    Log 'custom package DLLs refreshed.'
}

for (`$i = 1; `$i -le 8; `$i++) {
    `$dir = "$base\ext`$i"
    try {
        Add-AppxPackage -Register "`$dir\AppxManifest.xml" -ExternalLocation `$dir -ErrorAction Stop
        Log "Menu`$i REGISTER OK"
    } catch { Log "Menu`$i REGISTER FAILED: " + `$_.Exception.Message }
}

# Clean the two legacy experiment locations last (after de-registration)
foreach (`$d in @("$base\ext2", "$base\extension")) {
    if ((Test-Path `$d) -and (`$d -notmatch 'ext[1-8]$')) { Remove-Item -Recurse -Force `$d -ErrorAction SilentlyContinue }
}
"@
    $encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($inner))
    Start-Process -FilePath "powershell.exe" -ArgumentList @("-NoProfile", "-EncodedCommand", $encoded) -Verb RunAs -Wait
    Get-Content $logFile -ErrorAction SilentlyContinue | ForEach-Object { Write-Host $_ }
    exit 0
}

# Direct path (already admin)
foreach ($old in @('ContextX.MenuExtension', 'ContextX.MenuExtB')) {
    Get-AppxPackage -Name $old | Remove-AppxPackage -ErrorAction SilentlyContinue
}
for ($i = 1; $i -le 8; $i++) {
    $dir = "$base\ext$i"
    robocopy $Layout $dir /MIR /NFL /NDL /NJH /NJS | Out-Null
    Copy-Item (Join-Path $genDir "Menu$i\AppxManifest.xml") (Join-Path $dir "AppxManifest.xml") -Force
    Add-AppxPackage -Register (Join-Path $dir "AppxManifest.xml") -ExternalLocation $dir
}
Copy-Item (Join-Path $Layout "TestCommand.exe") (Join-Path $base "TestCommand.exe") -Force
Write-Host "8 slot packages registered."
