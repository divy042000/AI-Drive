<#
.SYNOPSIS
  Removes AI-Drive: the start-at-sign-in shortcut, the programs, the PATH entry, and (unless
  -KeepData) the index and settings. Your own files are never touched.
#>
param(
  [string]$Target = (Join-Path $env:LOCALAPPDATA "Programs\AIDrive"),
  [switch]$KeepData
)
$ErrorActionPreference = "Continue"
$exe = Join-Path $Target "aidrive.exe"
if (Test-Path $exe) {
  if ($KeepData) { & $exe uninstall --yes --keep-data } else { & $exe uninstall --yes }
}
Get-Process aidrive -ErrorAction SilentlyContinue | Stop-Process -Force
Remove-Item (Join-Path ([Environment]::GetFolderPath("Startup")) "AI-Drive.lnk") -Force -ErrorAction SilentlyContinue
$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
$clean = ($userPath -split ";" | Where-Object { $_ -and $_ -ne $Target }) -join ";"
[Environment]::SetEnvironmentVariable("Path", $clean, "User")
if (Test-Path $Target) { Remove-Item $Target -Recurse -Force }
Write-Host "AI-Drive was removed. Also run: claude mcp remove aidrive   (and delete the 'aidrive' entry in Cursor / Claude Desktop MCP settings)."
