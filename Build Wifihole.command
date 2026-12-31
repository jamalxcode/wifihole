#!/bin/bash
# Double-click this on a Mac to build Wifihole and install it in Applications.
cd "$(dirname "$0")" && mkdir -p dist
bash build/build.sh "$@" 2>&1 | tee dist/build-output.txt
echo "FINISHED ${PIPESTATUS[0]}" >> dist/build-output.txt
echo; read -n 1 -s -r -p "Press any key to close this window."
