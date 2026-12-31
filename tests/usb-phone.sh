#!/bin/bash
# Tests the app on a real phone, connected by USB with USB debugging on.
#   tests/usb-phone.sh         checks the installed app. It installs or updates it if it can, and never uninstalls.
#   tests/usb-phone.sh pair    also pairs it with a test computer over Wi-Fi and sends a file each way. Someone must hold the phone.
cd "$(dirname "$0")/.."; . build/common.sh; F=0; P=company.sala.wifihole; T="$(mktemp -d)"; trap 'kill $X 2>/dev/null; rm -rf "$T"' EXIT
ok() { if [ "$1" = 0 ]; then echo "ok   $2"; else echo "FAIL $2"; F=1; fi; }
SDK="${ANDROID_HOME:-$HOME/Library/Android/sdk}"; adb() { "$SDK/platform-tools/adb" "$@"; }
[ -n "$ANDROID_SERIAL" ] || [ "$(adb devices | grep -c 'device$')" = 1 ] || { echo "NOT TESTED: connect one phone by USB and allow USB debugging on it."; exit 2; }
V="$(sed -n 's/^const Version = "\(.*\)"/\1/p' desktop/update/update.go)"
adb install -r dist/Wifihole-android.apk > "$T/i" 2>&1 || { cat "$T/i"; echo "NOT TESTED: if this says the signatures differ, uninstall the old app on the phone first."; exit 2; }
adb shell dumpsys package $P | grep -q "versionName=$V"; ok $? "version $V is installed"
adb shell am force-stop $P; adb shell am start -W -n $P/.MainActivity >/dev/null; sleep 8; [ -z "$SHOT" ] || adb exec-out screencap -p > "$SHOT"
N="$(adb shell pidof $P | tr -d '\r')"; [ -n "$N" ]; ok $? "it opens and stays open"
adb logcat -d --pid="${N:-0}" 2>/dev/null | grep -E "FATAL|UnsatisfiedLink" && ok 1 "no crash" || ok 0 "no crash"
adb shell cat /proc/net/udp /proc/net/udp6 2>/dev/null | grep -qi ":BAC2 "; [ $? != 0 ]; ok $? "the pairing port is closed"
if [ "$1" = pair ]; then
  (cd desktop && go build -o "$T/whtest" ./cmd/whtest) || exit 1; W() { "$T/whtest" "$T/mac" "Test computer" 0 0 "$@"; }
  echo; echo ">> On the phone: Pair a device, choose the Mac called Test computer, and accept the number."
  W pair | grep --line-buffered PAIR; [ "${PIPESTATUS[0]}" = 0 ]; ok $? "pairs over Wi-Fi"
  if [ $F = 0 ]; then
    head -c 20000000 /dev/urandom > "$T/from-mac.bin"; NAME="$(adb shell settings get global device_name | tr -d '\r')"
    W send "$NAME" "$T/from-mac.bin" > "$T/s"; ok $? "computer to phone"
    adb pull /sdcard/Download/Wifihole/from-mac.bin "$T/back.bin" >/dev/null 2>&1; cmp -s "$T/from-mac.bin" "$T/back.bin"; ok $? "the file is identical"
    W run >/dev/null & X=$!; echo ">> On the phone: send any photo to Test computer (3 minutes)."
    for i in $(seq 180); do [ -n "$(find "$T/mac/in" -type f -not -path '*/.*' 2>/dev/null | head -1)" ] && break; sleep 1; done
    [ -n "$(find "$T/mac/in" -type f -not -path '*/.*' 2>/dev/null | head -1)" ]; ok $? "phone to computer"
    echo ">> Done. Remove Test computer on the phone, and delete from-mac.bin in Downloads > Wifihole."
  fi
fi
[ $F = 0 ] && echo "The phone app passed what was tested."; exit $F
