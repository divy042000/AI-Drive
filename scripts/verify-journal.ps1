<#
  Verifies the NTFS change-journal mode (Phase 1, step 1.7). Run it from an
  ADMINISTRATOR PowerShell:

      powershell -ExecutionPolicy Bypass -File scripts\verify-journal.ps1

  What it does (all inside a temporary folder and a temporary index; your real
  index and settings are not touched):
    1. starts the indexer and checks it chose "journal" mode,
    2. checks that live changes show up quickly,
    3. stops the indexer, renames a file while it is stopped,
    4. restarts it and checks it catches up from the journal without a full rescan.
#>
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$exe = Join-Path $root 'bin\aidrive.exe'
if (-not (Test-Path $exe)) { Push-Location $root; go build -o bin\aidrive.exe .\cmd\aidrive; Pop-Location }

$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) { Write-Host 'FAIL: this terminal is not elevated. Right-click PowerShell, "Run as administrator", and run again.' -ForegroundColor Red; exit 2 }

$work = Join-Path $env:USERPROFILE ("AIDriveJournalTest_" + (Get-Random))
$home2 = Join-Path $env:TEMP ("aidrive-journal-" + (Get-Random))
New-Item -ItemType Directory $work, $home2 | Out-Null
Set-Content (Join-Path $work 'before.txt') 'x'
$env:AIDRIVE_HOME = $home2
$drive = (Split-Path $work -Qualifier)
@"
roots = ["$($work.Replace('\','\\'))"]
"@ | Set-Content (Join-Path $home2 'config.toml') -Encoding utf8

function Find-Wait([string]$q, [string]$pattern, [int]$ms) {
  $sw = [Diagnostics.Stopwatch]::StartNew()
  do { $r = & $exe find $q 2>$null | Out-String; if ($r -match $pattern) { return $sw.ElapsedMilliseconds }; Start-Sleep -Milliseconds 50 } while ($sw.ElapsedMilliseconds -lt $ms)
  return -1
}
$fail = 0
function Check($ok, $msg) { if ($ok) { Write-Host "PASS  $msg" -ForegroundColor Green } else { Write-Host "FAIL  $msg" -ForegroundColor Red; $script:fail++ } }

try {
  $p = Start-Process $exe -ArgumentList 'run' -PassThru -WindowStyle Hidden -RedirectStandardError (Join-Path $home2 'run1.err')
  Start-Sleep -Seconds 6
  $status = & $exe status | Out-String
  Check ($status -match 'mode journal') "indexer chose journal mode ($($status -split "`n" | Select-String 'Indexer'))"
  Check ((Find-Wait 'before' 'before.txt' 5000) -ge 0) 'initial scan found the existing file'

  Set-Content (Join-Path $work 'live-new-file.txt') 'x'
  $t = Find-Wait 'live-new-file' 'live-new-file.txt' 5000
  Check ($t -ge 0 -and $t -lt 2500) "a new file is visible after $t ms (target: under 2000 ms plus polling)"

  # stop, change things while it is stopped, restart
  Stop-Process -Id $p.Id -Force; Start-Sleep -Seconds 1
  Rename-Item (Join-Path $work 'before.txt') 'renamed-while-stopped.txt'
  Remove-Item (Join-Path $work 'live-new-file.txt')
  New-Item -ItemType Directory (Join-Path $work 'made-while-stopped') | Out-Null
  Set-Content (Join-Path $work 'made-while-stopped\inside.txt') 'x'

  $p = Start-Process $exe -ArgumentList 'run' -PassThru -WindowStyle Hidden -RedirectStandardError (Join-Path $home2 'run2.err')
  $t = Find-Wait 'renamed-while-stopped' 'renamed-while-stopped.txt' 15000
  Check ($t -ge 0) 'a rename made while the indexer was stopped was picked up after restart'
  Check ((Find-Wait 'inside' 'inside.txt' 5000) -ge 0) 'a folder created while stopped was picked up'
  $gone = (& $exe find live-new-file 2>$null | Out-String) -match 'No matches'
  Check $gone 'a file deleted while stopped is gone from the index'
  $log = Get-Content (Join-Path $home2 'logs\aidrive.log') -ErrorAction SilentlyContinue | Out-String
  Check ($log -match 'resuming from the change journal') 'the second start resumed from the saved journal position (no full rescan needed)'

  # first-scan speed on the whole system drive (journal mode still uses a directory walk for the first scan)
  Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
  Write-Host ''
  Write-Host 'Optional: time a full scan of your drive with default rules:'
  Write-Host "  `$env:AIDRIVE_HOME='$home2'; Remove-Item '$home2\index.db*'; Measure-Command { $exe scan --quiet }"
}
finally {
  Get-Process aidrive -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe } | Stop-Process -Force -ErrorAction SilentlyContinue
  Remove-Item $work -Recurse -Force -ErrorAction SilentlyContinue
  Remove-Item Env:\AIDRIVE_HOME -ErrorAction SilentlyContinue
  Write-Host "temporary index kept for inspection: $home2"
}
if ($fail -eq 0) { Write-Host "`nALL CHECKS PASSED" -ForegroundColor Green } else { Write-Host "`n$fail CHECK(S) FAILED - send the output and $home2\logs\aidrive.log" -ForegroundColor Red; exit 1 }
