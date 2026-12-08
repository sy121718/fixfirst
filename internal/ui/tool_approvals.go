package ui

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// toolApprovalWait 是一次等待人工确认的写操作/付费调用；只在内存中保留。
type toolApprovalWait struct {
	ID, Role, Site, Tool, Params string
	Created                      time.Time
	decision                     chan bool
}

// toolApprovalBroker 让运行中的角色工具请求暂停，由界面批准后立即执行原参数。
type toolApprovalBroker struct {
	mu      sync.Mutex
	seq     int
	pending map[string]*toolApprovalWait
	notify  func()
}

func (b *toolApprovalBroker) setNotify(notify func()) {
	b.mu.Lock()
	b.notify = notify
	b.mu.Unlock()
}

// request 登记一次请求并等待批准；拒绝、取消或超时都不会执行。
func (b *toolApprovalBroker) request(ctx context.Context, role, site, tool, params string) (bool, error) {
	b.mu.Lock()
	if b.pending == nil {
		b.pending = make(map[string]*toolApprovalWait)
	}
	b.seq++
	wait := &toolApprovalWait{
		ID: fmt.Sprintf("a%d", b.seq), Role: role, Site: site, Tool: tool, Params: params,
		Created: time.Now(), decision: make(chan bool, 1),
	}
	b.pending[wait.ID] = wait
	notify := b.notify
	b.mu.Unlock()
	if notify != nil {
		notify()
	}
	timer := time.NewTimer(2 * time.Minute)
	defer timer.Stop()
	select {
	case approved := <-wait.decision:
		return approved, nil
	case <-ctx.Done():
		b.remove(wait.ID)
		return false, errors.New("审批等待已取消，未执行")
	case <-timer.C:
		b.remove(wait.ID)
		return false, errors.New("审批等待超时，未执行")
	}
}

func (b *toolApprovalBroker) remove(id string) {
	b.mu.Lock()
	delete(b.pending, id)
	notify := b.notify
	b.mu.Unlock()
	if notify != nil {
		notify()
	}
}

// resolve 只允许批准或拒绝一次；请求已消失时返回 false。
func (b *toolApprovalBroker) resolve(id string, approved bool) bool {
	b.mu.Lock()
	wait, ok := b.pending[id]
	if ok {
		delete(b.pending, id)
	}
	notify := b.notify
	b.mu.Unlock()
	if ok {
		wait.decision <- approved
	}
	if notify != nil {
		notify()
	}
	return ok
}

// renderToolApprovals 在 AI 工作台顶部显示所有等待人工确认的调用。
func (s *Shell) renderToolApprovals(c *ui.Context, t *ui.Theme) {
	waits := s.toolApprovals.list()
	if len(waits) == 0 {
		return
	}
	uiCard(c, t, func() {
		sectionHeading(c, t, "等待审批的写操作/付费调用", fmt.Sprintf("%d 项", len(waits)))
		settingsNote(c, "批准后会立即按下列参数执行；拒绝或 2 分钟未处理则不执行。", t.Warning)
		for _, wait := range waits {
			ui.Column(c).FillWidth().Gap(4).Padding(10, 10).Radius(8).Border(1, t.Border).Children(func() {
				ui.Text(c, wait.Role+" · "+wait.Tool).FontSize(13).FontWeight(600)
				if wait.Site != "" {
					settingsNote(c, "站点："+wait.Site, t.TextMuted)
				}
				settingsNote(c, "参数（批准后按完整内容执行）："+wait.Params, t.TextMuted)
				ui.Row(c).Wrap().Gap(8).Children(func() {
					if primaryButton(c, "批准并执行").Clicked() {
						s.toolApprovals.resolve(wait.ID, true)
					}
					if ui.Button(c, "拒绝").Clicked() {
						s.toolApprovals.resolve(wait.ID, false)
					}
				})
			})
		}
	})
}

func (b *toolApprovalBroker) list() []toolApprovalWait {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]toolApprovalWait, 0, len(b.pending))
	for _, wait := range b.pending {
		out = append(out, *wait)
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Created.Before(out[i].Created) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
