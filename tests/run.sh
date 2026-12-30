#!/bin/bash
# Runs the desktop engine and the Android engine against each other on this machine.
# Everything goes into a new temporary folder, which is left for the system to clean up.
export LC_ALL=C.UTF-8
cd "$(dirname "$0")"; W=$(mktemp -d) || exit 1; trap 'kill $(jobs -p) 2>/dev/null' EXIT
(cd ../desktop && go build -o "$W/go" ./cmd/whtest) || exit 1
mkdir -p "$W/cls" "$W/src/Trip/day 1"
javac --release 11 -Xlint:all -d "$W/cls" ../android/app/src/main/java/company/sala/wifihole/core/*.java JTest.java 2>&1 | grep -v "Picked up"
G="$W/go"; J="java -cp $W/cls JTest"; F=0; P=48000; N=
ok() { if [ "$1" = 0 ]; then echo "PASS  $2"; else echo "FAIL  $2"; F=1; for l in "$T"/*.log; do echo "$l"; tail -n 6 "$l"; done; fi; }
head -c 90000000 /dev/urandom > "$W/src/video صيف.mp4"; echo hi > "$W/src/a.txt"; : > "$W/src/empty.txt"; head -c 1500000000 /dev/urandom > "$W/src/big.bin"
head -c 3000000 /dev/urandom > "$W/src/Trip/day 1/x.jpg"; echo n > "$W/src/Trip/n.txt"
stopr() { kill -9 $RP 2>/dev/null; wait $RP 2>/dev/null; }
codes() { a=$(grep -oE 'code=[0-9]{6}' "$1"|head -1); b=$(grep -oE 'code=[0-9]{6}' "$2"|head -1); [ -n "$a" ] && [ "$a" = "$b" ]; }
round() { P=$((P+2)); Q=$((P+1)); T="$W/round$P"; R="$T/r"; S="$T/s"; mkdir -p "$R/in" "$S/in"; }
for c in "$G|$J|desktop to phone" "$J|$G|phone to desktop" "$G|$G|desktop to desktop" "$J|$J|phone to phone"; do
  IFS='|' read -r A B N <<< "$c"; round
  $B "$R" Receiver $P $Q pair > "$T/rp.log" 2>&1 & RP=$!
  timeout 90 $A "$S" Sender $Q $P pair Receiver > "$T/sp.log" 2>&1; RC=$?; wait $RP; [ $RC$? = 00 ] && codes "$T/rp.log" "$T/sp.log"; ok $? "$N: paired once, same number on both"
  $B "$R" Receiver $P $Q run > "$T/r.log" 2>&1 & RP=$!
  timeout 90 $A "$S" Sender $Q $P send Receiver "$W/src/video صيف.mp4" "$W/src/a.txt" "$W/src/empty.txt" "$W/src/Trip" > "$T/s.log" 2>&1; RC=$?; sleep .5
  [ $RC = 0 ] && cmp -s "$W/src/video صيف.mp4" "$R/in/video صيف.mp4" && cmp -s "$W/src/a.txt" "$R/in/a.txt" && [ -f "$R/in/empty.txt" ] && diff -r "$W/src/Trip" "$R/in/Trip" >/dev/null; ok $? "$N: video, text, empty file and folder arrive identical, without asking"
  # kill the receiver half way, start it again: the sender must carry on by itself
  timeout 200 $A "$S" Sender $Q $P send Receiver "$W/src/big.bin" > "$T/s2.log" 2>&1 & SP=$!
  for i in $(seq 400); do s=$(du -sb "$R/in" | cut -f1); [ "$s" -gt 300000000 ] && break; sleep .03; done; stopr; sleep 1
  $B "$R" Receiver $P $Q run > "$T/r2.log" 2>&1 & RP=$!
  wait $SP; RC=$?; sleep .5; r=$(grep -oE '"resumed":[0-9]+' "$T/s2.log" | grep -oE '[0-9]+' | sort -n | tail -1)
  [ $RC = 0 ] && cmp -s "$W/src/big.bin" "$R/in/big.bin" && [ "$r" -gt 100000000 ]; ok $? "$N: receiver crashes and restarts, transfer continues from $((r/1000000)) MB"
  stopr; [ -z "$(find "$R" -name '*.part' -o -name '.incoming')" ]; ok $? "$N: nothing left behind"
done
round
$J "$R" Receiver $P $Q pair > "$T/rp.log" 2>&1 & RP=$!; $G "$S" Sender $Q $P pair Receiver > "$T/sp.log" 2>&1; wait $RP
FREE=100000000 $J "$R" Receiver $P $Q run > "$T/r.log" 2>&1 & RP=$!
timeout 60 $G "$S" Sender $Q $P send Receiver "$W/src/big.bin" > "$T/s.log" 2>&1
grep -qE "Receiver is short of storage. Free up 1.[45] GB there" "$T/s.log"; ok $? "a full phone says so before anything is sent"; stopr
exit $F
