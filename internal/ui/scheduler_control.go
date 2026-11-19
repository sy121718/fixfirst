package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/localcfg"
)

// SchedulerState 是常驻执行器的桌面状态。
type SchedulerState struct {
	Running   bool
	PID       int
	UpdatedAt time.Time
	Schedules int
	Binary    string
	Err       string
}

// SchedulerStatus 读取心跳与可执行文件位置。
func SchedulerStatus() SchedulerState {
	state := SchedulerState{Binary: schedulerBinaryPath()}
	storeCfg, err := localcfg.Open()
	if err != nil {
		state.Err = err.Error()
		return state
	}
	heartbeat, running := automation.ReadHeartbeat(storeCfg.Path("scheduler-heartbeat.json"), 90*time.Second)
	state.Running = running
	state.PID = heartbeat.PID
	state.UpdatedAt = heartbeat.UpdatedAt
	state.Schedules = heartbeat.Schedules
	return state
}

// StartScheduler 启动同目录下的常驻执行器。
func StartScheduler() error {
	path := schedulerBinaryPath()
	if path == "" {
		return &schedulerError{message: "未找到 mygo-seo-scheduler；请与桌面程序一同安装"}
	}
	storeCfg, err := localcfg.Open()
	if err != nil {
		return err
	}
	logPath := storeCfg.Path("logs/scheduler.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return err
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	cmd := exec.Command(path)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := startDetached(cmd); err != nil {
		logFile.Close()
		return err
	}
	return nil
}

// schedulerBinaryPath 查找与桌面程序同目录的调度器，或 PATH 中的调度器。
func schedulerBinaryPath() string {
	if executable, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(executable), "mygo-seo-scheduler")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	if path, err := exec.LookPath("mygo-seo-scheduler"); err == nil {
		return path
	}
	return ""
}

type schedulerError struct{ message string }

func (e *schedulerError) Error() string { return e.message }
