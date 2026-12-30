package core

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var risky = map[string]bool{"": true, ".app": true, ".pkg": true, ".dmg": true, ".command": true, ".sh": true, ".zip": true, ".terminal": true, ".jar": true, ".tool": true, ".workflow": true, ".scpt": true, ".iso": true, ".tar": true, ".gz": true}

// markDownloaded tells macOS that a program or archive came from another machine, so
// Gatekeeper checks it. Photos and documents are left alone.
func markDownloaded(p string) {
	if risky[strings.ToLower(filepath.Ext(p))] {
		_ = exec.Command("/usr/bin/xattr", "-w", "com.apple.quarantine", fmt.Sprintf("0081;%x;Wifihole;", time.Now().Unix()), p).Run()
	}
}
