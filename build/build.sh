#!/bin/bash
# Builds Wifihole on this computer.
#   build/build.sh            everything this computer can build
#   build/build.sh mac        only one: mac, windows or android
#   build/build.sh dev        opens the app and updates it while you edit
#   build/build.sh test       checks the code and runs all tests; what hasn't changed is remembered
#   build/build.sh race       the same tests, looking for timing mistakes; for before a release
#   build/build.sh window     uses the window with a pretend engine, checks the Arabic, draws it in dist/window
#   build/build.sh mactest    checks the built and installed Mac app
#   build/build.sh phone      checks the app on a phone connected by USB
#   build/build.sh emulator   the same on an emulator that is already on this Mac, which stays unchanged
#   build/build.sh relcheck   checks what is in dist, as before publishing; publishes nothing
#   build/build.sh wintest    makes dist/Wifihole-windows-test.zip, to double-click on a Windows PC
#   build/build.sh check      shows the versions of the tools
set -e
. "$(dirname "$0")/common.sh"
need_go
OUT="$ROOT/dist"; mkdir -p "$OUT"; T=$SECONDS

tools() {
  [ "$(uname)" != Darwin ] || xcode-select -p >/dev/null 2>&1 || { xcode-select --install; fail "Apple's command line tools are being installed. Run this again when that has finished."; }
  "$(go env GOPATH)/bin/wails" version 2>/dev/null | grep -q "$WAILS" && return
  say "Getting Wails, only the first time"; go install "github.com/wailsapp/wails/v2/cmd/wails@$WAILS"
}
wails_() { (cd "$ROOT/desktop" && "$(go env GOPATH)/bin/wails" "$@"); }

mac() {
  tools; say "Building for Mac"
  local arch=darwin/universal; [ -z "$FAST" ] || arch="darwin/$(go env GOARCH)"
  wails_ build -clean -trimpath -platform "$arch"
  local app="$ROOT/desktop/build/bin/Wifihole.app"
  # Apple offers the Secure Enclave without the Keychain only to Swift, so this small helper goes inside the app.
  local h="$app/Contents/MacOS/wifihole-enclave" t; t="$(mktemp -d)"
  for a in arm64 x86_64; do xcrun swiftc -O -target $a-apple-macos13.0 "$ROOT/desktop/enclave/main.swift" -o "$t/$a"; done
  lipo -create "$t/arm64" "$t/x86_64" -output "$h"
  codesign --force --sign - "$h"
  codesign --force --deep --sign - "$app"
  if [ "$(echo works | "$h" seal "$t/k" 2>/dev/null | "$h" open "$t/k" 2>/dev/null)" = works ]; then say "Secure Enclave: works"; else say "Secure Enclave: not available on this Mac"; fi
  rm -rf "$t"
  ditto -c -k --keepParent "$app" "$OUT/Wifihole-mac.zip"
  if [ -z "$NO_INSTALL" ]; then
    # On its own the build can't ask an app to quit (macOS wants a click for that), so it stops it. A transfer continues later.
    if [ -n "$AUTO" ]; then pkill -x Wifihole || true
    else osascript -e 'tell application id "company.sala.wifihole" to quit' >/dev/null 2>&1 || true; fi
    for i in 1 2 3 4 5; do pgrep -x Wifihole >/dev/null || break; sleep 1; done
    ditto "$app" /Applications/Wifihole.app && open ${AUTO:+-g} /Applications/Wifihole.app && say "Installed in Applications and opened" || say "Built, but not installed in Applications. The new app is in dist."
  fi
}
windows() {
  tools; say "Building for Windows"
  wails_ build -trimpath -platform windows/amd64
  cp "$ROOT/desktop/build/bin/Wifihole.exe" "$OUT/Wifihole-windows.exe"
}
android() { bash "$ROOT/build/android.sh"; }

case "${1:-all}" in
  mac) mac ;;
  windows) windows ;;
  android) android ;;
  dev) tools; wails_ dev; exit ;;
  test)
    say "Testing on $(uname -s) $(uname -m)"; cd "$ROOT/desktop"
    APP=.; [ "$(uname)" = Darwin ] || APP= # the window needs libraries that a Linux machine may not have
    go vet $APP ./core ./update ./mobile ./cmd/... && GOOS=windows CGO_ENABLED=0 go vet . ./core && go test -parallel 16 $APP ./core ./update || fail "The tests didn't pass."
    say "All tests passed in $((SECONDS - T)) seconds"; exit ;;
  race)
    say "Looking for timing mistakes"; cd "$ROOT/desktop"; APP=.; [ "$(uname)" = Darwin ] || APP=
    go test -race -parallel 16 $APP ./core ./update || fail "The tests didn't pass."
    say "No timing mistakes found, in $((SECONDS - T)) seconds"; exit ;;
  window)
    E="$HOME/Library/Caches/wifihole-tests"; [ "$(uname)" = Darwin ] || E="$HOME/.cache/wifihole-tests"
    if [ ! -f "$E/ready" ]; then
      say "Getting the test tools, only the first time"; PY=python3; [ ! -x /opt/homebrew/bin/python3 ] || PY=/opt/homebrew/bin/python3
      "$PY" -m venv "$E" && "$E/bin/pip" -q install playwright pillow && touch "$E/ready" || fail "Couldn't get the test tools."
    fi
    export PYTHONDONTWRITEBYTECODE=1; "$E/bin/python" "$ROOT/tests/words.py" && "$E/bin/python" -u "$ROOT/tests/window/check.py" || fail "The window has problems."
    exit ;;
  mactest) bash "$ROOT/tests/mac.sh"; exit ;;
  phone) bash "$ROOT/tests/usb-phone.sh"; exit ;;
  relcheck) bash "$ROOT/build/publish.sh"; exit ;;
  emulator)
    S="$HOME/Library/Android/sdk"; EM="$S/emulator/emulator"; [ -x "$EM" ] || fail "NOT TESTED: there is no emulator on this Mac."
    N="${AVD:-$("$EM" -list-avds | grep -v INFO | head -1)}"; [ -n "$N" ] || fail "NOT TESTED: no virtual phone has been made on this Mac."
    say "Starting the virtual phone $N"; export ANDROID_SERIAL=emulator-5580
    "$EM" -avd "$N" -port 5580 -read-only -no-snapshot -no-window -no-audio -no-boot-anim > "$OUT/emulator.txt" 2>&1 & P=$!
    trap '"$S/platform-tools/adb" -s emulator-5580 emu kill >/dev/null 2>&1 || true; sleep 2; kill $P 2>/dev/null || true' EXIT
    for i in $(seq 70); do [ "$("$S/platform-tools/adb" shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = 1 ] && break; kill -0 $P 2>/dev/null || { tail -5 "$OUT/emulator.txt"; fail "NOT TESTED: the virtual phone didn't start."; }; sleep 2; done
    R=0; SHOT="$OUT/phone.png" bash "$ROOT/tests/usb-phone.sh" || R=$?; exit $R ;;
  wintest)
    W="$(mktemp -d)/Wifihole test"; mkdir "$W"; cd "$ROOT/desktop"; export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
    go test -c -trimpath -o "$W/engine.test.exe" ./core; go test -c -trimpath -o "$W/update.test.exe" ./update; go test -c -trimpath -o "$W/window.test.exe" .
    cp "$ROOT/tests/Test Wifihole on Windows.cmd" "$W/"; rm -f "$OUT/Wifihole-windows-test.zip"; (cd "$(dirname "$W")" && zip -qr "$OUT/Wifihole-windows-test.zip" "Wifihole test"); rm -rf "$(dirname "$W")"
    say "Made dist/Wifihole-windows-test.zip. NOT run: that needs a Windows PC."; exit ;;
  check)
    sw_vers 2>/dev/null; uname -sm; go version; "$(go env GOPATH)/bin/wails" version; xcrun swiftc --version 2>&1 | head -1; xcrun clang --version | head -1
    ls "$HOME/Library/Android/sdk/ndk" "$HOME/Library/Android/sdk/platforms" "$HOME/Library/Android/sdk/build-tools" 2>/dev/null
    for j in "/Applications/Android Studio.app/Contents/jbr/Contents/Home" /opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home; do [ -x "$j/bin/java" ] && "$j/bin/java" -version 2>&1 | head -1; done
    ls "$HOME/Library/Android/sdk/platform-tools/adb" 2>/dev/null; "$HOME/Library/Android/sdk/platform-tools/adb" devices 2>/dev/null
    echo "Emulators:"; ls "$HOME/Library/Android/sdk/system-images" "$HOME/.android/avd" 2>/dev/null; command -v gh git; ls /opt/homebrew/bin/python3 2>/dev/null; du -sh "$(go env GOCACHE)" "$HOME/.gradle" 2>/dev/null; exit ;;
  all)
    # The phone app shares nothing with the other two, so it is built at the same time.
    A="$(mktemp)"; (android) > "$A" 2>&1 & P=$!
    [ "$(uname)" != Darwin ] || mac
    windows
    OK=0; wait $P || OK=1; cat "$A"; rm -f "$A"
    [ $OK = 0 ] || fail "The Android app wasn't built. The reason is just above." ;;
  *) fail "Choose mac, windows, android, dev, test, race, window, mactest, phone, emulator, wintest, relcheck or check." ;;
esac
if [ "${1:-all}" = all ] && [ -f "$ROOT/private/update.key" ]; then
  # The key for updates exists only on this computer, so the signing happens here too.
  rm -f "$OUT/update2.json"
  (cd "$ROOT/desktop" && go run ./cmd/release "$ROOT/private/update.key" "$OUT" "$ROOT/build/notes.txt") && say "Signed for Check for updates"
fi
say "Done in $((SECONDS - T)) seconds"; ls -lh "$OUT"
