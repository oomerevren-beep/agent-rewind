# agent-rewind — time machine for coding agents

[![CI](https://github.com/oomerevren-beep/agent-rewind/actions/workflows/ci.yml/badge.svg)](https://github.com/oomerevren-beep/agent-rewind/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Your coding agent just ran for 15 minutes and broke the project at step 8. Rewind to step 7 — and fork from there with a different model.**

`agent-rewind` records the workspace state after every burst of file changes (polled at `--interval`) plus the terminal output of an autonomous coding agent run, locally, and lets you:

- **rewind** the workspace to any recorded step with one command,
- **fork** from that step and continue with a different model or prompt,
- **share** a whole session as one small `.tar.gz` bundle (attach it to a PR to show exactly how an agent broke — or fixed — something).

It is agent-agnostic: wrap `claude`, `codex`, `aider`, a shell script, anything.

```text
$ rewind run --interval 500ms -- claude "add auth"

[rewind] run 20261216-192633-218c85: claude (recording to .rewind/runs/…)
agent: editing auth.ts…
[rewind] step 2: +auth.ts
[rewind] step 3: ~index.ts
[rewind] step 4: +package.json ~package-lock.json
agent: tests failing, trying a quick hack…
[rewind] step 5: ~auth.ts +hacky-shim.ts
[rewind] done: 5 step(s), exit 0

$ rewind 1            # back to before the agent touched anything
$ rewind timeline     # step-by-step tree of every run
$ rewind fork 2 -- codex "implement auth properly, no hacks"
```

## The problem

Observability tools show you API logs and token spend — they can't restore your filesystem. Git only helps if the agent committed, and agents usually don't commit mid-run. So when an agent makes a wrong turn 15 minutes in:

- `git reset --hard` throws away the good steps too, or
- you hand-clean 12 changed files and guess what happened.

`agent-rewind` sits *under* the agent, at the filesystem level: every burst of file changes becomes a restorable step — no commits, no agent cooperation, no cloud.

## Install

Single static binary, zero runtime dependencies:

```sh
# from source (Go 1.24.2+, matching go.mod)
go install github.com/oomerevren-beep/agent-rewind@latest

# or download a release binary for your platform from GitHub Releases
```

## Quickstart (60 seconds)

```sh
cd your-project
rewind init                                  # creates .rewind/, adds it to .gitignore

rewind run -- claude                         # wrap any agent command
rewind run --interval 500ms -- codex "…"     # finer step granularity
rewind run -- ./your-build-script.sh         # works for plain commands too

rewind timeline                              # see every step of every run
rewind diff r1s1 r1s4                       # compare recorded steps by file
rewind plan r1s2                            # preview the exact rewind file list
rewind show 3                                # what changed at step 3 (+ terminal log tail)
rewind 2 --yes                               # restore the workspace to step 2
rewind fork 2 -- aider --model ollama/gpt-oss   # …or continue from step 2 differently
rewind ui                                    # interactive timeline picker (TUI)

rewind export 2                              # -> rewind-r1s2.tar.gz, shareable
rewind export 4 --from 2 --no-log            # share steps 2–4 without terminal output
rewind export 4 --step-only --no-log         # share only step 4, without terminal output
rewind export 4 --step-only --no-log --redact-command --redact-name --exclude '*.local'
rewind import rewind-r1s2.tar.gz             # on another machine / in a PR review
rewind doctor                                # verify the store's integrity
```

**Safe by construction:** every rewind first auto-saves the current workspace as a backup run, shows the files it will remove, replace, or restore, and records a recovery journal before changing files. If the process is terminated while the operating system remains running, the next rewind command attempts to return the workspace to its pre-restore state. Recovery from power loss, an OS crash, or storage that loses unsynced writes is not guaranteed. `rewind r2s1 --yes` undoes a completed rewind; `rewind 2 --dry-run` or `rewind plan 2` shows the plan without changing the workspace.

Steps are addressed three ways: `3` (step 3 of the latest run), `r2s3` (step 3 of run 2), or a full/prefix step id shown by `rewind list`.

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
| `rewind run [--interval 1s] [--name N] -- <cmd...>` | Wrap a command; record steps + output live |
| `rewind list` | Runs overview (ids, step counts, exit codes, fork parents) |
| `rewind timeline` | Step-by-step tree across all runs |
| `rewind diff <a> <b>` | Added, changed, and deleted paths between recorded steps |
| `rewind plan <step>` / `rewind <step> --dry-run` | Preview the paths a rewind will remove, replace, or restore |
| `rewind show <step>` | One step's changes + terminal log tail |
| `rewind <step>` / `rewind goto <step>` | Restore workspace to a step (prompts unless `--yes`) |
| `rewind fork <step> -- <cmd...>` | Restore to a step, then run a new command from there |
| `rewind ui` | Interactive timeline picker (full-screen TUI on a terminal) |
| `rewind export <step> [--from step] [--step-only] [--no-log] [--redact-command] [--redact-name] [--exclude pattern] [--out f]` | Share a whole run, step range, or one step; omit logs, redact metadata, or exclude paths |
| `rewind import <bundle>` | Verify + install a bundle's run and blobs |
| `rewind init` / `rewind doctor` | Initialize `.rewind/` / verify store integrity (+ warnings) |
| `rewind prune [--dry-run] [--older-than 30d] [--keep-last 1]` | Delete old runs (retention) + blobs no manifest references; fails closed on unreadable session data |

Run from your project root. Try the bundled demo (needs Go):

```sh
./scripts/demo.sh        # macOS/Linux
./scripts/demo.ps1       # Windows PowerShell
```

## Honest limitations (MVP)

- Step resolution is the polling interval — we capture *filesystem states*, not the agent's internal reasoning tokens, and intermediate states that start and finish within one interval are missed. (Agent-native hooks/MCP capture is on the roadmap.)
- The wrapped command's stdout is piped (not a PTY), so interactive TUIs run by the agent may look plainer. Scriptable agents (`claude -p`, `codex exec`, …) work great.
- Symlinked files are skipped; very large files are hashed in full on first sight.
- Run `rewind` from the project root (one workspace per `.rewind/`).

The first FVP supports root-level `.gitignore` and `.rewindignore` rules, and an agent-agnostic command wrapper. Nested `.gitignore` files, PTY fidelity, and native agent hooks remain explicit roadmap items. Public release binaries include SHA-256 sidecars and Sigstore-signed SLSA provenance attestations (via `actions/attest`); verify a downloaded binary with `gh attestation verify <binary> --repo oomerevren-beep/agent-rewind`. Binaries are not code-signed.

## Roadmap

PTY streaming · agent-native step hooks (Claude Code/Codex plugins, MCP call capture) · git-shadow mode · VS Code extension · bundle hosting/viewer

Current FVP release gates and known gaps are tracked in [FVP readiness](docs/FVP-READINESS.md).

## Contributing

Issues and PRs welcome — see [CONTRIBUTING.md](CONTRIBUTING.md). Tests: `go test ./...` (unit + a full end-to-end scenario against a fake agent in `testdata/fakeagent`).

## License

MIT — see [LICENSE](LICENSE). Built as an independent open-source project.
