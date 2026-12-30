# Copy the NSIS installer produced by `wails build -nsis` to
# publish\release\<app>-<ver>-win-x64-setup.exe and write its .sha256 file.
# Prerequisite: `make package` runs `wails build -nsis` before this script.
# Usage: .\scripts\package.ps1 [-SrcExe build\bin\SigxorVpn-amd64-installer.exe]
#
# Keep this script ASCII-only for Windows PowerShell 5.1.

param(
    [string]$SrcExe = '',
    [string]$OutputDir = ''
)

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$appId = 'SigxorVpn'
$runtime = 'win-x64'

if (-not $SrcExe) { $SrcExe = Join-Path $root "build\bin\$appId-amd64-installer.exe" }
if (-not [System.IO.Path]::IsPathRooted($SrcExe)) { $SrcExe = Join-Path $root $SrcExe }
if (-not (Test-Path -LiteralPath $SrcExe -PathType Leaf)) {
    Write-Error "Missing $SrcExe. Run 'make package' (wails build -nsis) first."
    exit 1
}

$semver = (Get-Content (Join-Path $root 'VERSION') -Raw).Trim().TrimStart('v')
if ($semver -notmatch '^\d+\.\d+\.\d+$') {
    Write-Error "VERSION '$semver' is not semver"
    exit 1
}

if (-not $OutputDir) {
    $OutputDir = Join-Path $root 'publish\release'
} elseif (-not [System.IO.Path]::IsPathRooted($OutputDir)) {
    $OutputDir = Join-Path $root $OutputDir
}
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null

$setupName = "$appId-$semver-$runtime-setup.exe"
$outFile = Join-Path $OutputDir $setupName
Copy-Item -LiteralPath $SrcExe -Destination $outFile -Force

$hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $outFile).Hash.ToLowerInvariant()
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
[System.IO.File]::WriteAllText("$outFile.sha256", "$hash  $setupName`n", $utf8NoBom)

Write-Host "[ok] installer -> $outFile"
exit 0
