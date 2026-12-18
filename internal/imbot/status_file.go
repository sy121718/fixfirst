package imbot

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// WriteRuntimeStatus 原子写入机器人运行状态快照（不含密钥）。
func WriteRuntimeStatus(path string, status RuntimeStatus) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(status, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".imbot-status-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// ReadRuntimeStatus 读取状态快照；若超过 maxAge 则视为过期。
func ReadRuntimeStatus(path string, maxAge time.Duration) (RuntimeStatus, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return RuntimeStatus{}, false
	}
	var status RuntimeStatus
	if err := json.Unmarshal(data, &status); err != nil {
		return RuntimeStatus{}, false
	}
	if maxAge > 0 && time.Since(status.UpdatedAt) > maxAge {
		return status, false
	}
	return status, true
}
