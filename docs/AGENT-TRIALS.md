# Verify a real coding-agent run

This exercise runs an agent against a synthetic `calc.py` in a new temporary
workspace, checks the edit, previews the baseline restore and restores that
baseline. It requires Go 1.26+, an installed and authenticated agent, and may
consume model usage. The temporary workspace and its local recording are retained.
Review the agent's own permissions before running it.

## Codex

From the repository root in PowerShell 7, pass the path to the native Codex
executable. On Windows, npm's `codex.cmd` and `codex.ps1` are wrappers, so use
the installed `codex.exe` itself.

```powershell
./scripts/verify-agent.ps1 -Agent codex -AgentExecutable 'C:/path/to/codex.exe'
```

On systems where `codex` is the native executable, use its path from
`(Get-Command codex).Source`. The script uses `codex exec --approve-for-me`,
which routes approval requests through automatic review with workspace-write
access. It does not disable the sandbox.

For a Windows x64 npm installation, the native executable can be located under
the global `@openai/codex` package. Inspect the result before passing it to the
script.

```powershell
$package = Join-Path (npm root -g) '@openai/codex'
Get-ChildItem -LiteralPath $package -Recurse -Filter codex.exe | Select-Object FullName
```

In a Windows trial with Codex CLI 0.177.1, this command recorded the `calc.py`
edit at `r1s2`; the preview and restore returned the file to its baseline.
An earlier `--sandbox workspace-write` run returned exit 0 without editing:
the child reported that file-change approval was unavailable in exec mode.
See [issue #22](https://github.com/oomerevren-beep/agent-rewind/issues/22).
Check the file and timeline even when the child exits successfully.

## Claude Code

After signing in to Claude Code, run the same exercise with its native executable.

```powershell
./scripts/verify-agent.ps1 -Agent claude -AgentExecutable 'C:/path/to/claude.exe'
```

The script uses print mode with `acceptEdits`, limits tools to Read, Edit and
Write, and sets a USD 0.50 API budget. The maintainer's Windows attempt reached
Claude Code 2.1.353 but returned `Not logged in`; an edit and restore have not
yet been verified with Claude. Sign in through Claude Code before retrying.

## Report the result

Look for `PASS: agent edit recorded and baseline restored.` If it fails, note
the agent version, operating system, exit status and whether the timeline
contains the edit. Use the [trial feedback form](https://github.com/oomerevren-beep/agent-rewind/issues/new?template=field-report.yml).
Remove credentials, private paths and logs before sharing.
