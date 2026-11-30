// Package automation 保存本地自动化任务、执行步骤与证据。
// 任务只记录真实执行结果；模型文本不会改变任务状态。
package automation

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"mygo-seo/internal/contracts"
)

// Status 是任务的生命周期状态。
type Status string

const (
	// StatusQueued 表示任务已创建但尚未开始。
	StatusQueued Status = "queued"
	// StatusRunning 表示任务正在执行。
	StatusRunning Status = "running"
	// StatusComplete 表示任务成功完成。
	StatusComplete Status = "complete"
	// StatusFailed 表示任务失败。
	StatusFailed Status = "failed"
	// StatusWaitingApproval 保留给需要人工确认的写操作。
	StatusWaitingApproval Status = "waiting_approval"
)

// Trigger 表示任务由什么触发。
type Trigger string

const (
	// TriggerManual 表示用户手动运行。
	TriggerManual Trigger = "manual"
	// TriggerScheduled 表示由计划任务触发。
	TriggerScheduled Trigger = "scheduled"
)

// Step 是任务中的一步。
type Step struct {
	Title     string    `json:"title"`
	Status    Status    `json:"status"`
	Detail    string    `json:"detail,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Evidence 是一条可追溯的结果证据。
type Evidence struct {
	Label  string    `json:"label"`
	Detail string    `json:"detail,omitempty"`
	At     time.Time `json:"at"`
}

// Task 是一次自动化执行。
type Task struct {
	ID            string            `json:"id"`
	Title         string            `json:"title"`
	SiteKey       string            `json:"siteKey"`
	SiteLabel     string            `json:"siteLabel"`
	Workflow      string            `json:"workflow"`
	WorkflowTitle string            `json:"workflowTitle"`
	Status        Status            `json:"status"`
	Trigger       Trigger           `json:"trigger"`
	CreatedAt     time.Time         `json:"createdAt"`
	UpdatedAt     time.Time         `json:"updatedAt"`
	Steps         []Step            `json:"steps"`
	Evidence      []Evidence        `json:"evidence,omitempty"`
	Result        *contracts.Result `json:"result,omitempty"`
	Error         string            `json:"error,omitempty"`
}

// Schedule 是一个本地计划任务；桌面运行时由进程内调度器触发。
type Schedule struct {
	ID            string    `json:"id"`
	SiteKey       string    `json:"siteKey"`
	SiteDomain    string    `json:"siteDomain"`
	SiteLabel     string    `json:"siteLabel"`
	WorkspaceID   int64     `json:"workspaceId"`
	SiteID        int64     `json:"siteId"`
	WorkflowID    string    `json:"workflowId"`
	WorkflowTitle string    `json:"workflowTitle"`
	Frequency     string    `json:"frequency"` // daily / weekly / monthly
	Hour          int       `json:"hour"`
	Minute        int       `json:"minute"`
	Enabled       bool      `json:"enabled"`
	LastRun       time.Time `json:"lastRun,omitempty"`
	NextRun       time.Time `json:"nextRun"`
}

// Store 是任务的本地持久化存储。
type Store struct {
	mu        sync.Mutex
	path      string
	db        *sql.DB
	tasks     []Task
	schedules []Schedule
	seq       int
}

// OpenStore 读取任务文件；不存在时返回空存储。
func OpenStore(path string) (*Store, error) {
	store := &Store{path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return store, nil
		}
		return nil, err
	}
	var payload struct {
		Tasks     []Task     `json:"tasks"`
		Schedules []Schedule `json:"schedules"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("解析自动化任务失败: %w", err)
	}
	store.tasks = payload.Tasks
	store.schedules = payload.Schedules
	return store, nil
}

// reloadLocked 在每次读写前同步磁盘，桌面与常驻执行器共用同一文件。
func (s *Store) reloadLocked() {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var payload struct {
		Tasks     []Task     `json:"tasks"`
		Schedules []Schedule `json:"schedules"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return
	}
	s.tasks, s.schedules = payload.Tasks, payload.Schedules
}

// saveLocked 原子写入任务文件；调用方必须持有锁。
func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	payload := struct {
		Tasks     []Task     `json:"tasks"`
		Schedules []Schedule `json:"schedules"`
	}{Tasks: s.tasks, Schedules: s.schedules}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, s.path)
}

// Create 创建并持久化一个任务。
func (s *Store) Create(task Task) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.createSQL(task)
	}
	s.reloadLocked()
	s.seq++
	if task.ID == "" {
		task.ID = fmt.Sprintf("%d-%d", time.Now().UnixNano(), s.seq)
	}
	now := time.Now().UTC()
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	task.UpdatedAt = now
	s.tasks = append(s.tasks, task)
	if err := s.saveLocked(); err != nil {
		s.tasks = s.tasks[:len(s.tasks)-1]
		return Task{}, err
	}
	return task, nil
}

// Update 修改任务并持久化。
func (s *Store) Update(id string, mutate func(*Task)) (Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.updateSQL(id, mutate)
	}
	s.reloadLocked()
	for i := range s.tasks {
		if s.tasks[i].ID != id {
			continue
		}
		mutate(&s.tasks[i])
		s.tasks[i].UpdatedAt = time.Now().UTC()
		_ = s.saveLocked()
		return s.tasks[i], true
	}
	return Task{}, false
}

// List 返回按创建时间倒序的任务副本。
func (s *Store) List() []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.listSQL()
	}
	s.reloadLocked()
	out := append([]Task(nil), s.tasks...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// ListForSite 只返回目标站点的任务副本。完整属性键在数据库侧过滤，
// 避免为其他站点反序列化整表；文件存储按站点键在内存过滤。
func (s *Store) ListForSite(siteKey string) []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	if siteKey == "" {
		return nil
	}
	if s.db != nil {
		return s.listForSiteSQL(siteKey)
	}
	s.reloadLocked()
	out := make([]Task, 0, len(s.tasks))
	for _, task := range s.tasks {
		if task.SiteKey == siteKey {
			out = append(out, task)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// Get 按 ID 读取任务副本。
func (s *Store) Get(id string) (Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.getSQL(id)
	}
	s.reloadLocked()
	for _, task := range s.tasks {
		if task.ID == id {
			return task, true
		}
	}
	return Task{}, false
}

// AddSchedule 创建计划任务并计算下一次运行时间。
func (s *Store) AddSchedule(schedule Schedule, now time.Time) (Schedule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.addScheduleSQL(schedule, now)
	}
	s.reloadLocked()
	s.seq++
	schedule.ID = fmt.Sprintf("plan-%d-%d", now.UnixNano(), s.seq)
	schedule.Enabled = true
	schedule.NextRun = nextRun(schedule, now)
	s.schedules = append(s.schedules, schedule)
	if err := s.saveLocked(); err != nil {
		s.schedules = s.schedules[:len(s.schedules)-1]
		return Schedule{}, err
	}
	return schedule, nil
}

// ListSchedules 返回计划任务副本。
func (s *Store) ListSchedules() []Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.listSchedulesSQL()
	}
	s.reloadLocked()
	out := append([]Schedule(nil), s.schedules...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].NextRun.Before(out[j].NextRun) })
	return out
}

// ToggleSchedule 启用或暂停计划任务。
func (s *Store) ToggleSchedule(id string, enabled bool, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.toggleScheduleSQL(id, enabled, now)
	}
	s.reloadLocked()
	for i := range s.schedules {
		if s.schedules[i].ID != id {
			continue
		}
		s.schedules[i].Enabled = enabled
		if enabled {
			s.schedules[i].NextRun = nextRun(s.schedules[i], now)
		}
		_ = s.saveLocked()
		return true
	}
	return false
}

// DueSchedules 返回已经到期的计划任务。
func (s *Store) DueSchedules(now time.Time) []Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.dueSchedulesSQL(now)
	}
	s.reloadLocked()
	var out []Schedule
	for _, schedule := range s.schedules {
		if !schedule.Enabled || schedule.NextRun.IsZero() || schedule.NextRun.After(now) {
			continue
		}
		out = append(out, schedule)
	}
	return out
}

// MarkScheduleRun 记录一次触发并推进下一次时间。
func (s *Store) MarkScheduleRun(id string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		s.markScheduleRunSQL(id, now)
		return
	}
	s.reloadLocked()
	for i := range s.schedules {
		if s.schedules[i].ID != id {
			continue
		}
		s.schedules[i].LastRun = now
		s.schedules[i].NextRun = nextRun(s.schedules[i], now)
		_ = s.saveLocked()
		return
	}
}

// nextRun 按日/周/月计算下一次运行时间。
func nextRun(schedule Schedule, from time.Time) time.Time {
	hour, minute := schedule.Hour, schedule.Minute
	if hour < 0 || hour > 23 {
		hour = 9
	}
	if minute < 0 || minute > 59 {
		minute = 0
	}
	local := from.Local()
	switch schedule.Frequency {
	case "weekly":
		target := time.Weekday(1)
		for d := 0; d < 7; d++ {
			day := local.AddDate(0, 0, d)
			if day.Weekday() != target {
				continue
			}
			candidate := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, local.Location())
			if candidate.After(local) {
				return candidate
			}
		}
		day := local.AddDate(0, 0, 7)
		return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, local.Location())
	case "monthly":
		candidate := time.Date(local.Year(), local.Month(), 1, hour, minute, 0, 0, local.Location())
		if candidate.After(local) {
			return candidate
		}
		return time.Date(local.Year(), local.Month()+1, 1, hour, minute, 0, 0, local.Location())
	default:
		candidate := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, local.Location())
		if candidate.After(local) {
			return candidate
		}
		return candidate.AddDate(0, 0, 1)
	}
}
