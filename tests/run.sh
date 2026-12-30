#!/bin/bash
# Runs the desktop engine and the Android engine against each other on this machine.
export LC_ALL=C.UTF-8
cd "$(dirname "$0")"; W=$(mktemp -d); trap 'kill $(jobs -p) 2>/dev/null; rm -rf "$W"' EXIT
(cd ../desktop && go build -o "$W/go" ./cmd/whtest) || exit 1
mkdir -p "$W/cls" && javac --release 11 -d "$W/cls" ../android/app/src/main/java/company/sala/wifihole/core/*.java JTest.java 2>/dev/null || exit 1
G="$W/go"; J="java -cp $W/cls JTest"; F=0
ok() { if [ "$1" = 0 ]; then echo "PASS  $2"; else echo "FAIL  $2"; F=1; for l in "$W"/*$P.log; do echo "$l"; tail -n 4 "$l"; done; fi; }
mkdir -p "$W/src/Trip/day 1"; head -c 90000000 /dev/urandom > "$W/src/video صيف.mp4"; echo hi > "$W/src/a.txt"; : > "$W/src/empty.txt"
head -c 3000000 /dev/urandom > "$W/src/Trip/day 1/x.jpg"; echo n > "$W/src/Trip/n.txt"
P=48000
pair() { # receiver-kind mode sender-kind files...
  P=$((P+2)); R="$W/r$P"; S="$W/s$P"; mkdir -p "$R/in" "$S/in"; local rk="$1" mode="$2" sk="$3"; shift 3
  $rk "$R" Receiver $P $((P+1)) "$mode" > "$W/r$P.log" 2>&1 & RP=$!
  timeout 60 $sk "$S" Sender $((P+1)) $P accept send Receiver "$@" > "$W/s$P.log" 2>&1; RC=$?; sleep .4
}
stopr() { kill $RP 2>/dev/null; wait $RP 2>/dev/null; }
codes() { a=$(grep -oE 'code"?[=:]"?[0-9]{4}' "$W/r$P.log"|grep -oE '[0-9]{4}'|head -1); b=$(grep -oE 'code"?[=:]"?[0-9]{4}' "$W/s$P.log"|grep -oE '[0-9]{4}'|head -1); [ -n "$a" ] && [ "$a" = "$b" ]; }
for c in "$G|$J|desktop to phone" "$J|$G|phone to desktop" "$G|$G|desktop to desktop" "$J|$J|phone to phone"; do
  IFS='|' read -r A B N <<< "$c"
  pair "$B" accept "$A" "$W/src/video صيف.mp4" "$W/src/a.txt" "$W/src/empty.txt"
  cmp -s "$W/src/video صيف.mp4" "$R/in/video صيف.mp4" && cmp -s "$W/src/a.txt" "$R/in/a.txt" && [ -f "$R/in/empty.txt" ] && [ $RC = 0 ]; ok $? "$N: 90 MB video, text and empty file arrive identical"
  codes; ok $? "$N: both screens show the same code"; stopr
  pair "$B" decline "$A" "$W/src/a.txt"; [ $RC = 1 ] && [ -z "$(ls "$R/in")" ] && grep -q declined "$W/s$P.log"; ok $? "$N: decline saves nothing"; stopr
  pair "$B" hidden "$A" "$W/src/a.txt"; [ $RC = 3 ] && [ -z "$(ls "$R/in")" ]; ok $? "$N: a hidden device can't be found"; stopr
done
pair "$J" accept "$G" "$W/src/Trip"; diff -r "$W/src/Trip" "$R/in/Trip" >/dev/null; ok $? "folder keeps its structure (desktop to phone)"; stopr
pair "$G" always "$G" "$W/src/Trip"; diff -r "$W/src/Trip" "$R/in/Trip" >/dev/null; ok $? "folder keeps its structure (desktop to desktop)"
timeout 60 $G "$S" Sender $((P+1)) $P accept send Receiver "$W/src/a.txt" "$W/src/Trip" > "$W/s2.log" 2>&1
[ "$(grep -c '"in".*"waiting"' "$W/r$P.log")" = 1 ] && [ -d "$R/in/Trip (1)" ]; ok $? "an always-accepted device isn't asked about again, and nothing is overwritten"; stopr
# sender gives up while the question is on screen
P=$((P+2)); mkdir -p "$W/r$P/in" "$W/s$P/in"; $J "$W/r$P" Receiver $P $((P+1)) ask > "$W/r$P.log" 2>&1 & RP=$!
timeout -s KILL 6 $G "$W/s$P" Sender $((P+1)) $P accept send Receiver "$W/src/a.txt" > "$W/s$P.log" 2>&1; sleep 1
grep -q "stopped.*cancelled" "$W/r$P.log"; ok $? "question goes away on the phone when the sender gives up"; stopr
P=$((P+2)); mkdir -p "$W/r$P/in" "$W/s$P/in"; $G "$W/r$P" Receiver $P $((P+1)) ask > "$W/r$P.log" 2>&1 & RP=$!
timeout -s KILL 6 $J "$W/s$P" Sender $((P+1)) $P accept send Receiver "$W/src/a.txt" > "$W/s$P.log" 2>&1; sleep 1
grep -q '"stopped"' "$W/r$P.log"; ok $? "question goes away on the desktop when the sender gives up"; stopr
exit $F
