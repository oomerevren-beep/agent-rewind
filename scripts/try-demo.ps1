# Run a small, isolated checkpoint exercise. Requires Go 1.26+.
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$root = Join-Path ([System.IO.Path]::GetTempPath()) ('agent-rewind-try-' + [Guid]::NewGuid())
$bin = Join-Path $root 'bin'
$work = Join-Path $root 'workspace'
New-Item -ItemType Directory -Path $bin, $work | Out-Null
$rewind = Join-Path $bin 'agent-rewind.exe'
$agent = Join-Path $bin 'fakeagent.exe'
$oldRoot = $env:REWIND_ROOT
$oldExit = $env:FAKEAGENT_EXIT

function Invoke-TryDemoCommand {
    param([string]$Program, [string[]]$Arguments)
    & $Program @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Program exited with code $LASTEXITCODE" }
}

try {
    Remove-Item Env:REWIND_ROOT, Env:FAKEAGENT_EXIT -ErrorAction SilentlyContinue
    Push-Location $repo
    try {
        Invoke-TryDemoCommand 'go' @('build', '-o', $rewind, '.')
        Invoke-TryDemoCommand 'go' @('build', '-o', $agent, './testdata/fakeagent')
    } finally { Pop-Location }

    Push-Location $work
    try {
        Set-Content -LiteralPath 'main.txt' -Value 'original main'
        Set-Content -LiteralPath 'todelete.txt' -Value 'precious'
        Write-Host '=== Record a simulated agent ==='
        Invoke-TryDemoCommand $rewind @('run', '--interval', '100ms', '--', $agent)
        Write-Host '=== Inspect timeline and preview baseline restore ==='
        Invoke-TryDemoCommand $rewind @('timeline')
        Invoke-TryDemoCommand $rewind @('plan', 'r1s1')
        Write-Host '=== Restore only this temporary workspace ==='
        Invoke-TryDemoCommand $rewind @('r1s1', '--yes')
        if ((Get-Content -LiteralPath 'main.txt' -Raw).Trim() -ne 'original main' -or
            (Get-Content -LiteralPath 'todelete.txt' -Raw).Trim() -ne 'precious' -or
            (Test-Path -LiteralPath 'wrong.txt')) { throw 'Restored files did not match the baseline.' }
        Write-Host 'PASS: baseline files restored.'
    } finally { Pop-Location }
} finally {
    $env:REWIND_ROOT = $oldRoot
    $env:FAKEAGENT_EXIT = $oldExit
    Write-Host "Temporary workspace retained at $work"
}
