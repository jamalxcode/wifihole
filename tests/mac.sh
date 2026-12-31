#!/bin/bash
# Checks the built Mac app and the copy that runs on this Mac. Changes nothing.
#   build/build.sh mactest
cd "$(dirname "$0")/.."; F=0; T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
ok() { if [ "$1" = 0 ]; then echo "ok   $2"; else echo "FAIL $2"; F=1; fi; }
V="$(sed -n 's/^const Version = "\(.*\)"/\1/p' desktop/update/update.go)"
ditto -x -k dist/Wifihole-mac.zip "$T"; A="$T/Wifihole.app"; I=/Applications/Wifihole.app
codesign --verify --deep --strict "$A"; ok $? "the signature is whole"
[ "$(lipo -archs "$A/Contents/MacOS/Wifihole" | tr ' ' '\n' | sort | xargs)" = "arm64 x86_64" ]; ok $? "for Apple silicon and Intel"
plutil -lint -s "$A/Contents/Info.plist"; ok $? "Info.plist"
[ "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$A/Contents/Info.plist")" = "$V" ]; ok $? "version $V"
H="$A/Contents/MacOS/wifihole-enclave"
[ "$(echo works | "$H" seal "$T/k" 2>/dev/null | "$H" open "$T/k" 2>/dev/null)" = works ]; ok $? "the Secure Enclave seals and opens"
cmp -s "$A/Contents/MacOS/Wifihole" "$I/Contents/MacOS/Wifihole"; ok $? "the installed app is this build"
P="$(pgrep -x Wifihole | head -1)"; [ -n "$P" ]; ok $? "it is running"
if [ -n "$P" ]; then
  U="$(lsof -nP -a -p "$P" -iUDP 2>/dev/null | grep -o ':[0-9]*' | tr -d : | sort -un | xargs)"
  ! echo " $U " | grep -q ' 47810 '; ok $? "the pairing port is closed (unless you are pairing now)"
  # Besides those, one port that macOS picks at each start: the one the app speaks from.
  B=0; O=0; for u in $U; do [ "$u" = 47810 ] || { [ "$u" -ge 20000 ] && [ "$u" -lt 45000 ]; } || O=$((O+1)); done; [ $O -le 1 ] || B=1; ok $B "no fixed port is open, only: ${U:-none}"
  D="$HOME/Library/Application Support/Wifihole"
  for f in me.pem book.json; do [ ! -f "$D/$f" ] || { [ "$(head -c 17 "$D/$f")" = WIFIHOLE-SEALED-1 ] && [ "$(stat -f %Lp "$D/$f")" = 600 ]; }; ok $? "$f is sealed, and only you can read it"; done
fi
[ $F = 0 ] && echo "The Mac app passed." ; exit $F
