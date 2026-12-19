# Quickstart: record, inspect, and rewind

This guide takes you from an existing project to a safely reviewed restore. It assumes `agent-rewind` is installed and your coding agent is available on `PATH`.

## 1. Start in your project

```sh
cd path/to/your-project
agent-rewind init
```

This creates `.rewind/` for local session data. If a `.gitignore` file exists, init adds `.rewind/` to it when needed. The tool does not require your project to be a Git repository.

## 2. Record an agent run

```sh
agent-rewind run -- claude
```

Or wrap another command, optionally choosing a polling interval and display name:

```sh
agent-rewind run --interval 500ms --name "auth attempt" -- codex "add authentication"
```

Use `--` to separate agent-rewind flags from the command and its arguments. The default poll interval is one second. A file change that begins and ends between polls may not appear as a step. Note that a wrapped child's stdout is piped through agent-rewind, which limits full-screen agent UIs — script/headless modes are recommended (see [Verified agent examples](#verified-agent-examples) below).

## 3. Review the timeline

```sh
agent-rewind timeline
agent-rewind list
agent-rewind show 2
agent-rewind diff 1 2
```

A step can be addressed by its number in the latest run (`2`), by run/step (`r2s3`), or by a displayed ID/prefix. Use `plan` before applying a restore:

```sh
agent-rewind plan 1
```

The plan lists paths to remove, replace, and restore. It does not modify files.

## 4. Rewind safely

Interactive restore previews the plan and asks for confirmation:

```sh
agent-rewind 1
# or: agent-rewind goto r1s2
```

Answer `y` to proceed. To skip the prompt in scripts, use `--yes` only after reviewing the target and surrounding automation:

```sh
agent-rewind 1 --yes
```

Every actual restore saves the current eligible workspace state as an auto-backup run and writes a recovery journal before changing files. Run any agent-rewind command after an interrupted restore to trigger recovery. For a non-mutating preview, use `agent-rewind 1 --dry-run` or `agent-rewind plan 1`.

## 5. Fork from a step

Use the step's displayed address from the timeline (`r<N>s<M>`), because the restore in step 4 created a backup run — and a bare number like `2` always addresses the *latest* run, which is now that backup:

```sh
agent-rewind fork r1s2 -- codex "try a different implementation"
```

This restores the workspace to step 2 of run r1 (saving the current state as a backup) and starts the new command from that state. Note what fork does and does not carry over: the **file state** is restored and a **new agent command** is started; the agent's conversation history is not restored — resuming the same conversation depends on the agent integration.

## Verified agent examples

`agent-rewind` wraps any CLI command. The two forms below were verified end-to-end (recorded step-by-step, exit 0) on 2026-12-19, in a scratch project containing a buggy `calc.py` (`add` returning `a - b`). Prefer these script/headless modes for wrapping: a wrapped child's stdout is piped, which limits full-screen agent UIs. See the [real-agent verification guide](docs/AGENT-TRIALS.md) for a repeatable edit, preview and restore exercise, including the Claude Code login limitation.

Codex (headless). `--approve-for-me` routes approval requests through automatic review with workspace-write access. A Windows run without that route returned exit 0 without editing the file. Check the timeline and file contents after the run.

```sh
agent-rewind run --interval 500ms -- codex exec --skip-git-repo-check --approve-for-me "Fix calc.py so that add(a, b) returns a + b. Edit the file."
```

Verified result: `step 2: ~calc.py` recorded, `add(2, 3)` returns `5` afterwards.

OpenCode (headless). `--auto` auto-approves permissions that are not explicitly denied; a headless run cannot answer interactive permission prompts.

```sh
agent-rewind run --interval 500ms -- opencode run --auto "Fix calc.py so that add(a, b) returns a + b. Edit the file."
```

Verified result: `step 2: ~calc.py` recorded, `add(2, 3)` returns `5` afterwards.

For either run, `agent-rewind timeline` shows the recorded steps and `agent-rewind plan <step>` previews a restore before you apply it.

## Optional: interactive picker and sharing

```sh
agent-rewind ui
agent-rewind export 2 --no-log --redact-command --redact-name
agent-rewind import rewind-r1s2.tar.gz
agent-rewind doctor
```

On a terminal, `ui` opens the full-screen timeline picker. With piped/non-terminal input it uses a line-based picker; type `q` to quit. Review bundle contents before sharing: session command metadata and logs may contain sensitive information. Use `--no-log`, redaction, and `--exclude` as appropriate.

For full commands, flags, exit statuses, coverage, and security limitations, see [COMMAND_REFERENCE.md](COMMAND_REFERENCE.md) and [README.md](README.md).
