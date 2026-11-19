//go:build !linux

package dshteam

import "os"

// 未核实其他平台的安装布局，不猜路径或执行 PATH 上的命令。
func localManifest() *os.File { return nil }
