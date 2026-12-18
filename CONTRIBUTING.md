# Contributing to agent-rewind

Thanks for helping build the time machine for coding agents.

## Setup

```sh
git clone https://github.com/oomerevren-beep/agent-rewind
cd agent-rewind
# Build locally (output name matches platform):
#   Windows: go build -o agent-rewind.exe .
#   macOS/Linux: go build -o agent-rewind .
# Or install globally:
go install .    # installs as `agent-rewind` (or `agent-rewind.exe` on Windows)
go test ./...   # unit tests + end-to-end scenario
```

Requirements: Go 1.26+ (matches `go.mod`; CI runs the latest stable plus a minimum-Go job from `go.mod`). No other dependencies at
runtime; the binary is self-contained.

## Workflow

1. Branch from `main`: `git checkout -b feat/short-name`.
2. Write or update tests first for behavior changes
   (`internal/*/*_test.go`, end-to-end in `tests/integration_test.go`).
3. Keep changes focused; follow `gofmt`, keep `go vet ./...` clean.
4. Run the full suite: `go test ./...` — must be green (including the
   fake-agent end-to-end test under `testdata/fakeagent`).
5. Open a PR describing what changed, why, and how you verified it
   (paste `go test` output when relevant).

## Project layout

- `main.go` — entry point (thin).
- `internal/store` — content-addressable blob store (SHA-256).
- `internal/snapshot` — tree capture, diff, restore.
- `internal/session` — runs/steps persistence under `.rewind/runs/`.
- `internal/cli` — commands: run wrapper, list/timeline/show/goto/fork,
  TUI (`ui`), bundle export/import, doctor.
- `tests/` — end-to-end tests driving the built binary.
- `testdata/fakeagent` — a fake "coding agent" used by tests and the demo.

## Ground rules

- No secrets, tokens, or credentials in code, tests, or fixtures — ever.
- Bundle/restore paths must stay inside the workspace (see
  `snapshot.ValidatePath`); treat manifests and bundles as untrusted input.
- Prefer small, tested changes over clever ones.
