package automation

import (
	"encoding/json"
	"os"
	"time"
)

// Heartbeat 是常驻调度器写给桌面的运行状态。
type Heartbeat struct {
	PID       int       `json:"pid"`
	UpdatedAt time.Time `json:"updatedAt"`
	Schedules int       `json:"schedules"`
}

// WriteHeartbeat 原子写入心跳文件。
func WriteHeartbeat(path string, heartbeat Heartbeat) error {
	data, err := json.MarshalIndent(heartbeat, "", "  ")
	if err != nil {
		return err
	}
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, path)
}

// ReadHeartbeat 读取心跳；超过 maxAge 视为未运行。
func ReadHeartbeat(path string, maxAge time.Duration) (Heartbeat, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Heartbeat{}, false
	}
	var heartbeat Heartbeat
	if err := json.Unmarshal(data, &heartbeat); err != nil {
		return Heartbeat{}, false
	}
	if maxAge > 0 && time.Since(heartbeat.UpdatedAt) > maxAge {
		return heartbeat, false
	}
	return heartbeat, true
}

// RemoveHeartbeat 在守护进程退出时移除心跳。
func RemoveHeartbeat(path string) {
	_ = os.Remove(path)
}
