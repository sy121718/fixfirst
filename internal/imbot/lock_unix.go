//go:build !windows

package imbot

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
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
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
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
	err1 := syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	err2 := l.file.Close()
	l.file = nil
	if err1 != nil {
		return err1
	}
	return err2
}
