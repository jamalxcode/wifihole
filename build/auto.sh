#!/bin/bash
# Run by the helper that "Automatic builds.command" sets up. Does one job for each new request.
# The first word of build/request says which. Only the jobs listed here exist:
#   check                 versions of the tools on this Mac
#   test                  checks the code and runs all tests
#   race, window, mactest, phone, emulator, relcheck: more tests; wintest makes the one for Windows (see build.sh)
#   mac, windows, android one app
#   all                   tests first, then the three apps; also for any other word
cd "$(dirname "$0")/.." || exit 1
R="$(head -c 200 build/request 2>/dev/null)"
[ -n "$R" ] && [ "$R" != "$(cat dist/auto-done 2>/dev/null)" ] || exit 0
mkdir -p dist
printf '%s' "$R" > dist/auto-done # first, so a job that fails isn't tried for ever
export AUTO=1
job() {
  case "${R%% *}" in
    check|test|race|window|mactest|phone|emulator|relcheck|wintest|mac|windows|android) bash build/build.sh "${R%% *}" ;;
    *) bash build/build.sh test && bash build/build.sh all ;;
  esac
}
job > dist/build-output.txt 2>&1 </dev/null
echo "FINISHED $? $R" >> dist/build-output.txt
