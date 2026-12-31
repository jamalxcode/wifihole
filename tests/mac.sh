#!/bin/bash
# Installs the built app on a Mac and uses it the way Finder would.
set -ex
cd "$(dirname "$0")/.."; APP=desktop/build/bin/Wifihole.app; OUT=dist
ditto -x -k dist/Wifihole-mac.zip /tmp/unzipped; APP=/tmp/unzipped/Wifihole.app
codesign --verify --deep --strict $APP
lipo -archs $APP/Contents/MacOS/Wifihole; plutil -lint $APP/Contents/Info.plist
ditto $APP /Applications/Wifihole.app
/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f /Applications/Wifihole.app
/System/Library/CoreServices/pbs -update || true
open /Applications/Wifihole.app; sleep 12
echo one > "/tmp/first file.txt"; echo two > /tmp/second.txt
osascript -l JavaScript -e 'ObjC.import("AppKit"); const b=$.NSPasteboard.pasteboardWithUniqueName; b.clearContents; b.writeObjects($([$.NSURL.fileURLWithPath("/tmp/first file.txt"),$.NSURL.fileURLWithPath("/tmp/second.txt")])); const ok=$.NSPerformService($("Send with Wifihole"),b); console.log("SERVICE "+ok); if(!ok) throw "service failed"'
sleep 3; screencapture -x $OUT/screen-mac.png || true
/System/Library/CoreServices/pbs -dump_pboard 2>/dev/null | grep -i -A3 -B8 wifihole | head -40 || true
pgrep -x Wifihole; lsof -nP -iUDP:47810
