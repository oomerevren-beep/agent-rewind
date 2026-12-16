# FVP readiness

This branch prepares the core rewind, review, and sharing flows for a functionally complete product. It is a release candidate checklist, not a claim that `v1.0` is ready to publish.

## Prepared in this branch

- `rewind plan <step>` and `--dry-run` show the paths a restore would remove, replace, and revive. The actual restore refuses to proceed if the workspace changed after the plan was shown.
- Restores validate paths and blobs before modifying the workspace, write files through sibling temporary files, and keep a durable journal. If a restore process is interrupted, the next normal rewind command rolls the workspace back to its saved pre-restore manifest under the ignore rules recorded with that manifest, even if the interrupted restore changed `.gitignore`.
- Replacing an existing file uses the platform's replace operation on Windows, where ordinary rename does not overwrite an existing destination. Manifest paths reject traversal, alternate-stream syntax, reserved device names, and names that cannot be represented consistently on Windows.
- Restore handles file-to-directory and directory-to-file transitions when the affected tree contains only tracked files. It fails closed when ignored, untracked, symlinked, or special files would be displaced.
- A capture fails as a whole when an entry cannot be read or a file's identity, size, mode, or mtime changes during hashing. The recorder discards that polling result rather than recording an incomplete tree as a deletion. A writer that changes bytes while preserving all those fields can still race the read.
- `rewind diff <from> <to>` compares file paths between recorded steps.
- Export can include a full run, a step range, or one step; omit the terminal log; redact the command; and exclude paths. Excluded paths carry preservation rules so restoring a partial bundle does not delete matching local files.
- Root `.gitignore` and `.rewindignore` support ordered negation, directory rules, and `**` path segments. Each snapshot retains the ignore rules active at capture time so restores and imported bundles preserve those paths even when the receiving workspace uses different rules. Protected credential paths remain excluded regardless of negation.
- Export rejects invalid exclusion patterns before writing a bundle, so it cannot create a partial bundle that its own importer would refuse.
- Bundle import checks that the staged run command matches the envelope command.
- Release binaries report the version from the pushed tag.

## Required before calling it an FVP release

1. Run the existing unit and end-to-end suites and require the GitHub Actions matrix to pass on Windows, macOS, and Linux. This review branch has been formatted, vetted, built, and cross-compiled; the test suites have not been run here.
2. Add regression coverage for restore interruption/recovery, path type transitions, capture changes during hashing, ignore negation, filtered exports, preserve-on-restore, command redaction, and bundle metadata mismatch.
3. Exercise restore interruption at each mutation boundary on all three operating systems, including replacement of existing files on Windows.
4. Decide whether to adopt a mature ignore-rule library or implement nested `.gitignore` files and the remaining Git ignore edge cases. Current support is limited to root-level ignore files.
5. Measure capture and export on large workspaces, set practical limits, and document the expected disk-space profile.
6. Decide the first native agent integrations and PTY scope. The command wrapper remains agent-agnostic; hooks and PTY support are not part of this branch.
7. Add signed release artifacts and build provenance if the release is intended for broad distribution. Current binaries have SHA-256 sidecar files but are not signed.
8. Keep credential scanning described as a heuristic. It can miss private or novel token formats and is not a data-loss-prevention system.

## Release decision

Do not tag the FVP release until items 1–3 are complete. Items 4–8 need explicit product decisions and should be reflected in the release notes and support expectations.
