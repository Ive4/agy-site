#!/usr/bin/env pwsh
<#
.SYNOPSIS
  Build static Linux (amd64 + arm64) release packages for DevSite with start.sh / stop.sh scripts.
#>
[CmdletBinding()]
param(
    [string]$Version = "1.0.0",
    [string]$OutDir = "dist/linux",
    [string[]]$Arches = @("amd64", "arm64")
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$cleanVer = $Version.TrimStart("v")
$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$deployDir = Join-Path $repoRoot "deploy/linux"
$outPath = if ([System.IO.Path]::IsPathRooted($OutDir)) { $OutDir } else { Join-Path $repoRoot $OutDir }

New-Item -ItemType Directory -Force -Path $outPath | Out-Null

# Resolve git metadata cleanly
$commit = "none"
try {
    $c = & git -C $repoRoot rev-parse --short HEAD 2>$null
    if ($LASTEXITCODE -eq 0 -and $c) { $commit = $c.Trim() }
} catch { }
$buildDate = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
$ldflags = "-s -w -X github.com/devsite/devsite/internal/version.Version=$cleanVer -X github.com/devsite/devsite/internal/version.Commit=$commit -X github.com/devsite/devsite/internal/version.Date=$buildDate"

# Ensure embedded frontends exist
foreach ($req in @("web/admin/dist/index.html", "web/viewer/dist/index.html", "web/mcp-app/dist/panel.html")) {
    if (-not (Test-Path (Join-Path $repoRoot $req))) {
        throw "Missing embedded frontend artifact: $req (run node web/build.mjs and npm --prefix web/mcp-app run build first)"
    }
}

$checksums = @()

Push-Location $repoRoot
try {
    foreach ($arch in $Arches) {
        Write-Host "Building linux/$arch (CGO_ENABLED=0)..."
        $binOut = Join-Path $outPath "devsite_linux_$arch"
        $stageDir = Join-Path $outPath "stage_linux_$arch"
        $pkgPrefix = "devsite-linux-$arch"
        $archiveName = "devsite_${cleanVer}_linux_${arch}.tar.gz"
        $archivePath = Join-Path $outPath $archiveName

        if (Test-Path $stageDir) { Remove-Item -Recurse -Force $stageDir }
        New-Item -ItemType Directory -Force -Path $stageDir | Out-Null

        $env:CGO_ENABLED = "0"
        $env:GOOS = "linux"
        $env:GOARCH = $arch
        & go build -trimpath "-ldflags=$ldflags" -o $binOut ./cmd/devsite
        if ($LASTEXITCODE -ne 0) {
            throw "go build failed for linux/$arch (exit $LASTEXITCODE)"
        }

        Copy-Item -Path $binOut -Destination (Join-Path $stageDir "devsite") -Force
        Copy-Item -Path (Join-Path $deployDir "start.sh") -Destination (Join-Path $stageDir "start.sh") -Force
        Copy-Item -Path (Join-Path $deployDir "stop.sh") -Destination (Join-Path $stageDir "stop.sh") -Force
        Copy-Item -Path (Join-Path $deployDir "devsite.env.example") -Destination (Join-Path $stageDir "devsite.env.example") -Force
        Copy-Item -Path (Join-Path $deployDir "README.txt") -Destination (Join-Path $stageDir "README.txt") -Force

        # Build deterministic POSIX tar.gz using host Go toolchain
        Remove-Item Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
        & go run ./scripts/mktargz -src $stageDir -out $archivePath -prefix $pkgPrefix -exec "devsite,start.sh,stop.sh"
        if ($LASTEXITCODE -ne 0) {
            throw "mktargz failed for linux/$arch (exit $LASTEXITCODE)"
        }

        Remove-Item -Recurse -Force $stageDir

        $binHash = (Get-FileHash -Algorithm SHA256 -Path $binOut).Hash.ToLowerInvariant()
        $arcHash = (Get-FileHash -Algorithm SHA256 -Path $archivePath).Hash.ToLowerInvariant()
        $checksums += "$arcHash  $archiveName"
        $checksums += "$binHash  devsite_linux_$arch"

        Write-Host "Packaged $archivePath ($((Get-Item $archivePath).Length) bytes)"
    }
} finally {
    Remove-Item Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
    Pop-Location
}

$checksumFile = Join-Path $outPath "checksums.txt"
($checksums -join "`n") + "`n" | Set-Content -Path $checksumFile -Encoding UTF8 -NoNewline
Write-Host "Wrote $checksumFile"
