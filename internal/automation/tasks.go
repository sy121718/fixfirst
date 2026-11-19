// Package automation 保存本地自动化任务、执行步骤与证据。
// 任务只记录真实执行结果；模型文本不会改变任务状态。
package automation

import (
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

// Store 是任务的本地持久化存储。
type Store struct {
	mu    sync.Mutex
	path  string
	tasks []Task
	seq   int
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
		Tasks []Task `json:"tasks"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("解析自动化任务失败: %w", err)
	}
	store.tasks = payload.Tasks
	return store, nil
}

// saveLocked 原子写入任务文件；调用方必须持有锁。
func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	payload := struct {
		Tasks []Task `json:"tasks"`
	}{Tasks: s.tasks}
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
	s.seq++
	if task.ID == "" {
		task.ID = fmt.Sprintf("%d-%d", time.Now().Unix(), s.seq)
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
	out := append([]Task(nil), s.tasks...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// Get 按 ID 读取任务副本。
func (s *Store) Get(id string) (Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, task := range s.tasks {
		if task.ID == id {
			return task, true
		}
	}
	return Task{}, false
}
