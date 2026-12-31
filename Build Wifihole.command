#!/bin/bash
# Double-click this on a Mac to build Wifihole and install it in Applications.
cd "$(dirname "$0")" && bash build/build.sh; echo; read -n 1 -s -r -p "Press any key to close this window."
