# Project review and development roadmap

Status: review performed on 2026-12-17. This document records the assessment, priorities, and verification criteria for follow-up work. It is not a claim that all future milestones have been implemented.

> **Current-status note (2026-12-19):** historical record. Several items below are since done (verified baseline: `go test ./...` / `go vet ./...` green on Go 1.26.4, CI/CodeQL/release green, v0.2.0 shipped). The live plan, priorities, and evidence log are in [`tasks/plan.md`](tasks/plan.md); measured performance numbers are in [`PERFORMANCE_BASELINE.md`](PERFORMANCE_BASELINE.md).

## Executive assessment

`agent-rewind` is a local Go CLI that captures periodic workspace snapshots around arbitrary commands, stores file bytes in a SHA-256 content-addressed store, and supports inspecting, restoring, forking, sharing, and pruning recorded sessions. The repository already has meaningful safety features: advisory workspace locking, restore planning and preflight, auto-backups, an interrupted-restore journal, path validation, sensitive-path exclusions, staged bundle import, and cross-platform CI intent.

The main strengths are its coherent snapshot model, a security-conscious restore/import design, a useful command surface, and tests covering difficult failure modes (interrupted restore, traversal, symlinks, corrupt data, and end-to-end workflows). Main concerns are the cost of repeated full-tree hashing, the high consequence of filesystem edge cases, large implementation files that raise maintenance cost, and the need to verify CI results rather than infer them from configuration.

## Scope and evidence

Reviewed the repository layout, README, contribution guide, Go module, CI/release workflows, CLI/session/snapshot/store source and tests, and integration test. The checkout was clean at review start. `go test ./...` and `go vet ./...` could not run in the review environment because the Go executable is not installed. No passing test result is claimed here.

## Findings and priorities

### P0 — Establish a verified baseline

- Run `gofmt` validation, `go vet ./...`, `go test ./...`, and `go test -race ./...` where supported.
- Inspect Linux, Windows, and macOS CI results, not just workflow configuration.
- Keep the end-to-end test in the required checks and investigate test duration/flakiness.
- CI now also runs on `arena/**`, `feat/**`, and `fix/**` pushes, in addition to main and pull requests.

Acceptance: clean formatting/build/vet/tests across the CI matrix; any platform-specific exclusions are justified and documented.

### P1 — Harden untrusted bundle and filesystem boundaries

- Import should accept only regular-file tar entries; reject links, devices, directories, and duplicate normalized entry names. This change is implemented in `internal/cli/bundle.go` with a regression test for duplicate entries.
- Continue testing traversal, absolute paths, drive-like paths, duplicate entries, malformed metadata, missing/corrupt blobs, size/entry limits, ignored paths, and failure without partial installation.
- Verify restore preflight validates every referenced blob and all target paths before mutation; test file/directory transitions and symlinked parents on every supported OS.
- Keep power-loss durability claims conservative: the journal is intended to recover process termination while the OS is running; it is not a guarantee against power loss or storage that drops unsynced writes.

Acceptance: adversarial input tests prove rejected imports leave no installed run/blob side effects; restore mutation-boundary tests pass on the platform matrix.

### P1 — Measure snapshot cost and operational limits

- Benchmarks now cover many small files, few large files, mixed files, and a 64 MiB tree; `PERFORMANCE_BASELINE.md` defines repeatable measurement and comparison criteria.
- Baseline numbers remain pending because the environment has no Go toolchain. Benchmarks report capture latency, allocations, throughput, store size, and store growth; peak RSS requires a controlled external measurement.
- Document that a change entirely between polls may be missed and that lower intervals trade increased I/O for finer capture granularity.
- Optimize only after measurements and retain correctness for same-size/same-mtime edits.
- Error-path status and explicit gaps for cancellation, ENOSPC, permissions, and concurrent mutation are recorded in `PERFORMANCE_BASELINE.md`.

Acceptance: reproducible benchmark commands and baseline output attached to a change; no correctness regression from any optimization.

### P2 — Make CLI behavior easier to learn and verify

- Added `COMMAND_REFERENCE.md` with command/flag/exit-status reference and test/manual-validation matrix; added parser and help/version/unknown-command tests.
- Added TUI tests for narrow terminal sizes, quit/Ctrl+C, and Escape cancellation; existing integration covers the piped/non-terminal picker.
- Split the beginner workflow into `QUICKSTART.md`; README links to the quickstart and technical command reference.
- Documented restore plan, CLI confirmation, auto-backup, recovery, and the explicit TUI-selection confirmation difference.

Acceptance: a first-time user can complete init → run → inspect → plan → restore from the quickstart. Local test execution remains pending because Go is not installed in this environment.

### P2 — Keep documentation and compatibility policy aligned

- Separate quickstart, command reference, security/data model, performance, and contributor material as documentation grows.
- Document supported operating systems/architectures, release checksums, and bundle compatibility expectations.
- Bundle format currently identifies itself as `rewind-session/1`; define how readers handle newer/older formats before changing its schema.
- Keep security statements proportional to tested guarantees. Secret scanning is heuristic; warnings should never print matched secret values.

Acceptance: documented platform/release/format policy and examples verified against the CLI.

### P3 — Maintainable module boundaries

- `internal/cli/cli.go` and `internal/snapshot/snapshot.go` are large. Consider extracting focused packages/files for argument parsing, restore planning, manifest/path validation, and filesystem mutation.
- Refactor only with tests green first; avoid broad rewrites of restore logic without equivalent failure-boundary coverage.

Acceptance: behavior-only refactor, full suite unchanged, and clearer ownership/interfaces for security-critical operations.

## Suggested execution order

1. Get the current test suite and cross-platform CI green; capture a baseline.
2. Expand and run adversarial import/restore testing; add any uncovered cases before altering core behavior.
3. Benchmark representative trees and define performance budgets.
4. Improve CLI/TUI discoverability and user-facing docs.
5. Apply small, test-backed refactors and define release/bundle compatibility policy.

## Changes made with this review

- Bundle import rejects non-regular tar entry types and duplicate normalized entry names before installing staged content; regression tests cover duplicates, archive limits, truncated blobs, and unknown format rejection.
- CI push triggers now include `arena/**`, `feat/**`, and `fix/**` development branches.
- Split bundle manifest validation and restore path/shape validation into focused files without changing package APIs or serialization.
- Added bundle compatibility, release artifact, checksum, and CI branch policy in `RELEASE_AND_COMPATIBILITY.md`; release workflow pins Go 1.24.2, runs vet/tests before builds, and verifies generated SHA-256 sidecars.
- Added quickstart, command reference and TUI/CLI tests as described in `COMMAND_REFERENCE.md`.

## Verification status (2026-12-17)

- Attempted `go test ./...`, `go vet ./...`, and `go test -race ./...`; all are blocked because this environment has no Go executable (`go: command not found`).
- Queried the latest successful CI run for base commit `5024fc402096d03ecd7aae3108b99f6646a76c5f` (run `50118483082`). Ubuntu, macOS, and Windows all passed Vet, Build, unit tests, and end-to-end tests. This does not verify the current local patch.
- `git diff --check` passed.
- Added `COMMAND_AND_SECURITY_AUDIT.md` with README command/flag coverage mapping, manual verification gaps, security-claim evidence/limitations, and current CI evidence.
- Current-branch CI remains pending until these changes are pushed or otherwise run in GitHub Actions. Do not claim a clean CI result for the patch until that run succeeds.
