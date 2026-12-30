#!/usr/bin/env pwsh
<#
.SYNOPSIS
  Package platform-specific Antigravity (AGY) native plugin bundles for DevSite.
#>
[CmdletBinding()]
param(
    [string]$Version = "1.0.0",
    [string]$DistDir = "dist",
    [string]$TemplateDir = "plugins/devsite",
    [string]$OutputDir = "dist/agy-plugins"
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$cleanVer = $Version.TrimStart("v")
$targets = @(
    @{ OS = "windows"; Arch = "amd64"; Bin = "devsite.exe"; Ext = "zip" },
    @{ OS = "darwin";  Arch = "arm64"; Bin = "devsite";     Ext = "tar.gz" },
    @{ OS = "darwin";  Arch = "amd64"; Bin = "devsite";     Ext = "tar.gz" },
    @{ OS = "linux";   Arch = "amd64"; Bin = "devsite";     Ext = "tar.gz" },
    @{ OS = "linux";   Arch = "arm64"; Bin = "devsite";     Ext = "tar.gz" }
)

New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null

# Strict top-level key whitelist check for plugin.json
$allowedKeys = @("name","displayName","version","description","logo","author","homepage","repository","suggestedPrompts","disabled")
$pluginJsonPath = Join-Path $TemplateDir "plugin.json"
$manifest = Get-Content -Raw -Path $pluginJsonPath | ConvertFrom-Json
foreach ($prop in $manifest.PSObject.Properties) {
    if ($allowedKeys -notcontains $prop.Name) {
        throw "plugin.json contains non-whitelisted top-level key: $($prop.Name)"
    }
}
$manifest.version = $cleanVer

$checksums = @()
foreach ($t in $targets) {
    $goos = $t.OS
    $goarch = $t.Arch
    $binName = $t.Bin

    $candidatePaths = @(
        (Join-Path $DistDir "devsite_${goos}_${goarch}_v1/$binName"),
        (Join-Path $DistDir "devsite_${goos}_${goarch}/$binName")
    )
    $binSrc = $candidatePaths | Where-Object { Test-Path $_ } | Select-Object -First 1
    if (-not $binSrc) {
        Write-Warning "Skipping ${goos}/${goarch}: binary not found under $DistDir"
        continue
    }

    $stage = Join-Path $OutputDir "stage_${goos}_${goarch}"
    if (Test-Path $stage) { Remove-Item -Recurse -Force $stage }
    New-Item -ItemType Directory -Force -Path (Join-Path $stage "bin"), (Join-Path $stage "assets"), (Join-Path $stage "rules"), (Join-Path $stage "skills/devsite-publish") | Out-Null

    Copy-Item -Path $binSrc -Destination (Join-Path $stage "bin/$binName") -Force
    Copy-Item -Path (Join-Path $TemplateDir "assets/logo.svg") -Destination (Join-Path $stage "assets/logo.svg") -Force
    Copy-Item -Path (Join-Path $TemplateDir "rules/AGENTS.md") -Destination (Join-Path $stage "rules/AGENTS.md") -Force
    Copy-Item -Path (Join-Path $TemplateDir "skills/devsite-publish/SKILL.md") -Destination (Join-Path $stage "skills/devsite-publish/SKILL.md") -Force

    ($manifest | ConvertTo-Json -Depth 10) + "`n" | Set-Content -Path (Join-Path $stage "plugin.json") -Encoding UTF8

    if ($goos -eq "windows") {
        $mcpCmd = './bin/devsite.exe'
        $hookSession = '.\bin\devsite.exe hook session-start'
        $hookGuard = '.\bin\devsite.exe hook pre-publish-guard'
    } else {
        $mcpCmd = './bin/devsite'
        $hookSession = './bin/devsite hook session-start'
        $hookGuard = './bin/devsite hook pre-publish-guard'
    }

    $mcpCfg = [ordered]@{
        mcpServers = [ordered]@{
            devsite = [ordered]@{
                command = $mcpCmd
                args    = @("mcp", "--data-dir", '${PLUGIN_DATA}')
                cwd     = '${PLUGIN_ROOT}'
                env     = [ordered]@{ DEVSITE_LOG_LEVEL = "info" }
            }
        }
    }
    ($mcpCfg | ConvertTo-Json -Depth 10) + "`n" | Set-Content -Path (Join-Path $stage "mcp_config.json") -Encoding UTF8

    $hooksCfg = [ordered]@{
        "devsite-context" = [ordered]@{
            enabled      = $true
            SessionStart = @(
                [ordered]@{
                    type    = "command"
                    command = $hookSession
                    timeout = 5
                }
            )
        }
        "devsite-publish-guard" = [ordered]@{
            enabled    = $true
            PreToolUse = @(
                [ordered]@{
                    matcher = ".*devsite_publish.*|.*devsite_delete.*|run_command"
                    hooks   = @(
                        [ordered]@{
                            type    = "command"
                            command = $hookGuard
                            timeout = 10
                        }
                    )
                }
            )
        }
    }
    ($hooksCfg | ConvertTo-Json -Depth 10) + "`n" | Set-Content -Path (Join-Path $stage "hooks.json") -Encoding UTF8

    $archiveName = "devsite-agy-plugin_${cleanVer}_${goos}_${goarch}.$($t.Ext)"
    $archivePath = Join-Path $OutputDir $archiveName
    if (Test-Path $archivePath) { Remove-Item -Force $archivePath }

    if ($t.Ext -eq "zip") {
        Compress-Archive -Path (Join-Path $stage "*") -DestinationPath $archivePath -Force
    } else {
        & tar -czf $archivePath -C $stage .
    }

    $hash = (Get-FileHash -Algorithm SHA256 -Path $archivePath).Hash.ToLowerInvariant()
    $checksums += "$hash  $archiveName"
    Remove-Item -Recurse -Force $stage
    Write-Host "Packaged $archivePath"
}

if ($checksums.Count -gt 0) {
    $checksumFile = Join-Path $OutputDir "checksums-plugins.txt"
    $checksums | Set-Content -Path $checksumFile -Encoding UTF8
    Write-Host "Wrote $checksumFile"
}
