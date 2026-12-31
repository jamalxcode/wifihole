#!/bin/bash
# Real pairing and transfers between the installed Android app (in an emulator) and the desktop
# engine. The emulator sees this machine as 10.0.2.2, a neighbour on its own network.
exec > >(tee dist/phone.log) 2>&1
set -x
P=company.sala.wifihole; D=/tmp/d; mkdir -p $D/in; F=0
adb emu redir add tcp:47810:47810
adb install dist/Wifihole-android.apk || exit 1
dump() { adb shell uiautomator dump /sdcard/u.xml >/dev/null 2>&1; adb shell cat /sdcard/u.xml; }
tap() { # text or description, tries
  for i in $(seq ${2:-15}); do
    b=$(dump | grep -oP "(text|content-desc)=\"(?i:$1)\"[^>]*?bounds=\"\K[^\"]+" | head -1)
    [ -n "$b" ] && { set -- "$1" $(echo "$b" | tr '[],' '   '); adb shell input tap $((($2+$4)/2)) $((($3+$5)/2)); return 0; }
    sleep 1
  done; echo "NOT FOUND $1"; return 1; }
shot() { adb exec-out screencap -p > dist/screen-android-$1.png; }
check() { if [ "$1" = 0 ]; then echo "PHONE PASS $2"; else echo "PHONE FAIL $2"; F=1; fi; }
W() { exec /tmp/whtest $D Desktop 47810 47999 "$@"; }
adb shell settings put global hide_error_dialogs 1; adb shell settings put global device_name Pixel; adb logcat -c
adb shell am start -W -n $P/.MainActivity; sleep 12; shot 1first
W pair > dist/pair.log 2>&1 & X=$!
for i in 1 2 3 4; do tap "Pair a device"; sleep 3; dump | grep -q 'text="Cancel"' && break; done
shot 2looking; tap "Computer"; check $? "finds the computer"
sleep 2; shot 3code; tap "Yes, pair"; check $? "shows the number"
wait $X; check $? "pairs once"; sleep 1; shot 4paired
if [ $F = 1 ]; then cat dist/pair.log; dump | grep -oP 'text="\K[^"]+' ; exit 1; fi # nothing else can work
tap "Done"
W run > dist/d.log 2>&1 & X=$!
sleep 6; shot 5home
adb shell "am start -n $P/.MainActivity -a android.intent.action.SEND -t text/plain --es android.intent.extra.TEXT 'hello from the phone'"; sleep 2; tap "Send to Desktop"; for i in $(seq 20); do [ -f "$D/in/Shared text.txt" ] && break; sleep 1; done
[ "$(cat "$D/in/Shared text.txt")" = "hello from the phone" ]; check $? "phone to computer"
# a folder, through Android's own picker
adb shell mkdir -p "/sdcard/Documents/Notes/deep"; echo one > /tmp/1.txt; head -c 5000000 /dev/urandom > /tmp/2.bin
adb push /tmp/1.txt /sdcard/Documents/Notes/1.txt; adb push /tmp/2.bin /sdcard/Documents/Notes/deep/2.bin
tap "Send to Desktop"; sleep 1; shot 6choose; tap "Choose a folder"; sleep 4; shot 7picker; tap "Notes" 8; sleep 2; tap "Use this folder"; sleep 2; tap "Allow"; for i in $(seq 20); do [ -f $D/in/Notes/deep/2.bin ] && break; sleep 1; done; sleep 1; shot 8foldersent
cmp /tmp/1.txt $D/in/Notes/1.txt && cmp /tmp/2.bin $D/in/Notes/deep/2.bin; check $? "folder from the phone"
kill $X; sleep 1
# computer to phone, with the computer crashing half way
head -c 900000000 /dev/urandom > "/tmp/صورة.jpg"; mkdir -p "/tmp/Trip/a"; echo one > /tmp/Trip/a/1.txt; echo '#!x' > /tmp/Trip/tool.xyz
W send Pixel "/tmp/صورة.jpg" /tmp/Trip > dist/e.log 2>&1 & X=$!
for i in $(seq 60); do grep -q '"active"' dist/e.log && break; sleep .5; done; sleep 2; shot 9moving; kill -9 $X; sleep 3; shot 10paused
timeout 200 /tmp/whtest $D Desktop 47810 47999 send Pixel "/tmp/صورة.jpg" /tmp/Trip > dist/e2.log 2>&1; check $? "computer to phone, without asking"
r=$(grep -oE '"resumed":[0-9]+' dist/e2.log | grep -oE '[0-9]+' | sort -n | tail -1); [ "${r:-0}" -gt 1000000 ]; check $? "continued from $((${r:-0}/1000000)) MB after the computer crashed"
sleep 2; shot 11done
adb pull /sdcard/Download/Wifihole /tmp/got; ls -laR /tmp/got
cmp "/tmp/صورة.jpg" "/tmp/got/صورة.jpg" && cmp /tmp/Trip/a/1.txt /tmp/got/Trip/a/1.txt && cmp /tmp/Trip/tool.xyz /tmp/got/Trip/tool.xyz; check $? "files are identical"
# still paired after the app is killed
adb shell am force-stop $P; adb shell am start -W -n $P/.MainActivity
/tmp/whtest $D Desktop 47810 47999 send Pixel /tmp/1.txt > dist/e3.log 2>&1; check $? "still paired after a restart"
tap "Settings"; sleep 4; shot 12settings
adb shell input keyevent BACK; adb shell cmd uimode night yes; sleep 6; shot 13dark
adb logcat -d | grep -iE "wifihole|AndroidRuntime|FATAL|GoLog" | tail -80 > dist/logcat.txt
grep -q "FATAL EXCEPTION" dist/logcat.txt; [ $? != 0 ]; check $? "no crashes"
for l in dist/pair.log dist/d.log dist/e.log dist/e2.log dist/e3.log; do echo "== $l"; tail -5 $l | cut -c1-400; done
adb logcat -d | grep -aE "صورة|tool.xyz|Shared text" | grep -v "adbd\|MediaProvider\|uiautomator" | head -5; [ -z "$(adb logcat -d | grep -a GoLog | grep -aE "صورة|Trip|Desktop")" ]; check $? "nothing written to the phone's system log"
adb shell run-as $P ls 2>/dev/null; exit $F
