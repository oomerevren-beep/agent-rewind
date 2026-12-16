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

- `internal/store` 65.1% · `internal/snapshot` 81.8% · `internal/session` 68.6%
- `internal/cli` 0% by this metric: CLI behavior is covered by the binary-level
  end-to-end test (`tests/`), which statement coverage does not instrument.
  The interactive TUI path (real terminal) is compile/vet-verified and falls
  back to the tested line-based picker on non-TTY; a visual TTY test remains
  manual follow-up.

## Verification commands run

- `go test ./... -count=1` → all PASS (unit + e2e, ~18s)
- `go vet ./...` → clean · `gofmt -l .` → clean
- Cross-compile (release matrix): windows/amd64, linux/amd64, linux/arm64,
  darwin/amd64, darwin/arm64 → all built (~4 MB binaries)
- `scripts/demo.ps1` → exit 0 (record → timeline → rewind → fork → export → doctor)
