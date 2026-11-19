//go:build windows

package ui

import (
	"os/exec"
	"syscall"
)

// startDetached 在 Windows 上用独立进程组启动。
func startDetached(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008}
	return cmd.Start()
}
