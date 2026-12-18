# Command and security coverage audit

Audit date: 2026-12-17. Scope: README command synopsis, quickstart, and command table, compared with the current Go tests. `Automated` means a test in the repository exercises the behavior; it does not mean the current uncommitted changes have passed a run in this environment. `Manual` means run the stated scenario on a Go-equipped machine/CI and inspect the result.

## README command coverage

| README operation | Automated coverage | Manual verification / gaps |
|---|---|---|
| `init` | `tests/integration_test.go::TestEndToEnd`; CLI package setup tests | Verify `.rewind/` creation and idempotence in an existing project with and without `.gitignore`. |
| `run [--interval] [--name] -- command...` | `internal/cli/run_test.go`; integration `TestEndToEnd` (interval, output, exit status) | Manually test `--name`, invalid intervals, signals/interrupt, and command args with spaces on all OSes. |
| `list` | Integration test checks backup run; session resolution tests | Verify empty store and multiple runs visually. |
| `timeline` | Integration test checks IDs, changes, deletion, fork parent | Manually review deep fork trees and long paths/terminal widths. |
| `diff <a> <b>` | CLI command implementation; `internal/snapshot/snapshot_test.go::TestCaptureAndDiff` exercises underlying diff | End-to-end CLI rendering, invalid/ambiguous references, and mode-only changes should be manually checked; add command-level coverage. |
| `plan <step>` / `<step> --dry-run` | `internal/cli/plan_test.go::TestPlanPreflightRejectsLiveIgnoredTarget` | Manually verify all three path categories (remove/replace/restore) and that dry-run makes no mutations. |
| `show <step>` | Integration test checks change and log tail | Manually test missing log, long output, and invalid reference. |
| `<step>` / `goto <step>` with `--yes` or confirmation | Integration rewind and undo; restore-journal and snapshot tests exercise recovery and filesystem behavior | Manually test declined prompt, non-interactive stdin, dry-run and cancellation. Power loss is explicitly outside guarantee. |
| `fork <step> -- command...` | Integration test fork; UI quoted-argument scenario | Manually test failing child exit status and command quoting on Windows shell environments. |
| `ui` | Integration smoke test feeds `q`; quoted fork integration | Manual verification required for full-screen TUI rendering, resize, terminal capability and accessibility. |
| `export <step>` | `internal/cli/bundle_test.go` export cases include filtering, redaction, warnings, malformed args | Manually check output artifact and metadata for ordinary export. |
| `export --from`, `--step-only`, `--no-log`, `--redact-command`, `--redact-name`, repeated `--exclude`, `--out` | Bundle export tests cover filtered/redacted bundles and malformed args; integration exports/imports a step | Verify each option combination from README on a Go-equipped machine; tests do not establish every combinatorial permutation. |
| `import <bundle>` | Bundle tests cover missing/corrupt data, mismatch, traversal, ignored/backslash paths, compressed/per-entry/aggregate/entry-count limits, duplicate names, non-regular tar entries, truncated blob rejection, and no side effects | Run the new regression test and full suite. Test non-regular tar entry types explicitly; verify bundle round trips on all OSes. |
| `doctor` | Integration health check; prune tests include warnings for sensitive content/path | Manually corrupt a blob and run doctor; verify exit code and warning text. |
| `prune [--dry-run] [--older-than] [--keep-last]` | `internal/cli/prune_test.go` covers dry-run/real deletion, retention, lock and fail-closed corruption | Manually verify unusual duration syntax and date boundaries; check dry-run has no side effects. |
| `help` / `version` | CLI entry point covered indirectly; no dedicated command-level matrix identified | Manual check output and release version injection. |
| `scripts/demo.sh` / `scripts/demo.ps1` | Not covered by automated test | Manual verification on Linux/macOS and Windows PowerShell respectively. |
| Go install / release binary | Build and release workflow are configured; no test of published artifacts in this checkout | Manually verify a tagged release, checksums, executable permissions, and install instructions. |

### Flag and parser follow-up

The tests exercise many flags through workflows, but there is not yet a single table-driven test asserting every README flag’s accepted/rejected spelling, missing value, conflicting combination, and exit code. Such a matrix remains a follow-up. In particular, run `go test ./...`, `go vet ./...`, and `go test -race ./...` before treating the added bundle tests as verified.

## User-facing security claims compared with implementation

| Claim in README / product behavior | Implementation/test evidence | Qualification / remaining verification |
|---|---|---|
| Captures locally; no cloud required | Snapshot/store/session are local filesystem code | This describes the tool architecture, not any external command the user runs. |
| Content-addressed deduplication | `internal/store/store.go`; put/get/dedup tests | Repeated `PutFile` still spools each file before determining the hash already exists; polling can be I/O intensive. |
| Sensitive-looking paths are excluded | `snapshot.IsSensitivePath`; capture and restore tests for credential paths | Path-based exclusions cannot identify every secret. Content scan is heuristic and should not be presented as complete secret detection. |
| Secret text is not printed in warnings | `internal/cli/secretscan.go` plus bundle warning tests | Verify every warning/logging path when changing scanner or exporter. |
| Restore previews and auto-backs up current state | CLI planning and `restoreWithBackup` flow; integration restore/undo | Auto-backup only protects files captured by current ignore/security rules. Arbitrary processes can write during restore; lock is advisory. |
| Interrupted process recovery | restore journal and mutation-boundary tests | README correctly limits this to process termination while OS remains running; power-loss durability is not promised. |
| Bundle import treats input as untrusted and stages before commit | `cmdImport` staging/validation; limits and no-side-effects tests | Added rejection for duplicate entry names and unsupported tar types. Regression test execution remains pending in this environment. |
| Workspace locking prevents cooperating commands interleaving | OS-specific lock implementation and mutual exclusion tests | Advisory; editors or arbitrary writers that ignore the lock are not prevented. Stale-plan checks are point-in-time, not a filesystem freeze. |
| Restore rejects unsafe path traversal/symlink escapes | `ValidatePath`, manifest validation, restore preflight; traversal and symlink tests | Platform matrix matters. Avoid broad security claims beyond tested path forms and OS behavior. |
| Prune fails closed on unreadable session data | `referencedHashes` and prune corruption tests | Verify new metadata/schema changes preserve this property. |

## Current CI evidence and local validation

The latest successful CI run for base commit `5024fc402096d03ecd7aae3108b99f6646a76c5f` was run `50118483082` (CI). Ubuntu, macOS, and Windows jobs all succeeded, including Vet, Build, unit tests, and end-to-end tests. This is evidence for the base commit only; it does not include the current local changes.

The current environment has no Go executable, so the requested local commands could not be executed. The current branch changes must receive a new CI run before claiming clean CI. No failure is known from the available base-commit CI run; validation of the current patch is pending.
