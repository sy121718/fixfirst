//go:build windows

package imbot

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// ProcessLock 保证同一台机器上只有一个进程拉取入站机器人消息。
type ProcessLock struct {
	file *os.File
}

// TryAcquireLock 以非阻塞方式尝试获取文件锁。
func TryAcquireLock(path string) (*ProcessLock, bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, false, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	var ol windows.Overlapped
	err = windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		1,
		0,
		&ol,
	)
	if err != nil {
		_ = f.Close()
		if err == windows.ERROR_LOCK_VIOLATION {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &ProcessLock{file: f}, true, nil
}

// Release 释放文件锁。
func (l *ProcessLock) Release() error {
	if l == nil || l.file == nil {
		return nil
	}
	var ol windows.Overlapped
	err1 := windows.UnlockFileEx(windows.Handle(l.file.Fd()), 0, 1, 0, &ol)
	err2 := l.file.Close()
	l.file = nil
	if err1 != nil {
		return err1
	}
	return err2
}
