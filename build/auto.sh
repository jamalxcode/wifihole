#!/bin/bash
# Run by the helper that "Automatic builds.command" sets up. Builds once for each new request.
cd "$(dirname "$0")/.." || exit 1
R="$(cat build/request 2>/dev/null)"
[ -n "$R" ] && [ "$R" != "$(cat dist/auto-done 2>/dev/null)" ] || exit 0
mkdir -p dist
printf '%s' "$R" > dist/auto-done # first, so a build that fails isn't tried for ever
export AUTO=1
bash build/build.sh > dist/build-output.txt 2>&1 </dev/null
echo "FINISHED $? $R" >> dist/build-output.txt
