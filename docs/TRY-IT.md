# Try agent-rewind in five minutes

This exercise records a simulated agent, previews a restore, then restores the
baseline in a newly created temporary workspace. It does not use an agent account
or API key. The temporary files are retained for inspection. Building requires
Go 1.26 or newer and access to the Go module dependencies.

From a clone of this repository, run one command.

```sh
sh scripts/try-demo.sh
```

On Windows PowerShell use the following command.

```powershell
powershell -NoProfile -File scripts/try-demo.ps1
```

Look for the timeline, the restore plan and `PASS: baseline files restored.`
The plan shows which files will change. The script applies the restore only in
the temporary workspace it created. The final line gives its location.

## Try a real task

For a workspace you control, follow the [Quickstart](../QUICKSTART.md). Start
with a disposable copy or a clean worktree and inspect `agent-rewind plan <step>`
before restoring. Polling may miss changes made and reverted between polls.
Full-screen agent interfaces may be limited by piped output.

## Share what happened

Use the [trial feedback form](https://github.com/oomerevren-beep/agent-rewind/issues/new?template=field-report.yml)
to report how far you got, what confused you and what would help. A report of an
installation failure is welcome. Remove secrets, private code, logs and local
paths before posting. For a vulnerability, follow [SECURITY.md](../SECURITY.md).
