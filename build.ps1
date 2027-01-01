<#
.SYNOPSIS
    Builds lazy-blade binaries into ./dist:
      - dist/lazy-blade.exe     (windowless Windows tray + visual editor binary for daily use / autostart)
      - dist/lazy-blade-cli.exe (console binary for terminal CLI usage & scripting)
#>
$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

New-Item -ItemType Directory -Path "$PSScriptRoot\dist" -Force | Out-Null

Write-Host "Running tests..."
go test -v ./...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "Building dist\lazy-blade.exe (tray + GUI, no console window)..."
go build -trimpath -ldflags="-s -w -H=windowsgui" -o "$PSScriptRoot\dist\lazy-blade.exe" ./cmd/lazy-blade
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "Building dist\lazy-blade-cli.exe (console CLI)..."
go build -trimpath -ldflags="-s -w" -o "$PSScriptRoot\dist\lazy-blade-cli.exe" ./cmd/lazy-blade
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Get-Item "$PSScriptRoot\dist\lazy-blade*.exe" | Select-Object Name, Length
