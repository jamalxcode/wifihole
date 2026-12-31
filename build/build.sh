#!/bin/bash
# Builds Wifihole on this computer.
#   build/build.sh            everything this computer can build
#   build/build.sh mac        only one: mac, windows or android
#   build/build.sh dev        opens the app and updates it while you edit
#   build/build.sh test       runs the engine tests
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
  test) cd "$ROOT/desktop" && exec go test -race ./core ;;
  all)
    [ "$(uname)" != Darwin ] || mac
    windows
    android || say "The Android app wasn't built. The reason is just above." ;;
  *) fail "Choose mac, windows, android, dev or test." ;;
esac
if [ "${1:-all}" = all ] && [ -f "$ROOT/private/update.key" ]; then
  # The key for updates exists only on this computer, so the signing happens here too.
  rm -f "$OUT/update2.json"
  (cd "$ROOT/desktop" && go run ./cmd/release "$ROOT/private/update.key" "$OUT" "$ROOT/build/notes.txt") && say "Signed for Check for updates"
fi
say "Done in $((SECONDS - T)) seconds"; ls -lh "$OUT"
