# Demo

`../demo.gif` (48 s) is the terminal demo embedded in the top-level README.
The "agent" is a shell script (`fake-agent.sh`, then `fixed-agent.sh` for
the fork) so the recording is deterministic; any real CLI agent wraps
exactly the same way (`agent-rewind run -- <agent command...>`).

## Re-record

Requires [`asciinema`](https://asciinema.org) (2.x) and
[`agg`](https://github.com/asciinema/agg) (produces the GIF via ffmpeg).

```sh
# 1. Put a current agent-rewind binary on PATH (e.g. `go build` into a bin dir).
# 2. Copy this directory somewhere scratch and work there:
cp -r docs/demo /tmp/rewind-demo
cd /tmp/rewind-demo
chmod +x demo.sh fake-agent.sh fixed-agent.sh

# 3. Record — keep the cast OUTSIDE the demo directory, otherwise the
#    recorder's own output file shows up as tracked workspace changes:
asciinema rec --cols 96 --rows 30 --command "bash /tmp/rewind-demo/demo.sh" /tmp/demo.cast

# 4. Convert to GIF and copy back:
agg /tmp/demo.cast /tmp/demo.gif
cp /tmp/demo.cast ../demo.cast   # path relative to your checkout layout
cp /tmp/demo.gif  ../demo.gif
```

The flow shown: record a run where the agent first fixes `greet()` (step
2) and then takes a hacky shortcut (step 3) → `timeline` → `plan r1s2`
preview (remove the shim, restore the good `app.py`) → rewind → `fork
r1s2` with a different command → final workspace state.
