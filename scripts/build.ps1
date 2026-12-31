<#
.SYNOPSIS
Builds the programs for multiple target systems into bin/<os>-<arch>/.

.EXAMPLE
./scripts/build.ps1                                  # all programs, all targets
./scripts/build.ps1 -Targets linux/amd64,linux/arm64  # Linux only
./scripts/build.ps1 -Apps paperboy -Targets linux/arm64
./scripts/build.ps1 -Apps paperboy -Version v2.0.0   # a named release build
#>
param(
    [string[]]$Targets = @('linux/amd64', 'linux/arm64', 'windows/amd64'),
    [string[]]$Apps = @('paperboy', 'weather', 'fuel', 'flight', 'calendar', 'evcc', 'pokedex', 'xkcd', 'magic', 'departures', 'countdown', 'github', 'myskoda', 'vicare', 'rss', 'dexcom', 'prusalink', 'unifi', 'timetable', 'qr'),
    # Release name baked into the Paperboy binary, e.g. v2.0.0. Empty builds
    # report "dev" plus the commit: Go never stamps the tag itself.
    [string]$Version = ''
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$saved = @{ GOOS = $env:GOOS; GOARCH = $env:GOARCH; CGO_ENABLED = $env:CGO_ENABLED }
$failed = @()
$ldflags = '-s -w'
if ($Version) { $ldflags += " -X github.com/maehld/paperboy/server/internal/paperboy.version=$Version" }

Push-Location $root
try {
    foreach ($target in $Targets) {
        $goos, $goarch = $target.Split('/')
        $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $goos, $goarch, '0'
        $ext = if ($goos -eq 'windows') { '.exe' } else { '' }
        foreach ($app in $Apps) {
            $source = if ($app -eq 'paperboy') { './server/cmd/paperboy' } else { "./plugins/cmd/$app" }
            $out = Join-Path 'bin' "$goos-$goarch/$app$ext"
            Write-Host "Building $out"
            go build -trimpath -ldflags $ldflags -o $out $source
            if ($LASTEXITCODE -ne 0) { $failed += "$target/$app" }
        }
    }
}
finally {
    foreach ($k in $saved.Keys) { Set-Item "env:$k" -Value $saved[$k] -ErrorAction SilentlyContinue }
    foreach ($k in $saved.Keys) { if ($null -eq $saved[$k]) { Remove-Item "env:$k" -ErrorAction SilentlyContinue } }
    Pop-Location
}

if ($failed) {
    Write-Error "Failed: $($failed -join ', ')"
    exit 1
}
Write-Host 'Done.'
