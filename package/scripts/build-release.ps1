# Build a portable Windows x64 release; does not register any app packages.
param([ValidatePattern('^[a-z0-9]+(-[a-z0-9]+)*$')][string]$Variant)

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$frontend = Join-Path $repo 'frontend'
$shell = Join-Path $repo 'shell-extension'
$infoFile = Join-Path $repo 'build\windows\info.json'
$version = (Get-Content -LiteralPath $infoFile -Raw | ConvertFrom-Json).fixed.file_version
if ($version -notmatch '^\d+\.\d+\.\d+(\.\d+)?$') {
    throw "Invalid Windows release version: $version"
}

$archiveName = "ContextX-$version-windows-x64"
if ($Variant) {
    # The archive and its top-level folder may vary; the app name is fixed.
    $archiveName = "$archiveName-$Variant"
}
$dist = Join-Path $repo 'dist'
$resource = Join-Path $repo 'contextx_release_windows_amd64.syso'
$tempRoot = (Resolve-Path ([IO.Path]::GetTempPath())).Path
$stage = Join-Path $tempRoot ('contextx-release-' + [guid]::NewGuid().ToString('N'))
$bundle = Join-Path $stage $archiveName
$zip = Join-Path $stage "$archiveName.zip"

Push-Location $repo
try {
    $platform = (go env GOOS GOARCH) -join '/'
    if ($LASTEXITCODE -ne 0 -or $platform -ne 'windows/amd64') {
        throw 'A Windows amd64 Go build environment is required.'
    }
    if (Get-ChildItem -Path (Join-Path $repo '*.syso') -File) {
        throw 'Remove stale root .syso build outputs before creating the release.'
    }

    npm.cmd --prefix $frontend ci
    if ($LASTEXITCODE -ne 0) { throw 'npm ci failed' }
    npm.cmd --prefix $frontend run build
    if ($LASTEXITCODE -ne 0) { throw 'Frontend build failed' }
    & (Join-Path $PSScriptRoot 'build.ps1') -Configuration Release

    New-Item -ItemType Directory -Path $bundle -Force | Out-Null
    $icon = Join-Path $stage 'contextx.ico'
    wails3 generate icons -input 'build/appicon.png' -windowsfilename $icon -macfilename (Join-Path $stage 'unused.icns')
    if ($LASTEXITCODE -ne 0) { throw 'App icon generation failed' }
    try {
        wails3 generate syso -arch amd64 -icon $icon -manifest 'build/windows/wails.exe.manifest' -info $infoFile -out $resource
        if ($LASTEXITCODE -ne 0) { throw 'Windows resource generation failed' }
        go build -mod=readonly -tags production -trimpath -buildvcs=false '-ldflags=-w -s -H windowsgui' -o (Join-Path $bundle 'ContextX.exe') .
        if ($LASTEXITCODE -ne 0) { throw 'ContextX build failed' }
    } finally {
        if (Test-Path -LiteralPath $resource -PathType Leaf) { Remove-Item -LiteralPath $resource }
    }

    Copy-Item -LiteralPath (Join-Path $shell 'build\bin\Release\MenuEnum.exe') -Destination $bundle
    Copy-Item -LiteralPath (Join-Path $repo 'LICENSE') -Destination $bundle
    Copy-Item -LiteralPath (Join-Path $repo 'licenses') -Destination $bundle -Recurse
    Copy-Item -LiteralPath (Join-Path $frontend 'Inter Font License.txt') -Destination $bundle
    $layout = Join-Path $bundle 'layout'
    New-Item -ItemType Directory -Path $layout | Out-Null
    $sourceLayout = Join-Path $shell 'out\layout'
    foreach ($name in @('ContextMenu.dll', 'ContextXMenuWorker.exe', 'TestCommand.exe', 'Assets')) {
        Copy-Item -LiteralPath (Join-Path $sourceLayout $name) -Destination $layout -Recurse
    }
    Compress-Archive -LiteralPath $bundle -DestinationPath $zip
    New-Item -ItemType Directory -Path $dist -Force | Out-Null
    $output = Join-Path $dist "$archiveName.zip"
    Move-Item -LiteralPath $zip -Destination $output -Force
    Write-Host "Release: $output"
} finally {
    Pop-Location
    if (Test-Path -LiteralPath $stage -PathType Container) {
        $resolved = (Resolve-Path -LiteralPath $stage).Path
        if ([IO.Path]::GetDirectoryName($resolved) -eq $tempRoot.TrimEnd('\') -and
            [IO.Path]::GetFileName($resolved) -match '^contextx-release-[0-9a-f]{32}$') {
            Remove-Item -LiteralPath $resolved -Recurse -Force
        }
    }
}
