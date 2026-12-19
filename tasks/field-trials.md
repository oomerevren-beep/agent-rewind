# Field trials and maintenance evidence

Snapshot from 19 December 2026. Recheck linked pages before using this in an
application. Counts below include only independently reported runs.

## Evidence

| Signal | Status |
|---|---|
| Independent trials | 0 confirmed |
| Reports of repeat use | 0 confirmed |
| Fixes based on external trial feedback | 0 confirmed |
| Guided exercise | [Try it](../docs/TRY-IT.md), tested locally on Windows with PowerShell and Git Bash |
| Maintenance | [v0.2.2 release](https://github.com/oomerevren-beep/agent-rewind/releases/tag/v0.2.2), [CI](https://github.com/oomerevren-beep/agent-rewind/actions) |
| Feedback channel | [Trial report](https://github.com/oomerevren-beep/agent-rewind/issues/new?template=field-report.yml), [discussion #21](https://github.com/oomerevren-beep/agent-rewind/discussions/21) |

A post, directory listing, clone, or maintainer's own test does not count as an
independent trial. Record a trial only when an external developer reports running
the tool. Keep private messages and identifying information out of this file
unless the person has agreed to publication.

## Trial log

No confirmed reports yet. For each report record the date, public link or a
consented anonymous summary, version, outcome, and any follow-up issue or fix.

## Issue priorities

1. [#16](https://github.com/oomerevren-beep/agent-rewind/issues/16) — add
   deterministic permission-error coverage. A failed capture must never look like
   a deletion. Prefer a narrow test seam where feasible.
2. [#14](https://github.com/oomerevren-beep/agent-rewind/issues/14) — shell
   completions improve everyday use. Keep the static scripts within the existing
   exit-status contract.
3. [#15](https://github.com/oomerevren-beep/agent-rewind/issues/15) — PTY research
   is useful for interactive agents and needs platform-specific investigation.
   Keep implementation deferred until the tradeoffs are understood.

These are maintenance priorities, not external bug reports.

## Channels and follow-up

- [DEV article](https://dev.to/oomerevren/how-to-preview-a-coding-agents-workspace-restore-2283)
  is published. Respond to substantive questions if they arrive.
- [ChatGPTCoding weekly thread](https://www.reddit.com/r/ChatGPTCoding/comments/1ykj90m/comment/19ucvzfsokqps/)
  was visible on review. The thread asks for free projects and replies to
  feedback. Use the current weekly thread for future sharing and check its rules.
- [SideProject post](https://www.reddit.com/r/SideProject/comments/1yomhba/agentrewind_local_checkpoints_for_coding_agents/)
  was removed by Reddit's filters on review. Do not count it as visible or
  repost to evade the filter.
- [Show HN guidelines](https://news.ycombinator.com/showhn.html) favor a usable
  project and discourage soliciting votes or comments. Earlier submission was
  restricted; wait for normal posting eligibility.
- [golang-nuts](https://groups.google.com/g/golang-nuts) is moderated. The
  announcement's visibility remains unverified. Check the archive before any
  follow-up and avoid duplicate announcements.
- [ToolIndex #310](https://github.com/OpenRootdev/toolindex/issues/310) received
  a request for a listing PR. Review the contribution requirements before
  proceeding; no listing or independent trial is confirmed.
- [Codex discussion #9618](https://github.com/openai/codex/discussions/9618#discussioncomment-20545611)
  received a maintainer comment inviting interested developers to try the
  guided restore exercise. No trial response is confirmed yet.
- [Issue #22](https://github.com/oomerevren-beep/agent-rewind/issues/22) records
  a Windows Codex approval failure observed in a maintainer trial. The updated
  guide explains the verified workaround and how to check the recorded edit.

## Agent verification

The [real-agent guide](../docs/AGENT-TRIALS.md) includes a reproducible local
exercise. Codex CLI 0.177.1 on Windows recorded `~calc.py` at `r1s2` and restored
the baseline. Claude Code 2.1.353 returned `Not logged in`; its edit and restore
remain unverified. These are maintainer tests and do not count as external trials.

## Application evidence

The [OpenAI program page](https://openai.com/form/codex-for-oss/) describes
rolling review of usage, ecosystem importance, and maintenance activity. Link
releases, reviewed changes and genuine usage reports. The 1 January checkpoint
is our planning date. No acceptance or minimum trial count is guaranteed.
