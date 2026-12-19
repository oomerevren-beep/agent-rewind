# Snapshot performance baseline protocol

Date: 2026-12-19. A numeric baseline was measured on 2026-12-19 (table below; Go 1.26.4). This file defines repeatable representative profiles and records actual measurements rather than inventing numbers. Earlier single-run figures quoted in reviews are superseded by the ≥3-run medians below.

## Run commands

Use a clean machine, Go version matching `go.mod` (Go 1.26.0+), local SSD, and no competing I/O. Run each command at least three times; retain raw output and record OS/CPU/filesystem/Go version.

```sh
go test ./internal/snapshot -run '^$' -bench '^BenchmarkCaptureProfiles$' -benchmem -count=3 | tee benchmark.txt
```

(`BenchmarkCaptureProfiles` is the only capture benchmark in the package; an earlier revision of this protocol also listed a `BenchmarkCapture` command that matches nothing.)

`BenchmarkCaptureProfiles` seeds the content-addressed store before timing. It reports `ns/op`, `B/op`, `allocs/op`, throughput (`MB/s`), final store bytes, and store growth per timed capture. Profiles: 1000 x 4 KiB files, 10 x 1 MiB files, 100 x 64 KiB files, and 256 x 256 KiB (64 MiB) files. They model metadata-heavy, large-file, mixed, and larger steady-state polling workloads. This is snapshot capture latency, not the full `run` command's scheduler/ticker latency. The CLI interval is a requested polling cadence; actual cadence can be longer than capture duration.

## Baseline results

Measured 2026-12-19, `-count=3`, values are medians of the three runs (ns/op ranges in parentheses). Machine: Windows (NT 10.0.26300) amd64, 12th Gen Intel Core i5-12450HX, Go 1.26.4, local disk on a shared developer machine — not a dedicated benchmark runner.

| Profile | ns/op (median, range) | MB/s | B/op | allocs/op | store bytes | store growth B/op | Machine / Go |
|---|---|---:|---:|---:|---:|---:|---|
| 1000 x 4 KiB | 2.93 s (2.38–3.30 s) | 1.40 | 38,273,992 | 45,761 | 4,096,000 | 0 | Win/amd64 i5-12450HX, Go 1.26.4 |
| 10 x 1 MiB | 95.3 ms (59.0–304 ms) | 110.03 | 396,026 | 584 | 10,485,760 | 0 | same |
| 100 x 64 KiB | 858 ms (667 ms–4.08 s) | 7.64 | 3,871,826 | 4,764 | 6,553,600 | 0 | same |
| 256 x 256 KiB | 1.65 s (1.20–2.44 s) | 40.72 | 9,848,936 | 11,826 | 67,108,864 | 0 | same |

Baseline run notes (2026-12-19):

- Run-to-run spread on this shared host is large (e.g. mixed profile 0.67–4.08 s). Treat these medians as an order-of-magnitude baseline; reproduce on a quiet host before gating regressions on wall-clock. Raw output of this run was retained with the working notes (`agent-rewind-benchmark-20261219.txt`); re-running the command above reproduces the protocol.
- The many-small median capture (~2.9 s) exceeds the default 1 s poll interval: with many-file trees the effective cadence is capture-bound, and `--interval` is a requested minimum cadence, not a guaranteed one.
- Allocation profile is dominated by per-file overhead on many-small trees (~38 MB/op and ~45.8k allocs/op for 4 MiB of file data). This was consistent with the per-file temporary write in `PutFile` before deduplication; the hash-first fast path below removes the spool write for already-stored content. These benchmarks measure wall time + allocations only; a CPU vs disk-I/O split has not been measured directly.
- Store growth is 0 B/op in every profile: re-capturing an unchanged, already-seeded tree adds nothing to the content-addressed store.

## After the hash-first fast path (2026-12-19, same host/protocol)

`store.PutFile` now hashes first and returns immediately when the blob already exists, skipping the temp-file spool on steady-state re-captures (the miss path still spool-copies and stores under the copied stream's hash — see the invariant test `TestPutFileHashMatchesStoredBytesUnderConcurrentEdit`). Re-measured `-count=3` on the same machine (Windows/amd64, i5-12450HX, Go 1.26.4); medians vs the baseline above:

| Profile | Before (median) | After (median, range) | After MB/s | After allocs/op | Store growth |
|---|---:|---:|---:|---:|---:|
| 1000 x 4 KiB | 2.93 s | 1.19 s (0.84–2.29 s) | 3.46 | 29,709 | 0 |
| 10 x 1 MiB | 95.3 ms | 19.9 ms (19.9–33.4 ms) | 526.20 | 423 | 0 |
| 100 x 64 KiB | 858 ms | 79.3 ms (74.4–116 ms) | 82.68 | 3,156 | 0 |
| 256 x 256 KiB | 1.65 s | 272 ms (236–280 ms) | 246.86 | 7,713 | 0 |

Steady-state capture is roughly 2.5–11× faster by median on this host, with the largest gains where temp-file writes dominated. Caveats unchanged: this is a shared developer machine (before/after runs were hours apart under different load, and the many-small after-run still shows a 2.29 s outlier), so treat the ratios as directional, not a controlled A/B. Correctness guards: `TestCaptureDetectsSameSizeSameMtimeChange` (detection is not traded away) and `TestPutFileHashMatchesStoredBytesUnderConcurrentEdit` (returned hash always matches stored bytes) both pass. Hashing every file on every capture remains the deliberate design (see the `Capture` doc comment); this change only removes spool writes for content already in the store. Raw output retained with the working notes (`agent-rewind-benchmark-after-20261219.txt`).

## Regression comparison

Compare like-for-like on the same host and Go version. Preserve raw benchmark outputs. Investigate a repeatable >10% regression in median latency or allocations; do not fail a build on noisy wall-clock numbers without a controlled runner. Store growth should be zero for unchanged seeded captures; nonzero growth is a correctness/behavior investigation. `go test -benchmem` includes allocations but not peak resident memory; measure RSS separately on a controlled runner if memory budget is required.

No optimization is proposed by this baseline. Current `PutFile` streams through a temporary file on every capture before deduplication, so the profile results will show whether repeated temporary writes dominate.

## Error-path coverage and limits

- **Concurrent file mutation:** `TestCaptureRejectsFileChangedDuringHash` deterministically changes a file after hashing and expects capture failure. `TestPutFileHashMatchesStoredBytesUnderConcurrentEdit` stress-checks that returned hashes correspond to stored bytes.
- **Store unavailable / write failure:** `TestExecuteRunSurfacesFinalSnapshotFailure` sabotages the store during a child process and asserts final capture errors are surfaced. `TestExecuteRunWarnsAndMarksIncompleteOnPollCaptureFailure` and `TestExecuteRunWarnsAndMarksIncompleteOnPollSaveFailure` sabotage the store / run record mid-run and assert visible stderr warnings, recovery reporting, continuation of recording, and the persisted `Incomplete` flag on the run. These simulate write-path failures but not an actual disk-full filesystem.
- **Disk full:** no deterministic cross-platform disk-full test exists. Filling the host disk is unsafe and unreliable. A future change should introduce a narrow injectable filesystem/writer seam in the store and test short-write/ENOSPC propagation without affecting production paths.
- **Permission errors:** root/admin test runners can bypass chmod-based denial, and Windows ACL setup differs. Existing error paths propagate filesystem failures, but deterministic permission-denial coverage remains a platform-specific follow-up (use an unprivileged CI user or an injectable open/write seam).
- **Cancellation:** `ExecuteRun` currently waits for the wrapped child using `exec.Command`; it has no context/cancellation API of its own. OS signal/child termination behavior needs an explicit product contract before a cancellation test can be specified. Do not claim graceful cancellation support.

These known gaps are explicit; benchmark/test work should not hide them behind flaky resource exhaustion or privilege-dependent tests.
