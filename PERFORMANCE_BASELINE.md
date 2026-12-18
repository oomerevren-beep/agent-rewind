# Snapshot performance baseline protocol

Date: 2026-12-17. No numeric baseline is claimed yet: the current workspace has no Go toolchain, so benchmarks could not be executed. This file defines repeatable representative profiles and a place to record actual measurements rather than inventing numbers.

## Run commands

Use a clean machine, Go version matching `go.mod` (Go 1.24.2+), local SSD, and no competing I/O. Run each command at least three times; retain raw output and record OS/CPU/filesystem/Go version.

```sh
go test ./internal/snapshot -run '^$' -bench '^BenchmarkCaptureProfiles$' -benchmem -count=3 | tee benchmark.txt
go test ./internal/snapshot -run '^$' -bench '^BenchmarkCapture$' -benchmem -count=3 | tee -a benchmark.txt
```

`BenchmarkCaptureProfiles` seeds the content-addressed store before timing. It reports `ns/op`, `B/op`, `allocs/op`, throughput (`MB/s`), final store bytes, and store growth per timed capture. Profiles: 1000 x 4 KiB files, 10 x 1 MiB files, 100 x 64 KiB files, and 256 x 256 KiB (64 MiB) files. They model metadata-heavy, large-file, mixed, and larger steady-state polling workloads. This is snapshot capture latency, not the full `run` command's scheduler/ticker latency. The CLI interval is a requested polling cadence; actual cadence can be longer than capture duration.

## Baseline results

| Profile | ns/op | MB/s | B/op | allocs/op | store bytes | store growth B/op | Machine / Go |
|---|---:|---:|---:|---:|---:|---:|---|
| 1000 x 4 KiB | pending | pending | pending | pending | pending | pending | pending |
| 10 x 1 MiB | pending | pending | pending | pending | pending | pending | pending |
| 100 x 64 KiB | pending | pending | pending | pending | pending | pending | pending |
| 256 x 256 KiB | pending | pending | pending | pending | pending | pending | pending |

## Regression comparison

Compare like-for-like on the same host and Go version. Preserve raw benchmark outputs. Investigate a repeatable >10% regression in median latency or allocations; do not fail a build on noisy wall-clock numbers without a controlled runner. Store growth should be zero for unchanged seeded captures; nonzero growth is a correctness/behavior investigation. `go test -benchmem` includes allocations but not peak resident memory; measure RSS separately on a controlled runner if memory budget is required.

No optimization is proposed by this baseline. Current `PutFile` streams through a temporary file on every capture before deduplication, so the profile results will show whether repeated temporary writes dominate.

## Error-path coverage and limits

- **Concurrent file mutation:** `TestCaptureRejectsFileChangedDuringHash` deterministically changes a file after hashing and expects capture failure. `TestPutFileHashMatchesStoredBytesUnderConcurrentEdit` stress-checks that returned hashes correspond to stored bytes.
- **Store unavailable / write failure:** `TestExecuteRunSurfacesFinalSnapshotFailure` sabotages the store during a child process and asserts final capture errors are surfaced. This simulates a write-path failure but not an actual disk-full filesystem.
- **Disk full:** no deterministic cross-platform disk-full test exists. Filling the host disk is unsafe and unreliable. A future change should introduce a narrow injectable filesystem/writer seam in the store and test short-write/ENOSPC propagation without affecting production paths.
- **Permission errors:** root/admin test runners can bypass chmod-based denial, and Windows ACL setup differs. Existing error paths propagate filesystem failures, but deterministic permission-denial coverage remains a platform-specific follow-up (use an unprivileged CI user or an injectable open/write seam).
- **Cancellation:** `ExecuteRun` currently waits for the wrapped child using `exec.Command`; it has no context/cancellation API of its own. OS signal/child termination behavior needs an explicit product contract before a cancellation test can be specified. Do not claim graceful cancellation support.

These known gaps are explicit; benchmark/test work should not hide them behind flaky resource exhaustion or privilege-dependent tests.
