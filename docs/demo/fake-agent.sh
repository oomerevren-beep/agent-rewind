#!/usr/bin/env bash
# Simulated coding agent #1, used in the demo: first a correct fix, then
# a hacky shortcut that breaks the intended behavior.
echo "agent: fixing greet() to include the name..."
printf 'def greet(name):\n    return f"Hello, {name}!"\n' > app.py
sleep 1.2
echo "agent: tests failing... trying a quick hack instead:"
printf 'def greet(name):\n    return "Hello, " + name.upper()\n' > app.py
printf '# TODO: remove this shim\n' > hacky-shim.py
echo "agent: done (not really)"
