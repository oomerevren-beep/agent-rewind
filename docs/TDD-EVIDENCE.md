# TDD Evidence

Journeys derived from `docs/PLAN.md` (the user's feature brief), implemented test-first per phase.

## RED → GREEN trail

| # | Guarantee | Test | RED evidence | GREEN evidence |
|---|---|---|---|---|
| 1 | Content store round-trips and dedups by SHA-256 | `internal/store/store_test.go` | compile RED: `undefined: New` (commit `f0282d8`) | `go test ./internal/store/` PASS |
| 2 | Snapshot diff classifies added/modified/deleted; default + `.rewindignore` exclusions apply | `internal/snapshot/snapshot_test.go` | same RED commit | PASS |
| 3 | Restore reverts tree exactly (revives deleted, removes added) and rejects `../`/absolute manifest paths | `internal/snapshot/snapshot_test.go` | same RED commit | PASS |
| 4 | Runs/steps persist and resolve by `3`, `r2s3`, full id, unique prefix; ambiguous/out-of-range refs error | `internal/session/session_test.go` | same RED commit | PASS |
| 5 | Full journey through the real binary: `init → run (fake agent) → timeline/show → rewind to baseline → auto-backup undo (r2s1) → fork r1s2 → export → import into fresh project → goto exported step → doctor → ui prompt → exit-code propagation (3)` | `tests/integration_test.go` (`TestEndToEnd`, 12s) | n/a (new binary feature; smoke-tested live in PowerShell first — caught the `r2s1 --yes` flag-drop bug, fixed in `parseBareRef`) | PASS `-count=1` |
| 6 | Corrupt blobs fail verification; invalid hashes rejected | `internal/store/store_test.go` | — | PASS |

## Coverage (statement, `go test ./internal/... -cover`)

- `internal/store` 70.9% · `internal/snapshot` 81.5% · `internal/session` 68.6%
- `internal/cli` 35.4% by unit tests (bundle limits/validation, export warning,
  prune, doctor warnings, command splitting); the rest of CLI behavior is
  covered by the binary-level end-to-end test (`tests/`), which statement
  coverage does not instrument.
  The interactive TUI path (real terminal) is compile/vet-verified and falls
  back to the tested line-based picker on non-TTY; a visual TTY test remains
  manual follow-up.

## Hardening pass (external review findings, branch `fix/hardening-10of10`)

Each finding got a failing test first (RED), then the fix (GREEN):

| # | Finding | Fix | Test |
|---|---|---|---|
| H1 | Restore could write outside the workspace through a symlinked parent directory | Reject restore when any existing parent component is a symlink; symlink *files* are unlinked and rewritten as regular files, never followed | `TestRestoreRejectsSymlinkedParent`, `TestRestoreReplacesSymlinkFileWithoutFollowing` |
| H2 | File permissions (and mtime) not diffed/restored — `chmod +x` lost on rewind | Mode-aware `Diff`; restore chmods and Chtimes to recorded values | `TestDiffDetectsModeOnlyChange`, `TestRestoreAppliesMode` (skip on Windows, runs on Linux/macOS CI), `TestRestoreAppliesMtime` |
| H3 | Size+mtime hash cache could miss same-size edits with preserved mtime; README overclaimed "every change" | Cache removed (streaming re-hash every poll; store dedups by content); README/PLAN now state the poll-window limitation precisely | `TestCaptureDetectsSameSizeSameMtimeChange` |
| H4 | Bundle import read entries unbounded into memory and committed before validating | Compressed/per-entry/total/entry-count limits; staged extraction + full validation (envelope, manifest paths, blob hashes) before any store/run commit; rejected bundles leave no staging behind | `TestImportRejectsOversizedBundleWithoutSideEffects`, `TestImportRejectsManifestTraversal` |
| H5 | Secrets could be captured/exported (`.env`, keys); no retention/GC | Sensitive names never captured (`.env` templates excepted) + `.gitignore` honored; export warns on sensitive paths; `rewind prune` GCs unreferenced blobs; `doctor` warns about sensitive history + unreferenced blobs | `TestCaptureExcludesSensitiveFiles`, `TestCaptureHonorsGitignore`, `TestExportWarnsAboutSensitivePaths`, `TestPruneDryRunThenReal`, `TestDoctorWarnsAboutSensitiveTrackedFiles`, E2E `.env` untouched by rewind |
| H6 | Go version docs (1.21+) vs `go.mod` (1.26) mismatch; no published release; internal `todo.md` in public repo | `go.mod` lowered to the true minimum the deps allow (1.24.2; `x/term`/`x/sys` pinned accordingly), docs aligned; `v0.1.0` tagged release; `todo.md` removed from the repo (now gitignored local-only) | build/vet/test on go 1.24.2 directive; release workflow |
| H7 | Fork command splitting (`strings.Fields`) broke quoted arguments like `codex "try again"` | Quote-aware `splitCommandLine` (single/double quotes, escapes, Windows paths, unterminated-quote errors) used by prompt UI and TUI | `TestSplitCommandLine`, `TestSplitCommandLineUnterminated`, E2E UI quoted fork |

## Verification commands run

- `go test ./... -count=1` → all PASS (unit + e2e, ~18s)
- `go vet ./...` → clean · `gofmt -l .` → clean
- Cross-compile (release matrix): windows/amd64, linux/amd64, linux/arm64,
  darwin/amd64, darwin/arm64 → all built (~4 MB binaries)
- `scripts/demo.ps1` → exit 0 (record → timeline → rewind → fork → export → doctor)
