# Security Policy

## Supported versions

`agent-rewind` is pre-1.0. Security fixes are applied to the **latest tagged release** only; please reproduce against the newest release before reporting.

| Version | Supported |
|---|---|
| Latest release (v0.2.x) | ✅ |
| Older releases | ❌ (please upgrade) |

## Reporting a vulnerability

Please report security issues privately through GitHub Private Vulnerability Reporting:

**https://github.com/oomerevren-beep/agent-rewind/security/advisories/new**

Please do not open a public issue for security problems.

Helpful details to include:

- Affected version or commit, and operating system
- Step-by-step reproduction (commands + files involved)
- The impact you observed (e.g. files written outside the workspace root, sensitive content captured into a bundle, restore/import behaving unsafely)
- A suggested fix, if you have one

## What to expect

This is a solo-maintained project, so responses are best-effort: expect an acknowledgement within about a week. Confirmed issues are fixed in a patch release, and we will coordinate disclosure timing with you. There is no bounty program.

## Scope notes

`agent-rewind` reads and writes workspace files and `.tar.gz` session bundles. Reports are especially welcome for:

- Path traversal or symlink escapes during restore or bundle import
- Writing outside the workspace root during restore/fork
- Sensitive files being captured into snapshots or exported bundles despite the exclusion rules
- Locking or recovery-journal bypasses that could lead to data loss or a corrupted workspace

Threats requiring an attacker who already has write access to the workspace or to `.rewind/` are generally out of scope: that is the same trust domain the tool itself operates in.
