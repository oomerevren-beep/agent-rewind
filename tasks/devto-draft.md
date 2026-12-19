# How I preview a coding agent's changes before rewinding

A coding agent can make a useful change, then keep editing until the workspace no longer works. If the agent hasn't committed each step, Git alone may not tell you which intermediate state to return to.

I built [agent-rewind](https://github.com/oomerevren-beep/agent-rewind), a local Go CLI that records workspace snapshots while a command runs. It lets you inspect a step, preview the files a restore would affect, and start another command from a saved state.

## Try the workflow

For a demo that uses a fake agent and needs no agent account, clone the repository and run the demo with Go 1.26 or newer installed.

~~~sh
git clone https://github.com/oomerevren-beep/agent-rewind.git
cd agent-rewind
./scripts/demo.sh
~~~

On Windows, run `powershell -File scripts/demo.ps1` from the cloned repository.

For your own workspace, install the CLI and initialize it in the directory you want to record.

~~~sh
go install github.com/oomerevren-beep/agent-rewind@v0.2.2
agent-rewind init
agent-rewind run -- codex exec "Describe the project"
agent-rewind timeline
~~~

Make sure the Go binary directory is on your PATH. The agent command needs its own installation and any required account. Pick a step address from the timeline and preview it with `agent-rewind plan <step>` before restoring. A restore changes files, so review the plan first.

## What gets recorded

The recorder polls the workspace and stores file contents locally. A step contains a manifest of paths and content hashes. Identical file contents can be reused across steps. Restore creates a backup of the eligible current workspace before applying the chosen state.

Polling can miss a change that starts and ends between two polls. Large workspaces can also take longer to capture than the requested interval. The tool restores files and can launch a new command from that state, but it does not restore an agent's conversation history.

## What I'd like to learn

If you try the demo, is the restore preview clear enough to tell which files would change? I'd also like to know where the setup or step selection gets confusing. The [quickstart](https://github.com/oomerevren-beep/agent-rewind/blob/main/QUICKSTART.md) includes verified headless examples for Codex and OpenCode.

I maintain the project. This draft was prepared with AI writing assistance.
