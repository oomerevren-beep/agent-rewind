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

- `internal/store` 66.3% · `internal/snapshot` 78.3% · `internal/session` 68.6%
- `internal/cli` 62.0% by unit tests (bundle limits/validation/completeness,
  export warning, prune fail-closed + retention, lock, doctor warnings,
  command splitting); the rest of CLI behavior is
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
- `go test ./internal/snapshot/ -bench Capture -benchtime 5x` → 51.5 ms/op
  (100 files x 4 KiB, i5-12450HX Windows; see README perf note)

## Hardening round 2 (second external review)

| # | Finding | Fix | Test |
|---|---|---|---|
| R1 | Restore accepted protected paths from old/crafted manifests (`.env`, `.git/hooks/...`) | `ValidatePath` rejects `IsProtectedPath` (sensitive names + default-excluded segments at any depth); import's manifest validation uses the same gate. `.gitignore` deliberately not protected (present in every legit manifest; secret exclusion is code-enforced regardless) | `TestRestoreRejectsProtectedPaths`, `TestRestoreAllowsGitignorePath` |
| R2 | Prune could delete everything when session references failed to load; prune vs live-run race | `referencedHashes` fails closed (load error or disk-vs-loaded run count mismatch or unreadable imported step → abort, nothing deleted); `.rewind/lock` mutual exclusion across run/restore/import/prune | `TestPruneAbortsOnCorruptStep`, `TestPruneAbortsOnUnreadableRunJSON`, `TestPruneRefusesWhenLocked`, `TestLockMutualExclusion`, `TestExecuteRunRefusesWhenLocked` |
| R3 | `PutFile` hash-then-copy race could store bytes under a wrong hash | Single-pass: hash computed over the same streamed bytes written to the temp file | `TestPutFileHashMatchesStoredBytesUnderConcurrentEdit` (reproduced corruption on the old code) |
| R4 | Import accepted bundles with missing blobs / inconsistent envelope / run.json | Completeness: every referenced blob must be in the bundle or local store; envelope step must match a staged step verbatim; step filenames/indexes consistent, no duplicates; run.json ID + command must match envelope | `TestImportRejectsMissingBlob`, `TestImportRejectsEnvelopeStepMismatch`, `TestImportRejectsRunJSONMismatch`, `TestImportAcceptsBlobAlreadyInLocalStore` |
| R5 | No retention policy; re-hash cost unmeasured | `prune --older-than <dur|30d> [--keep-last N]` deletes aged runs (newest N always kept) before blob GC, `--dry-run` honored; `BenchmarkCapture` added and measured (~51 ms/poll for 100x4KiB), numbers in README | `TestPruneOlderThanRetention`, `BenchmarkCapture` |

Residual (documented): a concurrent process swapping a directory for a symlink between
restore's check and write (TOCTOU) remains outside the MVP threat model; polling cannot
capture states that begin and end within one interval.

## Hardening round 3 (third external review)

| # | Finding | Fix | Test |
|---|---|---|---|
| S1 | Windows backslash paths (`linkdir\evil.txt`, `.git\hooks\...`) bypass `/`-split checks | Any `\` in a manifest path is rejected on every platform (`ValidatePath`); canonical format is `/`-separated. Import shares the same gate | `TestRestoreRejectsBackslashPaths`, `TestRestoreRejectsBackslashSymlinkEscape`, `TestImportRejectsBackslashAndIgnoredManifestPaths` |
| S2 | Prune inventory missed run dirs without `run.json`; ID/dir mismatch could misdirect retention deletes | Fail-closed full inventory: every `runs/` subdir must contain a parseable `run.json` whose ID equals the directory name, else prune aborts deleting nothing (step records in a `run.json`-less dir are exactly the invisible-reference case) | `TestPruneAbortsOnRunDirWithoutRunJSON`, `TestPruneAbortsOnRunIDDirMismatch`, earlier `TestPruneAbortsOnCorruptStep`/`…UnreadableRunJSON` |
| S3 | User's own `.gitignore`/`.rewindignore` rules not enforced at restore/import | Restore and import reject manifest paths matched by the workspace's current ignore patterns (`IsIgnoredPath`), with an explanatory error | `TestRestoreRejectsIgnoredPaths`, `TestImportRejectsBackslashAndIgnoredManifestPaths` |
| S4 | Name-list-only secret protection; export warning missed secrets in content/command/log | Broader defaults: `.aws/.ssh/.gnupg/.kube/.docker` dirs excluded wholesale; `credentials`, `kubeconfig`, `.kdbx`, `.keystore` names. Heuristic content scan (known token shapes: cloud keys, `ghp_`/`github_pat_`, `sk-`, PEM headers, …) at export (blob contents, terminal log, command line) and doctor — warnings name paths only, matched material is never printed. Documented as heuristic, not DLP | `TestCaptureExcludesCredentialLocations`, `TestExportWarnsOnCredentialLikeContentAndCommand`, `TestDoctorWarnsOnCredentialLikeContent` |

## FVP closeout (2026-12-18)

External FVP audit follow-ups completed on top of the arena FVP merge:

- Arena branch CI failure root-caused: `TestTUIEscapeCancelsForkWithoutAction` discarded the value-receiver `Update` result; test fixed, branch merged via PR #5, all-OS CI green.
- Kill-boundary matrix completed: new `after-replace-before-chmod` checkpoint in `writeFileAtomic`, plus the `replace-before-chmod` boundary case and the file-to-directory direction case — 7 subtests kill the real restore/recovery at named checkpoints and assert full rollback.
- staticcheck (5 findings fixed) and govulncheck clean (0 affecting vulnerabilities); CI gained a gofmt gate, staticcheck, govulncheck, a minimum-Go job (go-version-file), and a CodeQL workflow.
- `.gitattributes` added (LF normalization) to stop false gofmt noise on Windows checkouts.
- Documentation restored: README honest-limitations section, this evidence file, `docs/PLAN.md` and `docs/FVP-READINESS.md` (gate statuses updated); `CHANGELOG.md` added.
