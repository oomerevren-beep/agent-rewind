# Codex for Open Source — evidence draft

Updated 19 December 2026. Recheck links and counts before submitting.

## Project and maintainer

[Agent Rewind](https://github.com/oomerevren-beep/agent-rewind) is an MIT-licensed
Go CLI for recording workspace checkpoints while a coding-agent command runs.
Users can inspect a restore plan, restore a recorded file state, or start a new
command from a checkpoint. It does not restore an agent conversation. Polling
can miss changes made and reverted between captures.

The repository owner maintains the project, reviews changes, triages issues and
publishes releases. The [release history](https://github.com/oomerevren-beep/agent-rewind/releases)
and [CI runs](https://github.com/oomerevren-beep/agent-rewind/actions) document
maintenance. The latest tagged release at this snapshot is v0.2.2.

## Evidence to cite

- [v0.2.2](https://github.com/oomerevren-beep/agent-rewind/releases/tag/v0.2.2)
  includes the hash-first storage improvement and CLI documentation updates.
- [Guided exercise](../docs/TRY-IT.md) and
  [trial feedback form](https://github.com/oomerevren-beep/agent-rewind/issues/new?template=field-report.yml)
  make it possible to report setup and restore problems.
- [Real-agent guide](../docs/AGENT-TRIALS.md) records a successful Codex CLI
  0.177.1 Windows edit, checkpoint preview and restore. Claude Code 2.1.353
  could not complete the edit because it was not signed in.
- [Issue #22](https://github.com/oomerevren-beep/agent-rewind/issues/22)
  documents a maintainer-observed Windows approval failure and the guide update.
- [Outreach comment](https://github.com/openai/codex/discussions/9618#discussioncomment-20545611)
  invites interested Codex users to try the file-recovery workflow.

## Adoption and limitations

Confirmed independent trials, repeat users and external-feedback fixes are each
**0** at this snapshot. Outreach and maintainer tests are not adoption evidence.
See the [trial log](field-trials.md) for updates. Link actual reports and fixes
when they arrive, with permission for any private feedback.

## Application decision

The [official program page](https://openai.com/form/codex-for-oss/) describes
rolling review of meaningful usage, ecosystem importance and maintenance. Current
maintenance evidence is concrete. Independent adoption remains unverified.
Reassess at the 1 January planning checkpoint; acceptance is uncertain.
