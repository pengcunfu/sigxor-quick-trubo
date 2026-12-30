# Bump SigxorVpn version and keep VERSION / app.go / wails.json / CHANGELOG.md in sync.
# Usage:
#   .\scripts\bump-version.ps1                  # bump patch (2.0.0 -> 2.0.1)
#   .\scripts\bump-version.ps1 -Part minor      # bump minor
#   .\scripts\bump-version.ps1 -Part major      # bump major
#   .\scripts\bump-version.ps1 -Set 2.1.0       # set an exact version
#   .\scripts\bump-version.ps1 -Note "text"     # entry used when [Unreleased] is empty
#   .\scripts\bump-version.ps1 -DryRun          # print the new version only
#
# Keep this script ASCII-only for Windows PowerShell 5.1.

param(
    [ValidateSet('patch', 'minor', 'major')]
    [string]$Part = 'patch',

    [string]$Set = '',

    [string]$Note = '',

    [string]$Root = '',

    [switch]$DryRun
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

if (-not (Test-Path -LiteralPath $versionPath -PathType Leaf)) {
    Write-Error "VERSION file not found: $versionPath"
    exit 1
}

$current = ([System.IO.File]::ReadAllText($versionPath, [System.Text.Encoding]::UTF8)).Trim()
if ($current -notmatch '^(\d+)\.(\d+)\.(\d+)$') {
    Write-Error "VERSION '$current' is not semver"
    exit 1
}

if (-not [string]::IsNullOrWhiteSpace($Set)) {
    $exact = $Set.Trim()
    if ($exact -notmatch '^\d+\.\d+\.\d+$') {
        Write-Error "-Set '$exact' is not semver (expected x.y.z)"
        exit 1
    }
    $new = $exact
} else {
    $major = [int]$Matches[1]
    $minor = [int]$Matches[2]
    $patch = [int]$Matches[3]

    switch ($Part) {
        'major' { $major++; $minor = 0; $patch = 0 }
        'minor' { $minor++; $patch = 0 }
        default { $patch++ }
    }

    $new = "$major.$minor.$patch"
}

if ($DryRun) {
    Write-Output "[dry-run] version would change: $current -> $new"
    exit 0
}

$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
$date = Get-Date -Format 'yyyy-MM-dd'

# 1) CHANGELOG.md: convert the [Unreleased] section into the new version.
$changelog = [System.IO.File]::ReadAllText($changelogPath, [System.Text.Encoding]::UTF8)
$unreleasedTitle = ([string][char]0x672A) + ([string][char]0x53D1) + ([string][char]0x5E03)
$unreleased = [regex]::Match($changelog, '(?m)^## \[(' + $unreleasedTitle + '|Unreleased)\][ \t]*\r?\n?')
if ($unreleased.Success) {
    $after = $changelog.Substring($unreleased.Index + $unreleased.Length)
    $next = [regex]::Match($after, '(?m)^## \[')
    if ($next.Success) {
        $body = $after.Substring(0, $next.Index)
        $rest = $after.Substring($next.Index)
    } else {
        $body = $after
        $rest = ''
    }
    if ([regex]::IsMatch($body, '(?m)^\s*-\s+\S')) {
        $section = "## [$new] - $date`n$body"
    } else {
        if ([string]::IsNullOrWhiteSpace($Note)) {
            Write-Error "CHANGELOG.md [Unreleased] section is empty: add entries or pass -Note"
            exit 1
        }
        $section = "## [$new] - $date`n`n### Changed`n`n- $Note`n`n"
    }
    $changelog = $changelog.Substring(0, $unreleased.Index) + $section + $rest
} else {
    if ([string]::IsNullOrWhiteSpace($Note)) {
        Write-Error "CHANGELOG.md has no [Unreleased] section: add entries or pass -Note"
        exit 1
    }
    $section = "## [$new] - $date`n`n### Changed`n`n- $Note`n`n"
    $firstVersion = [regex]::Match($changelog, '(?m)^## \[')
    if ($firstVersion.Success) {
        $changelog = $changelog.Substring(0, $firstVersion.Index) + $section + $changelog.Substring($firstVersion.Index)
    } else {
        $changelog = $changelog.TrimEnd() + "`n`n" + $section
    }
}

# 2) app.go
$app = [System.IO.File]::ReadAllText($appPath, [System.Text.Encoding]::UTF8)
$app2 = [regex]::Replace($app, '(?m)^const Version = "[^"]*"', 'const Version = "' + $new + '"')
if ($app2 -notmatch [regex]::Escape('const Version = "' + $new + '"')) {
    Write-Error "app.go was not updated to $new"
    exit 1
}

# 3) wails.json
$wails = [System.IO.File]::ReadAllText($wailsPath, [System.Text.Encoding]::UTF8)
$wails2 = [regex]::Replace($wails, '"productVersion"\s*:\s*"[^"]*"', '"productVersion": "' + $new + '"')
if ($wails2 -notmatch [regex]::Escape('"productVersion": "' + $new + '"')) {
    Write-Error "wails.json was not updated to $new"
    exit 1
}

# 4) VERSION
[System.IO.File]::WriteAllText($versionPath, "$new`n", $utf8NoBom)
[System.IO.File]::WriteAllText($appPath, $app2, $utf8NoBom)
[System.IO.File]::WriteAllText($wailsPath, $wails2, $utf8NoBom)
[System.IO.File]::WriteAllText($changelogPath, $changelog, $utf8NoBom)

Write-Output "[ok] version bumped: $current -> $new"
exit 0
