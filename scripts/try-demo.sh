#!/usr/bin/env sh
# Run a small, isolated checkpoint exercise. Requires Go 1.26+.
set -eu
repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
root=$(mktemp -d "${TMPDIR:-/tmp}/agent-rewind-try.XXXXXX")
mkdir "$root/bin" "$root/workspace"
trap 'printf "Temporary workspace retained at %s\n" "$root/workspace"' EXIT
unset REWIND_ROOT FAKEAGENT_EXIT
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*) suffix=.exe ;;
  *) suffix= ;;
esac
rewind="$root/bin/agent-rewind$suffix"
agent="$root/bin/fakeagent$suffix"
(cd "$repo" && go build -o "$rewind" .)
(cd "$repo" && go build -o "$agent" ./testdata/fakeagent)
cd "$root/workspace"
printf 'original main\n' > main.txt
printf 'precious\n' > todelete.txt
printf '%s\n' '=== Record a simulated agent ==='
"$rewind" run --interval 100ms -- "$agent"
printf '%s\n' '=== Inspect timeline and preview baseline restore ==='
"$rewind" timeline
"$rewind" plan r1s1
printf '%s\n' '=== Restore only this temporary workspace ==='
"$rewind" r1s1 --yes
grep -Fxq 'original main' main.txt
grep -Fxq 'precious' todelete.txt
test ! -e wrong.txt
printf '%s\n' 'PASS: baseline files restored.'
