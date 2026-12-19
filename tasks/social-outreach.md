# Social outreach — 19 December 2026

## Channel status

| Channel | Status | Evidence |
|---|---|---|
| DEV Community | Published | [How to preview a coding agent’s workspace restore](https://dev.to/oomerevren/how-to-preview-a-coding-agents-workspace-restore-2283) |
| GitHub Discussions | Published | [How should checkpoint previews explain changes missed between polls?](https://github.com/oomerevren-beep/agent-rewind/discussions/21) |
| Google Groups / golang-nuts | Submitted, publication unverified | Sent an `[ANN]` post from the requested Google account. The group search did not yet show it. The group says first posts may take up to 24 hours for moderation. [Group](https://groups.google.com/g/golang-nuts) |
| Reddit | See review below | The new-account flow reached reCAPTCHA. |
| YouTube | Published | [Agent Rewind Short](https://youtube.com/shorts/crZWIqorWIk) |
| Instagram | Published | [Agent Rewind Reel](https://www.instagram.com/agentrewind_cli/reel/DhIdFOBRDpP/) |
| TikTok | Cancelled | Login was rate-limited. No video was published; the maintainer cancelled further attempts. |

These posts do not establish independent trials. Count a trial only after a developer reports running the tool. Avoid resubmitting the group announcement while moderation is pending.

On review, the [SideProject post](https://www.reddit.com/r/SideProject/comments/1yomhba/agentrewind_local_checkpoints_for_coding_agents/)
was removed by Reddit's filters. The [ChatGPTCoding weekly comment](https://www.reddit.com/r/ChatGPTCoding/comments/1ykj90m/comment/19ucvzfsokqps/)
was visible. Do not repost to bypass the filter.

## Reddit draft

Suggested title for a community that permits project sharing

> I built a local checkpoint and restore CLI for coding agents

Body

> I maintain agent-rewind, a Go CLI that records workspace snapshots while an agent runs. You can preview a restore plan and fork a new command from a recorded step.
>
> The local demo uses a fake agent and needs no API key. From a clone, run `./scripts/demo.sh` or on Windows `powershell -File scripts/demo.ps1`.
>
> One limitation is that polling can miss changes written and reverted between polls. I'd appreciate feedback on whether the restore preview makes the consequences clear.
>
> https://github.com/oomerevren-beep/agent-rewind

## X draft

> Coding agent took a wrong turn? agent-rewind records local workspace checkpoints so you can preview a restore or fork from a saved step. MIT-licensed Go CLI. Demo: https://github.com/oomerevren-beep/agent-rewind

X was not selected as one of the four channels for this round. Its earlier signup attempt was blocked by email verification.
