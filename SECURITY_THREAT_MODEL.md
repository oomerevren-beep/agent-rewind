# Security threat model

Version: 1.0 · reviewed 2026-12-17

## Security goals

1. Untrusted imported session data must not write outside `.rewind/` staging/store or the workspace during a later restore.
2. Invalid or incomplete data must be rejected before destructive workspace mutation or partial session installation.
3. A failed prune must not remove blobs that may still be referenced by any session.
4. Sensitive files explicitly excluded by built-in policy or workspace ignore rules must not be overwritten by restore.
5. A process interruption during restore should be recoverable on a later invocation while the OS and storage remain operational.

## Assets

- Workspace file contents, modes, and directory structure.
- Credential and configuration files that should not be captured or restored.
- Snapshot manifests, run metadata, logs, and content-addressed blobs.
- Integrity of backup/recovery data and the user's trust in previewed plans.

## Adversaries and assumptions

- A user may import a malicious or corrupted `.tar.gz` supplied by another person.
- An untrusted agent command may create files, symlinks, unusual names, or change files while capture is running.
- Local processes can race or tamper with workspace files. Advisory locks coordinate only agent-rewind commands that honor the lock; they do not freeze editors or arbitrary processes.
- The OS kernel and filesystem APIs are trusted. Power loss, kernel failure, broken storage that loses acknowledged writes, and a malicious privileged local user are out of scope.
- Secret detection by filename/content heuristics is incomplete. The user remains responsible for reviewing exports and their command/log contents.

## Trust boundaries and controls

### Bundle import

Input is untrusted. The importer enforces compressed, per-entry uncompressed, aggregate uncompressed, and entry-count limits; validates archive paths and expected entry namespaces; stages the archive under `.rewind/imports`; checks envelope/run/step consistency, manifest paths, and blob hashes; and commits only after validation. Import must reject duplicate normalized names and non-regular tar types. Staging is removed on failure.

Tests: `internal/cli/bundle_test.go` covers archive limits, traversal, backslashes, ignored/sensitive paths, missing/corrupt blobs, metadata mismatch, duplicate names, and rejection without partial installation. The recent size-limit, truncated-blob, duplicate-entry, and non-regular-type cases must be run in Go CI; local execution is currently unavailable in this environment.

Residual risk: a 1 GiB uncompressed upper bound is still substantial; disk exhaustion during the eventual commit phase may cause a partial store installation. Staging prevents validation failures from causing writes but is not a transactional filesystem commit across all blobs and run files. Verify cleanup/doctor recovery behavior for disk-full and forced termination during commit.

### Restore and workspace paths

Restore manifests are untrusted persisted data. Validation rejects traversal, absolute/nonportable names, backslashes, protected/sensitive paths, and file/child path collisions. Blob hashes are verified before mutation. Restore snapshots current state for automatic backup, writes a recovery journal, preflights live path shapes, avoids following symlinked parents, writes files atomically, and records mutation checkpoints for recovery tests.

Tests: `internal/snapshot/snapshot_test.go` covers traversal, symlinked parents, symlink replacement, protected/ignored paths, directory/file transitions, mode/mtime, and conflicting file/child paths. `internal/cli/restore_journal_test.go` covers interrupted restore boundaries and recovery. `tests/integration_test.go` exercises rewind and undo via backup.

Residual risk: non-cooperating writers can change paths between preflight and mutation (TOCTOU); advisory lock is not a sandbox. Process-kill recovery is not power-failure durability. Platform-specific replace/permission semantics need CI coverage on Linux, macOS, and Windows.

### Prune

Prune can delete runs and unreferenced blobs. It holds the workspace lock, scans references before deletion, and fails closed on unreadable or inconsistent run data. Dry-run is available.

Tests: `internal/cli/prune_test.go` covers dry-run/real pruning, retention, lock conflicts, corrupt step/run records, missing run metadata, and run-directory/metadata ID mismatch.

Residual risk: filesystem errors during deletion can leave a partially pruned store (expected to remain consistent if reference analysis succeeded); arbitrary external edits are not locked. Keep fail-closed behavior for every new metadata format.

### Symlinks and path portability

Capture uses regular file operations and path checks; restore validates manifest paths and symlink-sensitive target shapes. Windows reserved names and backslash separators are explicitly considered. Tests create symlinks where supported and skip or fail based on platform capability.

Residual risk: symlink creation permissions differ (notably Windows developer-mode/privilege requirements); CI must run the tests on all supported platforms. Review all new filesystem calls for path resolution and link-following behavior.

## Required verification matrix

For every security-sensitive change, run:

```sh
gofmt -w internal/cli/bundle.go internal/cli/bundle_test.go internal/snapshot/snapshot_test.go
go test ./...
go vet ./...
go test -race ./... # where supported by the target platform
```

GitHub Actions must pass Vet, Build, unit tests, and end-to-end tests on Ubuntu, macOS, and Windows. The race test is an additional local/CI check; add a dedicated CI job if required by the project policy. Record any platform-specific skip with rationale, never as an unexamined blanket skip.

## Known limitations

- Current local environment does not include Go, so newly added tests have not been executed here.
- The latest successful three-platform run available during this audit applies to base commit `5024fc4`, not the working tree patch.
- Content secret scanning is heuristic, not a guarantee that secrets are absent.
- Locks protect only cooperating processes; they do not stop arbitrary workspace writers.
- Restore recovery covers process interruption while OS/storage remain running, not power loss or hardware failure.
