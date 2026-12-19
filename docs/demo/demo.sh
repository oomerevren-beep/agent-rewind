#!/usr/bin/env bash
# Terminal demo for agent-rewind: record a (simulated) agent run, inspect
# the timeline, preview a restore plan, rewind to the last good step, then
# fork from there with a different command. Any real CLI agent works the
# same way: agent-rewind run -- <agent command...>
set -u
cd "$(dirname "$0")" || exit 1

echo "$ cat app.py"
cat app.py
sleep 1

echo
echo "$ agent-rewind run --interval 500ms -- ./fake-agent.sh"
agent-rewind run --interval 500ms -- ./fake-agent.sh
sleep 1.5

echo
echo "$ agent-rewind timeline"
agent-rewind timeline
sleep 1.5

echo
echo "$ agent-rewind plan r1s2"
agent-rewind plan r1s2
sleep 2.5

echo
echo "$ agent-rewind r1s2 --yes"
agent-rewind r1s2 --yes
sleep 1.5

echo
echo "$ agent-rewind fork r1s2 -- ./fixed-agent.sh"
agent-rewind fork r1s2 -- ./fixed-agent.sh
sleep 1.5

echo
echo "$ cat app.py && ls"
cat app.py
ls
echo
echo "Done — inspect, rewind and fork any CLI agent run, locally."
