#!/bin/bash
# Builds the Android app: first the Go engine with gomobile, then the app around it.
set -e
. "$(dirname "$0")/common.sh"
need_go
PLACES=("$ANDROID_HOME" "$HOME/Library/Android/sdk" /opt/homebrew/share/android-commandlinetools "$HOME/.homebrew/share/android-commandlinetools" /usr/local/share/android-commandlinetools)
# Use the place that already has an NDK, or else one that has anything at all.
SDK=; M=
for d in "${PLACES[@]}"; do [ -n "$d" ] && [ -d "$d/ndk" ] && SDK="$d" && break; done
for d in "${PLACES[@]}"; do [ -z "$SDK" ] && [ -n "$d" ] && [ -d "$d" ] && SDK="$d"; done
for d in "${PLACES[@]}"; do
  for x in "$d"/cmdline-tools/*/bin/sdkmanager; do [ -z "$M" ] && [ -n "$d" ] && [ -x "$x" ] && M="$x"; done
done
[ -n "$M" ] || M="$(command -v sdkmanager || true)"
if [ -z "$M" ] && { [ -z "$SDK" ] || [ ! -d "$SDK/ndk" ]; }; then
  command -v brew >/dev/null || fail "The Android tools aren't installed. Install Android Studio from https://developer.android.com/studio, open it once, and run this again."
  say "Getting Android's command line tools, only the first time"; brew install --cask android-commandlinetools
  M="$(command -v sdkmanager)"
fi
export ANDROID_HOME="${SDK:-$HOME/Library/Android/sdk}"; mkdir -p "$ANDROID_HOME"
unset ANDROID_SDK_ROOT
echo "Android tools: $ANDROID_HOME"
good_java() { [ -x "$1/bin/java" ] && "$1/bin/java" -version 2>&1 | grep -qE 'version "(17|21)'; }
if ! good_java "$JAVA_HOME"; then
  unset JAVA_HOME
  for J in "/Applications/Android Studio.app/Contents/jbr/Contents/Home" /opt/homebrew/opt/openjdk@{17,21}/libexec/openjdk.jdk/Contents/Home /usr/local/opt/openjdk@{17,21}/libexec/openjdk.jdk/Contents/Home /Library/Java/JavaVirtualMachines/*/Contents/Home; do
    good_java "$J" && export JAVA_HOME="$J" && break
  done
fi
if [ -z "$JAVA_HOME" ]; then
  command -v brew >/dev/null || fail "Java 17 is missing. Get it from https://adoptium.net and run this again."
  say "Getting Java 17, only the first time"; brew install openjdk@17
  export JAVA_HOME="$(brew --prefix openjdk@17)/libexec/openjdk.jdk/Contents/Home"
fi
WANT=28.2.13676358 # always the same one, so an update of Android Studio changes nothing here
NDK="$ANDROID_HOME/ndk/$WANT"; [ -d "$NDK" ] || NDK=
if [ -z "$NDK" ] || [ ! -d "$ANDROID_HOME/platforms/android-34" ]; then
  [ -n "$M" ] || fail "Android's build tools are incomplete. In Android Studio open Settings > Android SDK > SDK Tools, tick Show Package Details, then NDK $WANT, and run this again."
  say "Google asks you to accept its licences first. Read them and type y."
  "$M" --sdk_root="$ANDROID_HOME" --licenses
  say "Getting Android's build tools, only the first time (about 1 GB)"
  "$M" --sdk_root="$ANDROID_HOME" "platforms;android-34" "build-tools;34.0.0" "ndk;$WANT"
  NDK="$ANDROID_HOME/ndk/$WANT"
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
