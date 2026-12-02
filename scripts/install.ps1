<#
.SYNOPSIS
  Installs AI-Drive for the current user: copies the two programs, adds them to PATH,
  and runs the first-run setup. No administrator rights are needed.
.EXAMPLE
  .\scripts\install.ps1                 # install from the folder this script lives in (..\bin)
  .\scripts\install.ps1 -Source C:\dl   # install from a folder that holds aidrive.exe and aidrive-mcp.exe
#>
param(
  [string]$Source = (Join-Path (Split-Path -Parent $PSScriptRoot) "bin"),
  [string]$Target = (Join-Path $env:LOCALAPPDATA "Programs\AIDrive"),
  [switch]$NoQuickstart
)
$ErrorActionPreference = "Stop"

foreach ($f in "aidrive.exe", "aidrive-mcp.exe") {
  if (-not (Test-Path (Join-Path $Source $f))) {
    throw "$f not found in $Source. Build first: go build -o bin\aidrive.exe .\cmd\aidrive ; go build -o bin\aidrive-mcp.exe .\cmd\aidrive-mcp"
  }
}
New-Item -ItemType Directory -Force $Target | Out-Null
Copy-Item (Join-Path $Source "aidrive.exe"), (Join-Path $Source "aidrive-mcp.exe") $Target -Force

$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (($userPath -split ";") -notcontains $Target) {
  [Environment]::SetEnvironmentVariable("Path", ($userPath.TrimEnd(";") + ";" + $Target), "User")
  Write-Host "Added $Target to your PATH (open a new terminal to use 'aidrive')."
}

# Start the indexer at sign-in without needing administrator rights.
$startup = [Environment]::GetFolderPath("Startup")
$shortcut = Join-Path $startup "AI-Drive.lnk"
$shell = New-Object -ComObject WScript.Shell
$lnk = $shell.CreateShortcut($shortcut)
$lnk.TargetPath = Join-Path $Target "aidrive.exe"
$lnk.Arguments = "run"
$lnk.WindowStyle = 7   # minimised
$lnk.Description = "AI-Drive indexer"
$lnk.Save()
Write-Host "The indexer will start at sign-in (shortcut: $shortcut)."

Write-Host "Installed AI-Drive to $Target"
if (-not $NoQuickstart) { & (Join-Path $Target "aidrive.exe") quickstart }
