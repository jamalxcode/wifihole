#!/bin/bash
# Double-click to switch automatic builds on. Double-click again to switch them off.
#
# On: a small helper (a LaunchAgent, for this user only) watches the file build/request.
# When Claude has changed the code it writes there, and the helper runs build/build.sh.
# It does nothing else, needs no password, and nothing is listening on the network.
cd "$(dirname "$0")" || exit 1
ROOT="$PWD"; ID=company.sala.wifihole.build; P="$HOME/Library/LaunchAgents/$ID.plist"; ME="gui/$(id -u)"
end() { echo; read -n 1 -s -r -p "Press any key to close this window."; exit; }
if [ -f "$P" ]; then
  launchctl bootout "$ME/$ID" 2>/dev/null; rm -f "$P"; rm -f dist/auto-on
  echo "Automatic builds are OFF. The helper has been removed."; end
fi
echo "This lets Claude build Wifihole on this Mac without a double-click."
echo "It means code that Claude changes in this folder can run on this Mac without asking you first:"
echo "  $ROOT"
echo
read -r -p "Switch it on? Type y and press Return: " a
[ "$a" = y ] || [ "$a" = Y ] || { echo "Nothing was changed."; end; }
mkdir -p "$HOME/Library/LaunchAgents" dist
[ -f build/request ] || : > build/request # one that is waiting already is built at once
rm -f "$P"
/usr/libexec/PlistBuddy -c "Add :Label string $ID" -c "Add :ProgramArguments array" -c "Add :ProgramArguments:0 string /bin/bash" \
  -c "Add :WatchPaths array" -c "Add :RunAtLoad bool true" -c "Add :StartInterval integer 120" -c "Add :ProcessType string Interactive" "$P" >/dev/null
# plutil takes the paths as they are, spaces included
plutil -insert ProgramArguments.1 -string "$ROOT/build/auto.sh" "$P" && plutil -insert WatchPaths.0 -string "$ROOT/build/request" "$P" && plutil -lint "$P" >/dev/null || { rm -f "$P"; echo "Couldn't write the helper's settings."; end; }
if launchctl bootstrap "$ME" "$P"; then date > dist/auto-on; echo; echo "Automatic builds are ON. Double-click this file again to switch them off."
else rm -f "$P"; echo "macOS refused to start the helper. Nothing was switched on."; fi
end
