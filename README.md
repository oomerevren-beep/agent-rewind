# agent-rewind — time machine for coding agents

[![CI](https://github.com/oomerevren-beep/agent-rewind/actions/workflows/ci.yml/badge.svg)](https://github.com/oomerevren-beep/agent-rewind/actions/workflows/ci.yml)
[![Latest Release](https://img.shields.io/github/v/release/oomerevren-beep/agent-rewind?label=latest%20release)](https://github.com/oomerevren-beep/agent-rewind/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Your coding agent just ran for 15 minutes and broke the project at step 8. Rewind to step 7 — and fork from there with a different model.**

`agent-rewind` polls the workspace at `--interval` and records the state after every burst of file changes it observes, plus the terminal output of an autonomous coding agent run, locally, and lets you:

- **rewind** the workspace to any recorded step with one command,
- **fork** from that step and continue with a different model or prompt,
- **share** a whole session as one small `.tar.gz` bundle (attach it to a PR to show exactly how an agent broke — or fixed — something).

It is agent-agnostic: wrap `claude`, `codex`, `aider`, a shell script, anything.

![Terminal demo: record an agent run, preview the restore plan, rewind to the last good step, then fork with a different command](docs/demo.gif)

*48-second terminal demo (re-recordable — see [docs/demo](docs/demo/README.md)); the "agent" is a script, any CLI agent wraps the same way.*

Honest limits: polling is not filesystem watching — a change that begins and ends entirely between two polls may not appear as a step, and in very large trees a capture can take longer than the requested interval (see [PERFORMANCE_BASELINE.md](PERFORMANCE_BASELINE.md)). If recording hits an error mid-run (for example a disk write failure), the run warns on stderr and is marked incomplete instead of passing silently.

```text
$ agent-rewind run --interval 500ms -- claude "add auth"

[agent-rewind] run 20261216-192633-218c85: claude (recording to .rewind/runs/…)
agent: editing auth.ts…
[agent-rewind] step 2: +auth.ts
[agent-rewind] step 3: ~index.ts
[agent-rewind] step 4: +package.json ~package-lock.json
agent: tests failing, trying a quick hack…
[agent-rewind] step 5: ~auth.ts +hacky-shim.ts
[agent-rewind] done: 5 step(s), exit 0

$ agent-rewind 1            # back to before the agent touched anything
$ agent-rewind timeline     # step-by-step tree of every run
$ agent-rewind fork r1s2 -- codex "implement auth properly, no hacks"
```

## The problem

Observability tools show you API logs and token spend — they can't restore your filesystem. Git only helps if the agent committed, and agents usually don't commit mid-run. So when an agent makes a wrong turn 15 minutes in:

- `git reset --hard` throws away the good steps too, or
- you hand-clean 12 changed files and guess what happened.

`agent-rewind` sits *under* the agent, at the filesystem level: every burst of file changes it observes becomes a restorable step — no commits, no agent cooperation, no cloud.

## Install

Single static binary, zero runtime dependencies:

```sh
# from source (Go 1.26+, matching go.mod) — installs as `agent-rewind`
go install github.com/oomerevren-beep/agent-rewind@latest

# or download a release binary for your platform from GitHub Releases
# (release artifacts are named `agent-rewind-*`), or use the verify-then-install scripts:
#   sh <(curl -fsSL https://raw.githubusercontent.com/oomerevren-beep/agent-rewind/main/scripts/install.sh)   # Linux/macOS
#   powershell -c "irm https://raw.githubusercontent.com/oomerevren-beep/agent-rewind/main/scripts/install.ps1 | iex"  # Windows
```

## Try a local demo

For a guided five-minute exercise with a restore preview and a feedback form,
see [Try agent-rewind](docs/TRY-IT.md).

From a clone of this repository, run the demo below with Go 1.26+ installed.
It builds the tool and a fake agent in a temporary workspace. No agent account
or API key is needed.

```sh
./scripts/demo.sh
```

On Windows PowerShell, use `powershell -File scripts/demo.ps1` instead.
The demo records changes, rewinds, forks, and exports a session. It prints the
temporary workspace path so you can inspect the files afterward.
For manual use, pick a step address from `agent-rewind timeline` and preview
it with `agent-rewind plan r1s2` (replace `r1s2` with your step address).
`list`, `timeline`, and `show` flag unfinished or incomplete recordings.
A run remains marked incomplete until its final save succeeds.

## Quickstart

The step-by-step beginner workflow has moved to [QUICKSTART.md](QUICKSTART.md): initialize, record a run, inspect the timeline, preview a rewind, and safely restore or fork.

For complete command/flag/exit-status documentation and the test matrix, see [COMMAND_REFERENCE.md](COMMAND_REFERENCE.md). This README focuses on architecture, safety model, and technical behavior.

## How it works

```
your code ──► agent process ──► files change on disk
                   │
                   └─ rewind polls the tree (default 1s); each burst of
                      changes becomes a step in .rewind/runs/<id>/steps/

.rewind/
  store/ab/<sha256>        content-addressable blobs (each unique content once)
  runs/<run-id>/
    run.json               command, times, exit code, fork parent
    steps/0001.json …      manifest per step: path → {hash, size, mode, mtime}
    output.log             captured terminal output
```

- **Content-addressable store:** identical file contents are stored once, whatever the step count. No git required, no commits, nothing leaves your machine.
- **Manifests, not diffs:** each step stores the full path→hash map and the ignore rules active when it was captured, so restoring any step is exact (added files removed, deleted files revived) while files ignored at that point stay untouched.
- **Polling steps:** each poll streams and hashes file contents. Size and mtime alone cannot detect every edit. `PutFile` skips temporary writes for blobs already in the store; for new content it copies and hashes the same byte stream before storing it. Capture time can exceed `--interval`, especially for trees with many files. See [PERFORMANCE_BASELINE.md](PERFORMANCE_BASELINE.md) for measured profiles and `go test ./internal/snapshot -run '^$' -bench '^BenchmarkCaptureProfiles$' -benchmem -count=3`. Changes that begin and end between polls can be missed.
- **Workspace lock:** runs, restores, imports and prune hold `.rewind/lock`, so a prune can't delete blobs an in-flight run hasn't manifested yet, and two recorders can't interleave one workspace. The lock is an OS advisory lock (`flock`/`LockFileEx`) on that persistent file: the kernel releases it when the holder exits — even when killed — so a leftover lock file never blocks the next command. It coordinates only lock-cooperating processes (arbitrary editors can ignore it), so stale-plan detection is a point-in-time check under the lock, not a freeze on other writers.
- **Bundles:** `export` packs a run or a selected step range — manifests, referenced blobs and (unless `--no-log` is set) the terminal log — into one `.tar.gz` (format `rewind-session/1`). `--step-only` exports just the chosen snapshot; repeated `--exclude` patterns omit paths from every included snapshot and mark matching local files to be preserved during restore; `--redact-command` and `--redact-name` replace those metadata fields with placeholders. It warns when sensitive-looking paths or known credential shapes appear in file contents, terminal output, the command, or the run name. Warnings name locations only; matched secret text is never printed. This scan is a heuristic, not full secret detection. `import` treats bundles as untrusted: compressed/uncompressed size and entry-count limits apply, everything is staged and fully validated (envelope, manifest paths, blob hashes) before anything reaches the store.

Default exclusions: `.git`, `.rewind`, `node_modules`, `.venv`, `target`, `dist`, `build`, `__pycache__`, … — plus root-level patterns in `.rewindignore` and `.gitignore`. The matcher supports ordered negation, directory rules, and `**` path segments; nested `.gitignore` files and escaped trailing spaces are not supported yet. Credential-looking files are **never captured**: `.env*` (except `.env.example`-style templates), `*.key`, `*.pem`, `*.p12`, `*.pfx`, `id_rsa`/`id_ed25519`/…, `.npmrc`, `.netrc`. Restores and imports likewise reject them — plus any path your own `.gitignore`/`.rewindignore` matches, and any backslash-separated path (the Windows separator must not smuggle past the `/`-based checks). Credential-home directories (`.aws`, `.ssh`, `.kube`, `.docker`, `.gnupg`) and names like `credentials`/`kubeconfig` are excluded wholesale. `rewind doctor` warns if an older capture contains such paths.

## Commands

| Command | What it does |
|---|---|
| `agent-rewind run [--interval 1s] [--name N] -- <cmd...>` | Wrap a command; record steps + output live |
| `agent-rewind list` | Runs overview (ids, step counts, exit codes, fork parents) |
| `agent-rewind timeline` | Step-by-step tree across all runs |
| `agent-rewind diff <a> <b>` | Added, changed, and deleted paths between recorded steps |
| `agent-rewind plan <step>` / `agent-rewind <step> --dry-run` | Preview the paths a rewind will remove, replace, or restore |
| `agent-rewind show <step>` | One step's changes + terminal log tail |
| `agent-rewind <step>` / `agent-rewind goto <step>` | Restore workspace to a step (prompts unless `--yes`) |
| `agent-rewind fork <step> -- <cmd...>` | Restore to a step, then run a new command from there |
| `agent-rewind ui` | Interactive timeline picker (full-screen TUI on a terminal) |
| `agent-rewind export <step> [--from step] [--step-only] [--no-log] [--redact-command] [--redact-name] [--exclude pattern] [--out f]` | Share a whole run, step range, or one step; omit logs, redact metadata, or exclude paths |
| `agent-rewind import <bundle>` | Verify + install a bundle's run and blobs |
| `agent-rewind init` / `agent-rewind doctor` | Initialize `.rewind/` / verify store integrity (+ warnings) |
| `agent-rewind prune [--dry-run] [--older-than 30d] [--keep-last 1]` | Delete old runs (retention) + blobs no manifest references; fails closed on unreadable session data |

Run from your project root. Try the bundled demo (needs Go):

```sh
./scripts/demo.sh        # macOS/Linux (builds binary as ./rewind)
./scripts/demo.ps1       # Windows PowerShell (builds binary as ./rewind.exe)
```

> **Note:** The `go install` command produces a binary named `agent-rewind`. The demo scripts build locally as `rewind`/`rewind.exe` for brevity. Both work identically — use whichever name your binary has.

## Release and compatibility

Bundle format guarantees, supported release artifacts, checksums, and CI branch policy are documented in [RELEASE_AND_COMPATIBILITY.md](RELEASE_AND_COMPATIBILITY.md).

## Honest limitations

- **Polling resolution:** steps are filesystem states captured at `--interval` polls. States that begin and end within one interval are missed, and files changing mid-capture are flagged (recorded from the last read) rather than guaranteed consistent with their neighbours.
- **No PTY:** the wrapped command's stdout is piped, so interactive agent TUIs render plainly. Scriptable agent modes (`claude -p`, `codex exec`, `aider --message`, …) work best. Native agent hooks are post-FVP roadmap — see [docs/FVP-READINESS.md](docs/FVP-READINESS.md).
- **Root ignore files only:** `.gitignore`/`.rewindignore` at the workspace root, with negation, `**`, anchoring and directory rules — but not nested `.gitignore` files or the full git edge-case matrix.
- **Symlinks:** never recorded or restored. A restore through a symlinked parent fails closed; a symlinked target file is replaced by a regular file (its former target is never written).
- **Recovery scope:** interrupted restores are recovered on the next command (process termination). Power loss / OS crash durability is **not** guaranteed (journal contents are synced, directory metadata is not fully synced).
- **Startup auto-recovery:** every command except `help`/`version` first recovers an interrupted restore if one is pending, which may modify the workspace before the requested command runs.
- **Credential scanning is heuristic:** name/dir defaults plus known token shapes at export/doctor; novel formats can slip through. It is not DLP.
- **No code signing:** releases ship SHA-256 sidecars and Sigstore SLSA provenance attestations instead of Authenticode/notarization. Verify with `gh attestation verify <binary> --repo oomerevren-beep/agent-rewind`.
- Run from the project root (one workspace per `.rewind/`).

## Contributing

Issues and PRs welcome — see [CONTRIBUTING.md](CONTRIBUTING.md). Tests: `go test ./...` (unit + a full end-to-end scenario against a fake agent in `testdata/fakeagent`).

## License

MIT — see [LICENSE](LICENSE). Built as an independent open-source project.
