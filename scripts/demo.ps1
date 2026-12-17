# Demo: record a fake agent run, inspect the timeline, rewind, fork, export.
# Builds the binary locally as .\rewind.exe for brevity; `go install` produces `agent-rewind.exe`.
$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent $PSScriptRoot
$work = Join-Path $env:TEMP ("agent-rewind-demo-" + [Guid]::NewGuid().ToString())
New-Item -ItemType Directory -Force $work | Out-Null

Push-Location $repo
go build -o (Join-Path $work "rewind.exe") .
go build -o (Join-Path $work "fakeagent.exe") ./testdata/fakeagent
Pop-Location

Set-Location $work
"original main" | Set-Content main.txt
"precious" | Set-Content todelete.txt
$R = ".\rewind.exe"; $A = ".\fakeagent.exe"

Write-Host "`n=== record a run (fake agent breaks things at step 4) ==="
& $R run --interval 100ms -- $A
Write-Host "`n=== timeline ==="; & $R timeline

Write-Host "`n=== rewind to step 1 (baseline) ==="
& $R 1 --yes
Get-ChildItem -Name | Where-Object { $_ -notin ".rewind","rewind.exe","fakeagent.exe" }

Write-Host "`n=== fork from step 2 with a 'different approach' ==="
& $R fork r1s2 -- $A | Select-Object -Last 3

Write-Host "`n=== export the session bundle ==="
& $R export r1s3
& $R doctor
Write-Host "`nDemo files in $work -- try: .\rewind.exe ui"
