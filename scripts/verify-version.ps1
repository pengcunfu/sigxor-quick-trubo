# Check that VERSION / app.go / wails.json / CHANGELOG.md agree, and optionally that
# -Tag matches VERSION.
# Usage: .\scripts\verify-version.ps1 [-Tag v2.0.0] [-SkipChangelog]
#
# Keep this script ASCII-only for Windows PowerShell 5.1.

param(
    [string]$Tag = '',

    [string]$Root = '',

    [switch]$SkipChangelog
)

$ErrorActionPreference = 'Stop'

if ([string]::IsNullOrWhiteSpace($Root)) {
    $root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
} else {
    $root = (Resolve-Path $Root).Path
}

$versionPath = Join-Path $root 'VERSION'
$wailsPath = Join-Path $root 'wails.json'
$appPath = Join-Path $root 'app.go'
$changelogPath = Join-Path $root 'CHANGELOG.md'

$version = ([System.IO.File]::ReadAllText($versionPath, [System.Text.Encoding]::UTF8)).Trim()
if ($version -notmatch '^\d+\.\d+\.\d+$') {
    Write-Error "VERSION '$version' is not semver"
    exit 1
}

$app = [System.IO.File]::ReadAllText($appPath, [System.Text.Encoding]::UTF8)
if ($app -notmatch ('const Version = "' + [regex]::Escape($version) + '"')) {
    Write-Error "app.go Version does not match VERSION ($version)"
    exit 1
}

$wails = [System.IO.File]::ReadAllText($wailsPath, [System.Text.Encoding]::UTF8)
if ($wails -notmatch ('"productVersion"\s*:\s*"' + [regex]::Escape($version) + '"')) {
    Write-Error "wails.json productVersion does not match VERSION ($version)"
    exit 1
}

if (-not $SkipChangelog) {
    $changelog = [System.IO.File]::ReadAllText($changelogPath, [System.Text.Encoding]::UTF8)
    if ($changelog -notmatch ('## \[' + [regex]::Escape($version) + '\]')) {
        Write-Error "CHANGELOG.md is missing section ## [$version]"
        exit 1
    }
}

if ($Tag) {
    $tagVersion = $Tag.Trim()
    if ($tagVersion -match '^v') {
        $tagVersion = $tagVersion.Substring(1)
    }
    if ($tagVersion -ne $version) {
        Write-Error "Tag $Tag ($tagVersion) does not match VERSION ($version)"
        exit 1
    }
}

Write-Output "[ok] version files agree: $version"
exit 0
