package dshteam

import (
	"os"
	"path/filepath"
	"syscall"
)

// 仅识别核实过的 Linux 安装布局；逐级固定目录描述符，不跟随链接、执行入口或扫描 DSH_HOME。
func localManifest() *os.File {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return nil
	}
	const flags = syscall.O_RDONLY | syscall.O_CLOEXEC | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	fd, err := syscall.Open(home, flags|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil
	}
	for _, dir := range [...]string{".dsh", "vendor", "dsh-cli", "node_modules", "@deepseek-ai", "dsh"} {
		next, err := syscall.Openat(fd, dir, flags|syscall.O_DIRECTORY, 0)
		syscall.Close(fd)
		if err != nil {
			return nil
		}
		fd = next
	}
	file, err := syscall.Openat(fd, "package.json", flags, 0)
	syscall.Close(fd)
	if err != nil {
		return nil
	}
	return os.NewFile(uintptr(file), "DSH CLI package.json")
}
