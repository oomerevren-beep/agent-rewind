# Release, compatibility, and CI policy

## Bundle format policy

- Bundle format identifier is `rewind-session/1` and is a compatibility contract, not the application version.
- Within `/1`, readers must continue accepting valid bundles emitted by earlier `/1` writers. Additive optional metadata is allowed only when old readers safely ignore it; required fields, path semantics, hashing, or security-policy changes that make old readers unsafe require a new format identifier.
- An importer must reject unknown format identifiers and malformed or unsafe content. It must never guess a newer format or partially trust it.
- A newer agent-rewind release should import supported older `/1` bundles. A future major format must document an explicit migration path; old binaries are not expected to read newer format versions.
- Tests should include golden `/1` bundles, round trips, unknown-format rejection, and migration fixtures whenever the schema changes. Never weaken validation to achieve compatibility.

## Release policy

- Publish only from version tags `vMAJOR.MINOR.PATCH`; never publish an untagged working tree as a stable release.
- Release builds use the Go version from `go.mod` (currently 1.26+), `CGO_ENABLED=0`, `-trimpath`, and explicit `GOOS/GOARCH`. Build outputs currently target Windows amd64, Linux amd64/arm64, and macOS amd64/arm64.
- Before compiling release artifacts, the release workflow runs `go vet ./...` and `go test ./...`.
- Each artifact has a SHA-256 sidecar, verified with `sha256sum -c`, and artifacts are GitHub-attested before publication.
- Rebuilding the same commit with the pinned toolchain and target should yield functionally identical binaries. Byte-for-byte reproducibility should be checked before claiming it; Go build metadata/VCS stamping and runner image changes may influence output and must be accounted for.
- Before expanding supported architectures or changing toolchain, run cross-platform CI and update install docs. Keep checksums adjacent to downloadable artifacts.

## CI branch policy

- Push CI runs on `main`, `arena/**`, `feat/**`, and `fix/**` branches. This explicitly covers Arena work branches and conventional feature/fix branches.
- Every pull request runs the same Linux/Windows/macOS matrix regardless of source branch.
- Other temporary branches are not push-triggered; open a PR to receive required matrix validation or add a durable prefix to `.github/workflows/ci.yml`.
- Each matrix job runs vet, build, unit tests, and end-to-end tests. Race testing remains a separate optional check and is not part of the current three-OS workflow.

## Module boundaries

- Bundle serialization/import validation helpers live in `internal/cli/bundle_validate.go`; command handling and archive I/O remain in `bundle.go`.
- Restore manifest/path/shape preflight helpers live in `internal/snapshot/restore_validate.go`; capture/diff/restore orchestration remains in `snapshot.go`.
- These are file-level package splits only: package APIs, types, serialized data, and runtime behavior are unchanged. Further extraction should be behavior-preserving and covered by the existing recovery/import suites.
