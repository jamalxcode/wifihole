#!/bin/bash
# Real transfers between the installed Android app (in an emulator) and the desktop engine.
# The emulator sees this machine as 10.0.2.2, a neighbour on its own network.
exec > >(tee out/phone.log) 2>&1
set -x
P=company.sala.wifihole; D=/tmp/d; mkdir -p $D/in $D/conf /tmp/e/in /tmp/e/conf; F=0
adb emu redir add tcp:47810:47810
adb install out/Wifihole-android-test.apk || exit 1
dump() { adb shell uiautomator dump /sdcard/u.xml >/dev/null 2>&1; adb shell cat /sdcard/u.xml; }
tap() { # text or description
  for i in $(seq 15); do
    b=$(dump | grep -oP "(text|content-desc)=\"$1\"[^>]*?bounds=\"\K[^\"]+" | head -1)
    [ -n "$b" ] && { set -- "$1" $(echo "$b" | tr '[],' '   '); adb shell input tap $((($2+$4)/2)) $((($3+$5)/2)); return 0; }
    sleep 1
  done; echo "NOT FOUND $1"; return 1; }
shot() { adb exec-out screencap -p > out/screen-android-$1.png; }
check() { if [ "$1" = 0 ]; then echo "PHONE PASS $2"; else echo "PHONE FAIL $2"; F=1; fi; }
/tmp/whtest $D Desktop 47810 47999 accept > out/d.log 2>&1 & W=$!
adb shell settings put global device_name Pixel; adb logcat -c
adb shell am start -W -n $P/.MainActivity; sleep 9; shot 1home
adb shell "am start -n $P/.MainActivity -a android.intent.action.SEND -t text/plain --es android.intent.extra.TEXT 'hello from the phone'"
sleep 2; shot 2staged
tap "Send to Desktop"; check $? "finds the computer"
sleep 4; shot 3sent
[ "$(cat "$D/in/Shared text.txt")" = "hello from the phone" ]; check $? "phone to computer"
kill $W; sleep 1
head -c 40000000 /dev/urandom > "/tmp/صورة.jpg"; mkdir -p "/tmp/Trip/a"; echo one > /tmp/Trip/a/1.txt; echo '#!x' > /tmp/Trip/tool.xyz
/tmp/whtest /tmp/e Laptop 47810 47999 accept send Pixel "/tmp/صورة.jpg" /tmp/Trip > out/e.log 2>&1 & W=$!
sleep 8; shot 4ask
tap "Accept"; check $? "shows the request"
shot 5moving; wait $W; check $? "computer to phone"
sleep 2; shot 6done
adb pull /sdcard/Download/Wifihole /tmp/got; ls -laR /tmp/got
cmp "/tmp/صورة.jpg" "/tmp/got/صورة.jpg" && cmp /tmp/Trip/a/1.txt /tmp/got/Trip/a/1.txt && cmp /tmp/Trip/tool.xyz /tmp/got/Trip/tool.xyz; check $? "files are identical"
sleep 15; shot 6later; tap "Settings"; sleep 4; shot 7settings
adb shell input keyevent BACK; adb shell cmd uimode night yes; sleep 6; shot 8dark
adb logcat -d | grep -iE "wifihole|AndroidRuntime|FATAL" | tail -80 > out/logcat.txt
grep -q "FATAL EXCEPTION" out/logcat.txt; [ $? != 0 ]; check $? "no crashes"
cat out/d.log out/e.log | tail -30
adb shell dumpsys package $P | grep -A20 "runtime permissions"
exit $F
