//go:build !windows

package ui

import (
	"os/exec"
	"syscall"
)

// startDetached 让常驻执行器脱离桌面进程组。
func startDetached(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
