package main

import (
	"os/exec"
	"syscall"
)

func explore(folder, target string) {
	c := exec.Command("explorer.exe")
	line := `explorer.exe "` + folder + `"`
	if target != "" {
		line = `explorer.exe /select,"` + target + `"`
	}
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: line}
	_ = c.Start()
}
