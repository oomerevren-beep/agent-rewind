# FVP Readiness Checklist

This branch prepares the core rewind, restore, review, and sharing flows for a functionally complete product candidate. It is a **release candidate checklist**, not a claim that `v1.0` is ready to publish. The FVP (First Viable Product) scope is deliberately narrower than the full roadmap.

---

## Scope Decisions

- **Root-level ignore files only — accepted for FVP**: `.gitignore` and `.rewindignore` at the workspace root, handled by the custom matcher. Ordered negation, directory rules (`dir/`), and `**` path segments are supported. Nested `.gitignore` files, escaped trailing spaces, and the full Git ignore edge-case matrix are **out of scope** for this FVP; no nested-file support is promised.
- **Agent-agnostic command wrapper**: `rewind run -- <cmd...>` captures stdout/stderr via pipes. PTY fidelity (interactive TUI rendering, raw terminal modes) is **explicitly deferred post-FVP**.
- **No native agent integrations — explicitly deferred post-FVP**: No Claude Code/Codex plugins, no MCP call capture. The wrapper remains agent-agnostic for FVP; integrations are a post-FVP roadmap item, not an FVP gate.
- **Content-addressable store with full manifests**: Each step stores the complete path→hash map plus the ignore rules active at capture time. Restores and bundle imports honor those recorded rules even when the receiving workspace uses different rules.
- **Restore with recovery journal**: Before mutating the workspace, `rewind` writes `restore-pending.json`, syncing the journal file contents before renaming the temp file into place. If the process is terminated while the operating system remains running, the next `rewind` command attempts to roll the workspace back to the saved manifest using its **recorded** ignore rules — even if the interrupted operation already changed `.gitignore` or `.rewindignore`. Directory metadata, backup blobs/run records, and all rename/remove operations are not synced in a transaction that guarantees recovery after power loss or an OS crash; **FVP claims process-termination recovery only, not power-loss durability**.
- **Workspace lock (OS advisory)**: runs, restores, imports and prune hold an OS advisory lock (`flock` on Unix, `LockFileEx` on Windows) on the persistent `.rewind/lock` file. The kernel releases it when the holder exits — however it exits, including being killed — so a leftover lock file never blocks the next command. Stale-plan detection is a point-in-time check taken under this lock and is scoped to **lock-cooperating processes**: arbitrary editors or other tools that ignore `.rewind/lock` can still write during a restore. The lock coordinates cooperating processes; it is not a freeze on other writers.
- **Windows-safe path validation**: Manifest paths reject traversal, alternate-stream syntax (`:`), reserved device names (`CON`, `PRN`, `AUX`, `NUL`, `COM1`–`COM9`, `LPT1`–`LPT9`), trailing dots/spaces, and characters invalid on Windows. File replacement uses a sibling temporary file + `ReplaceFile` semantics on Windows.
- **File↔Directory transitions**: Restore handles file-to-directory and directory-to-file transitions when the affected tree contains only tracked files. It fails closed when ignored, untracked, symlinked, or special files would be displaced.
- **Filtered bundles with preservation rules**: `--exclude` patterns omit paths from every exported snapshot and mark matching local files to be preserved during restore. `--redact-command` and `--redact-name` replace those metadata fields with `[redacted]` placeholders.
- **Credential scanning as a heuristic — accepted for FVP**: Export warns when sensitive-looking paths (`.env*`, `*.key`, `*.pem`, `id_rsa`, etc.) or known credential shapes appear in file contents, terminal output, the command, or the run name. Warnings name locations only; matched secret text is never printed. This is **not** a data-loss-prevention system and can miss private or novel token formats.
- **GitHub artifact attestations; no code signing for FVP**: Release workflows build binaries for Windows, Linux, macOS (amd64/arm64), generate SHA-256 sidecars, and produce Sigstore-signed SLSA provenance attestations via `actions/attest` (which creates a signed provenance attestation for each artifact). **No Authenticode/notarization code signing is included in FVP**; SHA-256 checksums plus Sigstore SLSA provenance are accepted instead. Verify a downloaded binary with:
  ```
  gh attestation verify <binary> --repo oomerevren-beep/agent-rewind
  ```

---

## Tested Restore Recovery (Killed Process Locally on Windows; Not Actual Power-Loss)

Restore interruption recovery is tested at two levels (both in `internal/cli/restore_journal_test.go`):

- `TestRecoverInterruptedRestoreUsesSavedIgnoreRules` constructs a journal representing a restore that had already replaced `.gitignore`, modified one file, and deleted another — then verifies that `recoverInterruptedRestore()` rolls back to the pre-restore manifest using the **ignore rules saved in that manifest**.
- `TestInterruptedRestoreRecoversAfterKilledLockHolder` (with helper `TestInterruptedRestoreKillHelper`) exercises an actual killed process: the helper runs separately, holds the workspace lock, writes the `applying` journal (its temp-file contents are synced before rename), applies a **representative staged partial mutation** (replaced `.gitignore`, modified and deleted files, and a new partial-restore file), signals readiness, and blocks. The parent verifies the lock, journal, and partial mutation, kills the helper, then runs the next ordinary command (`list`), which must obtain the released lock, recover to the pre-restore manifest using the saved ignore rules, and remove the journal and partial file. This demonstrates process-termination recovery only, not power-loss durability.
- The killed-lock-holder test passed locally on Windows and in GitHub CI on Windows, Linux, and macOS for implementation commit `690ea3e8a7072e07ad0f3f9565ab4c338a4e364e`. Subsequent branch pushes trigger the matrix again.
- Limits, stated precisely: this is **not a power-loss test** and makes no power-loss guarantee. It kills one helper at a staged partial state; it does **not** yet kill the real restore implementation at each mutation boundary. The explicit additional boundaries that must be covered before an FVP release are listed under **Required Before Calling It an FVP Release**.

---

## Known Limitations (Honest)

| Limitation | Status |
|------------|--------|
| Nested `.gitignore` files not supported | **Accepted for FVP**: root-only custom ignore matcher (no nested files); out of scope for FVP |
| PTY/terminal fidelity for interactive agents | **Explicitly deferred post-FVP** |
| Native agent integrations/hooks (Claude Code, Codex, MCP) | **Explicitly deferred post-FVP** |
| Interrupted-restore recovery after a killed lock holder | `TestInterruptedRestoreMutationBoundaries` kills a child process inside the **real** restore at each named boundary (after-delete-extras incl. read-only extra, after-temp-written, after-replace-before-chmod, both file↔directory directions at after-dir-cleanup, after-last-mutation-before-journal-removal, and during recovery), then asserts full rollback to the pre-restore manifest. Remaining uncheckpointed instants: per-file steps inside the delete/cleanup loops and the instant after journal removal |
| Recovery after power loss or OS crash | **Not guaranteed or tested**: journal contents are synced before rename, but directory metadata and the ordering of blobs, run records, workspace renames, and journal removal are not fully synced |
| Windows file-to-directory transition with read-only files | Tested in `TestRestoreReplacesReadOnlyDestination` and `TestRestoreRestoresReadOnlyTargetMode` (captured 0444 target restored content+mode); Linux/macOS pending GitHub CI |
| Stale-plan protection vs non-cooperating writers | Point-in-time check under the workspace lock; scoped to lock-cooperating processes — editors/tools ignoring `.rewind/lock` can still write mid-restore |
| Credential scan is a heuristic, not a guarantee | **Accepted for FVP** as a heuristic; documented in README and export warnings |
| No Authenticode/notarization code signing | **Accepted for FVP**: SHA-256 checksums + Sigstore SLSA provenance instead of code signing |
| Large-workspace performance (64 MiB benchmark) | Measured in this environment only; **hardware-dependent**, not a universal claim |
| `go test ./...` matrix on Windows/macOS/Linux in CI | Passed for implementation commit `690ea3e8a7072e07ad0f3f9565ab4c338a4e364e`; GitHub reruns the matrix on subsequent branch pushes |

---

## Benchmarks

- **Small workspace**: 100 files × 4 KiB (400 KiB total) — `BenchmarkCapture`
- **Large workspace (steady-state)**: 256 files × 256 KiB (**64 MiB total**) — `BenchmarkCapture64MiB`

The large-workspace benchmark **seeds the content store before timing**, so it measures steady-state polling. Note what steady state still costs: `PutFile` spools **every** captured file to a temporary file before the dedup check, so each poll pays read + temporary-write + hash per file; only repeat *permanent* blob storage is avoided. Results are **hardware-dependent** and reported from this development environment only. They are **not** a universal performance claim.

**Measured on this environment (Windows, 12th Gen Intel Core i5-12450HX, go1.26.4 windows/amd64):**

| Benchmark | Iterations | ns/op | Throughput | Allocs/op |
|-----------|------------|-------|------------|-----------|
| `BenchmarkCapture` | 20 | ~59.5 ms | ~6.7 MB/s | ~3.8 MB / 4,775 |
| `BenchmarkCapture64MiB` | 2 | ~608 ms | **~110 MB/s** | ~9.8 MB / 12,060 |

Run locally:
```bash
go test ./internal/snapshot/ -run '^$' -bench Capture -benchmem
```

---

## Disk-Space Profile

- **Store growth**: the content store grows with **unique file contents** (deduplicated blobs) **plus per-step manifests** and run metadata. Re-capturing unchanged content does not add permanent blob storage.
- **Capture transient cost**: each capture still **spools every file to a temporary file before the dedup check**, so transient temporary space and per-file read/write/hash I/O scale with the captured file sizes even when permanent store growth is zero (see the benchmark note above).
- **Export size**: an export holds the **selected unique blobs** (each referenced blob once) plus the selected step manifests and the terminal log unless `--no-log` is set, so bundle size tracks unique selected content (+ log), not per-reference duplicates.
- **Importer caps** (bundles are treated as untrusted): import rejects archives over **256 MiB compressed**, **512 MiB per entry** (uncompressed), **1 GiB total uncompressed**, or **20,000 entries**.

---

## Required Before Calling It an FVP Release

Only objective gates remain in this section:

1. **CI matrix passes on the current PR head on Windows, macOS, and Linux** — The implementation commit `690ea3e8a7072e07ad0f3f9565ab4c338a4e364e` passed the existing unit and end-to-end suites via GitHub Actions on all three platforms, **including `TestInterruptedRestoreRecoversAfterKilledLockHolder`**. This readiness-document follow-up must also remain green on the latest PR head before release.
   - Regression coverage verified by that CI run should include at least:
   - Restore interruption/recovery, simulated and killed-lock-holder (`TestRecoverInterruptedRestoreUsesSavedIgnoreRules`, `TestInterruptedRestoreRecoversAfterKilledLockHolder` / helper `TestInterruptedRestoreKillHelper`)
   - Path type transitions (`TestRestoreSupportsFileDirectoryTransitions`)
   - Capture changes during hashing (`TestCaptureRejectsFileChangedDuringHash`)
   - Ignore negation and root-anchored rules (`TestCaptureHonorsIgnoreNegationAndDirectoryRules`)
   - Filtered exports with preserve-on-restore (`TestExportFilteredBundleRedactsAndPreservesExcludedPaths`)
   - Command/name redaction (`TestExportFilteredBundleRedactsAndPreservesExcludedPaths`)
   - Bundle metadata mismatch (`TestImportRejectsRunCommandMismatch`, `TestImportRejectsRunNameMismatch`, `TestImportRejectsUnsafeStepChangePaths`)
   - Stale plan rejection (`TestRestoreWithBackupRejectsStalePlan`)
   - Plan preflight vs live ignore rules (`TestPlanPreflightRejectsLiveIgnoredTarget`)
   - Read-only (0444) target restore (`TestRestoreRestoresReadOnlyTargetMode`)
   - OS lock leftover file (`TestLockIgnoresLeftoverFileFromDeadProcess`)
   - Malformed export args (`TestExportRejectsMalformedArgs`)
   - Empty parent directory cleanup (`TestRestoreRemovesEmptyParentDirectories`)
   - Final snapshot failure surfaced (`TestExecuteRunSurfacesFinalSnapshotFailure`)
   - Child of ignored dir not re-included by negation alone (`TestIgnoredChildNotReincludableWhileParentIgnored`)
   - Non-portable path rejection (`TestValidatePathRejectsNonportableNames`)
2. **The restore process-kill boundary matrix is complete on all three OSes** — add and run real child-process interruption tests (or deterministic failpoints in the actual restore implementation) for: (a) after deletion of extra files, including a read-only extra; (b) between sibling-temp creation/write and atomic replacement, including a read-only target mode; (c) after empty-directory cleanup and file↔directory preparation; (d) after the last workspace mutation but before journal removal; and (e) interruption during recovery followed by a second recovery attempt. Each case must assert the restored manifest and journal/temp cleanup. Run on Windows, macOS, and Linux via CI. The current helper stages one partial state directly and does not close these gates. These tests address process termination only; they cannot establish power-loss durability.
   - **Status (2026-12-18): implemented and passing locally on Windows** — `TestInterruptedRestoreMutationBoundaries` (7 subtests in `internal/cli/restore_journal_test.go`, helper `TestRestoreBoundaryKillHelper`) kills the real restore at `restore-after-delete-extras`, `restore-after-temp-written`, `restore-after-replace-before-chmod` (new checkpoint between atomic replacement and final chmod), `restore-after-dir-cleanup` in **both** transition directions (`file-to-dir-cleanup`), `after-restore-before-journal-removal`, and `recovery-after-delete-extras`; each asserts workspace state at the checkpoint, lock held, journal present, then full rollback to the pre-restore manifest with no orphaned `.rewind-restore-*` temps. Remaining verification for this gate is the CI matrix on the final release head (gate 1). Process-termination only; power-loss durability remains explicitly unsupported.

**Resolved for FVP — not release gates:** root-only custom ignore matcher with no nested files is accepted for FVP; native integrations and PTY are explicitly deferred post-FVP; no Authenticode/notarization code signing is included for FVP (SHA-256 checksums + Sigstore SLSA provenance accepted); and credential scanning as a heuristic is accepted. The disk-space profile above is documented here rather than gated. Broader post-FVP roadmap work is intentionally excluded from this gating list.

---

## Release Decision

**Do not tag the FVP release until gates 1–2 above are complete** (the CI matrix passes on all three OSes, including the killed-lock-holder regression, and the enumerated process-kill boundary matrix passes on those OSes). Power-loss recovery remains explicitly unsupported for this FVP. The resolved FVP decisions above — root-only custom ignore matcher, deferred integrations/PTY, no Authenticode/notarization signing, and credential scan as an accepted heuristic — are scope decisions for release notes and support expectations, not additional release gates.

**Status (2026-12-18):** Gate 2's test matrix is implemented (7 boundary subtests, incl. both file↔directory directions and the replace-before-chmod checkpoint) and passes locally on Windows; gate 1 is the remaining release-time verification — the full CI matrix (unit + end-to-end + lint/vuln jobs) must be green on the exact head that gets tagged. Dependency-version decisions (Dependabot Go-module bumps and the resulting minimum Go version) must be recorded in the changelog before tagging.

---

## Local Verification Checklist (Completed in This Worktree)

- [x] `gofmt` on edited files only — no repo-wide gofmt; prior formatting-only churn in unrelated files reverted
- [x] `go vet ./...` — no issues
- [x] `go test ./... -count=1 -timeout 180s` — all unit and integration tests pass locally; GitHub CI matrix also passed on implementation commit `690ea3e8a7072e07ad0f3f9565ab4c338a4e364e`
- [x] Native build (binary written outside the worktree; `/dist/` and `/rewind-bin` gitignored, no build artifacts left in tree)
- [x] Cross-build: `windows/amd64`, `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64` — all succeed
- [x] `git diff --check` — no whitespace errors (LF/CRLF warnings only, no functional issues)
- [x] Release workflow: pinned action SHAs, attestation permissions (`id-token: write`, `attestations: write`, `artifact-metadata: write`), subject pattern `dist/agent-rewind-*`
- [x] Dependabot configured for `gomod` and `github-actions` weekly

---

## CI Requirements After Push

The following CI workflow passed on implementation commit `690ea3e8a7072e07ad0f3f9565ab4c338a4e364e`. GitHub runs it again after subsequent pushes; the current PR head must remain green before release:

1. **CI workflow** (`.github/workflows/ci.yml`) — matrix on `ubuntu-latest`, `windows-latest`, `macos-latest` with pinned `actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1` (v7.0.1) and `actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5` (v7.1.0), **including `TestInterruptedRestoreRecoversAfterKilledLockHolder`** (helper `TestInterruptedRestoreKillHelper`).
2. **Release workflow** (`.github/workflows/release.yml`) — on tag push `v*`, builds all 5 targets, generates SHA-256 sidecars, runs `actions/attest@v4` with `subject-path: dist/agent-rewind-*`, publishes via `softprops/action-gh-release@v2.6.2`.
3. **Dependabot** — weekly updates for Go modules and GitHub Actions.

No additional dependencies were added for workflow linting (actionlint not available in this environment).
