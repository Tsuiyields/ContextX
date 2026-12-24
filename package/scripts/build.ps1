# Builds the ContextX shell extension and assembles the sparse-package layout.
#
# NOTE: dev-mode re-registration (Add-AppxPackage -Register) rejects the same
# package version with 0x80073CFB — bump Version in Package.appxmanifest for
# every layout change that must reach a registered package.
#
# Usage:
#   pwsh ./build.ps1                 # build + assemble layout
#   pwsh ./build.ps1 -MakeMsix       # additionally pack ContextX.MenuExtension.msix
#   pwsh ./build.ps1 -MakeMsix -Sign # additionally sign (needs cert with private key)
param(
    [string]$Configuration = "Release",
    [switch]$MakeMsix,
    [switch]$Sign
)

$ErrorActionPreference = "Stop"
$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$shellDir = Join-Path $repoRoot "shell-extension"
$packageDir = Join-Path $repoRoot "package"
$outDir = Join-Path $shellDir "out"
$layoutDir = Join-Path $outDir "layout"

# --- Locate the Visual Studio-bundled CMake -------------------------------
$vswhere = Join-Path ${env:ProgramFiles(x86)} "Microsoft Visual Studio\Installer\vswhere.exe"
if (-not (Test-Path $vswhere)) { throw "vswhere not found; install Visual Studio" }
$vsPath = & $vswhere -latest -requires Microsoft.VisualStudio.Workload.NativeDesktop -property installationPath
if (-not $vsPath) { $vsPath = & $vswhere -latest -property installationPath }
$cmake = Join-Path $vsPath "Common7\IDE\CommonExtensions\Microsoft\CMake\CMake\bin\cmake.exe"
if (-not (Test-Path $cmake)) { throw "CMake not found inside Visual Studio at $vsPath" }
Write-Host "Using CMake: $cmake"

# --- Configure + build ----------------------------------------------------
$buildDir = Join-Path $shellDir "build"
if (-not (Test-Path (Join-Path $buildDir "CMakeCache.txt"))) {
    & $cmake -S $shellDir -B $buildDir -A x64
    if ($LASTEXITCODE -ne 0) { throw "cmake configure failed" }
}
& $cmake --build $buildDir --config $Configuration
if ($LASTEXITCODE -ne 0) { throw "cmake build failed" }

$binDir = Join-Path $buildDir "bin\$Configuration"
foreach ($file in @("ContextMenu.dll", "ContextXMenuWorker.exe", "TestCommand.exe")) {
    if (-not (Test-Path (Join-Path $binDir $file))) { throw "expected build output missing: $file" }
}

# --- Assemble the sparse-package layout -----------------------------------
New-Item -ItemType Directory -Force -Path (Join-Path $layoutDir "Assets") | Out-Null
Copy-Item (Join-Path $binDir "ContextMenu.dll") $layoutDir -Force
Copy-Item (Join-Path $binDir "ContextXMenuWorker.exe") $layoutDir -Force
Copy-Item (Join-Path $binDir "TestCommand.exe") $layoutDir -Force
Copy-Item (Join-Path $packageDir "Assets\*") (Join-Path $layoutDir "Assets") -Force
# makeappx and Add-AppxPackage both expect the manifest to be named AppxManifest.xml
Copy-Item (Join-Path $packageDir "Package.appxmanifest") (Join-Path $layoutDir "AppxManifest.xml") -Force
Write-Host "Layout assembled at $layoutDir"

# --- Optional: pack an MSIX ----------------------------------------------
if ($MakeMsix) {
    $sdkBin = Get-ChildItem "C:\Program Files (x86)\Windows Kits\10\bin" -Directory |
        Sort-Object Name -Descending |
        Where-Object { Test-Path (Join-Path $_.FullName "x64\makeappx.exe") } |
        Select-Object -First 1
    if (-not $sdkBin) { throw "Windows SDK bin with makeappx.exe not found" }
    $msixPath = Join-Path $outDir "ContextX.MenuExtension.msix"
    & (Join-Path $sdkBin.FullName "x64\makeappx.exe") pack /d $layoutDir /p $msixPath /o
    if ($LASTEXITCODE -ne 0) { throw "makeappx pack failed" }
    Write-Host "MSIX packed: $msixPath"

    if ($Sign) {
        $cert = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert |
            Where-Object Subject -like "*ContextX*" | Sort-Object NotAfter -Descending | Select-Object -First 1
        if (-not $cert) { throw "No ContextX code-signing cert in Cert:\CurrentUser\My (create one first)" }
        & (Join-Path $sdkBin.FullName "x64\signtool.exe") sign /fd SHA256 /a /n "CN=ContextX Local" $msixPath
        if ($LASTEXITCODE -ne 0) { throw "signtool failed" }
        Write-Host "MSIX signed"
    }
}

Write-Host "Build complete."
