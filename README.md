# agent-rewind — time machine for coding agents

[![CI](https://github.com/oomerevren-beep/agent-rewind/actions/workflows/ci.yml/badge.svg)](https://github.com/oomerevren-beep/agent-rewind/actions/workflows/ci.yml)
[![Latest Release](https://img.shields.io/github/v/release/oomerevren-beep/agent-rewind?label=latest%20release)](https://github.com/oomerevren-beep/agent-rewind/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Your coding agent just ran for 15 minutes and broke the project at step 8. Rewind to step 7 — and fork from there with a different model.**

`agent-rewind` records the workspace state after every burst of file changes (polled at `--interval`) plus the terminal output of an autonomous coding agent run, locally, and lets you:

- **rewind** the workspace to any recorded step with one command,
- **fork** from that step and continue with a different model or prompt,
- **share** a whole session as one small `.tar.gz` bundle (attach it to a PR to show exactly how an agent broke — or fixed — something).

It is agent-agnostic: wrap `claude`, `codex`, `aider`, a shell script, anything.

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
$ agent-rewind fork 2 -- codex "implement auth properly, no hacks"
```

## The problem

Observability tools show you API logs and token spend — they can't restore your filesystem. Git only helps if the agent committed, and agents usually don't commit mid-run. So when an agent makes a wrong turn 15 minutes in:

- `git reset --hard` throws away the good steps too, or
- you hand-clean 12 changed files and guess what happened.

`agent-rewind` sits *under* the agent, at the filesystem level: every burst of file changes becomes a restorable step — no commits, no agent cooperation, no cloud.

## Install

Single static binary, zero runtime dependencies:

```sh
# from source (Go 1.24.2+, matching go.mod) — installs as `agent-rewind`
go install github.com/oomerevren-beep/agent-rewind@latest

# or download a release binary for your platform from GitHub Releases
# (release artifacts are named `agent-rewind-*`)
```

## Quickstart (60 seconds)

```sh
cd your-project
agent-rewind init                                  # creates .rewind/, adds it to .gitignore

agent-rewind run -- claude                         # wrap any agent command
agent-rewind run --interval 500ms -- codex "…"     # finer step granularity
agent-rewind run -- ./your-build-script.sh         # works for plain commands too

agent-rewind timeline                              # see every step of every run
agent-rewind diff r1s1 r1s4                       # compare recorded steps by file
agent-rewind plan r1s2                            # preview the exact rewind file list
agent-rewind show 3                                # what changed at step 3 (+ terminal log tail)
agent-rewind 2 --yes                               # restore the workspace to step 2
agent-rewind fork 2 -- aider --model ollama/gpt-oss   # …or continue from step 2 differently
agent-rewind ui                                    # interactive timeline picker (TUI)

agent-rewind export 2                              # -> rewind-r1s2.tar.gz, shareable
agent-rewind export 4 --from 2 --no-log            # share steps 2–4 without terminal output
agent-rewind export 4 --step-only --no-log         # share only step 4, without terminal output
agent-rewind export 4 --step-only --no-log --redact-command --redact-name --exclude '*.local'
agent-rewind import rewind-r1s2.tar.gz             # on another machine / in a PR review
agent-rewind doctor                                # verify the store's integrity
```

**Safe by construction:** every rewind first auto-saves the current workspace as a backup run, shows the files it will remove, replace, or restore, and records a recovery journal before changing files. If the process is terminated while the operating system remains running, the next `agent-rewind` command attempts to return the workspace to its pre-restore state. Recovery from power loss, an OS crash, or storage that loses unsynced writes is not guaranteed. `agent-rewind r2s1 --yes` undoes a completed rewind; `agent-rewind 2 --dry-run` or `agent-rewind plan 2` shows the plan without changing the workspace.

Steps are addressed three ways: `3` (step 3 of the latest run), `r2s3` (step 3 of run 2), or a full/prefix step id shown by `agent-rewind list`.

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
- **Polling steps:** step granularity is `--interval` (default `1s`); each poll re-hashes file contents by streaming — deliberately no size+mtime cache, because a same-size edit whose mtime was preserved must not be missed. Unchanged contents are deduped in the store, so the repeated cost is hashing (single-pass: the hash covers the exact bytes stored), not storage. Benchmarks cover a 100-file x 4 KiB tree and a 256-file x 256 KiB (64 MiB) tree (`go test ./internal/snapshot/ -run '^$' -bench Capture`); the large-workspace benchmark seeds the content store before timing, so it measures steady-state polling — note `PutFile` still spools each file to a temporary file before the dedup check (read + temporary write + hash per poll); only repeat permanent blob storage is avoided. Treat results as hardware-dependent. States that begin and end entirely between two polls are not captured — lower `--interval` when that matters.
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

## Honest limitations (MVP)

- Step resolution is the polling interval — we capture *filesystem states*, not the agent's internal reasoning tokens, and intermediate states that start and finish within one interval are missed. (Agent-native hooks/MCP capture is on the roadmap.)
- The wrapped command's stdout is piped (not a PTY), so interactive TUIs run by the agent may look plainer. Scriptable agents (`claude -p`, `codex exec`, …) work great.
- Symlinked files are skipped; very large files are hashed in full on first sight.
- Run `agent-rewind` from the project root (one workspace per `.rewind/`).

This release supports root-level `.gitignore` and `.rewindignore` rules and an agent-agnostic command wrapper. Nested `.gitignore` files, PTY fidelity, and native agent hooks remain on the roadmap. Release artifacts include SHA-256 sidecars. Releases built with the current [release workflow](.github/workflows/release.yml) also include Sigstore-signed SLSA provenance; earlier releases may not have an attestation. Binaries are not code-signed. Verify an available attestation with `gh attestation verify <binary> --repo oomerevren-beep/agent-rewind`.

## Roadmap

PTY streaming · agent-native step hooks (Claude Code/Codex plugins, MCP call capture) · git-shadow mode · VS Code extension · bundle hosting/viewer

## Contributing

Issues and PRs welcome — see [CONTRIBUTING.md](CONTRIBUTING.md). Tests: `go test ./...` (unit + a full end-to-end scenario against a fake agent in `testdata/fakeagent`).

## License

MIT — see [LICENSE](LICENSE). Built as an independent open-source project.
