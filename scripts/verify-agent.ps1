# Run a real agent in a disposable workspace. This can consume model usage.
param(
    [Parameter(Mandatory)][ValidateSet('codex', 'claude')][string]$Agent,
    [Parameter(Mandatory)][string]$AgentExecutable
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$agentPath = (Resolve-Path -LiteralPath $AgentExecutable).Path
if (-not (Test-Path -LiteralPath $agentPath -PathType Leaf)) { throw 'Agent executable not found.' }
if ($IsWindows -and [IO.Path]::GetExtension($agentPath) -ne '.exe') {
    throw 'On Windows, pass the native .exe path instead of a .cmd or .ps1 wrapper.'
}
$root = Join-Path ([IO.Path]::GetTempPath()) ('agent-rewind-verify-' + [Guid]::NewGuid())
$work = Join-Path $root 'workspace'
New-Item -ItemType Directory -Path $work | Out-Null
$rewind = Join-Path $root $(if ($IsWindows) { 'agent-rewind.exe' } else { 'agent-rewind' })
$oldRoot = $env:REWIND_ROOT
try {
    Remove-Item Env:REWIND_ROOT -ErrorAction SilentlyContinue
    Push-Location $repo
    try {
        & go build -o $rewind .
        if ($LASTEXITCODE -ne 0) { throw 'Go build failed.' }
    } finally { Pop-Location }

    Push-Location $work
    try {
        Set-Content -LiteralPath 'calc.py' -Value "def add(a, b):`n    return a - b" -Encoding utf8
        $prompt = 'Edit only calc.py so add(a, b) returns a + b. Do not run commands or access other files.'
        if ($Agent -eq 'codex') {
            & $rewind run --interval 200ms -- $agentPath exec --skip-git-repo-check --approve-for-me $prompt
        } else {
            & $rewind run --interval 200ms -- $agentPath -p --permission-mode acceptEdits --tools 'Read,Edit,Write' --no-session-persistence --max-budget-usd 0.5 $prompt
        }
        if ($LASTEXITCODE -ne 0) { throw 'Agent run failed. Check the output above and the agent login.' }
        $updated = (Get-Content -LiteralPath 'calc.py' -Raw).TrimStart([char]0xFEFF)
        if ($updated -notmatch 'def\s+add\(a,\s*b\):\s*return\s+a\s*\+\s*b') {
            throw 'The agent exited without the expected edit. Inspect the timeline and agent output.'
        }
        $timeline = & $rewind timeline | Out-String
        if ($LASTEXITCODE -ne 0) { throw 'Timeline failed.' }
        Write-Output $timeline
        if ($timeline -notmatch '~calc\.py') { throw 'The timeline did not record the edit.' }
        & $rewind plan r1s1
        if ($LASTEXITCODE -ne 0) { throw 'Restore preview failed.' }
        & $rewind r1s1 --yes
        if ($LASTEXITCODE -ne 0) { throw 'Restore failed.' }
        $restored = (Get-Content -LiteralPath 'calc.py' -Raw).TrimStart([char]0xFEFF)
        if ($restored -notmatch 'def\s+add\(a,\s*b\):\s*return\s+a\s*-\s*b') {
            throw 'Baseline was not restored.'
        }
        Write-Host 'PASS: agent edit recorded and baseline restored.'
    } finally { Pop-Location }
} finally {
    $env:REWIND_ROOT = $oldRoot
    Write-Host "Temporary workspace retained at $work"
}
