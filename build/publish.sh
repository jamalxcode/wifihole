#!/bin/bash
# Checks what is in dist/, and publishes it only when the version is typed as well.
#   build/publish.sh          checks, and changes nothing anywhere
#   build/publish.sh 2.7.0    checks, then puts that version behind the download links and Check for updates
# Only for when the owner asks for a release. The automatic helper can't start it.
set -e
. "$(dirname "$0")/common.sh"; need_go; cd "$ROOT"
CERT=bdce2e86697198153037c366a87488f247d50a76d04e05de3d61a395728657f1 # the public half of the Android key
V="$(sed -n 's/^const Version = "\(.*\)"/\1/p' desktop/update/update.go)"; D="$ROOT/dist"
SDK="${ANDROID_HOME:-$HOME/Library/Android/sdk}"; BT="$(ls -d "$SDK"/build-tools/* | sort -V | tail -1)"; T="$(mktemp -d)"
trap 'git worktree remove --force "$T/w" 2>/dev/null || true; rm -rf "$T"' EXIT
if ! java -version >/dev/null 2>&1; then for J in "/Applications/Android Studio.app/Contents/jbr/Contents/Home" /opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home; do [ -x "$J/bin/java" ] && export JAVA_HOME="$J" PATH="$J/bin:$PATH" && break; done; fi
say "Checking $V"
"$BT/aapt2" dump badging "$D/Wifihole-android.apk" > "$T/apk"; grep -q "versionName='$V'" "$T/apk" || fail "The Android app isn't $V."
"$BT/apksigner" verify --print-certs "$D/Wifihole-android.apk" > "$T/cert"; grep -qi "$CERT" "$T/cert" || fail "The Android app has the wrong key."
ditto -x -k "$D/Wifihole-mac.zip" "$T/mac"; codesign --verify --deep --strict "$T/mac/Wifihole.app"
[ "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$T/mac/Wifihole.app/Contents/Info.plist")" = "$V" ] || fail "The Mac app isn't $V."
K="$(sed -n 's/^var PublicKey = "\(.*\)"/\1/p' desktop/update/update.go)"
for f in "$T/mac/Wifihole.app/Contents/MacOS/Wifihole" "$D/Wifihole-windows.exe"; do grep -aqF "$K" "$f" || fail "$(basename "$f") doesn't trust the update key."; done
grep -aqF "$V" "$D/Wifihole-windows.exe" || fail "The Windows app isn't $V."
(cd desktop && go run ./cmd/release check "$D") || fail "The update file is wrong. Build everything again."
grep -q "Version $V" README.md || fail "README.md names another version."
git fetch -q origin
OLD=; ! git rev-parse -q --verify "refs/remotes/origin/v$V" >/dev/null || OLD=1
say "The files are right."
[ -n "$1" ] || { [ -z "$OLD" ] || echo "$V is published already. A release needs a new number."; echo "Nothing was published."; exit 0; }
[ "$1" = "$V" ] || fail "You typed $1, but the files are $V."
[ -z "$OLD" ] || fail "$V is published already. A release needs a new number."
[ -z "$(git status --porcelain)" ] || fail "Commit the changes first."
bash build/build.sh test && bash build/build.sh race || fail "The tests didn't pass."
export GIT_TERMINAL_PROMPT=0; git push -q --dry-run origin HEAD:main || fail "Git can't push from this Mac. Sign in to GitHub first."
G=(git -c user.name="jamal xcode" -c user.email="j.mutawa@gmail.com"); C="$(git rev-parse --short HEAD)"
git worktree add -q --detach "$T/w" origin/downloads; cd "$T/w"
cp "$D"/Wifihole-android.apk "$D"/Wifihole-mac.zip "$D"/Wifihole-windows.exe "$D"/update2.json . # update.json stays as it is, for 2.4
{ printf '# Wifihole %s installers\n\nHow to install: see the [README](https://github.com/jamalxcode/wifihole#download). Built from commit %s. `update2.json` is what Check for updates reads.\n\nSHA-256:\n\n```\n' "$V" "$C"; shasum -a 256 Wifihole-*; echo '```'; } > README.md
"${G[@]}" add -A; "${G[@]}" commit -qm "Wifihole $V installers"
git push origin "HEAD:refs/heads/v$V"; git push origin HEAD:downloads # the files first, then the news of them
cd "$ROOT"; git push origin HEAD:one-engine HEAD:main
say "$V is published."
