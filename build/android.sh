#!/bin/bash
# Builds the Android app: first the Go engine with gomobile, then the app around it.
set -e
. "$(dirname "$0")/common.sh"
need_go
for d in "$ANDROID_HOME" "$HOME/Library/Android/sdk" /opt/homebrew/share/android-commandlinetools "$HOME/.homebrew/share/android-commandlinetools" /usr/local/share/android-commandlinetools; do
  [ -n "$d" ] && [ -d "$d" ] && export ANDROID_HOME="$d" && break
done
[ -d "$ANDROID_HOME" ] || fail "The Android tools aren't installed. Install Android Studio from https://developer.android.com/studio, open it once, and run this again."
if [ -z "$JAVA_HOME" ]; then
  J="/Applications/Android Studio.app/Contents/jbr/Contents/Home"
  [ ! -d "$J" ] || export JAVA_HOME="$J"
fi
NDK="$(ls -d "$ANDROID_HOME"/ndk/* 2>/dev/null | sort -V | tail -1)"
if [ -z "$NDK" ]; then
  M="$(ls "$ANDROID_HOME"/cmdline-tools/*/bin/sdkmanager 2>/dev/null | tail -1)"
  [ -n "$M" ] || fail "The Android NDK is missing. In Android Studio open Settings > Android SDK > SDK Tools, tick NDK (Side by side) and Android SDK Command-line Tools, and run this again."
  say "Getting the Android NDK, only the first time (about 1 GB)"; "$M" "ndk;28.2.13676358"
  NDK="$(ls -d "$ANDROID_HOME"/ndk/* | sort -V | tail -1)"
fi
export ANDROID_NDK_HOME="$NDK"

say "Building the engine for Android"
cd "$ROOT/desktop"
go install golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
mkdir -p "$ROOT/android/app/libs"
PATH="$(go env GOPATH)/bin:$PATH" gomobile bind -target=android/arm64,android/arm,android/amd64 -androidapi 29 -javapkg company.sala.wifihole \
  -trimpath -ldflags "-s -w -extldflags=-Wl,-z,max-page-size=16384" -o "$ROOT/android/app/libs/engine.aar" ./mobile

# The real signing key lives in private/, which never goes to GitHub.
if [ -f "$ROOT/private/wifihole.p12" ]; then
  export WIFIHOLE_KEY="$ROOT/private/wifihole.p12" WIFIHOLE_KEY_PASS="$(cat "$ROOT/private/password.txt")"
elif [ -z "$WIFIHOLE_KEY" ] && [ ! -f "$ROOT/android/signing/test.p12" ]; then
  mkdir -p "$ROOT/android/signing"
  "${JAVA_HOME:+$JAVA_HOME/bin/}keytool" -genkeypair -keystore "$ROOT/android/signing/test.p12" -storetype PKCS12 -storepass testing -alias wifihole -keyalg RSA -keysize 2048 -validity 3650 -dname CN=test
fi
say "Building the Android app"
cd "$ROOT/android"
./gradlew --console=plain -q assembleRelease ${LINT:+lintRelease}
mkdir -p "$ROOT/dist"; cp app/build/outputs/apk/release/app-release.apk "$ROOT/dist/Wifihole-android.apk"
