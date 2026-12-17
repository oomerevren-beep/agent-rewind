#!/usr/bin/env sh
# Demo: record a fake agent run, inspect the timeline, rewind, fork, export.
# Builds the binary locally as ./rewind for brevity; `go install` produces `agent-rewind`.
set -eu
REPO=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
WORK=$(mktemp -d)
trap 'echo "demo dir: $WORK"' EXIT

(cd "$REPO" && go build -o "$WORK/rewind" .)
(cd "$REPO" && go build -o "$WORK/fakeagent" ./testdata/fakeagent)
cd "$WORK"
printf 'original main\n' > main.txt
printf 'precious\n' > todelete.txt

echo "=== record a run (fake agent breaks things at step 4) ==="
./rewind run --interval 100ms -- ./fakeagent
echo; echo "=== timeline ==="; ./rewind timeline

echo; echo "=== rewind to step 1 (baseline) ==="
./rewind 1 --yes
ls

echo; echo "=== fork from step 2 with a 'different approach' ==="
./rewind fork r1s2 -- ./fakeagent | tail -3

echo; echo "=== export the session bundle ==="
./rewind export r1s3
./rewind doctor
echo; echo "try: ./rewind ui"
