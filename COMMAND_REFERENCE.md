# Command and flag reference

For an end-to-end first run, see [QUICKSTART.md](QUICKSTART.md). Every command runs from the workspace root. `agent-rewind` is local-first and stores state under `.rewind/`.

## Commands and flags

| Command | Flags / arguments | Behavior |
|---|---|---|
| `init` | — | Create store directories and add `.rewind/` to an existing `.gitignore` if absent. |
| `run -- <cmd...>` | `--interval <duration>` (default `1s`), `--name <text>` | Capture baseline, poll snapshots while the child runs, capture final state, and record output. Child exit status is propagated. |
| `list` / `ls` | — | List runs and step counts. |
| `timeline` | — | Show steps and changes across runs. |
| `diff <from> <to>` | — | Compare two step manifests. |
| `plan <step>` / `preview <step>` | — | Show restore changes without mutation. |
| `show <step>` | — | Display one step's changes and available log tail. |
| `<step>` / `goto <step>` | `--yes` / `-y`, `--dry-run` | Preview and restore; prompts unless confirmed with `--yes`. Dry-run only previews. |
| `fork <step> -- <cmd...>` | confirmation flags are parsed before `--` | Restore to the selected point, auto-backup current workspace, then execute the new command. |
| `ui` | — | Full-screen TUI on a terminal; line-oriented picker on non-terminal input. `q`/Ctrl+C quits; Escape cancels/backtracks in applicable TUI modes. |
| `export <step>` | `--from <step>`, `--step-only`, `--no-log`, `--redact-command`, `--redact-name`, repeatable `--exclude <pattern>`, `--out <file>` | Export selected snapshot/range. Treat logs and command metadata as potentially sensitive. |
| `import <bundle>` | bundle path | Validate and stage bundle before installation; size/count limits apply. |
| `doctor` | — | Check store/session integrity and warn about sensitive-looking historical captures. |
| `prune` | `--dry-run`, `--older-than <duration>`, `--keep-last <count>` | Retain recent runs and remove unreferenced blobs; fails closed on inconsistent session data. |
| `version` | `-v`, `--version` | Print build version. |
| `help` | `-h`, `--help` | Print usage. |

Step references: a number addresses the latest run; `r<N>s<M>` addresses a run and step; full IDs and unambiguous prefixes are accepted where shown by `list`/`timeline`.

## Exit status contract

| Status | Meaning |
|---:|---|
| `0` | Command succeeded, informational command completed, dry-run completed, or user quit/cancelled an interactive UI. |
| `1` | General command failure, rejected confirmation for a non-empty restore, or restore/import/export/prune operation error reported through command handler. |
| `2` | Usage/argument resolution or initialization/preflight failure in commands that explicitly return usage status; unknown command; child launch/setup failure in run paths. |
| Child status | `run` returns the wrapped process exit status when the child starts and exits normally with a non-zero code. |

Not every command currently has a fully uniform error taxonomy; preserve observed command-specific statuses and update tests before changing them. User cancellation from the line picker is a successful quit (0); declining an actual CLI restore prompt returns 1.

`fork` restores the workspace before starting the new command. If that command cannot be started, fork exits `2`, reports that the command did not start, and leaves the workspace restored to the fork step; the pre-fork state remains available in the auto-backup run.

## Safety and restore interaction

`plan`, `preview`, and `--dry-run` are non-mutating. For a real CLI restore, the command prints a plan, asks for `y`/`yes` unless `--yes`/`-y` is given, then saves an auto-backup and writes a recovery journal before applying changes. UI restore/fork previews the plan and then applies without a second confirmation because selection is the explicit interactive action; it also auto-backs up and journals. If application fails, the implementation attempts immediate recovery and reports whether the workspace was restored or later recovery is needed.

The lock is advisory, not a filesystem freeze. Arbitrary writers can still race. Process-interruption recovery is not a power-loss durability guarantee.

## Command/test matrix

| Area | Automated coverage | Manual / CI validation |
|---|---|---|
| `run`, interval, child exit/output | `internal/cli/run_test.go`, `tests/integration_test.go` | Test `--name`, invalid durations, process interruption, and shell quoting on all OSes. |
| list/timeline/show/diff | `tests/integration_test.go`, snapshot/session tests | Exercise empty sessions, long paths/logs, invalid refs. |
| plan/goto/dry-run/confirmation/backup | `internal/cli/plan_test.go`, restore-journal tests, integration test | Verify prompt yes/no/EOF and no mutation for dry-run. |
| fork/UI | integration UI prompt and quoted fork; fork whose command cannot start (unit + integration); `internal/cli/tui_test.go` for small sizes, quit/Ctrl+C, Escape | Full-screen terminal rendering/resize on Windows, macOS, Linux. |
| bundle export/import flags | `internal/cli/bundle_test.go` plus integration round-trip | Verify every option combination before release. |
| prune/doctor | `internal/cli/prune_test.go`, integration test | Validate unusual retention durations and corrupt-store output. |
| help/version/init/demo/release | implementation/workflows; init and doctor in integration | Help/version snapshots, demo scripts, and published release artifacts need manual checks. |

Run `go test ./...`, `go vet ./...`, and platform CI before release. This repository's current environment did not have Go installed when this reference was written; current patch results are not asserted here.
