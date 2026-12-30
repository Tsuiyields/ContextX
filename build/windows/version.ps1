# Resolve the Windows app version and optionally render build metadata.
param([string]$Version, [string]$OutputDirectory)

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$pattern = '(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'

if (!$Version -and (Test-Path -LiteralPath (Join-Path $repo '.git'))) {
    $tags = @(git -C $repo tag --merged HEAD --list 'v*' --sort=-version:refname)
    if ($LASTEXITCODE -ne 0) { throw 'Could not read version tags from Git.' }
    $tag = $tags | Where-Object { $_ -cmatch "^v$pattern$" } | Select-Object -First 1
    if ($tag) { $Version = $tag.Substring(1) }
}
if (!$Version) { $Version = '0.0.0' }
if ($Version -cnotmatch "^$pattern$") { throw "Expected a release version X.Y.Z, got: $Version" }
$parsed = $null
if (![version]::TryParse($Version, [ref]$parsed) -or
    $parsed.Major -gt 65535 -or $parsed.Minor -gt 65535 -or $parsed.Build -gt 65535) {
    throw "Version is outside the Windows resource range: $Version"
}

if ($OutputDirectory) {
    New-Item -ItemType Directory -Path $OutputDirectory -Force | Out-Null
    $OutputDirectory = (Resolve-Path -LiteralPath $OutputDirectory).Path
    $info = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'info.json') -Raw -Encoding UTF8 | ConvertFrom-Json
    $info.fixed.file_version = $Version
    $info.fixed.product_version = $Version
    foreach ($language in $info.info.PSObject.Properties) {
        $language.Value.FileVersion = $Version
        $language.Value.ProductVersion = $Version
    }
    [IO.File]::WriteAllText((Join-Path $OutputDirectory 'info.json'), ($info | ConvertTo-Json -Depth 8))

    $manifest = [xml]([IO.File]::ReadAllText((Join-Path $PSScriptRoot 'wails.exe.manifest')))
    $identity = $manifest.SelectSingleNode("/*[local-name()='assembly']/*[local-name()='assemblyIdentity']")
    $identity.SetAttribute('version', "$Version.0")
    $manifest.Save((Join-Path $OutputDirectory 'wails.exe.manifest'))

    # The base Wails config is also the template used by the MSIX tool.
    $config = [IO.File]::ReadAllText((Join-Path $repo 'build/config.yml'))
    $versionLine = '(?m)^  version: "0\.0\.0"(?=\r?$)'
    if ($config -cnotmatch $versionLine) { throw 'Missing version placeholder in build/config.yml' }
    $config = $config -creplace $versionLine, ('  version: "' + $Version + '"')
    [IO.File]::WriteAllText((Join-Path $OutputDirectory 'config.yml'), $config)
}

$Version
