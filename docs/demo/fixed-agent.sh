#!/usr/bin/env bash
# Simulated coding agent #2, used in the demo fork: a cleaner approach.
echo "agent (different approach): proper greeting, trimmed + punctuation..."
printf 'def greet(name):\n    return f"Hello, {name.strip()}!"\n' > app.py
sleep 1.2
echo "agent: done"
