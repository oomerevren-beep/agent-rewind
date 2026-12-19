# Outreach kit — Phase 3 (working doc, not user documentation)

Final send-ready texts for the channels in `tasks/plan.md` Phase 3.
Rules for every channel: no identical crossposts, no star-begging, answer
feedback with issues/fixes, never invent user numbers. Invitee names are
deliberately **not** stored in this repo file (privacy) — the personal
invite list lives with the user.

## Channel status (2026-12-19)

| Channel | Status | Evidence / next step |
|---|---|---|
| FindOpenSources | Check failed twice | [Submission](https://findopensources.com/submit/e79ff064d273e67c61ccf78d) — automated documentation check could not finish after one retry; no listing published. |
| Lists Open Source | Suggestion submitted | [Issue #71](https://github.com/Sofyan232/lists-opensource/issues/71) — suggested Runtime & Tooling. |
| Awesome CLI Coding Agents | Draft PR open | [PR #871](https://github.com/bradAGI/awesome-cli-coding-agents/pull/871) — proposed Agent infrastructure entry, pending maintainer review. |
| OpenSrc | Form checked | [Submission page](https://opensrc.studio/submit?repo=oomerevren-beep%2Fagent-rewind) estimated 55/100; its linked GitHub repository returned 404, so no issue was filed. |
| OpenCodex | Not submitted | The form requires a human confirmation. No confirmation was made. |
| Go Packages | Indexed v0.2.2 | [Package documentation](https://pkg.go.dev/github.com/oomerevren-beep/agent-rewind) — requested indexing through the official package page. |
| ToolIndex | Listing PR requested | [Submission #310](https://github.com/OpenRootdev/toolindex/issues/310#issuecomment-7867870517) received a request for a listing PR. Check the contribution requirements before proceeding. |
| DEV Community | Published | [Restore workflow article](https://dev.to/oomerevren/how-to-preview-a-coding-agents-workspace-restore-2283) |
| Google Groups / golang-nuts | Submitted, publication unverified | First-post moderation may take 24 hours. See `tasks/social-outreach.md`. |
| GitHub Discussions | Published | [Polling and restore preview discussion #21](https://github.com/oomerevren-beep/agent-rewind/discussions/21) |
| Reddit (new account) | Draft only | Registration reached reCAPTCHA; the existing browser account uses a different email. See `tasks/social-outreach.md`. |
| r/SideProject | Removed by Reddit filters | [Project post](https://www.reddit.com/r/SideProject/comments/1yomhba/agentrewind_local_checkpoints_for_coding_agents/) — do not repost to evade filtering. |
| r/ChatGPTCoding | Published 2026-12-19 | [Weekly Project Feedback comment](https://www.reddit.com/r/ChatGPTCoding/comments/1ykj90m/comment/19ucvzfsokqps/) — requested a demo and feedback on the restore preview. |
| GitHub Discussions (own repo) | ✅ Published | Enabled + "Show and tell" post: https://github.com/oomerevren-beep/agent-rewind/discussions/12 |
| awesome-codex-cli (RoggeOhta) listing | ⏳ PR open | https://github.com/RoggeOhta/awesome-codex-cli/pull/825 — maintainer decision pending |
| awesome-claude-code (hesreallyhim) | 📅 Eligible 2026-12-30 | Ground rule: ≥14 days since first commit (2026-12-16) + active dev, or ≥100 stars. Submissions are **human-only via web UI form** (no PR, no gh CLI) — user submits on/after 2026-12-30 using the description draft below |
| Hacker News (Show HN) | Account created, posting restricted | Account `oomerevren` created 2026-12-19 via headed browser. Show HN is temporarily restricted for new accounts (showlim notice) and plain link submission was rejected for the new account ("isn't able to submit this site"). Submit later once the account is established — do not force it. Text below |
| Reddit (r/ClaudeAI, r/golang) | Earlier signup blocked | Earlier signup hit reCAPTCHA and Google rejection. An existing Reddit session was later available for the two contributions above. |
| X | Blocked (needs Gmail access) | Email signup needs a verification code from Gmail; Google sign-in rejects this automation. Needs own session |
| Personal invites (10–15) | Templates ready, sending blocked | Gmail sending hits the same Google automation rejection, and the 10–15 person list is still with the maintainer. Templates below |

Description draft for awesome-claude-code form (one line, no sales pitch, per their style rules):
`Local checkpoint and recovery CLI for coding agents: snapshots the workspace during a run so earlier states can be previewed, restored, or forked with a different command.`

## Hacker News (Show HN)

Title: `Show HN: agent-rewind – local checkpoints and rewind for coding agents`

Body:
> I built agent-rewind, a local checkpoint and recovery CLI for coding agents.
>
> It captures workspace snapshots while a CLI agent runs, lets you preview and restore earlier states, and supports starting a new run from a checkpoint. It works without Git commits and runs locally. The project is MIT licensed.
>
> 48s demo (record → plan → rewind → fork): https://github.com/oomerevren-beep/agent-rewind (demo at the top of the README)
>
> I'm looking for feedback from developers who use Codex, Claude Code, or other coding agents — especially where the restore workflow feels confusing or misses a need. Verified end-to-end with `codex exec` and `opencode run` (forms in QUICKSTART.md).

## Reddit

r/ClaudeAI / r/codex (participate in comments; do not spam-identical crosspost):
Title: `I built a local checkpoint/rewind tool for coding agents (demo inside)`
Body: same core text as HN body, first line adjusted: "Sharing a small tool I built..." + demo link. Ask one genuine question: "How do you currently recover when an agent breaks the tree mid-run?"

r/golang (Go angle):
Title: `agent-rewind: a zero-dependency Go CLI for checkpointing coding-agent runs`
Body: "Single static Go binary, no cgo. It polls the workspace while a wrapped command runs, stores blobs content-addressed (SHA-256), and restores/forks from any recorded step with a preview plan and auto-backup. Demo + measured capture baseline in the repo. Feedback on the polling-vs-watch tradeoffs very welcome."

## X

Single post:
> I built agent-rewind: local checkpoints for coding agents. Record a run, preview a restore plan, rewind to the last good step, fork with a different command. No Git commits, runs locally, MIT. 48s demo: https://github.com/oomerevren-beep/agent-rewind

Thread (optional follow-up posts):
> 2/ Verified wrapped: `agent-rewind run -- codex exec ...` and `opencode run ...` — any CLI works; script/headless modes recommended since stdout is piped.
> 3/ Honest limits: polling can miss changes between polls; recording failures now warn and mark the run incomplete instead of passing silently. Looking for feedback from Codex/Claude Code users.

## Discord (only in channels that allow sharing/self-promo)

> Sharing a small tool I built: agent-rewind — local checkpoints for coding agents. It snapshots your workspace while an agent runs so you can preview + restore earlier steps, or fork from one with a different command. 48s demo: https://github.com/oomerevren-beep/agent-rewind — feedback welcome, especially on where the restore flow confuses.

## Personal invite templates

DM (short):
> Hi [name] — I built agent-rewind, a local checkpoint/rewind CLI for coding agents (record a run, preview + restore any step, fork with a different command; no Git commits needed). 48s demo at the top of the README: https://github.com/oomerevren-beep/agent-rewind
> Would you try it on a real task and tell me where it breaks or confuses? Headless forms for Codex/OpenCode are in QUICKSTART. Happy to fix what you hit.

Email:
Subject: `Quick ask: try a checkpoint tool for coding agents?`
Body:
> Hi [name],
>
> I released agent-rewind (v0.2.x, MIT), a local CLI that snapshots your workspace while a coding agent runs, so you can preview a restore plan and rewind or fork from any recorded step — no commits needed. Demo (48s) and verified Codex/OpenCode commands: https://github.com/oomerevren-beep/agent-rewind
>
> If you have 10 minutes, I'd value a try on a real task and your notes on where the flow is unclear or missing. Issues welcome; I'll respond and fix.
>
> Thanks,
> [user]

One follow-up (max one, after ~5 days, only if no reply):
> Quick bump on the agent-rewind note above — still happy to take any quick impressions, critical ones included.

## Tracking

- GitHub Insights baseline recorded in `tasks/plan.md` Evidence (19 Dec): views 17 (5 uniques), clones 397 (121 uniques — pre-outreach, likely CI/evaluation traffic, not users), referrers: github.com only.
- After each send: log date + channel + text version here, and record resulting views/clones/referrers + any replies/issues in the plan Evidence. Clones alone are not active users.
- Independent trials target: 5–10 (plan §7). Count a "trial" when someone outside this project reports running it (issue, discussion reply, or direct message confirmed by the user).
