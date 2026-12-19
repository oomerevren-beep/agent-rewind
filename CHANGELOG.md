# Changelog

All notable changes to agent-rewind are documented here.
Format follows [Keep a Changelog](https://keepachangelog.com/) loosely.
Bundle format versions and compatibility guarantees are in
[RELEASE_AND_COMPATIBILITY.md](RELEASE_AND_COMPATIBILITY.md).

## v0.2.2

### Fixed

- Commands that cannot be started (e.g. executable not found) are now
  reported as launch failures (the CLI exits 2, per the documented exit
  contract; the attempt is recorded with exit code 127) instead of being
  disguised as a completed run with exit 1. `fork` additionally states
  that the workspace remains restored to the fork step and that the
  pre-fork state is preserved in the auto-backup run.
- `--help` examples now show fork addresses as `r1s2`: bare step numbers
  address the latest run, which after a restore is the auto-backup run,
  so the old `fork 2` example failed when followed literally.

### Performance

- Steady-state snapshot capture is faster: `PutFile` hashes first and
  skips the temporary-file spool when the blob is already stored (the
  common polling case). Same-host `-count=3` medians: 1000×4 KiB
  2.93 s → 1.19 s, 100×64 KiB 858 ms → 79 ms, 256×256 KiB 1.65 s → 272 ms
  (see `PERFORMANCE_BASELINE.md`). Hashing every file on every capture is
  unchanged by design, and regression tests cover the same-size/
  same-mtime detection and stored-bytes invariants.

### Changed

- CLI help tagline aligned with the checkpoint positioning ("local
  checkpoints for coding agents").

## v0.2.1

### Fixed

- Recording failures are no longer silent: a failed poll-tick snapshot
  capture or per-step record save during `agent-rewind run` now warns on
  stderr (first failure of an episode, plus a recovery notice when
  recording resumes), marks the run `incomplete` in its persisted record,
  and repeats the warning in the final `done` line. Previously such
  failures were skipped without any signal, so a run could look complete
  while steps were missing.
- QUICKSTART fork example corrected: after a restore, the newest run is
  the automatic backup, so a bare step number addresses that run, not the
  original agent run. The guide now forks via the displayed `r<N>s<M>`
  address.

### Changed

- Documentation honesty pass: GitHub and README wording no longer claim
  every file change is recorded (polling can miss changes that begin and
  end between polls), and `PERFORMANCE_BASELINE.md` now carries measured
  numbers (Go 1.26.4, `-count=3` medians) instead of pending placeholders.

## v0.2.0

The FVP (First Viable Product) candidate: the core record → review →
preview/restore → fork → share flow completed and hardened.

### Added

- `agent-rewind diff <from> <to>` — compare any two recorded steps.
- `agent-rewind plan <step>` and `goto --dry-run` — restore previews
  (revive/restore/remove/mode-only + blocked paths) before anything changes.
- Interrupted-restore recovery: a synced journal (`restore-pending.json`)
  is written before restore mutations; the next command automatically
  rolls the workspace back to the pre-restore manifest. Process-kill
  boundary matrix covers delete-extras, temp-write, replace-before-chmod,
  both file↔directory directions, dir-cleanup, journal-removal, and
  interruption-during-recovery.
- OS advisory workspace lock (`flock` / `LockFileEx`) — released by the
  kernel on any process exit; no stale-lock deadlock.
- Staged atomic restore (sibling temp + atomic replace, fsynced journal),
  with checkpoint hooks used by the boundary tests.
- Export scoping: `--from/--to` step ranges, `--step-only`, `--no-log`,
  `--exclude <pattern>` (with preserve-on-restore semantics),
  `--redact-command`, `--redact-name`, and a scope summary printed before
  writing. Import validates envelope↔run.json command/name equality,
  step-manifest consistency, and referenced-blob completeness.
- Ignore matcher: negation, `**` segments, root anchoring, directory
  rules; snapshots record the ignore rules active at capture time and
  restores honor the recorded rules.
- CI: gofmt gate, staticcheck, govulncheck, minimum-Go job, CodeQL
  analysis; release workflow pins actions by SHA and produces Sigstore
  SLSA provenance attestations (SHA-256 sidecars included).
- Install scripts (`scripts/install.sh` / `scripts/install.ps1`) that
  download a release binary, verify its SHA-256 sidecar (and attestation
  when `gh` is available), and install it.

### Changed

- Minimum Go version raised to 1.26 (`golang.org/x/term` v0.49.0 and
  `golang.org/x/sys` v0.51.0 via Dependabot; `softprops/action-gh-release`
  updated to v3). Release workflow now runs `go vet` + unit tests before
  building artifacts.
- Help text, docs, and prompts now use the binary name `agent-rewind`
  (release assets were always named `agent-rewind-*`). If you scripted
  the old `rewind` name, alias or symlink the binary to `rewind`.
- Every command except `help`/`version` first recovers an interrupted
  restore if a journal is pending (this may modify the workspace before
  the requested command runs).

### Fixed

- Import now rejects bundles whose envelope command/name disagrees with
  `run.json` (previously only ID + non-empty command were checked).
- TUI escape-from-fork test corrected (value-receiver `Update` result).

### Security

- Restore/import reject protected paths (`.env`, key material, `.git/`,
  default-excluded directories) even from old or crafted manifests, any
  backslash-separated path, and paths the user's own ignore rules match.
- Prune fails closed: any unreadable or inconsistent session metadata
  (missing `run.json`, ID/directory mismatch, corrupt steps) aborts the
  prune without deleting anything.
- Credential-content heuristic warnings at export/doctor time (paths
  only — matched secrets are never printed).

## v0.1.2 — 2026-12-16

Hardening round 3: backslash path rejection on all platforms, user
ignore-rule gate at restore/import, broader credential-location
exclusions (`.aws`, `.ssh`, `.kube`, `.docker`, `credentials`, …),
name-based + content-pattern credential warnings.

## v0.1.1 — 2026-12-16

Hardening round 2: protected-path rejection in restore, fail-closed
prune with workspace lock and `--older-than` retention, single-pass
blob hashing (no hash/copy race), bundle import completeness checks.

## v0.1.0 — 2026-12-16

First release: record agent runs (`run`), timeline/show/list,
rewind/fork, interactive UI, shareable `.rewind` bundles
(`export`/`import`), `doctor`, content-addressable store.
