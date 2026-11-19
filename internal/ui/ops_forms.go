package ui

import "io"

// opsForms 保存操作层独有的草稿与结果；付费检查的进度按站点隔离。
type opsForms struct {
	rankChecks         map[string]rankCheckStatus // 由 Shell.rankMu 保护。
	rankCheckSubmitted bool                       // 仅由当前弹窗在界面线程设置。
	commandDraft       string
	commandRunner      func(args []string, stdout, stderr io.Writer) int
}

// rankCheckStatus 是一个站点最近一次付费检查的状态。
type rankCheckStatus struct {
	notice  string
	running bool
	failed  bool
}
