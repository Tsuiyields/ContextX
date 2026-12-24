# Removes the ContextX sparse package registration for the current user.
# The layout at C:\Program Files\ContextX\extension is left in place;
# pass -RemoveLayout to also clean it up (needs admin).

param(
    [switch]$RemoveLayout
)

$ErrorActionPreference = "Stop"

$pkg = Get-AppxPackage -Name "ContextX.MenuExtension"
if ($pkg) {
    $pkg | Remove-AppxPackage
    Write-Host "Package ContextX.MenuExtension removed."
} else {
    Write-Host "Package ContextX.MenuExtension was not registered."
}

if ($RemoveLayout) {
    $installDir = "C:\Program Files\ContextX\extension"
    if (Test-Path $installDir) {
        $identity = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
        if (-not $identity.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
            $argList = @("-NoProfile", "-ExecutionPolicy", "Bypass", "-File", $PSCommandPath, "-RemoveLayout")
            Start-Process -FilePath "powershell.exe" -ArgumentList $argList -Verb RunAs -Wait
            exit $LASTEXITCODE
        }
        Remove-Item -Recurse -Force $installDir
        Write-Host "Layout directory removed: $installDir"
    }
}
