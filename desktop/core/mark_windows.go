package core

import "os"

// markDownloaded tells Windows the file came from another machine, so SmartScreen checks it.
func markDownloaded(p string) {
	_ = os.WriteFile(p+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o644)
}
